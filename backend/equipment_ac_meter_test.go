package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
)

// The AC meter is a second source an item holds beside its own (ADR 0314, PR
// 4c). The generator's real power is read from the generator item's AC meter.

const (
	acGen    = "electrical.generator.0"
	acMeter0 = "electrical.ac.0"
	acMeter1 = "electrical.ac.1"
)

func mustCreate(t *testing.T, store *documentStore, item equipmentItem) equipmentItem {
	t.Helper()
	created, err := store.CreateEquipment(item)
	if err != nil {
		t.Fatalf("create %q: %v", item.Name, err)
	}
	return created
}

func mustGet(t *testing.T, store *documentStore, id string) equipmentItem {
	t.Helper()
	item, err := store.GetEquipment(id)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func itemRuleOn(t *testing.T, itemID, group, reading string) alarmRule {
	t.Helper()
	r := validRule()
	r.ItemID, r.SourceGroup, r.Reading, r.Path = itemID, group, reading, ""
	created, err := createAlarmRule(r)
	if err != nil {
		t.Fatalf("create the rule on %s/%s: %v", group, reading, err)
	}
	return created
}

func capturedLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

// ── the limit ────────────────────────────────────────────────────────────

func TestAnItemHoldsOneSourcePlusOneACMeter(t *testing.T) {
	store := newTestDocumentStore(t)
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	if got := mustGet(t, store, gen.ID); got.Sources["generator"] != acGen || got.Sources["ac"] != acMeter0 {
		t.Fatalf("both sources should be kept: %v", got.Sources)
	}

	// A second source outside ac is refused, and the message says why.
	gen.Sources = map[string]string{"generator": acGen, "battery": "electrical.batteries.1", "ac": acMeter0}
	_, err := store.UpdateEquipment(gen.ID, gen)
	if !errors.Is(err, errEquipmentSourceInvalid) || !strings.Contains(err.Error(), "one source plus an AC meter") {
		t.Fatalf("want the limit message, got %v", err)
	}
	gen.Sources = map[string]string{"generator": acGen, "battery": "electrical.batteries.1"}
	if _, err := store.UpdateEquipment(gen.ID, gen); !errors.Is(err, errEquipmentSourceInvalid) {
		t.Fatalf("two own sources are refused with no AC meter too: %v", err)
	}
}

func TestASecondACMeterIsRefused(t *testing.T) {
	// The map holds one entry per group, so a second AC meter can only arrive
	// under a key that is not its group, which is refused.
	_, err := checkSources(map[string]string{"ac": acMeter0, "ac2": acMeter1})
	if err == nil {
		t.Fatal("two AC meters must be refused")
	}
	// The table itself refuses a second ac row for one item.
	store := newTestDocumentStore(t)
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	_, err = store.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, 'ac', ?)`, gen.ID, acMeter1)
	mustBeConstraint(t, err, "a second AC meter on one item")
}

func TestOnlyAnACMeterNodeIsASource(t *testing.T) {
	if group, instance, ok := parseSource("electrical.ac.0"); !ok || group != sourceAC || instance != "0" {
		t.Fatalf("electrical.ac.0 is an AC meter: %q %q %v", group, instance, ok)
	}
	for _, path := range []string{"electrical.ac.0.phase.A", "electrical.ac.0.phase.A.realPower", "electrical.ac"} {
		if _, _, ok := parseSource(path); ok {
			t.Errorf("%s is not a source", path)
		}
		if err := validateSource(path); err == nil {
			t.Errorf("%s must not be assignable", path)
		}
	}
}

func TestDiscoveryNeverOffersTheACLoadsNode(t *testing.T) {
	seedSelfTree(t, `{"electrical":{"ac":{
		"0":{"phase":{"A":{"realPower":{"value":10}}}},
		"loads":{"total":{"power":{"value":99}}}}}}`)
	got := vesselDiscovery(globalSignalKSnapshot, vesselView{}, nil, sourceRecord{})
	var ids []string
	for _, r := range discoveryGroupRows(got, "ac") {
		ids = append(ids, r.Instance)
	}
	if strings.Join(ids, ",") != "0" {
		t.Fatalf("only the node with a real power leaf is offered, got %v", ids)
	}
}

func TestDiscoveryOffersACMetersAsAssignableRowsWithTheirOwner(t *testing.T) {
	seedSelfTree(t, `{"electrical":{"ac":{"0":{"phase":{"A":{"realPower":{"value":10}}}},"1":{"realPower":{"value":4}}}}}`)
	items := []sourceItem{
		{ID: "g1", Name: "Genset", Source: acGen, Group: sourceGenerator, Instance: "0", CapacityAh: 0},
		{ID: "g1", Name: "Genset", Source: acMeter0, Group: sourceAC, Instance: "0", Cells: 8},
	}
	got := vesselDiscovery(globalSignalKSnapshot, vesselView{}, items, sourceRecord{})
	var group *discoveryGroup
	for i := range got.Groups {
		if got.Groups[i].Kind == "ac" {
			group = &got.Groups[i]
		}
	}
	if group == nil || !group.Mappable || group.SignatureLabel == "" || len(group.Rows) != 2 {
		t.Fatalf("the ac group is listed and assignable: %+v", group)
	}
	owned := group.Rows[0]
	if owned.Item == nil || owned.Item.ID != "g1" || owned.Item.Figures != "" {
		t.Fatalf("moving an AC meter clears no figures: %+v", owned.Item)
	}
	if group.Rows[1].Item != nil {
		t.Fatalf("ac.1 is free: %+v", group.Rows[1])
	}
}

// ── the generator's real power ───────────────────────────────────────────

func setGeneratorRole(t *testing.T, id string) {
	t.Helper()
	invalidateSourceItems()
	if code, body := postSettings(t, getEnv("SETTINGS_FILE", ""), func(p *settingsPayload) { p.Roles = &vesselRoles{Generator: id} }); code != http.StatusOK {
		t.Fatalf("roles save: %d %v", code, body)
	}
}

func TestTheGeneratorItemsACMeterDrivesRealPower(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap("electrical.generator.3", "electrical.ac.5")})
	setGeneratorRole(t, gen.ID)
	seedSelfTree(t, electricalInstancesTree)
	vessel, err := loadVesselView(getEnv("SETTINGS_FILE", ""))
	if err != nil {
		t.Fatal(err)
	}
	if vessel.Electrical.GeneratorACInstance != "5" || vessel.Electrical.GeneratorACMissing != "" {
		t.Fatalf("the view takes the AC meter from the item: %+v", vessel.Electrical)
	}
	state, err := fetchSignalKElectricalState(vessel)
	if err != nil {
		t.Fatal(err)
	}
	if state.GeneratorRealPowerW != 1250 {
		t.Fatalf("real power from ac.5: got %v", state.GeneratorRealPowerW)
	}
}

func TestAGeneratorWithNoACMeterHasNoRealPowerAndTheLogSaysWhy(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: oneSource("electrical.generator.3")})
	setGeneratorRole(t, gen.ID)
	seedSelfTree(t, electricalInstancesTree)
	resetGeneratorACMeterLog()
	resetElectricalUnsetLog()
	buf := capturedLog(t)

	payload := buildElectricalStatePayload()
	if payload["generator_real_power_w"] != float64(-1) {
		t.Fatalf("no AC meter, no real power: %v", payload["generator_real_power_w"])
	}
	if payload["generator_ac_missing"] != "Genset" {
		t.Fatalf("the tile is told which generator has no AC meter: %v", payload["generator_ac_missing"])
	}
	buildElectricalStatePayload()
	if n := strings.Count(buf.String(), "the generator's AC meter"); n != 1 {
		t.Fatalf("the gap is logged once and names the generator's AC meter, got %d in %q", n, buf.String())
	}
	if strings.Contains(electricalUnsetLine(mustVessel(t)), "AC") {
		t.Fatal("a missing AC meter is not a setup gap")
	}
}

func mustVessel(t *testing.T) vesselView {
	t.Helper()
	v, err := loadVesselView(getEnv("SETTINGS_FILE", ""))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// ── the old role ─────────────────────────────────────────────────────────

func TestTheOldGeneratorACInstanceIsLoggedOnceIgnoredAndDroppedOnSave(t *testing.T) {
	holdersTest(t)
	settingsPath := getEnv("SETTINGS_FILE", "")
	legacyGeneratorACLog.mu.Lock()
	legacyGeneratorACLog.seen = map[string]bool{}
	legacyGeneratorACLog.mu.Unlock()
	settings, err := readSettings(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	settings["roles"] = map[string]any{"inverter": roleNone, "generator_ac_instance": "5"}
	if err := writeSettings(settingsPath, settings); err != nil {
		t.Fatal(err)
	}
	buf := capturedLog(t)

	for i := 0; i < 2; i++ {
		roles, err := loadVesselRoles(settingsPath)
		if err != nil {
			t.Fatalf("an old key must still parse: %v", err)
		}
		if roles.Inverter != roleNone {
			t.Fatalf("the rest of the block is read: %+v", roles)
		}
		v, err := loadVesselView(settingsPath)
		if err != nil || v.Electrical.GeneratorACInstance != "" {
			t.Fatalf("the old value is ignored: %+v %v", v.Electrical, err)
		}
	}
	if n := strings.Count(buf.String(), "generator_ac_instance"); n != 1 {
		t.Fatalf("logged once, got %d in %q", n, buf.String())
	}
	if !strings.Contains(buf.String(), "Discovery") {
		t.Fatalf("the line says where to assign it: %q", buf.String())
	}

	if code, body := postSettings(t, settingsPath, func(p *settingsPayload) { p.Roles = &vesselRoles{Inverter: roleNone} }); code != http.StatusOK {
		t.Fatalf("save: %d %v", code, body)
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "generator_ac_instance") {
		t.Fatalf("the old key is dropped on the next save of the roles block:\n%s", raw)
	}
}

// ── rules follow the source, per group ───────────────────────────────────

func TestAPlainEditToAnotherACMeterKeepsTheACRulesAndClearingReleasesOnlyThem(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	acRule := vesselRuleOn(t, "electrical.ac.1.phase.A.realPower")
	genRule := vesselRuleOn(t, acGen+".state")
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: oneSource(acGen)})
	if got := mustGetRule(t, genRule.ID); got.ItemID != gen.ID || got.SourceGroup != "generator" {
		t.Fatalf("the generator rule is claimed: %+v", got)
	}

	// Assigning an AC meter claims the Vessel's rules on it.
	gen.Sources = sourcesMap(acGen, acMeter1)
	if _, err := store.UpdateEquipment(gen.ID, gen); err != nil {
		t.Fatal(err)
	}
	got := mustGetRule(t, acRule.ID)
	if got.ItemID != gen.ID || got.SourceGroup != "ac" || got.Reading != "phase.A.realPower" || got.Path != "electrical.ac.1.phase.A.realPower" {
		t.Fatalf("assigning the AC meter claims the Vessel's rules on it: %+v", got)
	}

	// A plain edit to another AC meter keeps the rule, which follows the item.
	gen = mustGet(t, store, gen.ID)
	gen.Sources = sourcesMap(acGen, "electrical.ac.7")
	if _, err := store.UpdateEquipment(gen.ID, gen); err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, acRule.ID); got.ItemID != gen.ID || got.Path != "electrical.ac.7.phase.A.realPower" {
		t.Fatalf("the rule follows the item to its new AC meter: %+v", got)
	}

	// Clearing the AC meter releases the AC rules only.
	gen.Sources = oneSource(acGen)
	if _, err := store.UpdateEquipment(gen.ID, gen); err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, acRule.ID); got.ItemID != alarmVesselItemID || got.Path != "electrical.ac.7.phase.A.realPower" {
		t.Fatalf("clearing releases the AC rule with its full path: %+v", got)
	}
	if got := mustGetRule(t, genRule.ID); got.ItemID != gen.ID || got.Path != acGen+".state" {
		t.Fatalf("the generator rule stays: %+v", got)
	}
}

func TestSwappingACMetersKeepsEachItemsRulesAndLeavesTheGeneratorAlone(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	x := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	y := mustCreate(t, store, equipmentItem{Name: "Shore meter", Sources: oneSource(acMeter1)})
	xRule := itemRuleOn(t, x.ID, "ac", "phase.A.realPower")
	yRule := itemRuleOn(t, y.ID, "ac", "phase.A.realPower")
	xGenRule := itemRuleOn(t, x.ID, "generator", "state")

	y.Sources = oneSource(acMeter0)
	if _, err := store.UpdateEquipmentTakingSource(y.ID, y, x.ID, "swap"); err != nil {
		t.Fatal(err)
	}
	gotX, gotY := mustGet(t, store, x.ID), mustGet(t, store, y.ID)
	if gotX.Sources["ac"] != acMeter1 || gotX.Sources["generator"] != acGen || gotY.Sources["ac"] != acMeter0 {
		t.Fatalf("after the swap: %v %v", gotX.Sources, gotY.Sources)
	}
	if r := mustGetRule(t, xRule.ID); r.ItemID != x.ID || r.Path != "electrical.ac.1.phase.A.realPower" {
		t.Fatalf("X keeps its AC rule, now on ac.1: %+v", r)
	}
	if r := mustGetRule(t, yRule.ID); r.ItemID != y.ID || r.Path != "electrical.ac.0.phase.A.realPower" {
		t.Fatalf("Y keeps its AC rule, now on ac.0: %+v", r)
	}
	if r := mustGetRule(t, xGenRule.ID); r.ItemID != x.ID || r.Path != acGen+".state" {
		t.Fatalf("the generator rule is untouched: %+v", r)
	}
}

func TestMovingAnACMeterLeavesTheGiverItsOtherSourceRulesAndFigures(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	bank := mustCreate(t, store, equipmentItem{Name: "Bank", Sources: sourcesMap("electrical.batteries.1", acMeter0), CapacityAh: 400, Cells: 8})
	spare := mustCreate(t, store, equipmentItem{Name: "Spare meter"})
	bankRule := itemRuleOn(t, bank.ID, "battery", "voltage")
	acRule := itemRuleOn(t, bank.ID, "ac", "phase.A.realPower")

	spare.Sources = oneSource(acMeter0)
	if _, err := store.UpdateEquipmentTakingSource(spare.ID, spare, bank.ID, "move"); err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, store, bank.ID)
	if got.Sources["battery"] != "electrical.batteries.1" || got.Sources["ac"] != "" {
		t.Fatalf("the bank keeps its battery and loses the meter: %v", got.Sources)
	}
	if got.CapacityAh != 400 || got.Cells != 8 {
		t.Fatalf("moving an AC meter does not clear battery figures: %+v", got)
	}
	if r := mustGetRule(t, bankRule.ID); r.ItemID != bank.ID || r.Path != "electrical.batteries.1.voltage" {
		t.Fatalf("the battery rule is untouched: %+v", r)
	}
	if r := mustGetRule(t, acRule.ID); r.ItemID != bank.ID || r.Path != "" {
		t.Fatalf("the AC rule stays on the bank and watches nothing: %+v", r)
	}

	// Moving the battery itself does clear the figures.
	other := mustCreate(t, store, equipmentItem{Name: "Other bank"})
	other.Sources = oneSource("electrical.batteries.1")
	if _, err := store.UpdateEquipmentTakingSource(other.ID, other, bank.ID, "move"); err != nil {
		t.Fatal(err)
	}
	got = mustGet(t, store, bank.ID)
	if got.CapacityAh != 0 || got.Cells != 0 || len(got.Sources) != 0 {
		t.Fatalf("a moved battery takes the bank figures with it: %+v", got)
	}
}

func TestATakeIntoAnEmptySlotIsAMoveAndIntoAFilledSlotIsASwap(t *testing.T) {
	store := newTestDocumentStore(t)
	x := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	filled := mustCreate(t, store, equipmentItem{Name: "Filled", Sources: oneSource(acMeter1)})
	empty := mustCreate(t, store, equipmentItem{Name: "Empty"})

	filled.Sources = oneSource(acMeter0)
	if _, err := store.UpdateEquipmentTakingSource(filled.ID, filled, x.ID, "move"); !errors.Is(err, errEquipmentSourceChanged) {
		t.Fatalf("a filled slot is a swap, not a move: %v", err)
	}
	empty.Sources = oneSource(acMeter0)
	if _, err := store.UpdateEquipmentTakingSource(empty.ID, empty, x.ID, "swap"); !errors.Is(err, errEquipmentSourceChanged) {
		t.Fatalf("an empty slot is a move, not a swap: %v", err)
	}
	if _, err := store.UpdateEquipmentTakingSource(empty.ID, empty, x.ID, "move"); err != nil {
		t.Fatal(err)
	}
}

func TestOneTakePerSave(t *testing.T) {
	store := newTestDocumentStore(t)
	a := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: oneSource(acGen)})
	b := mustCreate(t, store, equipmentItem{Name: "Meter", Sources: oneSource(acMeter0)})
	taker := mustCreate(t, store, equipmentItem{Name: "Taker"})
	taker.Sources = sourcesMap(acGen, acMeter0)
	if _, err := store.UpdateEquipmentTakingSource(taker.ID, taker, a.ID, "move"); !errors.Is(err, errEquipmentSourceInvalid) || !strings.Contains(err.Error(), "one source at a time") {
		t.Fatalf("two takes in one save are refused: %v", err)
	}
	if got := mustGet(t, store, b.ID); got.Sources["ac"] != acMeter0 {
		t.Fatalf("nothing moved: %v", got.Sources)
	}
}

func TestDeletingTheGeneratorReturnsBothSourcesToTheVessel(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	genRule := itemRuleOn(t, gen.ID, "generator", "state")
	acRule := itemRuleOn(t, gen.ID, "ac", "phase.A.realPower")
	if _, err := store.DeleteEquipment(gen.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, genRule.ID); got.ItemID != alarmVesselItemID || got.Path != acGen+".state" {
		t.Fatalf("the generator rule goes back to the Vessel: %+v", got)
	}
	if got := mustGetRule(t, acRule.ID); got.ItemID != alarmVesselItemID || got.Path != "electrical.ac.0.phase.A.realPower" {
		t.Fatalf("the AC rule goes back to the Vessel: %+v", got)
	}
	if n := sourceRowCount(t, store, ``); n != 0 {
		t.Fatalf("no source rows are left: %d", n)
	}
	// Both sources are free again.
	mustCreate(t, store, equipmentItem{Name: "New genset", Sources: sourcesMap(acGen, acMeter0)})
}

func TestDeletingAnItemDeletesRulesWhoseSourceHasGone(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	spare := mustCreate(t, store, equipmentItem{Name: "Spare meter"})
	genRule := itemRuleOn(t, gen.ID, "generator", "state")
	acRule := itemRuleOn(t, gen.ID, "ac", "phase.A.realPower")
	spare.Sources = oneSource(acMeter0)
	if _, err := store.UpdateEquipmentTakingSource(spare.ID, spare, gen.ID, "move"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeleteEquipment(gen.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := getAlarmRule(acRule.ID); ok {
		t.Fatal("the AC rule had no source left and goes with the item")
	}
	if got := mustGetRule(t, genRule.ID); got.ItemID != alarmVesselItemID {
		t.Fatalf("the generator rule goes back to the Vessel: %+v", got)
	}
}

// ── rules on an item with two sources ────────────────────────────────────

func TestARuleOnAnItemWithTwoSourcesMustNameWhichOne(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	r := validRule()
	r.ItemID, r.Reading, r.Path = gen.ID, "state", ""
	if _, err := createAlarmRule(r); err == nil || !strings.Contains(err.Error(), "choose which of its sources") {
		t.Fatalf("a rule with no source group is refused: %v", err)
	}
	r.SourceGroup = "ac"
	r.Reading = "phase.A.realPower"
	created, err := createAlarmRule(r)
	if err != nil {
		t.Fatal(err)
	}
	if created.SourceGroup != "ac" || mustGetRule(t, created.ID).Path != "electrical.ac.0.phase.A.realPower" {
		t.Fatalf("a named group resolves against that source: %+v", mustGetRule(t, created.ID))
	}
	r.SourceGroup = "battery"
	if _, err := createAlarmRule(r); err == nil {
		t.Fatal("a group the item does not hold is refused")
	}
}

func TestMateMustNameTheSourceOfAnItemWithTwo(t *testing.T) {
	env := alarmProposalEnv(t)
	t.Setenv("SETTINGS_FILE", writeTestSettings(t, "127.0.0.1", 3000))
	gen := env.equipment(t, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	invalidateSourceItems()
	msg := proposeError(t, env.deps, fmt.Sprintf(`{"operations":[{"type":"alarm_rule","action":"create","fields":{
		"label":"Gen stopped","item_id":%q,"reading":"state","op":"equal","value":1,"state":"warn","dwell_seconds":30}}]}`, gen.ID))
	if !strings.Contains(msg, "choose which of its sources") {
		t.Fatalf("Mate is told to choose a source: %q", msg)
	}
}

func TestTheHoldersListHasOneEntryPerItemAndSource(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	tank := mustCreate(t, store, equipmentItem{Name: "Fuel", Sources: oneSource("tanks.fuel.1")})
	c, rec := newDocumentEchoContext(http.MethodGet, "/api/alarm-rules/holders", "", "")
	if err := alarmRuleHoldersHandler(c); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Items []alarmHolder `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var forGen, forTank []alarmHolder
	for _, h := range body.Items {
		switch h.ID {
		case gen.ID:
			forGen = append(forGen, h)
		case tank.ID:
			forTank = append(forTank, h)
		}
	}
	if len(forGen) != 2 || len(forTank) != 1 {
		t.Fatalf("one entry per source: %+v %+v", forGen, forTank)
	}
	labels := map[string]string{}
	for _, h := range forGen {
		labels[h.SourceGroup] = h.GroupLabel
	}
	if labels["ac"] != "AC meter" || labels["generator"] != "" {
		t.Fatalf("only the AC meter entry of a two-source item is labelled, so the own source reads as the item's name: %v", labels)
	}
	if forTank[0].GroupLabel != "" {
		t.Fatalf("a one-source item needs no label: %+v", forTank[0])
	}
}

