package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A gauge slot or a lamp bound to an item can name which of the item's sources it
// reads (sourceGroup). Absent means the item's own source; a group the item does
// not hold means no path, never the own source (ADR 0314, PR 8b).

const acPower = "phase.A.realPower"

// genWithACProfile is a generator profile that has zones on the same suffix the
// AC meter publishes, so a slot that wrongly took the profile gauge would show.
func genWithACProfile() engineProfile {
	min, max, high := 0.0, 10000.0, 9000.0
	return engineProfile{
		SchemaVersion: 1, Kind: profileKindEngine, ID: "gen-p", Name: "Gen",
		Gauges: []engineProfileGauge{{
			PathSuffix: acPower, Label: "Power", Display: "radial", Quantity: "power", Unit: "W", Min: &min, Max: &max,
			Zones: []engineProfileZone{{Direction: "above", Threshold: &high, State: alarmStateAlarm}},
		}},
	}
}

// newGenWithAC makes a generator item that also holds an AC meter, and returns its id.
func newGenWithAC(t *testing.T) string {
	t.Helper()
	useProfiles(t, genWithACProfile())
	store := vesselFixtureStore(t)
	created, err := store.CreateEquipment(equipmentItem{Name: "Genset", System: "electrical", Quantity: 1,
		Sources: sourcesMap(acGen, acMeter0), ProfileID: "gen-p"})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	return created.ID
}

func acSlot(zones ...gaugeZone) dashboardGaugeConfig {
	min, max := 0.0, 10000.0
	return dashboardGaugeConfig{Suffix: acPower, SourceGroup: "ac", Label: "AC", Display: "radial", Quantity: "power", Unit: "W", Min: &min, Max: &max, Zones: zones}
}

func genGroupWidget(itemID string, slots ...dashboardGaugeConfig) dashboardLayoutItem {
	return gaugeGroupWidget("gauge-group:aaaa1111", &dashboardGaugeGroupConfig{
		EquipmentKind: "generator", EquipmentID: itemID, Title: "Gen", Gauges: slots})
}

func TestASlotWithASourceGroupReadsThatSource(t *testing.T) {
	id := newGenWithAC(t)
	got, _, ok := currentEquipmentIndex().resolveSlot(id, acSlot())
	if !ok || got.Path != "electrical.ac.0."+acPower {
		t.Fatalf("path = %q ok=%v", got.Path, ok)
	}
}

func TestASlotWithNoSourceGroupReadsTheOwnSource(t *testing.T) {
	id := newGenWithAC(t)
	slot := acSlot()
	slot.SourceGroup = ""
	got, _, ok := currentEquipmentIndex().resolveSlot(id, slot)
	if !ok || got.Path != "electrical.generator.0."+acPower {
		t.Fatalf("path = %q ok=%v", got.Path, ok)
	}
}

func TestASourceGroupTheItemDoesNotHoldGivesNoPathAndNoAlarm(t *testing.T) {
	id := newGenWithAC(t)
	slot := acSlot(gaugeZone{From: 9000, To: 10000, State: alarmStateAlarm})
	slot.SourceGroup = "temperature"
	if _, _, ok := currentEquipmentIndex().resolveSlot(id, slot); ok {
		t.Fatal("an unheld group must resolve to nothing, not the own source")
	}
	withPages(t, genGroupWidget(id, slot))
	if rules := zoneDerivedAlarmRules(); len(rules) != 0 {
		t.Fatalf("no source, no alarm: %+v", rules)
	}
	if paths := gaugeBoundPaths(); len(paths) != 0 {
		t.Fatalf("no source, no subscription: %v", paths)
	}
}

func TestAProfileGaugeWithTheSameSuffixDoesNotApplyToAnotherGroup(t *testing.T) {
	id := newGenWithAC(t)
	// A slot with no zones of its own: on the own source it takes the profile's.
	own := acSlot()
	own.SourceGroup = ""
	if got, _, _ := currentEquipmentIndex().resolveSlot(id, own); len(got.Zones) != 1 {
		t.Fatalf("the own source still takes the profile gauge: %+v", got.Zones)
	}
	got, _, _ := currentEquipmentIndex().resolveSlot(id, acSlot())
	if len(got.Zones) != 0 {
		t.Fatalf("the AC slot must not take the profile gauge's zones: %+v", got.Zones)
	}
	withPages(t, genGroupWidget(id, acSlot()))
	for _, r := range zoneDerivedAlarmRules() {
		if strings.HasPrefix(r.ID, zoneDerivedAlarmRuleIDPrefix+"item:") {
			t.Fatalf("no profile rule for the AC slot: %+v", r)
		}
	}
}

