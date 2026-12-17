package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An item holds one source per group (ADR 0314, PR 8d). The boat's MultiPlus
// publishes a charger and an inverter, and is one item that holds both. Every
// reader asks for the group it means; the own source is the one the group order
// puts first.

const (
	multiCharger  = "electrical.chargers.276"
	multiCharger2 = "electrical.chargers.277"
	multiInverter = "electrical.inverters.276"
	gxRelay1      = "electrical.switches.venus-0"
)

func TestAMultiHoldsAChargerAndAnInverterAndASecondChargerIsRefused(t *testing.T) {
	store := newTestDocumentStore(t)
	multi := mustCreate(t, store, equipmentItem{Name: "MultiPlus", Sources: sourcesMap(multiCharger, multiInverter)})
	got := mustGet(t, store, multi.ID)
	if got.Sources["charger"] != multiCharger || got.Sources["inverter"] != multiInverter || len(got.Sources) != 2 {
		t.Fatalf("both sources are kept: %v", got.Sources)
	}

	// Two sources of one group can only arrive under keys that are not the
	// group; the refusal says it is the second of a kind.
	_, err := checkSources(map[string]string{"charger": multiCharger, "charger-2": multiCharger2})
	if err == nil || !strings.Contains(err.Error(), "one charger") {
		t.Fatalf("a second charger is refused and the message names the group: %v", err)
	}

	got.Sources = map[string]string{"charger": multiCharger, "inverter": multiInverter, "charger-2": multiCharger2}
	if _, err := store.UpdateEquipment(multi.ID, got); !errors.Is(err, errEquipmentSourceInvalid) || !strings.Contains(err.Error(), "one charger") {
		t.Fatalf("the store refuses it as an invalid source: %v", err)
	}
	// Two different own groups are no longer a limit.
	if _, err := checkSources(map[string]string{"engine": "propulsion.port", "battery": "electrical.batteries.1"}); err != nil {
		t.Fatalf("two groups are fine: %v", err)
	}
}

func TestTheOwnSourceOfAnItemWithTwoOwnGroupsFollowsTheGroupOrder(t *testing.T) {
	// Pairs whose alphabetical order differs from sourceGroupOrder, so a pass
	// cannot come from how the rows happen to sort.
	cases := []struct {
		sources map[string]string
		want    string
	}{
		{sourcesMap(multiInverter, multiCharger), multiCharger},
		{sourcesMap("electrical.batteries.1", "propulsion.port"), "propulsion.port"},
		{sourcesMap("electrical.chargers.1", acGen), acGen},
		{sourcesMap(hwSwitchSource, "tanks.fuel.1"), "tanks.fuel.1"},
		{sourcesMap(acMeter0, gxRelay1), gxRelay1},
	}
	for _, c := range cases {
		for i := 0; i < 30; i++ {
			if got := ownSource(equipmentItem{Sources: c.sources}); got != c.want {
				t.Fatalf("ownSource(%v) = %q, want %q", c.sources, got, c.want)
			}
		}
	}
}

func TestTheOwnSourceQueryDoesNotDependOnRowOrder(t *testing.T) {
	store := newTestDocumentStore(t)
	a := mustCreate(t, store, equipmentItem{Name: "A"})
	b := mustCreate(t, store, equipmentItem{Name: "B"})
	// Written in opposite orders, with the group the order puts last first.
	for _, row := range [][3]string{{a.ID, "battery", "electrical.batteries.1"}, {a.ID, "engine", "propulsion.port"}, {a.ID, "ac", acMeter0}} {
		if _, err := store.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, ?, ?)`, row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range [][3]string{{b.ID, "engine", "propulsion.starboard"}, {b.ID, "battery", "electrical.batteries.2"}} {
		if _, err := store.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, ?, ?)`, row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{a.ID: "propulsion.port", b.ID: "propulsion.starboard"} {
		var viaExpr, viaID string
		if err := store.db.QueryRow(`SELECT `+equipmentSourceExpr+` FROM equipment e WHERE e.id = ?`, id).Scan(&viaExpr); err != nil {
			t.Fatal(err)
		}
		if err := store.db.QueryRow(`SELECT `+equipmentSourceOf("?"), id, id).Scan(&viaID); err != nil {
			t.Fatal(err)
		}
		if viaExpr != want || viaID != want {
			t.Fatalf("own source of %s: expr %q, byID %q, want %q", id, viaExpr, viaID, want)
		}
		if got := mustGet(t, store, id); ownSource(got) != want || len(got.Sources) < 2 {
			t.Fatalf("the item reads %v, own %q", got.Sources, ownSource(got))
		}
	}

	refs, err := equipmentRefsQ(store.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		if ref.ID != a.ID {
			continue
		}
		if ref.Source != "propulsion.port" || ref.Group != sourceEngine {
			t.Fatalf("the ref's own source is the engine: %+v", ref)
		}
		if ref.sourceIn("battery") != "electrical.batteries.1" || ref.sourceIn("ac") != acMeter0 || ref.sourceIn("engine") != "propulsion.port" {
			t.Fatalf("every held source is reachable by group: %+v", ref)
		}
		if got := strings.Join(ref.heldGroups(), ","); got != "engine,battery,ac" {
			t.Fatalf("held groups, the own one first then the group order: %q", got)
		}
	}
}