func TestAVesselRuleUnderAnOwnedACMeterNeedsItsItem(t *testing.T) {
	refs := []equipmentRef{{ID: "g1", Name: "Genset", Source: acGen, Group: sourceGenerator, Extras: map[string]string{"ac": acMeter0}}}
	owned := alarmRule{ItemID: alarmVesselItemID, Reading: "electrical.ac.0.phase.A.realPower"}
	free := alarmRule{ItemID: alarmVesselItemID, Reading: "electrical.ac.1.phase.A.realPower"}
	if !alarmRuleNeedsItem(owned, refs) {
		t.Fatal("a Vessel rule under an owned AC meter must be reopened to choose its item")
	}
	if alarmRuleNeedsItem(free, refs) {
		t.Fatal("an AC meter nobody owns stays with the Vessel")
	}
}

// ── dependants ───────────────────────────────────────────────────────────

func TestDependantsForTheACGroupListACRulesAndTheGeneratorFeatureOnly(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	setGeneratorRole(t, gen.ID)
	acRule := itemRuleOn(t, gen.ID, "ac", "phase.A.realPower")
	genRule := itemRuleOn(t, gen.ID, "generator", "state")

	got, err := equipmentDependantsForGroup(gen.ID, sourceAC)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.AlarmRules) != 1 || got.AlarmRules[0].ID != acRule.ID {
		t.Fatalf("only the AC rules: %+v", got.AlarmRules)
	}
	if len(got.Features) != 1 || got.Features[0] != "Generator real power on the Generator tile" {
		t.Fatalf("the generator's real power is the feature: %v", got.Features)
	}
	if len(got.Tiles) != 0 || len(got.Roles) != 0 {
		t.Fatalf("no generator tiles or roles hang off the AC meter: %+v", got)
	}

	whole, err := equipmentDependantsFor(gen.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, r := range whole.AlarmRules {
		ids[r.ID] = true
	}
	if !ids[acRule.ID] || !ids[genRule.ID] || len(whole.Roles) != 1 {
		t.Fatalf("a delete covers the whole item: %+v", whole)
	}

	ownGroup, err := equipmentDependantsForGroup(gen.ID, sourceGenerator)
	if err != nil {
		t.Fatal(err)
	}
	if len(ownGroup.AlarmRules) != 1 || ownGroup.AlarmRules[0].ID != genRule.ID {
		t.Fatalf("the generator group lists its own rules: %+v", ownGroup.AlarmRules)
	}
	for _, f := range ownGroup.Features {
		if f == dependantACFeature {
			t.Fatal("the AC feature belongs to the AC group")
		}
	}
}

