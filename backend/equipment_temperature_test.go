package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A temperature sensor on a GX input is a third kind of source an item can hold
// beside its own source and an AC meter (ADR 0314, PR 5a). The tests below name
// the group and the sources as strings so that they read as the boat does.

const (
	tempSensor24 = "environment.venus.24"
	tempSensor25 = "environment.venus.25"
	tempBank1    = "electrical.batteries.1"
	tempSolar288 = "electrical.solar.288"
)

func sensorGroupOf(source string) (string, string, bool) {
	group, instance, ok := parseSource(source)
	return string(group), instance, ok
}

// ── the shape ────────────────────────────────────────────────────────────

func TestAGXTemperatureInputIsATemperatureSource(t *testing.T) {
	group, instance, ok := sensorGroupOf(tempSensor24)
	if !ok || group != "temperature" || instance != "24" {
		t.Fatalf("environment.venus.24 is temperature sensor 24: %q %q %v", group, instance, ok)
	}
	if err := validateSource(tempSensor24); err != nil {
		t.Fatalf("a sensor is a source an item can own: %v", err)
	}
	for _, path := range []string{
		"environment.venus",
		"environment.venus.24.temperature",
		"environment.venus.24.",
		"environment.outside",
		"environment.water",
		"environment.venus.a/b",
	} {
		if _, _, ok := parseSource(path); ok {
			t.Errorf("%s is not a source", path)
		}
		if err := validateSource(path); err == nil {
			t.Errorf("%s must not be assignable", path)
		}
	}
}

func TestSourceOfPathFindsATemperatureSensorFromItsLeaf(t *testing.T) {
	for path, want := range map[string]string{
		"environment.venus.24.temperature": tempSensor24,
		"environment.venus.24.humidity":    tempSensor24,
		// A battery's own temperature belongs to the battery.
		"electrical.batteries.1.temperature": tempBank1,
	} {
		if got, ok := sourceOfPath(path); !ok || got != want {
			t.Errorf("%s -> %q %v, want %q", path, got, ok, want)
		}
	}
	for _, path := range []string{
		"environment.outside.temperature",
		"environment.water.temperature",
		"environment.venus",
		"environment.depth.belowTransducer",
		tempSensor24,
	} {
		if got, ok := sourceOfPath(path); ok {
			t.Errorf("%s is under no source, got %q", path, got)
		}
	}
}

func TestTheSourceRegistryAndTheInfluxSeedKeepTheSensorsPaths(t *testing.T) {
	if got, ok := recordedSourceOfPath("environment.venus.24.temperature"); !ok || got != tempSensor24 {
		t.Fatalf("the registry records a sensor's paths: %q %v", got, ok)
	}
	if got, ok := trackedSourceOfPath("environment.venus.24.temperature"); !ok || got != tempSensor24 {
		t.Fatalf("the registry tracks a sensor's paths: %q %v", got, ok)
	}
	if !strings.Contains(historyFluxRegex(), `environment\.venus\.`) {
		t.Fatalf("the InfluxDB seed reads the sensors' paths: %s", historyFluxRegex())
	}
}

func TestATemperatureSensorHasANounASignatureAndAnEntryInTheOrder(t *testing.T) {
	found := false
	for _, g := range sourceGroupOrder {
		found = found || string(g) == "temperature"
	}
	if !found {
		t.Fatal("temperature is not in sourceGroupOrder")
	}
	if got := sourceKindNouns["temperature"]; got != "temperature sensor" {
		t.Errorf("noun = %q", got)
	}
	if sig := sourceSignatures["temperature"]; sig.label != "temperature" || len(sig.leaves) != 1 || sig.leaves[0] != "temperature" {
		t.Errorf("signature = %+v", sig)
	}
	if !validSourceGroup("temperature") {
		t.Error("temperature is not a valid group")
	}
	if got := sourcePath("temperature", "24"); got != tempSensor24 {
		t.Errorf("sourcePath = %q", got)
	}
}