func multiSourceItems() []sourceItem {
	return []sourceItem{
		{ID: "multi", Name: "MultiPlus", Source: multiCharger, Group: sourceCharger, Instance: "276", Kind: "inverter"},
		{ID: "multi", Name: "MultiPlus", Source: multiInverter, Group: sourceInverter, Instance: "276", Kind: "inverter"},
		{ID: "bank", Name: "House bank", Source: "electrical.batteries.1", Group: sourceBattery, Instance: "1"},
	}
}

func TestTheInverterRoleFindsTheMultiThroughItsInverterAndTheChargerRoleThroughItsCharger(t *testing.T) {
	items := multiSourceItems()
	roles := vesselRoles{HouseBank: "bank", VoltageReadoutBattery: "bank", ShoreCharger: "multi", Inverter: "multi"}
	if err := validateVesselRoles(roles, items, nil); err != nil {
		t.Fatalf("the Multi is both the shore charger and the inverter: %v", err)
	}
	v := resolveVesselView(roles, items)
	if v.Electrical.ShoreChargerInstance != "276" || v.Electrical.InverterInstance != "276" {
		t.Fatalf("both roles resolve: %+v", v.Electrical)
	}
	if v.RoleItems["shore_charger"] != "multi" || v.RoleItems["inverter"] != "multi" {
		t.Fatalf("both roles name the Multi: %v", v.RoleItems)
	}

	// An item that holds only the other group does not fit the role.
	onlyCharger := items[:1]
	if err := validateVesselRoles(vesselRoles{Inverter: "multi"}, onlyCharger, nil); err == nil || !strings.Contains(err.Message, "inverter") {
		t.Fatalf("a Multi without its inverter cannot be the inverter: %v", err)
	}
	if v := resolveVesselView(vesselRoles{Inverter: "multi", ShoreCharger: "multi"}, onlyCharger); v.Electrical.InverterInstance != "" || v.Electrical.ShoreChargerInstance != "276" {
		t.Fatalf("only the charger role resolves: %+v", v.Electrical)
	}
}

func TestTheMultiIsListedOnceAsAnEngineOrTankWouldBe(t *testing.T) {
	items := append(multiSourceItems(),
		sourceItem{ID: "e", Name: "Port", Source: "propulsion.port", Group: sourceEngine, Instance: "port"},
		sourceItem{ID: "e", Name: "Port", Source: "electrical.batteries.9", Group: sourceBattery, Instance: "9"},
	)
	v := resolveVesselView(vesselRoles{}, items)
	if len(v.Engines) != 1 || len(v.Batteries) != 2 {
		t.Fatalf("each source counts in its own group, wherever the item holds it: engines %d batteries %d", len(v.Engines), len(v.Batteries))
	}
}