func TestTheDependantsRouteTakesAGroup(t *testing.T) {
	holdersTest(t)
	gen := mustCreate(t, globalDocumentStore, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	c, rec := newDocumentEchoContext(http.MethodGet, "/api/inventory/equipment/"+gen.ID+"/dependants?group=ac", "", gen.ID)
	if err := equipmentDependantsHandler(c); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("group=ac: %v %d", err, rec.Code)
	}
	c, rec = newDocumentEchoContext(http.MethodGet, "/api/inventory/equipment/"+gen.ID+"/dependants?group=nonsense", "", gen.ID)
	if err := equipmentDependantsHandler(c); err != nil || rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown group is a 400: %v %d", err, rec.Code)
	}
}

// ── hour meter ───────────────────────────────────────────────────────────

func TestTheHourMeterOfAGeneratorWithACIsTheGeneratorsRuntime(t *testing.T) {
	store := newTestDocumentStore(t)
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap("electrical.generator.3", "electrical.ac.5")})
	if gen.HourMeterSource != "electrical.generator.3.runtime" || gen.Category != "mechanical" {
		t.Fatalf("hour meter %q category %q", gen.HourMeterSource, gen.Category)
	}
	meterOnly := mustCreate(t, store, equipmentItem{Name: "Shore meter", Sources: oneSource(acMeter1)})
	if meterOnly.HourMeterSource != "" || meterOnly.Category != "general" {
		t.Fatalf("an AC meter alone has no hour meter: %q %q", meterOnly.HourMeterSource, meterOnly.Category)
	}
	tx, err := store.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if has, err := itemHasHourMeterTx(tx, gen.ID); err != nil || !has {
		t.Fatalf("the generator with an AC meter has an hour meter: %v %v", has, err)
	}
}
