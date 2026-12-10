package main

import (
	"strings"
	"testing"
)

// The groups an item holds beside its own source are one list (ADR 0314, PR
// 5a). Every reader that means "the item's own source" asks the list, so a new
// extra group cannot be mistaken for it.

func TestTheExtraGroupsAreTheACMeterAndTheTemperatureSensor(t *testing.T) {
	if len(extraSourceGroups) != 2 || extraSourceGroups[0] != sourceAC || extraSourceGroups[1] != sourceTemperature {
		t.Fatalf("extraSourceGroups = %v", extraSourceGroups)
	}
	for _, g := range extraSourceGroups {
		if !isExtraGroup(g) {
			t.Errorf("%s is an extra group", g)
		}
		if !validSourceGroup(g) {
			t.Errorf("%s is not a valid group", g)
		}
	}
	for _, g := range []sourceGroup{sourceEngine, sourceBattery, sourceAlternator, sourceSolar, sourceTank, sourceGenerator, sourceCharger, sourceInverter, sourceSwitch, ""} {
		if isExtraGroup(g) {
			t.Errorf("%q is an own-source group", g)
		}
	}
}

func TestEveryExtraGroupIsLeftOutOfTheOwnSourceQuery(t *testing.T) {
	for _, g := range extraSourceGroups {
		if !strings.Contains(equipmentSourceExpr, "'"+string(g)+"'") {
			t.Errorf("equipmentSourceExpr does not exclude %s: %s", g, equipmentSourceExpr)
		}
		if !strings.Contains(equipmentSourceOf("?"), "'"+string(g)+"'") {
			t.Errorf("equipmentSourceOf does not exclude %s", g)
		}
	}
	if !strings.Contains(equipmentSourceExpr, "NOT IN") {
		t.Errorf("the own source is every group not in the list: %s", equipmentSourceExpr)
	}
}

func TestTileSourceIgnoresEveryExtraGroup(t *testing.T) {
	onlyExtras := equipmentItem{Sources: map[string]string{"ac": acMeter0, "temperature": tempSensor24}}
	for i := 0; i < 50; i++ {
		if got := ownSource(onlyExtras); got != "" {
			t.Fatalf("an item with only extras has no own source, got %q", got)
		}
	}
	withOwn := equipmentItem{Sources: map[string]string{"ac": acMeter0, "temperature": tempSensor24, "generator": acGen}}
	for i := 0; i < 50; i++ {
		if got := ownSource(withOwn); got != acGen {
			t.Fatalf("own source = %q", got)
		}
	}
}

func TestSourcesMapTakesAnyNumberOfExtras(t *testing.T) {
	got := sourcesMap(acGen, acMeter0, tempSensor24, "")
	if len(got) != 3 || got["generator"] != acGen || got["ac"] != acMeter0 || got["temperature"] != tempSensor24 {
		t.Fatalf("sourcesMap = %v", got)
	}
	if got := sourcesMap("", "", ""); len(got) != 0 {
		t.Fatalf("nothing held: %v", got)
	}
}

func TestAnEquipmentRefHoldsItsExtrasByGroup(t *testing.T) {
	ref := equipmentRef{ID: "h", Name: "Heater", Source: hwSwitchSource, Group: sourceSwitch,
		Extras: map[string]string{"ac": acMeter0, "temperature": tempSensor24}}
	if got := strings.Join(ref.heldGroups(), ","); got != "switch,ac,temperature" {
		t.Fatalf("held groups, own first then the extras in list order: %q", got)
	}
	if ref.sourceIn("temperature") != tempSensor24 || ref.sourceIn("ac") != acMeter0 || ref.sourceIn("switch") != hwSwitchSource || ref.sourceIn("battery") != "" {
		t.Fatalf("sourceIn: %+v", ref)
	}
	if ref.onlyGroup() != "" {
		t.Fatal("an item holding three sources has no only group")
	}
	sensorOnly := equipmentRef{ID: "s", Name: "Cabin", Extras: map[string]string{"temperature": tempSensor24}}
	if sensorOnly.onlyGroup() != "temperature" {
		t.Fatalf("a sensor-only item's only group is the sensor: %q", sensorOnly.onlyGroup())
	}
}

func TestAVesselRuleUnderAnOwnedSensorNeedsItsItem(t *testing.T) {
	refs := []equipmentRef{{ID: "h", Name: "Heater", Source: hwSwitchSource, Group: sourceSwitch, Extras: map[string]string{"temperature": tempSensor24}}}
	if !alarmRuleNeedsItem(alarmRule{ItemID: alarmVesselItemID, Reading: "environment.venus.24.temperature"}, refs) {
		t.Fatal("a Vessel rule under an owned sensor must be reopened to choose its item")
	}
	if alarmRuleNeedsItem(alarmRule{ItemID: alarmVesselItemID, Reading: "environment.venus.25.temperature"}, refs) {
		t.Fatal("a sensor nobody owns stays with the Vessel")
	}
}

func TestAGaugeGroupCannotBeOfAnExtraGroupKind(t *testing.T) {
	for _, kind := range []string{"ac", "temperature", "switch"} {
		w := dashboardLayoutItem{ID: gaugeGroupWidgetIDPrefix + "abcdefgh", GaugeGroup: &dashboardGaugeGroupConfig{EquipmentKind: kind, Gauges: []dashboardGaugeConfig{{}}}}
		if msg := validateGaugeGroupWidget(w); !strings.Contains(msg, "unknown gauge group equipment kind") {
			t.Errorf("%s: %q", kind, msg)
		}
	}
}

func TestAnItemsSourceRowsAreFoundByGroupAndItsOwnIsTheFirstOutsideTheExtras(t *testing.T) {
	items := []sourceItem{
		{ID: "g", Name: "Genset", Source: acGen, Group: sourceGenerator, Instance: "0"},
		{ID: "g", Name: "Genset", Source: tempSensor24, Group: sourceTemperature, Instance: "24"},
		{ID: "g", Name: "Genset", Source: acMeter0, Group: sourceAC, Instance: "0"},
	}
	holdings := holdingsByID(items)
	if first, ok := holdings.first("g"); len(holdings) != 1 || !ok || first.Group != sourceGenerator {
		t.Fatalf("holdings: %+v", holdings)
	}
	if ac, ok := holdings.in("g", sourceAC); !ok || ac.Source != acMeter0 {
		t.Fatalf("the AC meter is found by its group: %+v", ac)
	}
}