func TestBatteryFiguresNeedABatteryGroupAndAMultiHasNone(t *testing.T) {
	store := newTestDocumentStore(t)
	_, err := store.CreateEquipment(equipmentItem{Name: "MultiPlus", Sources: sourcesMap(multiCharger, multiInverter), CapacityAh: 200, Cells: 4})
	if !errors.Is(err, errEquipmentSourceInvalid) || !strings.Contains(err.Error(), "battery") {
		t.Fatalf("a Multi has no battery group to hold bank figures: %v", err)
	}
	// An item that holds a battery beside a charger keeps its figures, whatever
	// the group order puts first.
	bank := mustCreate(t, store, equipmentItem{Name: "Bank with charger", Sources: sourcesMap(multiCharger, "electrical.batteries.1"), CapacityAh: 200, Cells: 4})
	if got := mustGet(t, store, bank.ID); got.CapacityAh != 200 || got.Cells != 4 {
		t.Fatalf("figures are kept: %+v", got)
	}
	// A tank override needs a tank group.
	if _, err := store.CreateEquipment(equipmentItem{Name: "Multi again", Sources: sourcesMap("electrical.chargers.1", "electrical.inverters.1"), TankWarnPercent: 20}); !errors.Is(err, errEquipmentSourceInvalid) {
		t.Fatalf("tank levels on a Multi are refused: %v", err)
	}
	tank := mustCreate(t, store, equipmentItem{Name: "Fuel with sender", Sources: sourcesMap("tanks.fuel.1", hwSwitchSource), TankWarnPercent: 20})
	if got := mustGet(t, store, tank.ID); got.TankWarnPercent != 20 {
		t.Fatalf("a tank beside another group keeps its levels: %+v", got)
	}
}

func TestATileWithNoGroupOnTheMultiReadsTheChargerAndAGroupReadsItsOwnSource(t *testing.T) {
	store := newTestDocumentStore(t)
	multi := mustCreate(t, store, equipmentItem{Name: "MultiPlus", Sources: sourcesMap(multiInverter, multiCharger)})
	refs, err := equipmentRefsQ(store.db)
	if err != nil {
		t.Fatal(err)
	}
	ix := newEquipmentIndex(refs, nil)
	got, _, ok := ix.resolveSlot(multi.ID, dashboardGaugeConfig{Suffix: "current"})
	if !ok || got.Path != multiCharger+".current" {
		t.Fatalf("no group reads the charger: %+v %v", got, ok)
	}
	got, _, ok = ix.resolveSlot(multi.ID, dashboardGaugeConfig{Suffix: "ac.output.power", SourceGroup: "inverter"})
	if !ok || got.Path != multiInverter+".ac.output.power" {
		t.Fatalf("the inverter group reads the inverter: %+v %v", got, ok)
	}
	if got, _, ok = ix.resolveSlot(multi.ID, dashboardGaugeConfig{Suffix: "current", SourceGroup: "charger"}); !ok || got.Path != multiCharger+".current" {
		t.Fatalf("the own group spelled out is the own source: %+v %v", got, ok)
	}
	if _, _, ok = ix.resolveSlot(multi.ID, dashboardGaugeConfig{Suffix: "voltage", SourceGroup: "battery"}); ok {
		t.Fatal("a group the Multi does not hold reads nothing")
	}
	// The source an inverter row belongs to is found by its holder.
	if h, found := ix.holderOfPath(multiInverter + ".ac.output.power"); !found || h.item.ID != multi.ID || h.group != sourceInverter {
		t.Fatalf("holder of the inverter path: %+v %v", h, found)
	}
}

func TestTakingTheInverterMovesOnlyThatGroupAndTheGiverKeepsItsChargerAndRules(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	multi := mustCreate(t, store, equipmentItem{Name: "MultiPlus", Sources: sourcesMap(multiCharger, multiInverter)})
	chargerRule := itemRuleOn(t, multi.ID, "charger", "current")
	inverterRule := itemRuleOn(t, multi.ID, "inverter", "ac.output.power")
	taker := mustCreate(t, store, equipmentItem{Name: "Inverter"})

	taker.Sources = oneSource(multiInverter)
	if _, err := store.UpdateEquipmentTakingSource(taker.ID, taker, multi.ID, "move"); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, store, multi.ID)
	if got.Sources["charger"] != multiCharger || got.Sources["inverter"] != "" || len(got.Sources) != 1 {
		t.Fatalf("the giver keeps its charger and loses the inverter: %v", got.Sources)
	}
	if r := mustGetRule(t, chargerRule.ID); r.ItemID != multi.ID || r.Path != multiCharger+".current" {
		t.Fatalf("the charger rule is untouched: %+v", r)
	}
	if r := mustGetRule(t, inverterRule.ID); r.ItemID != multi.ID || r.Path != "" {
		t.Fatalf("the inverter rule stays on the Multi and watches nothing: %+v", r)
	}
	if mustGet(t, store, taker.ID).Sources["inverter"] != multiInverter {
		t.Fatal("the taker holds the inverter")
	}
}