// ── the limit ────────────────────────────────────────────────────────────

func TestAnItemMayHoldOneSourcePlusAnACMeterPlusATemperatureSensor(t *testing.T) {
	for name, sources := range map[string]map[string]string{
		"a switch and a sensor":          {"switch": hwSwitchSource, "temperature": tempSensor24},
		"a switch, a meter and a sensor": {"switch": hwSwitchSource, "ac": acMeter0, "temperature": tempSensor24},
		"a sensor alone":                 {"temperature": tempSensor24},
	} {
		if _, err := checkSources(sources); err != nil {
			t.Errorf("%s is accepted: %v", name, err)
		}
	}
	_, err := checkSources(map[string]string{"switch": hwSwitchSource, "battery": tempBank1})
	if err == nil || !strings.Contains(err.Error(), "an item holds one source plus an AC meter and a temperature sensor for now") {
		t.Fatalf("two own sources are refused with the new wording: %v", err)
	}
	if _, err := checkSources(map[string]string{"temperature": tempSensor24, "temp2": tempSensor25}); err == nil {
		t.Fatal("two sensors must be refused")
	}
}

func TestOneSensorPerItemIsThePrimaryKeyAndOneItemPerSensorIsUnique(t *testing.T) {
	store := newTestDocumentStore(t)
	a := mustCreate(t, store, equipmentItem{Name: "Heater", Sources: sourcesMap(hwSwitchSource, tempSensor24)})
	_, err := store.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, 'temperature', ?)`, a.ID, tempSensor25)
	mustBeConstraint(t, err, "a second sensor on one item")
	_, err = store.CreateEquipment(equipmentItem{Name: "Other", Sources: oneSource(tempSensor24)})
	if !isEquipmentSourceTaken(err) {
		t.Fatalf("a sensor belongs to one item: %v", err)
	}
}

// ── an item's own source is not "whatever is not the AC meter" ───────────

// insertSourceRowsInOrder writes the rows by SQL, one after the other, so the
// sensor can be the first row the table holds for the item.
func insertSourceRowsInOrder(t *testing.T, store *documentStore, itemID string, rows ...[2]string) {
	t.Helper()
	for _, r := range rows {
		if _, err := store.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, ?, ?)`, itemID, r[0], r[1]); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnItemHoldingASwitchAndASensorReadsTheSwitchAsItsOwnSource(t *testing.T) {
	store := newTestDocumentStore(t)
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater"})
	insertSourceRowsInOrder(t, store, heater.ID, [2]string{"temperature", tempSensor24}, [2]string{"switch", hwSwitchSource})

	var own, byID string
	if err := store.db.QueryRow(`SELECT `+equipmentSourceExpr+` FROM equipment e WHERE e.id = ?`, heater.ID).Scan(&own); err != nil {
		t.Fatal(err)
	}
	if err := store.db.QueryRow(`SELECT `+equipmentSourceOf("?"), heater.ID).Scan(&byID); err != nil {
		t.Fatal(err)
	}
	if own != hwSwitchSource || byID != hwSwitchSource {
		t.Fatalf("the own source is the switch: %q %q", own, byID)
	}

	got := mustGet(t, store, heater.ID)
	if tileSource(got) != hwSwitchSource {
		t.Fatalf("tileSource = %q", tileSource(got))
	}
	for i := 0; i < 200; i++ { // map order is random: one run proves nothing
		if s := tileSource(got); s != hwSwitchSource {
			t.Fatalf("tileSource flipped to %q on run %d", s, i)
		}
	}
	if got.Sources["switch"] != hwSwitchSource || got.Sources["temperature"] != tempSensor24 || len(got.Sources) != 2 {
		t.Fatalf("GET carries both sources: %v", got.Sources)
	}
	ref := refFor(t, store, heater.ID)
	if ref.Source != hwSwitchSource || ref.Group != "switch" || ref.sourceIn("temperature") != tempSensor24 {
		t.Fatalf("the ref keeps the switch as its own source and the sensor beside it: %+v", ref)
	}
	if held := strings.Join(ref.heldGroups(), ","); held != "switch,temperature" {
		t.Fatalf("held groups: %q", held)
	}
}

