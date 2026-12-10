package main

import (
	"log"
	"os"
	"strings"
	"testing"
)

// A plain gauge keeps its raw path, and its zone rules name the item that holds
// the path's source, found now (ADR 0314, PR 8c).

var zoneBand = gaugeZone{From: 0, To: 20, State: alarmStateAlarm}

func plainZoneGauge(path string) *dashboardGaugeConfig {
	min, max := 0.0, 100.0
	return &dashboardGaugeConfig{Path: path, Label: "Plain", Display: "radial", Quantity: "raw", Unit: "raw",
		Min: &min, Max: &max, Zones: []gaugeZone{zoneBand}}
}

func onlyZoneRule(t *testing.T) alarmRule {
	t.Helper()
	rules := zoneDerivedAlarmRules()
	if len(rules) != 1 {
		t.Fatalf("want one rule, got %+v", rules)
	}
	return rules[0]
}

func TestAPlainGaugeOnATankNamesTheTankAndKeepsItsRuleID(t *testing.T) {
	tankTest(t)
	id := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	withPages(t, gaugeWidget("gauge:abcd1234", plainZoneGauge("tanks.fuel.2.currentLevel")))
	r := onlyZoneRule(t)
	if r.ItemID != id || r.SourceGroup != "" {
		t.Fatalf("item and group: %+v", r)
	}
	if r.ID != "zone:gauge:abcd1234:0:0" || r.Path != "tanks.fuel.2.currentLevel" {
		t.Fatalf("id and path unchanged: %+v", r)
	}
}

func TestAPlainGaugeUnderNoItemNamesNone(t *testing.T) {
	vesselFixtureStore(t)
	invalidateSourceItems()
	withPages(t, gaugeWidget("gauge:abcd1234", plainZoneGauge("environment.depth.belowTransducer")))
	if r := onlyZoneRule(t); r.ItemID != "" || r.SourceGroup != "" {
		t.Fatalf("no item: %+v", r)
	}
}

func TestAPlainGaugeOnAHeatersTemperatureSensorNamesTheHeater(t *testing.T) {
	vesselFixtureStore(t)
	heater := mustCreate(t, globalDocumentStore, equipmentItem{Name: "Heater", Sources: sourcesMap(hwSwitchSource, tempSensor24)})
	invalidateSourceItems()
	withPages(t, gaugeWidget("gauge:abcd1234", plainZoneGauge("environment.venus.24.temperature")))
	r := onlyZoneRule(t)
	if r.ItemID != heater.ID || r.SourceGroup != string(sourceTemperature) {
		t.Fatalf("heater and temperature: %+v", r)
	}
}