func TestAnACSlotZoneRuleCarriesItsItemAndGroup(t *testing.T) {
	id := newGenWithAC(t)
	withPages(t, genGroupWidget(id, acSlot(gaugeZone{From: 9000, To: 10000, State: alarmStateAlarm})))
	rules := zoneDerivedAlarmRules()
	if len(rules) != 1 {
		t.Fatalf("one rule from the slot's own zone: %+v", rules)
	}
	r := rules[0]
	if r.ItemID != id || r.SourceGroup != "ac" || r.Path != "electrical.ac.0."+acPower {
		t.Fatalf("rule = %+v", r)
	}
	if !strings.Contains(r.ID, "gauge-group:aaaa1111") {
		t.Fatalf("a plain zone lives under its tile id, got %q", r.ID)
	}
}

func TestAnACSlotZoneRuleIsADependantOfTheACGroupOnly(t *testing.T) {
	holdersTest(t)
	id := newGenWithAC(t)
	withPages(t, genGroupWidget(id, acSlot(gaugeZone{From: 9000, To: 10000, State: alarmStateAlarm})))

	ac, err := equipmentDependantsForGroup(id, sourceAC)
	if err != nil {
		t.Fatal(err)
	}
	if len(ac.AlarmRules) != 1 || ac.AlarmRules[0].Kind != dependantRuleZone {
		t.Fatalf("?group=ac lists the zone rule: %+v", ac.AlarmRules)
	}
	gen, err := equipmentDependantsForGroup(id, sourceGenerator)
	if err != nil {
		t.Fatal(err)
	}
	if len(gen.AlarmRules) != 0 {
		t.Fatalf("?group=generator does not: %+v", gen.AlarmRules)
	}
	whole, _ := equipmentDependantsFor(id)
	if len(whole.AlarmRules) != 1 {
		t.Fatalf("a delete lists it once: %+v", whole.AlarmRules)
	}
}

func TestGaugeBoundPathsIncludeTheACPath(t *testing.T) {
	id := newGenWithAC(t)
	withPages(t, genGroupWidget(id, acSlot()))
	paths := gaugeBoundPaths()
	if len(paths) != 1 || paths[0] != "electrical.ac.0."+acPower {
		t.Fatalf("paths = %v", paths)
	}
}

func TestAnUnknownSourceGroupIsRefusedOnSave(t *testing.T) {
	id := newGenWithAC(t)
	bad := acSlot()
	bad.SourceGroup = "nonsense"
	if msg := validateDashboardWidgets([]dashboardLayoutItem{genGroupWidget(id, bad)}, ""); !strings.Contains(msg, "source group") {
		t.Fatalf("gauge group: %q", msg)
	}
	cluster := dashboardLayoutItem{ID: "cluster:abcd1234", W: 6, H: 10,
		Cluster: &dashboardClusterConfig{EquipmentID: id, Ring: bad, Centre: acSlot()}}
	if msg := validateDashboardWidgets([]dashboardLayoutItem{cluster}, ""); !strings.Contains(msg, "source group") {
		t.Fatalf("cluster: %q", msg)
	}
	lamps := lampStripWidget("lamps:abcd1234", &dashboardLampStripConfig{Title: "S",
		Lamps: []dashboardLamp{{EquipmentID: id, Suffix: acPower, SourceGroup: "nonsense", Label: "AC"}}})
	if msg := validateDashboardWidgets([]dashboardLayoutItem{lamps}, ""); !strings.Contains(msg, "source group") {
		t.Fatalf("lamp: %q", msg)
	}
	// A real group is accepted, and a lamp that reads a path takes none.
	if msg := validateDashboardWidgets([]dashboardLayoutItem{genGroupWidget(id, acSlot())}, ""); msg != "" {
		t.Fatalf("a held group is fine: %q", msg)
	}
	pathLamp := lampStripWidget("lamps:abcd1234", &dashboardLampStripConfig{Title: "S",
		Lamps: []dashboardLamp{{Path: "a.b", SourceGroup: "ac", Label: "X"}}})
	if msg := validateDashboardWidgets([]dashboardLayoutItem{pathLamp}, ""); msg == "" {
		t.Fatal("a lamp that reads a path names no source group")
	}
}