func refFor(t *testing.T, store *documentStore, id string) equipmentRef {
	t.Helper()
	refs, err := store.EquipmentRefs()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range refs {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no ref for %s", id)
	return equipmentRef{}
}

func TestMovingAGeneratorsSensorFirstLeavesItsCategoryFromTheGenerator(t *testing.T) {
	store := newTestDocumentStore(t)
	gen := mustCreate(t, store, equipmentItem{Name: "Genset"})
	insertSourceRowsInOrder(t, store, gen.ID, [2]string{"temperature", tempSensor24}, [2]string{"generator", acGen})
	if err := store.RunTx(lockDocumentsSwapEquipmentSource, func(tx *sql.Tx, now time.Time) error {
		return refreshEquipmentCategoryTx(tx, now, gen.ID, false)
	}); err != nil {
		t.Fatal(err)
	}
	if got := mustGet(t, store, gen.ID); got.Category != "mechanical" {
		t.Fatalf("the generator's hour meter makes it mechanical, whatever row comes first: %q", got.Category)
	}
}

func TestGETCarriesTheSwitchAndTheSensor(t *testing.T) {
	store := withTestDocumentStore(t)
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater"})
	insertSourceRowsInOrder(t, store, heater.ID, [2]string{"temperature", tempSensor24}, [2]string{"switch", hwSwitchSource})
	got := getItemJSON(t, heater.ID)
	sources, _ := got["sources"].(map[string]any)
	if len(sources) != 2 || sources["switch"] != hwSwitchSource || sources["temperature"] != tempSensor24 {
		t.Fatalf("sources: %v", got["sources"])
	}
}

// ── items with a sensor still resolve as what they are ───────────────────

func TestABatteryItemWithASensorIsStillTheHouseBank(t *testing.T) {
	bank := sourceItem{ID: "b1", Name: "House bank", Source: tempBank1, Group: sourceBattery, Instance: "1", CapacityAh: 400, Cells: 8}
	sensor := sourceItem{ID: "b1", Name: "House bank", Source: tempSensor24, Group: "temperature", Instance: "24"}
	for name, items := range map[string][]sourceItem{
		"battery then sensor": {bank, sensor},
		"sensor then battery": {sensor, bank},
	} {
		roles := vesselRoles{HouseBank: "b1"}
		if invalid := validateVesselRoles(roles, items, nil); invalid != nil {
			t.Errorf("%s: the bank is still a battery item: %+v", name, invalid)
		}
		view := resolveVesselView(roles, items)
		if view.HouseBank == nil || view.HouseBank.Path != tempBank1 || view.HouseBank.CapacityAh != 400 || view.HouseBankUnresolved {
			t.Errorf("%s: the bank resolves from its battery source: %+v", name, view.HouseBank)
		}
		if len(view.Batteries) != 1 {
			t.Errorf("%s: one battery, not two: %+v", name, view.Batteries)
		}
	}
}

func TestASolarItemWithASensorIsStillWatchedForHotWater(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.solarItem("Roof MPPT", tempSolar288)
	item.Sources = sourcesMap(tempSolar288, tempSensor24)
	if _, err := globalDocumentStore.UpdateEquipment(item.ID, item); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.seedRoles(vesselRoles{SolarItemsToWatch: []string{item.ID}})

	for i := 0; i < 50; i++ { // the lookup is a map: run it until order would have shown
		w := s.wiring()
		if len(w.Sources) != 1 || w.Sources[0].Unresolved || w.Sources[0].Path != tempSolar288+".operationMode" {
			t.Fatalf("the solar charger still resolves: %+v", w.Sources)
		}
		d := s.decideWith(w, "bulk")
		for _, p := range d.Problems {
			if p.Title == "Hot Water Solar Charger Not Set" {
				t.Fatalf("a sensor on the solar item raised %q", p.Title)
			}
		}
	}
}

func TestSetupViewAndWiringReadTheHeatersSwitchWhateverElseTheItemHolds(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	item.Sources = sourcesMap(hwSwitchSource, tempSensor24)
	if _, err := globalDocumentStore.UpdateEquipment(item.ID, item); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.seedRoles(vesselRoles{HotWaterHeater: item.ID})

	for i := 0; i < 50; i++ {
		w := s.wiring()
		if w.RelayPath != hwSwitchSource+".state" {
			t.Fatalf("the relay comes from the switch: %q", w.RelayPath)
		}
		code, out := s.get()
		if code != 200 || out["heater_source"] != hwSwitchSource || out["heater_name"] != "Hot water heater" {
			t.Fatalf("the setup names the switch: %d %+v", code, out)
		}
	}
	// Even with the sensor listed after the switch, in both orders.
	items := []sourceItem{
		{ID: "h", Name: "Heater", Source: hwSwitchSource, Group: sourceSwitch, Instance: "gx.gxInternalRelay2"},
		{ID: "h", Name: "Heater", Source: tempSensor24, Group: "temperature", Instance: "24"},
	}
	for _, order := range [][]sourceItem{items, {items[1], items[0]}} {
		view := heaterSetupView(hotWaterSetup{HotWaterHeater: "h"}, order)
		if view.HeaterSource != hwSwitchSource {
			t.Fatalf("heaterSetupView read %q", view.HeaterSource)
		}
		got, ok := heaterSwitchItem(vesselView{RoleItems: map[string]string{"hot_water_heater": "h"}}, order)
		if !ok || got.Source != hwSwitchSource {
			t.Fatalf("heaterSwitchItem: %+v %v", got, ok)
		}
	}
}

// ── Discovery ────────────────────────────────────────────────────────────

func TestDiscoveryListsAVenusNodeThatReportsATemperature(t *testing.T) {
	snapshot := newSignalKSnapshot()
	snapshot.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{{Values: []signalKValue{
		{Path: "environment.venus.24.temperature", Value: 300.15},
		{Path: "environment.venus.25.humidity", Value: 55.0},
	}}}}, time.Now().UTC())
	snapshot.setSelfContext("vessels.self")
	withGlobalSnapshot(t, snapshot)
	got := vesselDiscovery(globalSignalKSnapshot, vesselView{}, nil, sourceRecord{})
	rows := discoveryGroupRows(got, "temperature")
	if len(rows) != 1 || rows[0].Source != tempSensor24 || rows[0].Instance != "24" || !rows[0].Reporting {
		t.Fatalf("only the node with a temperature is offered: %+v", rows)
	}
	var reading string
	for _, m := range rows[0].Metrics {
		if m.Label == "Temperature" {
			reading = m.Text
		}
	}
	if reading != "27.0 °C" {
		t.Fatalf("kelvin shown in degrees C: %q (%+v)", reading, rows[0].Metrics)
	}
	var sig string
	for _, g := range got.Groups {
		if g.Kind == "temperature" {
			sig = g.SignatureLabel
			if !g.Mappable {
				t.Error("the group is mappable")
			}
		}
	}
	if sig != "temperature" {
		t.Fatalf("signature label %q", sig)
	}
}