func TestTheHeaterCheckKeysOnItsSwitchWhateverElseTheItemHolds(t *testing.T) {
	heater := equipmentItem{ID: "h", Sources: sourcesMap(hwSwitchSource, tempSensor24)}
	// The item gains a charger, which the group order puts before the switch.
	edited := equipmentItem{ID: "h", Sources: sourcesMap(hwSwitchSource, tempSensor24, multiCharger)}
	for _, ch := range heaterSwitchChanges(heater, edited, nil) {
		if ch.OldSource != ch.NewSource {
			t.Fatalf("the switch did not change: %+v", ch)
		}
	}

	// Changing the switch is a change of the heater's switch.
	moved := equipmentItem{ID: "h", Sources: sourcesMap("electrical.switches.other", tempSensor24, multiCharger)}
	changes := heaterSwitchChanges(heater, moved, nil)
	if len(changes) != 1 || changes[0].ID != "h" || changes[0].OldSource != hwSwitchSource || changes[0].NewSource != "electrical.switches.other" {
		t.Fatalf("the switch change: %+v", changes)
	}

	// A take of the switch from another item: the owner hands over, or loses, it.
	owner := equipmentItem{ID: "o", Sources: sourcesMap("electrical.switches.other", multiInverter)}
	taking := heaterSwitchChanges(heater, moved, &owner)
	if len(taking) != 2 || taking[1].ID != "o" || taking[1].OldSource != "electrical.switches.other" || taking[1].NewSource != hwSwitchSource {
		t.Fatalf("a swap hands the owner the heater's old switch: %+v", taking)
	}
	// Taking the owner's inverter is no change of anyone's switch.
	for _, ch := range heaterSwitchChanges(heater, equipmentItem{ID: "h", Sources: sourcesMap(hwSwitchSource, multiInverter)}, &owner) {
		if ch.OldSource != ch.NewSource {
			t.Fatalf("an inverter take moves no switch: %+v", ch)
		}
	}
}

func generatorWithRelay() equipmentItem {
	return equipmentItem{Name: "Generator", Sources: sourcesMap(acGen, gxRelay1, acMeter0)}
}

func TestAGeneratorCanHoldTheGXStartRelayBesideItsMeter(t *testing.T) {
	store := newTestDocumentStore(t)
	gen := mustCreate(t, store, generatorWithRelay())
	got := mustGet(t, store, gen.ID)
	if got.Sources["generator"] != acGen || got.Sources["switch"] != gxRelay1 || got.Sources["ac"] != acMeter0 {
		t.Fatalf("all three kept: %v", got.Sources)
	}
	if ownSource(got) != acGen || got.HourMeterSource != acGen+".runtime" || got.Category != "mechanical" {
		t.Fatalf("the generator is still the item's own source and hour meter: %q %q %q", ownSource(got), got.HourMeterSource, got.Category)
	}
}

func TestASwitchHeldByAGeneratorItemIsNeverWritten(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, generatorWithRelay())
	plain := mustCreate(t, store, equipmentItem{Name: "Heater", Sources: oneSource(hwSwitchSource)})

	err := refuseGeneratorSwitchWrite(gxRelay1 + ".state")
	if err == nil || !strings.Contains(err.Error(), "Generator") {
		t.Fatalf("a write to the generator's relay is refused and names the item: %v", err)
	}
	if err := refuseGeneratorSwitchWrite(hwSwitchSource + ".state"); err != nil {
		t.Fatalf("the heater's own switch may be written: %v", err)
	}
	if err := hotWaterPutRelay(gxRelay1+".state", true); err == nil || !strings.Contains(err.Error(), "Generator") {
		t.Fatalf("the hot water controller's write is refused before it reaches SignalK: %v", err)
	}

	// The role refuses such an item, and the wiring never offers its relay.
	items, err2 := listSourceItems()
	if err2 != nil {
		t.Fatal(err2)
	}
	if err := validateVesselRoles(vesselRoles{HotWaterHeater: gen.ID}, items, nil); err == nil || !strings.Contains(err.Message, "generator") {
		t.Fatalf("a generator item cannot be the hot water heater: %v", err)
	}
	if err := validateVesselRoles(vesselRoles{HotWaterHeater: plain.ID}, items, nil); err != nil {
		t.Fatalf("an ordinary switch item can: %v", err)
	}
	if _, ok := heaterSwitchItem(vesselView{RoleItems: map[string]string{"hot_water_heater": gen.ID}}, items); ok {
		t.Fatal("the wiring never takes a generator's relay as the heater's switch")
	}
}

