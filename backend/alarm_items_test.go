package main

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"strings"
	"testing"
	"time"
)

// PR 6b (ADR 0314): an active alarm names the item it is on and the larger item
// that item is part of, one level up. Only the alarm card shows it.

func firingEngineStatus(t *testing.T, rule alarmRule) alarmStatus {
	t.Helper()
	rule.Enabled, rule.DwellSeconds, rule.Op, rule.Value = true, 0, alarmOpBelow, 12
	if rule.Path == "" {
		rule.Path = "electrical.batteries.2.voltage"
	}
	engine := newAlarmEngine()
	events := engine.evaluate([]alarmRule{rule}, func(string) alarmSample {
		return alarmSample{Value: 11, Present: true, LastSeen: alarmNow}
	}, alarmNow)
	if len(events) != 1 {
		t.Fatalf("want one raise, got %d", len(events))
	}
	active := engine.active()
	if len(active) != 1 {
		t.Fatalf("want one active alarm, got %d", len(active))
	}
	return active[0]
}

func TestEngineStatusCarriesTheRulesItem(t *testing.T) {
	rule := validRule()
	rule.ItemID = "battery"
	if got := firingEngineStatus(t, rule).ItemID; got != "battery" {
		t.Fatalf("item_id %q, want battery", got)
	}
}

func TestEngineStatusOfARoleRuleCarriesTheItemTheRoleNames(t *testing.T) {
	rule := validRule()
	rule.ItemID, rule.Role = "", "house_bank"
	rule.resolvedItemID = "bank-item"
	if got := firingEngineStatus(t, rule).ItemID; got != "bank-item" {
		t.Fatalf("item_id %q, want bank-item", got)
	}
}

func TestEngineStatusOfAVesselRuleCarriesNoItem(t *testing.T) {
	rule := validRule() // ItemID is the Vessel
	if got := firingEngineStatus(t, rule).ItemID; got != "" {
		t.Fatalf("a Vessel rule carries no item, got %q", got)
	}
	rule.ItemID = ""
	if got := firingEngineStatus(t, rule).ItemID; got != "" {
		t.Fatalf("a rule with no item carries none, got %q", got)
	}
}