func TestDiscoveryNamesTheOwnerOfASensorAndLeavesOutFigures(t *testing.T) {
	seedSelfTree(t, `{"environment":{"venus":{"24":{"temperature":{"value":300.15}}}}}`)
	items := []sourceItem{{ID: "h", Name: "Hot water heater", Source: tempSensor24, Group: "temperature", Instance: "24", Cells: 8}}
	rows := discoveryGroupRows(vesselDiscovery(globalSignalKSnapshot, vesselView{}, items, sourceRecord{}), "temperature")
	if len(rows) != 1 || rows[0].Item == nil || rows[0].Item.ID != "h" {
		t.Fatalf("the owner shows: %+v", rows)
	}
	if rows[0].Item.Figures != "" {
		t.Fatalf("a sensor carries no figures: %q", rows[0].Item.Figures)
	}
}

func TestNewOnTheBoatNeverOffersATemperatureSensor(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		"environment.venus.24.temperature": {3 * time.Hour, time.Minute},
		switchPath + ".state":              {3 * time.Hour, time.Minute},
	})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec}), switchPath)
}

// ── rules ────────────────────────────────────────────────────────────────

func TestAssigningASensorClaimsTheVesselsRulesOnIt(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	vr := vesselRuleOn(t, "environment.venus.24.temperature")
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	heater.Sources = sourcesMap(hwSwitchSource, tempSensor24)
	if _, err := store.UpdateEquipment(heater.ID, heater); err != nil {
		t.Fatal(err)
	}
	got := mustGetRule(t, vr.ID)
	if got.ItemID != heater.ID || got.SourceGroup != "temperature" || got.Reading != "temperature" || got.Path != "environment.venus.24.temperature" {
		t.Fatalf("the sensor claims the Vessel's rule on it: %+v", got)
	}
}