// The own source is the held source of the group the item's kind stands for; the
// group order decides only when the item holds none of its kind's group, or its
// kind stands for no group.

func TestTheOwnGroupFollowsTheKindThenTheGroupOrder(t *testing.T) {
	multi := sourcesMap(multiCharger, multiInverter)
	cases := []struct {
		name    string
		kind    string
		sources map[string]string
		want    sourceGroup
	}{
		{"a Multi is its inverter", profileKindInverter, multi, sourceInverter},
		{"a charger-kind item holding both is its charger", profileKindCharger, multi, sourceCharger},
		{"an Other item uses the order", profileKindOther, multi, sourceCharger},
		{"no kind uses the order", "", multi, sourceCharger},
		{"an inverter item with no inverter falls back to the order", profileKindInverter, sourcesMap(multiCharger), sourceCharger},
		{"a generator is its generator, not the switch", profileKindGenerator, sourcesMap(gxRelay1, acGen), sourceGenerator},
		{"a tank beside a battery is its tank", profileKindTank, sourcesMap("electrical.batteries.1", "tanks.fuel.1"), sourceTank},
		{"a heater kind stands for no group", profileKindHeater, sourcesMap("electrical.batteries.1", hwSwitchSource), sourceBattery},
	}
	for _, c := range cases {
		got, _, ok := ownGroupOf(c.sources, c.kind)
		if !ok || got != c.want {
			t.Errorf("%s: got %q ok=%v, want %q", c.name, got, ok, c.want)
		}
	}
	if _, _, ok := ownGroupOf(sourcesMap(acMeter0, tempSensor24), profileKindInverter); ok {
		t.Error("an item holding only extras has no own source whatever its kind")
	}
}

// noProfileProblems clears the loader's list of failed profiles for the test:
// itemKind reads no kind while it holds one.
func noProfileProblems(t *testing.T) {
	t.Helper()
	profiles, problems := engineProfiles()
	storeEngineProfiles(profiles, nil)
	t.Cleanup(func() { storeEngineProfiles(profiles, problems) })
}

// storeWithKinds is a document store whose generic profiles exist, so an item
// given generic.<kind> reads that kind.
func storeWithKinds(t *testing.T) *documentStore {
	t.Helper()
	store := newTestDocumentStore(t)
	if err := seedGenericProfiles(store.db); err != nil {
		t.Fatal(err)
	}
	noProfileProblems(t)
	return store
}

func TestAMultiOfKindInverterReadsItsInverterEverywhere(t *testing.T) {
	store := storeWithKinds(t)
	multi := mustCreate(t, store, equipmentItem{Name: "MultiPlus", ProfileID: genericProfileID(profileKindInverter), Sources: sourcesMap(multiCharger, multiInverter)})
	other := mustCreate(t, store, equipmentItem{Name: "Other pair", Sources: sourcesMap("electrical.chargers.9", "electrical.inverters.9")})

	got := mustGet(t, store, multi.ID)
	if ownSource(got) != multiInverter {
		t.Fatalf("the item's own source is the inverter: %q", ownSource(got))
	}
	var viaExpr string
	if err := store.db.QueryRow(`SELECT `+equipmentSourceExpr+` FROM equipment e WHERE e.id = ?`, multi.ID).Scan(&viaExpr); err != nil || viaExpr != multiInverter {
		t.Fatalf("the query agrees: %q %v", viaExpr, err)
	}
	if err := store.db.QueryRow(`SELECT `+equipmentSourceExpr+` FROM equipment e WHERE e.id = ?`, other.ID).Scan(&viaExpr); err != nil || viaExpr != "electrical.chargers.9" {
		t.Fatalf("an Other item takes the group order: %q %v", viaExpr, err)
	}

	refs, err := equipmentRefsQ(store.db)
	if err != nil {
		t.Fatal(err)
	}
	ix := newEquipmentIndex(refs, nil)
	slot, _, ok := ix.resolveSlot(multi.ID, dashboardGaugeConfig{Suffix: "current"})
	if !ok || slot.Path != multiInverter+".current" {
		t.Fatalf("a tile with no group reads the inverter: %+v %v", slot, ok)
	}
	if ref := ix.items[multi.ID]; ref.Group != sourceInverter || ref.sourceIn("charger") != multiCharger {
		t.Fatalf("the ref's own group is the inverter and the charger stays reachable: %+v", ref)
	}

	// Adding a charger to an inverter item leaves its tiles on the inverter.
	inv := mustCreate(t, store, equipmentItem{Name: "Inverter", ProfileID: genericProfileID(profileKindInverter), Sources: oneSource("electrical.inverters.5")})
	inv.Sources = sourcesMap("electrical.chargers.5", "electrical.inverters.5")
	if _, err := store.UpdateEquipment(inv.ID, inv); err != nil {
		t.Fatal(err)
	}
	if ownSource(mustGet(t, store, inv.ID)) != "electrical.inverters.5" {
		t.Fatal("the inverter stays the own source after a charger is added")
	}
}