func TestResolvingARoleRecordsTheItemAndItIsNotSerialised(t *testing.T) {
	refs := []equipmentRef{{ID: "bank-item", Name: "House bank", Source: "electrical.batteries.2", Group: sourceBattery}}
	rules := []alarmRule{{ID: "r", Role: "house_bank", Reading: "voltage"}}
	out := resolveAlarmRulePathsWith(rules, refs, func() (vesselRoles, error) {
		return vesselRoles{HouseBank: "bank-item"}, nil
	})
	if out[0].resolvedItemID != "bank-item" || out[0].heldBy() != "bank-item" {
		t.Fatalf("resolvedItemID %q heldBy %q", out[0].resolvedItemID, out[0].heldBy())
	}
	raw, err := json.Marshal(out[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "bank-item") {
		t.Fatalf("the item a role resolved to must not be serialised: %s", raw)
	}
}

func TestResolvingARoleWithTheWrongGroupRecordsNoItem(t *testing.T) {
	refs := []equipmentRef{{ID: "x", Name: "X", Source: "tanks.fuel.1", Group: sourceTank}}
	out := resolveAlarmRulePathsWith([]alarmRule{{ID: "r", Role: "house_bank", Reading: "voltage"}}, refs,
		func() (vesselRoles, error) { return vesselRoles{HouseBank: "x"}, nil })
	if out[0].Path != "" || out[0].heldBy() != "" {
		t.Fatalf("a rule that watches nothing holds no item: path %q heldBy %q", out[0].Path, out[0].heldBy())
	}
}

func alarmOn(itemID string) alarmStatus {
	return alarmStatus{RuleID: "r-" + itemID, ItemID: itemID, Path: "p"}
}

func TestWithAlarmItemsNamesTheItemAndItsParent(t *testing.T) {
	engine, vessel := "engine", "vessel"
	refs := []equipmentRef{
		{ID: "battery", Name: "Port starter battery", PartOf: engine},
		{ID: engine, Name: "Port engine", PartOf: "boat-part"},
		{ID: "boat-part", Name: "Engine room"},
		{ID: vessel, Name: "Pikorua"},
	}
	got := withAlarmItems([]alarmStatus{alarmOn("battery")}, refs)[0]
	if got.ItemID != "battery" || got.ItemName != "Port starter battery" || got.PartOf != engine || got.PartOfName != "Port engine" {
		t.Fatalf("got %+v", got)
	}
	if strings.Contains(got.PartOfName, "Engine room") || got.PartOf == "boat-part" {
		t.Fatalf("one level only, never the grandparent: %+v", got)
	}
}

func TestWithAlarmItemsAnItemWithNoParentHasNoPartOf(t *testing.T) {
	got := withAlarmItems([]alarmStatus{alarmOn("engine")}, []equipmentRef{{ID: "engine", Name: "Port engine"}})[0]
	if got.ItemName != "Port engine" || got.PartOf != "" || got.PartOfName != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestWithAlarmItemsAnItemMayBePartOfTheVessel(t *testing.T) {
	refs := []equipmentRef{{ID: "bank", Name: "House bank", PartOf: alarmVesselItemID}, {ID: alarmVesselItemID, Name: "Pikorua"}}
	got := withAlarmItems([]alarmStatus{alarmOn("bank")}, refs)[0]
	if got.PartOf != alarmVesselItemID || got.PartOfName != "Pikorua" {
		t.Fatalf("got %+v", got)
	}
}

func TestWithAlarmItemsLeavesAnAlarmWithNoItemAlone(t *testing.T) {
	refs := []equipmentRef{{ID: "engine", Name: "Port engine"}}
	got := withAlarmItems([]alarmStatus{{RuleID: "gauge", Path: "depth"}}, refs)[0]
	if got.ItemID != "" || got.ItemName != "" || got.PartOf != "" || got.PartOfName != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestWithAlarmItemsDropsAnItemTheStoreNoLongerHolds(t *testing.T) {
	got := withAlarmItems([]alarmStatus{alarmOn("gone")}, []equipmentRef{{ID: "engine", Name: "Port engine"}})[0]
	if got.ItemID != "" || got.ItemName != "" {
		t.Fatalf("an item that is not there is named by nothing: %+v", got)
	}
}

func TestAlarmStatusJSONOmitsEmptyItemFields(t *testing.T) {
	raw, err := json.Marshal(alarmStatus{RuleID: "r"})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"item_id", "item_name", "part_of", "part_of_name"} {
		if strings.Contains(string(raw), `"`+key+`"`) {
			t.Fatalf("%s should be omitted when empty: %s", key, raw)
		}
	}
	raw, _ = json.Marshal(alarmStatus{RuleID: "r", ItemID: "a", ItemName: "A", PartOf: "b", PartOfName: "B"})
	for _, key := range []string{"item_id", "item_name", "part_of", "part_of_name"} {
		if !strings.Contains(string(raw), `"`+key+`"`) {
			t.Fatalf("%s missing: %s", key, raw)
		}
	}
}

// ── end to end through activeAlarms ────────────────────────────────────────

func whereTest(t *testing.T) *documentStore {
	t.Helper()
	t.Setenv("SETTINGS_FILE", writeTestSettings(t, "127.0.0.1", 3000))
	store := vesselFixtureStore(t)
	withTempAlarmRules(t)
	invalidateSourceItems()
	original := globalAlarmEngine
	globalAlarmEngine = newAlarmEngine()
	t.Cleanup(func() { globalAlarmEngine = original })
	return store
}

func activeByRule(t *testing.T, ruleID string) alarmStatus {
	t.Helper()
	for _, a := range activeAlarms() {
		if a.RuleID == ruleID {
			return a
		}
	}
	t.Fatalf("no active alarm for rule %s in %+v", ruleID, activeAlarms())
	return alarmStatus{}
}

func TestActiveAlarmsAStoredItemRuleNamesItsItemAndParent(t *testing.T) {
	store := whereTest(t)
	withGlobalSnapshot(t, snapshotWithSelfDelta("electrical.batteries.7.voltage", 11.0, alarmNow))
	engine, err := store.CreateEquipment(equipmentItem{Name: "Port engine"})
	if err != nil {
		t.Fatal(err)
	}
	battery, err := store.CreateEquipment(equipmentItem{
		Name: "Port starter battery", System: sourceSystem(sourceBattery), Quantity: 1,
		Sources: oneSource("electrical.batteries.7"), PartOf: &engine.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	rule := validRule()
	rule.ItemID, rule.SourceGroup, rule.Reading, rule.Path, rule.DwellSeconds = battery.ID, string(sourceBattery), "voltage", "", 0
	created, err := createAlarmRule(rule)
	if err != nil {
		t.Fatal(err)
	}
	evaluateAlarmsOnce(alarmNow)

	got := activeByRule(t, created.ID)
	if got.ItemID != battery.ID || got.ItemName != "Port starter battery" || got.PartOf != engine.ID || got.PartOfName != "Port engine" {
		t.Fatalf("got %+v", got)
	}
}

func TestActiveAlarmsARoleRuleCarriesTheItemTheRoleNames(t *testing.T) {
	store := whereTest(t)
	withGlobalSnapshot(t, snapshotWithSelfDelta("electrical.batteries.7.voltage", 11.0, alarmNow))
	bank, err := store.CreateEquipment(equipmentItem{
		Name: "House bank", System: sourceSystem(sourceBattery), Quantity: 1, Sources: oneSource("electrical.batteries.7"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SETTINGS_FILE", writeVesselTestSettings(t, "roles:\n  house_bank: "+bank.ID+"\n"))
	invalidateSourceItems()
	rule := validRule()
	rule.ItemID, rule.Role, rule.Reading, rule.Path, rule.DwellSeconds = "", "house_bank", "voltage", "", 0
	created, err := createAlarmRule(rule)
	if err != nil {
		t.Fatal(err)
	}
	evaluateAlarmsOnce(alarmNow)

	got := activeByRule(t, created.ID)
	if got.ItemID != bank.ID || got.ItemName != "House bank" {
		t.Fatalf("got %+v", got)
	}
}

func TestActiveAlarmsAVesselRuleCarriesNoItemEvenOnAnItemsSourcePath(t *testing.T) {
	store := whereTest(t)
	withGlobalSnapshot(t, snapshotWithSelfDelta("electrical.batteries.7.voltage", 11.0, alarmNow))
	if _, err := store.CreateEquipment(equipmentItem{
		Name: "Port starter battery", System: sourceSystem(sourceBattery), Quantity: 1, Sources: oneSource("electrical.batteries.7"),
	}); err != nil {
		t.Fatal(err)
	}
	// A Vessel rule on a path under that item's source. Saving one is refused
	// and an item claims them, so the stored row is written straight in.
	rule := validRule()
	rule.Reading, rule.Path, rule.DwellSeconds = "electrical.batteries.7.voltage", "", 0
	rule.ID = "vessel-rule-under-an-item"
	rule.ItemID = alarmVesselItemID
	tx, err := store.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := insertAlarmRuleTx(tx, rule); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := refreshAlarmRules(store); err != nil {
		t.Fatal(err)
	}
	evaluateAlarmsOnce(alarmNow)

	got := activeByRule(t, rule.ID)
	if got.ItemID != "" || got.ItemName != "" || got.PartOf != "" || got.PartOfName != "" {
		t.Fatalf("a Vessel rule names no item, whatever sits on its path: %+v", got)
	}
}

func TestActiveAlarmsATankRuleCarriesItsTank(t *testing.T) {
	whereTest(t)
	withGlobalSnapshot(t, snapshotWithSelfDelta("tanks.fuel.2.currentLevel", 0.05, alarmNow))
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 20, 10, false)
	evaluateAlarmsOnce(alarmNow)
	evaluateAlarmsOnce(alarmNow.Add(tankAlarmDwellSeconds * time.Second))

	got := activeByRule(t, tankAlarmRuleIDPrefix+tank)
	if got.ItemID != tank || got.ItemName != "Fuel starboard" {
		t.Fatalf("got %+v", got)
	}
}

func TestActiveAlarmsAPlainGaugeBandCarriesNoItem(t *testing.T) {
	whereTest(t)
	withGlobalSnapshot(t, snapshotWithSelfDelta("propulsion.port.oilPressure", 0.0, alarmNow))
	withPages(t, gaugeWidget("gauge:abcd1234", zoneGaugeConfig(0, 100,
		gaugeZone{From: 0, To: 15, State: alarmStateAlarm},
	)))
	rules := zoneDerivedAlarmRules()
	if len(rules) == 0 {
		t.Fatal("the gauge should have made a zone rule")
	}
	for _, r := range rules {
		if r.ItemID != "" {
			t.Fatalf("a band on a tile with no item has no item: %+v", r)
		}
	}
	evaluateAlarmsOnce(alarmNow)
	evaluateAlarmsOnce(alarmNow.Add(time.Minute))

	got := activeByRule(t, rules[0].ID)
	if got.ItemID != "" || got.ItemName != "" || got.PartOf != "" || got.PartOfName != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestActiveAlarmsABusNotificationCarriesNoItem(t *testing.T) {
	whereTest(t)
	withGlobalSnapshot(t, snapshotWithNotification("notifications.electrical.batteries.7.voltage", map[string]any{
		"state":   "alarm",
		"message": "Starter battery low",
		"method":  []any{"visual", "sound"},
	}))
	evaluateAlarmsOnce(alarmNow)

	alarms := activeAlarms()
	if len(alarms) != 1 {
		t.Fatalf("want the one bus alarm, got %+v", alarms)
	}
	got := alarms[0]
	if got.Path != "notifications.electrical.batteries.7.voltage" {
		t.Fatalf("unexpected alarm %+v", got)
	}
	if got.ItemID != "" || got.ItemName != "" || got.PartOf != "" || got.PartOfName != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestActiveAlarmsPartOfFollowsAnUnlinkAndADelete(t *testing.T) {
	store := whereTest(t)
	withGlobalSnapshot(t, snapshotWithSelfDelta("electrical.batteries.7.voltage", 11.0, alarmNow))
	engine, _ := store.CreateEquipment(equipmentItem{Name: "Port engine"})
	battery, err := store.CreateEquipment(equipmentItem{
		Name: "Port starter battery", System: sourceSystem(sourceBattery), Quantity: 1,
		Sources: oneSource("electrical.batteries.7"), PartOf: &engine.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	rule := validRule()
	rule.ItemID, rule.SourceGroup, rule.Reading, rule.Path, rule.DwellSeconds = battery.ID, string(sourceBattery), "voltage", "", 0
	created, err := createAlarmRule(rule)
	if err != nil {
		t.Fatal(err)
	}
	evaluateAlarmsOnce(alarmNow)
	if got := activeByRule(t, created.ID); got.PartOf != engine.ID {
		t.Fatalf("before: %+v", got)
	}

	if err := setPartOf(store, battery.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := activeByRule(t, created.ID); got.PartOf != "" || got.PartOfName != "" || got.ItemName != "Port starter battery" {
		t.Fatalf("after unlinking the parent: %+v", got)
	}

	if err := setPartOf(store, battery.ID, &engine.ID); err != nil {
		t.Fatal(err)
	}
	if got := activeByRule(t, created.ID); got.PartOf != engine.ID {
		t.Fatalf("after relinking: %+v", got)
	}
	if _, err := store.DeleteEquipment(engine.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := activeByRule(t, created.ID); got.PartOf != "" || got.PartOfName != "" {
		t.Fatalf("after deleting the parent: %+v", got)
	}
}

func TestActiveAlarmsStillListWithNoItemFieldsWhenTheItemsCannotBeRead(t *testing.T) {
	store := whereTest(t)
	withGlobalSnapshot(t, snapshotWithSelfDelta("electrical.batteries.7.voltage", 11.0, alarmNow))
	battery, err := store.CreateEquipment(equipmentItem{
		Name: "Port starter battery", System: sourceSystem(sourceBattery), Quantity: 1, Sources: oneSource("electrical.batteries.7"),
	})
	if err != nil {
		t.Fatal(err)
	}
	rule := validRule()
	rule.ItemID, rule.SourceGroup, rule.Reading, rule.Path, rule.DwellSeconds = battery.ID, string(sourceBattery), "voltage", "", 0
	created, err := createAlarmRule(rule)
	if err != nil {
		t.Fatal(err)
	}
	evaluateAlarmsOnce(alarmNow)

	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	if _, err := store.db.Exec(`ALTER TABLE equipment RENAME TO equipment_gone`); err != nil {
		t.Fatal(err)
	}
	invalidateEquipmentRefs()
	resetVesselReadLog()

	got := activeByRule(t, created.ID)
	if got.ItemID != "" || got.ItemName != "" || got.PartOf != "" || got.PartOfName != "" {
		t.Fatalf("item fields should be empty: %+v", got)
	}
	if !strings.Contains(logged.String(), "alarm items") {
		t.Fatalf("the failure should be logged, log was %q", logged.String())
	}
}

// PR 7a: a quiet source's alarm sits on the item, so the card says where.
func TestQuietItemAlarmCarriesItsItemAndTheOneItIsPartOf(t *testing.T) {
	store := whereTest(t)
	engine, err := store.CreateEquipment(equipmentItem{Name: "Port engine"})
	if err != nil {
		t.Fatal(err)
	}
	alt, err := store.CreateEquipment(equipmentItem{
		Name: "Port alternator", System: sourceSystem(sourceAlternator), Quantity: 1,
		Sources: oneSource("electrical.alternator.1"), PartOf: &engine.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	rules := quietItemDerivedAlarmRules()
	if len(rules) != 1 {
		t.Fatalf("rules %+v", rules)
	}
	eng := newAlarmEngine()
	read := func(string) alarmSample { return alarmSample{Value: 1, Present: true, LastSeen: alarmNow} }
	eng.evaluate(rules, read, alarmNow)
	eng.evaluate(rules, read, alarmNow.Add(61*time.Second))
	active := withLiveAlarmItems(eng.active())
	if len(active) != 1 {
		t.Fatalf("active %+v", active)
	}
	got := active[0]
	if got.ItemID != alt.ID || got.ItemName != "Port alternator" || got.PartOf != engine.ID || got.PartOfName != "Port engine" {
		t.Fatalf("got %+v", got)
	}
}