func TestClearingASensorReleasesOnlyTheTemperatureRules(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: sourcesMap(hwSwitchSource, tempSensor24)})
	switchRule := itemRuleOn(t, heater.ID, "switch", "state")
	tempRule := itemRuleOn(t, heater.ID, "temperature", "temperature")

	// A plain edit within the group keeps the rule, which follows the item.
	heater = mustGet(t, store, heater.ID)
	heater.Sources = sourcesMap(hwSwitchSource, tempSensor25)
	if _, err := store.UpdateEquipment(heater.ID, heater); err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, tempRule.ID); got.ItemID != heater.ID || got.Path != "environment.venus.25.temperature" {
		t.Fatalf("the rule follows the item to its new sensor: %+v", got)
	}

	heater.Sources = oneSource(hwSwitchSource)
	if _, err := store.UpdateEquipment(heater.ID, heater); err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, tempRule.ID); got.ItemID != alarmVesselItemID || got.Path != "environment.venus.25.temperature" {
		t.Fatalf("clearing releases the sensor's rule with its full path: %+v", got)
	}
	if got := mustGetRule(t, switchRule.ID); got.ItemID != heater.ID || got.Path != hwSwitchSource+".state" {
		t.Fatalf("the switch rule stays: %+v", got)
	}
}

func TestARuleOnAnItemWithASwitchAndASensorMustNameWhichOne(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: sourcesMap(hwSwitchSource, tempSensor24)})
	r := validRule()
	r.ItemID, r.Reading, r.Path = heater.ID, "temperature", ""
	if _, err := createAlarmRule(r); err == nil || !strings.Contains(err.Error(), "choose which of its sources") {
		t.Fatalf("a rule with no source group is refused: %v", err)
	}
	r.SourceGroup = "temperature"
	created, err := createAlarmRule(r)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, created.ID); got.Path != "environment.venus.24.temperature" {
		t.Fatalf("a named group resolves against the sensor: %+v", got)
	}
}

func TestTheHoldersListLabelsTheSensorOfAnItemThatHoldsTwo(t *testing.T) {
	holdersTest(t)
	heater := mustCreate(t, globalDocumentStore, equipmentItem{Name: "Hot water heater", Sources: sourcesMap(hwSwitchSource, tempSensor24)})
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
	labels := map[string]string{}
	for _, h := range body.Items {
		if h.ID == heater.ID {
			labels[h.SourceGroup] = h.GroupLabel
		}
	}
	if len(labels) != 2 || labels["temperature"] != "Temperature sensor" || labels["switch"] != "" {
		t.Fatalf("only the sensor entry is labelled: %v", labels)
	}
}