func TestATanksLevelRulesBelongToTheTankGroupOfAnItemThatHoldsABatteryToo(t *testing.T) {
	holdersTest(t)
	item := mustCreate(t, globalDocumentStore, equipmentItem{Name: "Fuel with sender", Sources: sourcesMap("electrical.batteries.1", "tanks.fuel.1")})
	invalidateSourceItems()
	ruleID := tankAlarmRuleIDPrefix + item.ID
	has := func(d equipmentDependants) bool {
		for _, r := range d.AlarmRules {
			if r.ID == ruleID {
				return true
			}
		}
		return false
	}
	if whole, err := equipmentDependantsFor(item.ID); err != nil || !has(whole) {
		t.Fatalf("a delete lists the tank's rule: %v %+v", err, whole.AlarmRules)
	}
	if tank, err := equipmentDependantsForGroup(item.ID, sourceTank); err != nil || !has(tank) {
		t.Fatalf("the tank group lists its level rule: %v %+v", err, tank.AlarmRules)
	}
	if bat, err := equipmentDependantsForGroup(item.ID, sourceBattery); err != nil || has(bat) {
		t.Fatalf("the battery group does not list the tank's rule: %v %+v", err, bat.AlarmRules)
	}
}

func TestAMoveClearsOnlyTheMovedGroupsFigures(t *testing.T) {
	store := newTestDocumentStore(t)
	mk := func() equipmentItem {
		return mustCreate(t, store, equipmentItem{Name: "Bank and tank", Sources: sourcesMap("electrical.batteries.1", "tanks.fuel.1"), CapacityAh: 200, Cells: 4, TankWarnPercent: 25, TankAlarmPercent: 10})
	}
	giver := mk()
	taker := mustCreate(t, store, equipmentItem{Name: "Tank"})
	taker.Sources = oneSource("tanks.fuel.1")
	if _, err := store.UpdateEquipmentTakingSource(taker.ID, taker, giver.ID, "move"); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, store, giver.ID)
	if got.CapacityAh != 200 || got.Cells != 4 || got.TankWarnPercent != 0 || got.TankAlarmPercent != 0 {
		t.Fatalf("losing the tank clears the tank levels only: %+v", got)
	}

	giver2 := mk2(t, store)
	taker2 := mustCreate(t, store, equipmentItem{Name: "Bank"})
	taker2.Sources = oneSource("electrical.batteries.2")
	if _, err := store.UpdateEquipmentTakingSource(taker2.ID, taker2, giver2.ID, "move"); err != nil {
		t.Fatal(err)
	}
	got = mustGet(t, store, giver2.ID)
	if got.CapacityAh != 0 || got.Cells != 0 || got.TankWarnPercent != 25 || got.TankAlarmPercent != 10 {
		t.Fatalf("losing the battery clears the bank figures only: %+v", got)
	}
}

func mk2(t *testing.T, store *documentStore) equipmentItem {
	t.Helper()
	return mustCreate(t, store, equipmentItem{Name: "Bank and tank 2", Sources: sourcesMap("electrical.batteries.2", "tanks.fuel.2"), CapacityAh: 200, Cells: 4, TankWarnPercent: 25, TankAlarmPercent: 10})
}