func TestALampSourceGroupLeavesItsGroupHeadingAlone(t *testing.T) {
	id := newGenWithAC(t)
	lamp := dashboardLamp{EquipmentID: id, Suffix: acPower, SourceGroup: "ac", Label: "AC", Group: "Generator"}
	path, ok := currentEquipmentIndex().resolveLamp(lamp)
	if !ok || path != "electrical.ac.0."+acPower {
		t.Fatalf("path = %q ok=%v", path, ok)
	}
	raw, err := json.Marshal(lamp)
	if err != nil {
		t.Fatal(err)
	}
	var back dashboardLamp
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Group != "Generator" || back.SourceGroup != "ac" {
		t.Fatalf("round trip = %+v (%s)", back, raw)
	}
	lamp.SourceGroup = "temperature"
	if _, ok := currentEquipmentIndex().resolveLamp(lamp); ok {
		t.Fatal("an unheld group gives a lamp no path")
	}
}

// ── review fixes ─────────────────────────────────────────────────────────

func tileIDs(tiles []dependantTile) []string {
	ids := []string{}
	for _, t := range tiles {
		ids = append(ids, t.TileID)
	}
	return ids
}

func TestDependantsOfAnExtraGroupListTheTilesReadingIt(t *testing.T) {
	holdersTest(t)
	id := newGenWithAC(t)
	own := acSlot()
	own.SourceGroup, own.Suffix = "", "state"
	lamps := lampStripWidget("lamps:abcd1234", &dashboardLampStripConfig{Title: "S", Lamps: []dashboardLamp{
		{EquipmentID: id, Suffix: acPower, SourceGroup: "ac", Label: "AC"}}})
	withPages(t,
		genGroupWidget(id, acSlot()),
		gaugeGroupWidget("gauge-group:bbbb2222", &dashboardGaugeGroupConfig{EquipmentKind: "generator", EquipmentID: id, Title: "Own", Gauges: []dashboardGaugeConfig{own}}),
		gaugeGroupWidget("gauge-group:cccc3333", &dashboardGaugeGroupConfig{EquipmentKind: "generator", EquipmentID: id, Title: "Both", Gauges: []dashboardGaugeConfig{own, acSlot()}}),
		lamps,
	)
	ac, err := equipmentDependantsForGroup(id, sourceAC)
	if err != nil {
		t.Fatal(err)
	}
	if got := tileIDs(ac.Tiles); len(got) != 3 {
		t.Fatalf("ac tiles = %v", got)
	}
	gen, _ := equipmentDependantsForGroup(id, sourceGenerator)
	if got := tileIDs(gen.Tiles); len(got) != 2 || got[0] == "gauge-group:aaaa1111" || got[1] == "gauge-group:aaaa1111" {
		t.Fatalf("the own group skips the tile that reads only the AC meter: %v", got)
	}
	whole, _ := equipmentDependantsFor(id)
	if len(whole.Tiles) != 4 {
		t.Fatalf("a delete lists every tile: %v", tileIDs(whole.Tiles))
	}
}

func TestASourceGroupNamingTheItemsOwnGroupIsTheOwnSource(t *testing.T) {
	holdersTest(t)
	id := newGenWithAC(t)
	slot := acSlot()
	slot.SourceGroup = "generator"
	got, _, ok := currentEquipmentIndex().resolveSlot(id, slot)
	if !ok || got.Path != "electrical.generator.0."+acPower || len(got.Zones) != 1 {
		t.Fatalf("it takes the profile gauge like no group: %q %+v", got.Path, got.Zones)
	}
	slot.Zones = nil
	withPages(t, genGroupWidget(id, slot))
	rules := zoneDerivedAlarmRules()
	if len(rules) != 1 || !strings.Contains(rules[0].ID, "item:") || rules[0].SourceGroup != "" {
		t.Fatalf("the profile rule stays: %+v", rules)
	}
	lamp := dashboardLamp{EquipmentID: id, Suffix: "state", SourceGroup: "generator", Label: "G"}
	if path, ok := currentEquipmentIndex().resolveLamp(lamp); !ok || path != "electrical.generator.0.state" {
		t.Fatalf("lamp path = %q", path)
	}
	dep, _ := equipmentDependantsForGroup(id, sourceGenerator)
	if len(dep.Tiles) != 1 {
		t.Fatalf("the tile reads the own group: %v", tileIDs(dep.Tiles))
	}
}