func TestADependantsListForTheSensorNamesOnlyTheSensorsRules(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	heater := mustCreate(t, store, equipmentItem{Name: "Hot water heater", Sources: sourcesMap(hwSwitchSource, tempSensor24)})
	switchRule := itemRuleOn(t, heater.ID, "switch", "state")
	tempRule := itemRuleOn(t, heater.ID, "temperature", "temperature")
	got, err := equipmentDependantsForGroup(heater.ID, "temperature")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.AlarmRules) != 1 || got.AlarmRules[0].ID != tempRule.ID || len(got.Tiles) != 0 {
		t.Fatalf("only the sensor's rule, and no tiles: %+v (switch rule %s)", got, switchRule.ID)
	}
}

// ── takes ────────────────────────────────────────────────────────────────

func TestMovingASensorAwayFromTheHeaterLeavesItsSwitchAndItsRole(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	heater.Sources = sourcesMap(hwSwitchSource, tempSensor24)
	if _, err := globalDocumentStore.UpdateEquipment(heater.ID, heater); err != nil {
		t.Fatal(err)
	}
	spare, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Cabin sensor"})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})

	// A write user may move the sensor: it is not the heater's switch.
	body := `{"name":"Cabin sensor","part_of":null,"sources":{"temperature":"` + tempSensor24 + `"},"take_source_from":"` + heater.ID + `","take_source_mode":"move"}`
	if code, out := saveItemAs(t, roleReadwrite, spare.ID, body); code != http.StatusOK {
		t.Fatalf("a sensor move: %d %s", code, out)
	}
	got := mustGet(t, globalDocumentStore, heater.ID)
	if got.Sources["switch"] != hwSwitchSource || got.Sources["temperature"] != "" || len(got.Sources) != 1 {
		t.Fatalf("the heater keeps its switch and loses the sensor: %v", got.Sources)
	}
	if got.Category != "general" {
		t.Fatalf("category %q", got.Category)
	}
	if s.roles().HotWaterHeater != heater.ID {
		t.Fatal("the move cleared the heater role")
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("SignalK is not asked: %v", s.relayChecks)
	}
}

func TestSwappingSensorsLeavesBothItemsSwitches(t *testing.T) {
	store := newTestDocumentStore(t)
	x := mustCreate(t, store, equipmentItem{Name: "Heater", Sources: sourcesMap(hwSwitchSource, tempSensor24)})
	y := mustCreate(t, store, equipmentItem{Name: "Pump", Sources: sourcesMap(hwSwitchSource2, tempSensor25)})

	y.Sources = sourcesMap(hwSwitchSource2, tempSensor24)
	if _, err := store.UpdateEquipmentTakingSource(y.ID, y, x.ID, "swap"); err != nil {
		t.Fatal(err)
	}
	gotX, gotY := mustGet(t, store, x.ID), mustGet(t, store, y.ID)
	if gotX.Sources["switch"] != hwSwitchSource || gotX.Sources["temperature"] != tempSensor25 {
		t.Fatalf("X: %v", gotX.Sources)
	}
	if gotY.Sources["switch"] != hwSwitchSource2 || gotY.Sources["temperature"] != tempSensor24 {
		t.Fatalf("Y: %v", gotY.Sources)
	}
}

func TestATakeIntoAnEmptySensorSlotIsAMoveAndANonSensorSourceIsNotSwappedForIt(t *testing.T) {
	store := newTestDocumentStore(t)
	x := mustCreate(t, store, equipmentItem{Name: "Heater", Sources: sourcesMap(hwSwitchSource, tempSensor24)})
	y := mustCreate(t, store, equipmentItem{Name: "Cabin", Sources: oneSource(tempBank1)})
	y.Sources = sourcesMap(tempBank1, tempSensor24)
	if _, err := store.UpdateEquipmentTakingSource(y.ID, y, x.ID, "swap"); !errors.Is(err, errEquipmentSourceChanged) {
		t.Fatalf("an empty sensor slot is a move, not a swap: %v", err)
	}
	if _, err := store.UpdateEquipmentTakingSource(y.ID, y, x.ID, "move"); err != nil {
		t.Fatal(err)
	}
	if got := mustGet(t, store, y.ID); got.Sources["battery"] != tempBank1 || got.Sources["temperature"] != tempSensor24 {
		t.Fatalf("the taker keeps its battery: %v", got.Sources)
	}
}