func TestAPlainGaugeInAGaugeGroupOnAnACMeterNamesTheGenerator(t *testing.T) {
	holdersTest(t)
	gen := mustCreate(t, globalDocumentStore, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	invalidateSourceItems()
	withPages(t, gaugeGroupWidget("gauge-group:bbbb2222", &dashboardGaugeGroupConfig{
		Title: "Mine", Gauges: []dashboardGaugeConfig{*plainZoneGauge("electrical.ac.0.phase.A.realPower")}}))
	r := onlyZoneRule(t)
	if r.ItemID != gen.ID || r.SourceGroup != string(sourceAC) {
		t.Fatalf("generator and ac: %+v", r)
	}
}

func TestAClusterSlotThatPicksItsOwnPathNamesTheItemHoldingIt(t *testing.T) {
	tankTest(t)
	id := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	cluster := &dashboardClusterConfig{Ring: *plainZoneGauge("x")}
	cluster.Ring.Suffix = "currentLevel"
	cluster.Source = "tanks.fuel.2"
	withPages(t, dashboardLayoutItem{ID: "cluster:cccc3333", Cluster: cluster})
	r := onlyZoneRule(t)
	if r.ItemID != id {
		t.Fatalf("a slot on a source an item holds names it: %+v", r)
	}
}

func TestAfterASwapAPlainGaugesRuleNamesTheSourcesNewHolder(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	x := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	y := mustCreate(t, store, equipmentItem{Name: "Shore meter", Sources: oneSource(acMeter1)})
	invalidateSourceItems()
	withPages(t, gaugeWidget("gauge:abcd1234", plainZoneGauge("electrical.ac.0.phase.A.realPower")))
	if r := onlyZoneRule(t); r.ItemID != x.ID {
		t.Fatalf("before: %+v", r)
	}
	y.Sources = oneSource(acMeter0)
	if _, err := store.UpdateEquipmentTakingSource(y.ID, y, x.ID, "swap"); err != nil {
		t.Fatal(err)
	}
	invalidateEquipmentRefs()
	r := onlyZoneRule(t)
	if r.ItemID != y.ID || r.SourceGroup != string(sourceAC) || r.Path != "electrical.ac.0.phase.A.realPower" {
		t.Fatalf("after: the rule follows the source to Y: %+v", r)
	}
}

func TestADependantsListFindsAPlainGaugesRuleByItemAndGroup(t *testing.T) {
	holdersTest(t)
	gen := mustCreate(t, globalDocumentStore, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	invalidateSourceItems()
	withPages(t, gaugeWidget("gauge:abcd1234", plainZoneGauge("electrical.ac.0.phase.A.realPower")),
		gaugeWidget("gauge:eeee5555", plainZoneGauge("electrical.generator.0.runTime")))
	hasRule := func(d equipmentDependants, id string) bool {
		for _, r := range d.AlarmRules {
			if r.ID == id {
				return true
			}
		}
		return false
	}
	acRule, genRule := "zone:gauge:abcd1234:0:0", "zone:gauge:eeee5555:0:0"
	whole, err := equipmentDependantsFor(gen.ID)
	if err != nil || !hasRule(whole, acRule) || !hasRule(whole, genRule) {
		t.Fatalf("a delete lists both: %v %+v", err, whole.AlarmRules)
	}
	ac, _ := equipmentDependantsForGroup(gen.ID, sourceAC)
	if !hasRule(ac, acRule) || hasRule(ac, genRule) {
		t.Fatalf("group=ac lists the AC gauge only: %+v", ac.AlarmRules)
	}
	own, _ := equipmentDependantsForGroup(gen.ID, sourceGenerator)
	if !hasRule(own, genRule) || hasRule(own, acRule) {
		t.Fatalf("group=generator lists the generator gauge only: %+v", own.AlarmRules)
	}
}

func TestPlainGaugeRulesDeriveWithNoItemWhenEquipmentCannotBeRead(t *testing.T) {
	withPages(t, gaugeWidget("gauge:abcd1234", plainZoneGauge("electrical.ac.0.phase.A.realPower")))
	old := globalDocumentStore
	closed := newTestDocumentStore(t)
	if err := closed.db.Close(); err != nil {
		t.Fatal(err)
	}
	globalDocumentStore = closed
	t.Cleanup(func() { globalDocumentStore = old; invalidateEquipmentRefs() })
	invalidateEquipmentRefs()
	resetVesselReadLog()
	var logged strings.Builder
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	r := onlyZoneRule(t)
	if r.ItemID != "" || r.SourceGroup != "" {
		t.Fatalf("unreadable equipment: no item, rule still derives: %+v", r)
	}
	onlyZoneRule(t)
	if got := strings.Count(logged.String(), "could not read the equipment items"); got != 1 {
		t.Fatalf("the failure is logged once, got %d: %q", got, logged.String())
	}
}

func TestAPlainGaugeOnAnyLeafOfASwitchNamesItsItem(t *testing.T) {
	vesselFixtureStore(t)
	heater := mustCreate(t, globalDocumentStore, equipmentItem{Name: "Heater", Sources: oneSource(hwSwitchSource)})
	invalidateSourceItems()
	withPages(t, gaugeWidget("gauge:abcd1234", plainZoneGauge(hwSwitchSource+".dimmingLevel")))
	if r := onlyZoneRule(t); r.ItemID != heater.ID {
		t.Fatalf("a switch leaf other than state or name: %+v", r)
	}
}

func TestAPlainGaugeOnExactlyAHeldSourceNamesItsItem(t *testing.T) {
	tankTest(t)
	id := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	withPages(t, gaugeWidget("gauge:abcd1234", plainZoneGauge("tanks.fuel.2")))
	if r := onlyZoneRule(t); r.ItemID != id {
		t.Fatalf("a path that is the source itself: %+v", r)
	}
}

func TestASlotNamingADeletedItemKeepsNoItem(t *testing.T) {
	tankTest(t)
	newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	cluster := &dashboardClusterConfig{EquipmentID: "deleted-item", Source: "tanks.fuel.2", Ring: *plainZoneGauge("x")}
	cluster.Ring.Suffix = "currentLevel"
	withPages(t, dashboardLayoutItem{ID: "cluster:cccc3333", Cluster: cluster})
	if r := onlyZoneRule(t); r.ItemID != "" {
		t.Fatalf("a deleted item is not replaced by whoever holds the source now: %+v", r)
	}
}
