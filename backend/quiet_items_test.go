package main

import (
	"strings"
	"testing"
	"time"
)

// PR 7a (ADR 0314): a source on any item that stops sending is an alarm on
// that item. judgeQuietItems is the pure judgement over the refs, the devices
// the silent-source check reports, and the devices under each item source.

var quietTestNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func quietInput(refs []equipmentRef, silent []string, devices map[string][]string) quietItemInput {
	return quietItemInput{Refs: refs, Silent: silent, Devices: devices, LastMessage: quietTestNow}
}

func quietVerdictFor(t *testing.T, got []quietVerdict, item, group string) quietVerdict {
	t.Helper()
	for _, v := range got {
		if v.ItemID == item && v.Group == group {
			return v
		}
	}
	t.Fatalf("no verdict for %s/%s in %+v", item, group, got)
	return quietVerdict{}
}

func hasQuietVerdict(got []quietVerdict, item, group string) bool {
	for _, v := range got {
		if v.ItemID == item && v.Group == group {
			return true
		}
	}
	return false
}

var quietTank = equipmentRef{ID: "tank", Name: "Diesel tank", Source: "tanks.fuel.0", Group: sourceTank}

func TestJudgeQuietItemsAReportedDeviceIsQuiet(t *testing.T) {
	got := judgeQuietItems(quietInput([]equipmentRef{quietTank}, []string{"n2k.tank.1"},
		map[string][]string{"tanks.fuel.0": {"n2k.tank.1"}}), quietTestNow)
	v := quietVerdictFor(t, got, "tank", "tank")
	if !v.Quiet || v.Partial {
		t.Fatalf("want quiet, not partial: %+v", v)
	}
	if v.Path != quietItemPath("tank", "tank") || !strings.HasPrefix(v.Path, "helmcentral.anomaly.items.tank.tank.") {
		t.Fatalf("path %q", v.Path)
	}
	if v.Body != "Diesel tank has stopped sending." {
		t.Fatalf("body %q", v.Body)
	}
}

func TestJudgeQuietItemsAFreshDeviceReadsZero(t *testing.T) {
	got := judgeQuietItems(quietInput([]equipmentRef{quietTank}, nil,
		map[string][]string{"tanks.fuel.0": {"n2k.tank.1"}}), quietTestNow)
	if v := quietVerdictFor(t, got, "tank", "tank"); v.Quiet {
		t.Fatalf("a fresh device is not quiet: %+v", v)
	}
}

func TestJudgeQuietItemsASourceNeverPublishedGivesNoValue(t *testing.T) {
	got := judgeQuietItems(quietInput([]equipmentRef{quietTank}, []string{"n2k.other"}, map[string][]string{}), quietTestNow)
	if hasQuietVerdict(got, "tank", "tank") {
		t.Fatalf("a source with no devices has no value: %+v", got)
	}
}

func TestJudgeQuietItemsOneOfTwoDevicesIsQuietAndPartial(t *testing.T) {
	in := quietInput([]equipmentRef{quietTank}, []string{"n2k.tank.1"},
		map[string][]string{"tanks.fuel.0": {"n2k.tank.1", "n2k.tank.2"}})
	in.Alive = []string{"n2k.tank.2"}
	got := judgeQuietItems(in, quietTestNow)
	v := quietVerdictFor(t, got, "tank", "tank")
	if !v.Quiet || !v.Partial {
		t.Fatalf("want quiet and partial: %+v", v)
	}
	if v.Body != "Some of Diesel tank's readings have stopped." {
		t.Fatalf("body %q", v.Body)
	}
}

func TestJudgeQuietItemsADeviceThatIsNotSilentButNotSendingEitherIsNotAlive(t *testing.T) {
	got := judgeQuietItems(quietInput([]equipmentRef{quietTank}, []string{"n2k.tank.1"},
		map[string][]string{"tanks.fuel.0": {"n2k.tank.1", "n2k.tank.2"}}), quietTestNow)
	if v := quietVerdictFor(t, got, "tank", "tank"); !v.Quiet || v.Partial {
		t.Fatalf("an unwatched or excused sibling is not still sending: %+v", v)
	}
}

func TestJudgeQuietItemsAllDevicesQuietIsNotPartial(t *testing.T) {
	got := judgeQuietItems(quietInput([]equipmentRef{quietTank}, []string{"a", "b"},
		map[string][]string{"tanks.fuel.0": {"a", "b"}}), quietTestNow)
	if v := quietVerdictFor(t, got, "tank", "tank"); !v.Quiet || v.Partial {
		t.Fatalf("%+v", v)
	}
}