// ── the heater item and the admin gate ───────────────────────────────────

func TestAWriteUserMayAddAndClearASensorOnTheHeaterItem(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})

	add := `{"name":"Hot water heater","part_of":null,"sources":{"switch":"` + hwSwitchSource + `","temperature":"` + tempSensor24 + `"}}`
	if code, body := saveItemAs(t, roleReadwrite, heater.ID, add); code != http.StatusOK {
		t.Fatalf("adding a sensor: %d %s", code, body)
	}
	if got := mustGet(t, globalDocumentStore, heater.ID); got.Sources["temperature"] != tempSensor24 || got.Sources["switch"] != hwSwitchSource {
		t.Fatalf("after the add: %v", got.Sources)
	}
	clear := `{"name":"Hot water heater","part_of":null,"sources":{"switch":"` + hwSwitchSource + `"}}`
	if code, body := saveItemAs(t, roleReadwrite, heater.ID, clear); code != http.StatusOK {
		t.Fatalf("clearing a sensor: %d %s", code, body)
	}
	if got := mustGet(t, globalDocumentStore, heater.ID); got.Sources["temperature"] != "" || got.Sources["switch"] != hwSwitchSource {
		t.Fatalf("after the clear: %v", got.Sources)
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("SignalK is not asked about a sensor: %v", s.relayChecks)
	}
	// Taking the switch away is still the admin's.
	away := `{"name":"Hot water heater","part_of":null,"sources":{"temperature":"` + tempSensor24 + `"}}`
	if code, body := saveItemAs(t, roleReadwrite, heater.ID, away); code != http.StatusForbidden {
		t.Fatalf("dropping the switch stays admin only: %d %s", code, body)
	}
}

func TestAnItemHoldingOnlyASensorHasNoOwnSource(t *testing.T) {
	store := newTestDocumentStore(t)
	cabin := mustCreate(t, store, equipmentItem{Name: "Cabin sensor", Sources: oneSource(tempSensor24)})
	var own string
	if err := store.db.QueryRow(`SELECT `+equipmentSourceOf("?"), cabin.ID).Scan(&own); err != nil {
		t.Fatal(err)
	}
	if own != "" || tileSource(mustGet(t, store, cabin.ID)) != "" {
		t.Fatalf("a sensor is not the item's own source: %q", own)
	}
	if ref := refFor(t, store, cabin.ID); ref.Source != "" || ref.Group != "" || ref.sourceIn("temperature") != tempSensor24 {
		t.Fatalf("the ref: %+v", ref)
	}
	items, err := store.ListEquipment(equipmentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.ID == cabin.ID && it.Category != "general" {
			t.Fatalf("category %q", it.Category)
		}
	}
}

func TestPickingAHeaterItemThatAlsoHoldsASensorOrAMeterSaves(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	item.Sources = sourcesMap(hwSwitchSource, acMeter0, tempSensor24)
	if _, err := globalDocumentStore.UpdateEquipment(item.ID, item); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()

	code, out := s.put(`{"hot_water_heater":"` + item.ID + `"}`)
	if code != 200 || out["hot_water_heater"] != item.ID || out["heater_source"] != hwSwitchSource {
		t.Fatalf("a heater that holds a switch, a meter and a sensor: %d %+v", code, out)
	}
	// Only the switch is asked about.
	if len(s.relayChecks) != 1 || s.relayChecks[0] != hwSwitchSource+".state" {
		t.Fatalf("relay checks: %v", s.relayChecks)
	}
}