func TestAGeneratorProfileItemHoldingOnlyASwitchIsNeverTheHeaterOrWritten(t *testing.T) {
	holdersTest(t)
	if err := seedGenericProfiles(globalDocumentStore.db); err != nil {
		t.Fatal(err)
	}
	noProfileProblems(t)
	gen := mustCreate(t, globalDocumentStore, equipmentItem{Name: "Genset", ProfileID: genericProfileID(profileKindGenerator), Sources: oneSource(gxRelay1)})
	invalidateSourceItems()
	invalidateEquipmentRefs()
	items, err := listSourceItems()
	if err != nil {
		t.Fatal(err)
	}
	if err := validateVesselRoles(vesselRoles{HotWaterHeater: gen.ID}, items, nil); err == nil || !strings.Contains(err.Message, "generator") {
		t.Fatalf("a generator-profile item cannot be the heater: %v", err)
	}
	if _, ok := heaterSwitchItem(vesselView{RoleItems: map[string]string{"hot_water_heater": gen.ID}}, items); ok {
		t.Fatal("the wiring never takes its switch")
	}
	if err := refuseGeneratorSwitchWrite(gxRelay1 + ".state"); err == nil || !strings.Contains(err.Error(), "Genset") {
		t.Fatalf("its switch is never written: %v", err)
	}
}

func TestAnUnreadableStoreNeverStopsTheHeaterBeingSwitchedOff(t *testing.T) {
	holdersTest(t)
	old := globalDocumentStore
	closed := newTestDocumentStore(t)
	if err := closed.db.Close(); err != nil {
		t.Fatal(err)
	}
	globalDocumentStore = closed
	t.Cleanup(func() { globalDocumentStore = old; invalidateEquipmentRefs() })
	invalidateEquipmentRefs()
	invalidateSourceItems()

	const unread = "could not read the equipment items"
	if err := hotWaterPutRelay(hwSwitchSource+".state", true); err == nil || !strings.Contains(err.Error(), unread) {
		t.Fatalf("an ON write is refused when ownership cannot be read: %v", err)
	}
	// The OFF write goes on to SignalK. Nothing answers here, so it fails there,
	// and never with the ownership refusal.
	if err := hotWaterPutRelay(hwSwitchSource+".state", false); err != nil && strings.Contains(err.Error(), unread) {
		t.Fatalf("an OFF write is never stopped by a failed read: %v", err)
	}
}

func TestASecondUnparseableSourceIsLoggedNotDropped(t *testing.T) {
	var logged strings.Builder
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	got := sourcesFromList("electrical.batteries.1,junk.one,junk.two")
	if got["battery"] != "electrical.batteries.1" || got[""] == "" {
		t.Fatalf("the good source and one bad one are kept: %v", got)
	}
	if !strings.Contains(logged.String(), "junk.one") || !strings.Contains(logged.String(), "junk.two") {
		t.Fatalf("the source that was overwritten is named in the log: %q", logged.String())
	}
}