func TestJudgeQuietItemsAStreamOlderThanTenSecondsGivesNoValues(t *testing.T) {
	in := quietInput([]equipmentRef{quietTank}, []string{"n2k.tank.1"}, map[string][]string{"tanks.fuel.0": {"n2k.tank.1"}})
	in.LastMessage = quietTestNow.Add(-11 * time.Second)
	if got := judgeQuietItems(in, quietTestNow); len(got) != 0 {
		t.Fatalf("a dead stream says nothing about devices: %+v", got)
	}
}

func TestJudgeQuietItemsAQuietTemperatureSensorRaisesOnlyItsOwnGroup(t *testing.T) {
	heater := equipmentRef{
		ID: "heater", Name: "Hot water heater", Source: "electrical.switches.hw", Group: sourceSwitch,
		Extras: map[string]string{string(sourceTemperature): "environment.venus.7"},
	}
	got := judgeQuietItems(quietInput([]equipmentRef{heater}, []string{"venus.temp"},
		map[string][]string{"electrical.switches.hw": {"czone.1"}, "environment.venus.7": {"venus.temp"}}), quietTestNow)
	temp := quietVerdictFor(t, got, "heater", "temperature")
	if !temp.Quiet || temp.Body != "Hot water heater's temperature sensor has stopped sending." {
		t.Fatalf("%+v", temp)
	}
	if sw := quietVerdictFor(t, got, "heater", "switch"); sw.Quiet {
		t.Fatalf("the switch is fresh: %+v", sw)
	}
}

func TestJudgeQuietItemsTheVesselAndSourcelessItemsAreNeverJudged(t *testing.T) {
	refs := []equipmentRef{
		{ID: alarmVesselItemID, Name: "Pikorua", Source: "tanks.fuel.9", Group: sourceTank},
		{ID: "bilge pump", Name: "Pump"},
	}
	got := judgeQuietItems(quietInput(refs, []string{"x"}, map[string][]string{"tanks.fuel.9": {"x"}}), quietTestNow)
	if len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestJudgeQuietItemsADevicePublishingUnderTwoItemsRaisesBoth(t *testing.T) {
	other := equipmentRef{ID: "tank2", Name: "Water tank", Source: "tanks.freshWater.0", Group: sourceTank}
	got := judgeQuietItems(quietInput([]equipmentRef{quietTank, other}, []string{"gw"},
		map[string][]string{"tanks.fuel.0": {"gw"}, "tanks.freshWater.0": {"gw"}}), quietTestNow)
	if !quietVerdictFor(t, got, "tank", "tank").Quiet || !quietVerdictFor(t, got, "tank2", "tank").Quiet {
		t.Fatalf("%+v", got)
	}
}

func TestJudgeQuietItemsAnItemWithAnACMeterNamesItInTheBody(t *testing.T) {
	gen := equipmentRef{ID: "gen", Name: "Generator", Source: "electrical.generators.1", Group: sourceGenerator,
		Extras: map[string]string{string(sourceAC): "electrical.ac.3"}}
	got := judgeQuietItems(quietInput([]equipmentRef{gen}, []string{"m"}, map[string][]string{"electrical.ac.3": {"m"}}), quietTestNow)
	if v := quietVerdictFor(t, got, "gen", "ac"); v.Body != "Generator's AC meter has stopped sending." {
		t.Fatalf("%q", v.Body)
	}
}

// ── itemSourceDevices ──────────────────────────────────────────────────────

func TestItemSourceDevicesListsDistinctRealDevices(t *testing.T) {
	snapshot := newAnomalyTestSnapshot()
	pub := func(source string, bus bool, path string) {
		update := signalKUpdate{SourceRef: source, Timestamp: quietTestNow.Format(time.RFC3339), Values: []signalKValue{{Path: path, Value: 0.5}}}
		if bus {
			update.Source = map[string]any{"type": "NMEA2000"}
		}
		snapshot.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{update}}, quietTestNow)
	}
	pub("n2k.tank.2", true, "tanks.fuel.0.currentLevel")
	pub("n2k.tank.1", true, "tanks.fuel.0.capacity")
	pub("n2k.tank.1", true, "tanks.fuel.0.name")
	pub("some-plugin", false, "tanks.fuel.0.derived")
	pub("helmcentral", false, "tanks.fuel.0.own")
	pub("n2k.tank.9", true, "tanks.fuel.01.currentLevel") // another tank, same prefix text

	got := snapshot.itemSourceDevices("tanks.fuel.0")
	if len(got) != 2 || got[0] != "n2k.tank.1" || got[1] != "n2k.tank.2" {
		t.Fatalf("got %v, want the two bus devices sorted", got)
	}
	if got := snapshot.itemSourceDevices("tanks.fuel.7"); len(got) != 0 {
		t.Fatalf("a source never published has no devices: %v", got)
	}
}