func heaterRoleSettings(t *testing.T, heaterID string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.yaml")
	if err := os.WriteFile(path, []byte("roles:\n    hot_water_heater: "+heaterID+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestASaveNeverMakesTheHeaterItemAGeneratorItem(t *testing.T) {
	store := storeWithKinds(t)
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	plain := mustCreate(t, store, equipmentItem{Name: "Other relay", Sources: oneSource("electrical.switches.other")})
	settings := heaterRoleSettings(t, heater.ID)
	kindOf := func(profileID string) string {
		kind, err := itemKind(store.db, profileID)
		if err != nil {
			t.Fatal(err)
		}
		return kind
	}

	// Adding a generator source to the heater item.
	withGen := heater
	withGen.Sources = sourcesMap(hwSwitchSource, acGen)
	if r := heaterKindSaveCheck(settings, heater.ID, withGen, kindOf(withGen.ProfileID), kindOf(heater.ProfileID)); r == nil || r.Status != http.StatusBadRequest || !strings.Contains(r.Message, "generator") {
		t.Fatalf("a generator source on the heater is refused: %+v", r)
	}
	// Changing its profile to the generator kind.
	asGenProfile := heater
	asGenProfile.ProfileID = genericProfileID(profileKindGenerator)
	if r := heaterKindSaveCheck(settings, heater.ID, asGenProfile, kindOf(asGenProfile.ProfileID), kindOf(heater.ProfileID)); r == nil || r.Status != http.StatusBadRequest {
		t.Fatalf("the generator profile on the heater is refused: %+v", r)
	}
	// Changing its profile to the pump kind.
	asPump := heater
	asPump.ProfileID = genericProfileID(profileKindPump)
	if r := heaterKindSaveCheck(settings, heater.ID, asPump, kindOf(asPump.ProfileID), kindOf(heater.ProfileID)); r == nil || r.Status != http.StatusBadRequest ||
		r.Message != "This item is the hot water heater's switch, so it can't become a pump: the hot water rules would keep switching it. Choose another item for the heater under Settings > Hot water first." {
		t.Fatalf("the pump profile on the heater is refused: %+v", r)
	}
	// A pump that is not the heater is accepted.
	otherPump := plain
	otherPump.ProfileID = genericProfileID(profileKindPump)
	if r := heaterKindSaveCheck(settings, plain.ID, otherPump, kindOf(otherPump.ProfileID), kindOf(plain.ProfileID)); r != nil {
		t.Fatalf("not the heater: %+v", r)
	}
	// The same saves on an item that is not the heater are accepted.
	otherGen := plain
	otherGen.Sources = sourcesMap("electrical.switches.other", acGen)
	if r := heaterKindSaveCheck(settings, plain.ID, otherGen, kindOf(otherGen.ProfileID), kindOf(plain.ProfileID)); r != nil {
		t.Fatalf("not the heater: %+v", r)
	}
	otherProfile := plain
	otherProfile.ProfileID = genericProfileID(profileKindGenerator)
	if r := heaterKindSaveCheck(settings, plain.ID, otherProfile, kindOf(otherProfile.ProfileID), kindOf(plain.ProfileID)); r != nil {
		t.Fatalf("not the heater: %+v", r)
	}
	// An ordinary save of the heater is untouched.
	if r := heaterKindSaveCheck(settings, heater.ID, heater, kindOf(heater.ProfileID), kindOf(heater.ProfileID)); r != nil {
		t.Fatalf("an ordinary heater save: %+v", r)
	}
}

func TestTheKindCheckNamesTheFieldAtFault(t *testing.T) {
	store := storeWithKinds(t)
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	settings := heaterRoleSettings(t, heater.ID)

	asPump := heater
	r := heaterKindSaveCheck(settings, heater.ID, asPump, profileKindPump, profileKindOther)
	if r == nil || r.FieldName() != "profile_id" {
		t.Fatalf("a pump kind is the profile's fault: %+v", r)
	}
	withGen := heater
	withGen.Sources = sourcesMap(hwSwitchSource, acGen)
	r = heaterKindSaveCheck(settings, heater.ID, withGen, profileKindOther, profileKindOther)
	if r == nil || r.FieldName() != "sources" {
		t.Fatalf("a generator source is the sources' fault: %+v", r)
	}
	// The kind changes to Other and a generator source is added: the source is
	// what the refusal is about.
	r = heaterKindSaveCheck(settings, heater.ID, withGen, profileKindOther, profileKindPump)
	if r == nil || r.FieldName() != "sources" {
		t.Fatalf("a generator source added with a kind change names sources: %+v", r)
	}
	asGenKind := heater
	r = heaterKindSaveCheck(settings, heater.ID, asGenKind, profileKindGenerator, profileKindOther)
	if r == nil || r.FieldName() != "profile_id" {
		t.Fatalf("a generator kind is the profile's fault: %+v", r)
	}
}

func TestMateCannotMakeTheHeaterItemAGeneratorByItsProfile(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	newTestProfileStore(t)
	loadEngineProfiles()
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	plain := mustCreate(t, store, equipmentItem{Name: "Other relay", Sources: oneSource("electrical.switches.other")})
	t.Setenv("SETTINGS_FILE", heaterRoleSettings(t, heater.ID))

	setProfile := func(id string) error {
		tx, err := store.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		before, err := getEquipmentRecord(tx, id)
		if err != nil {
			t.Fatal(err)
		}
		return updateEquipmentRecord(changeEnv{tx: tx, now: time.Now()}, before, fieldSet{"profile_id": genericProfileID(profileKindGenerator)})
	}
	err := setProfile(heater.ID)
	var fe *fieldedError
	if !errors.As(err, &fe) || fe.Field != "profile_id" || !strings.Contains(fe.Message, "generator") {
		t.Fatalf("the heater item's profile can't become the generator's: %v", err)
	}
	if err := setProfile(plain.ID); err != nil {
		t.Fatalf("the same update on another item is accepted: %v", err)
	}
}
