package main

import (
	"math"
	"testing"
	"time"
)

type builtinLeaf struct {
	path  string
	value any
	age   time.Duration
}

// builtinBoat loads the leaves, each with its own source timestamp, and a page
// with a floorplan showing every built-in. It returns the house bank set up.
func builtinBoat(t *testing.T, leaves ...builtinLeaf) {
	t.Helper()
	store := vesselFixtureStore(t)
	bank := mustCreate(t, store, equipmentItem{Name: "Bank", Sources: oneSource("electrical.batteries.1")})
	invalidateSourceItems()
	t.Setenv("SETTINGS_FILE", writeVesselTestSettings(t, "roles:\n  house_bank: "+bank.ID+"\n"))

	now := time.Now().UTC()
	snapshot := newSignalKSnapshot()
	for _, l := range leaves {
		snapshot.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{{
			Timestamp: now.Add(-l.age).Format(time.RFC3339Nano),
			Values:    []signalKValue{{Path: l.path, Value: l.value}},
		}}}, now)
	}
	snapshot.setSelfContext("vessels.self")
	withGlobalSnapshot(t, snapshot)

	var readings []floorplanReading
	for _, b := range []string{"house-bank", "dc-load", "solar", "true-wind", "pressure", "depth", "anchor"} {
		readings = append(readings, builtinReading(b))
	}
	withPages(t, floorplanWidget("", readings...))

	resetGNSSPositionValidationState()
	t.Cleanup(resetGNSSPositionValidationState)
	withAnchorWatch(t, nil)
}

type builtinReadings struct {
	t      *testing.T
	values map[string]any
	ages   map[string]float64
}

func readBuiltins(t *testing.T) builtinReadings {
	t.Helper()
	p := buildGaugeValuesPayload()
	return builtinReadings{t: t, values: p["values"].(map[string]any), ages: p["ages"].(map[string]float64)}
}

// want asserts a value and roughly how old it is.
func (b builtinReadings) want(key string, value float64, age time.Duration) {
	b.t.Helper()
	got, ok := numericTelemetryValue(b.values[key])
	if !ok || math.Abs(got-value) > 0.01*math.Max(1, math.Abs(value)) {
		b.t.Errorf("%s: value %v, want %v", key, b.values[key], value)
	}
	if a, ok := b.ages[key]; !ok || math.Abs(a-age.Seconds()) > 5 {
		b.t.Errorf("%s: age %v, want %v", key, a, age.Seconds())
	}
}

func (b builtinReadings) missing(keys ...string) {
	b.t.Helper()
	for _, key := range keys {
		v, has := b.values[key]
		if !has || v != nil || b.ages[key] != -1 {
			b.t.Errorf("%s: want null and unknown, got %v (present %v) age %v", key, v, has, b.ages[key])
		}
	}
}

const old = 10 * time.Minute

// Every built-in ages by its own leaf: a fresh sibling never refreshes it.
func TestFloorplanBuiltinsAgeByTheirOwnLeaves(t *testing.T) {
	builtinBoat(t,
		builtinLeaf{"electrical.batteries.1.capacity.stateOfCharge", 0.8, old},
		builtinLeaf{"electrical.batteries.1.voltage", 13.0, 0},
		builtinLeaf{"electrical.venus.dcPower", 120.0, old},
		builtinLeaf{"electrical.dc.12v.power", 90.0, 0},
		builtinLeaf{"electrical.venus.totalPanelPower", 500.0, old},
		builtinLeaf{"electrical.solar.1.panelPower", 300.0, 0},
		builtinLeaf{"environment.wind.speedTrue", 6.0, old},
		builtinLeaf{"environment.wind.directionTrue", 1.5, 0},
		builtinLeaf{"environment.wind.speedApparent", 7.0, 0},
		builtinLeaf{"environment.outside.pressure", 101300.0, old},
		builtinLeaf{"environment.outside.temperature", 290.0, 0},
		builtinLeaf{"environment.depth.belowTransducer", 4.5, old},
		builtinLeaf{"environment.depth.belowSurface", 5.0, 0},
		// The boat's GPS clock stopped a day ago.
		builtinLeaf{"navigation.datetime", time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339), 0},
	)
	b := readBuiltins(t)
	b.want("builtin:house-bank.soc", 0.8, old)
	b.want("builtin:dc-load.power", 120, old)
	b.want("builtin:solar.power", 500, old)
	b.want("builtin:solar.silent", 0, 0)
	b.want("builtin:true-wind.speed", 6, old)
	b.want("builtin:true-wind.direction", 1.5, 0)
	b.want("builtin:pressure", 101300, old)
	b.want("builtin:depth", 4.5, old)
}

func TestFloorplanBuiltinsAbsentAreNull(t *testing.T) {
	builtinBoat(t, builtinLeaf{"navigation.speedOverGround", 1.0, 0})
	b := readBuiltins(t)
	b.missing("builtin:house-bank.soc", "builtin:dc-load.power", "builtin:solar.power", "builtin:solar.silent",
		"builtin:true-wind.speed", "builtin:true-wind.direction", "builtin:pressure", "builtin:depth",
		"builtin:anchor.distance", "builtin:anchor.radius")
	b.want("builtin:anchor.set", 0, -time.Second)
}

func TestFloorplanSolarTotalFreshWithSilentControllers(t *testing.T) {
	builtinBoat(t,
		builtinLeaf{"electrical.venus.totalPanelPower", 0.0, 0},
		builtinLeaf{"electrical.solar.1.panelPower", 100.0, 0},
		builtinLeaf{"electrical.solar.2.panelPower", 100.0, old},
		builtinLeaf{"electrical.solar.3.panelPower", 100.0, old},
	)
	b := readBuiltins(t)
	b.want("builtin:solar.power", 0, 0)
	b.want("builtin:solar.silent", 2, 0)
}

// Without the Victron total, a dead charger's frozen watts leave the sum and
// the count says so. One dead charger must not blank the rest.
func TestFloorplanSolarSumLeavesOutSilentControllers(t *testing.T) {
	builtinBoat(t,
		builtinLeaf{"electrical.solar.1.panelPower", 100.0, 0},
		builtinLeaf{"electrical.solar.2.panelPower", 50.0, old},
		builtinLeaf{"electrical.solar.3.yieldToday", 10.0, 20 * time.Minute},
		// The power stopped while the yield kept coming.
		builtinLeaf{"electrical.solar.4.power", 25.0, old},
		builtinLeaf{"electrical.solar.4.yieldToday", 10.0, 0},
		// No power and no yield: aged by whatever it last sent.
		builtinLeaf{"electrical.solar.5.chargingMode", "off", old},
	)
	b := readBuiltins(t)
	b.want("builtin:solar.power", 100, 0)
	b.want("builtin:solar.silent", 4, 0)
}

func TestFloorplanSolarSumIsOldWhenEveryControllerIsSilent(t *testing.T) {
	builtinBoat(t,
		builtinLeaf{"electrical.solar.1.panelPower", 100.0, old},
		builtinLeaf{"electrical.solar.2.panelPower", 50.0, 2 * old},
	)
	b := readBuiltins(t)
	b.want("builtin:solar.power", 150, 2*old)
	b.want("builtin:solar.silent", 2, 0)
}

// A source clock slightly ahead of ours is current, not missing.
func TestFloorplanSolarControllerWithAClockAheadIsNotSilent(t *testing.T) {
	builtinBoat(t,
		builtinLeaf{"electrical.solar.1.panelPower", 100.0, -30 * time.Second},
		builtinLeaf{"electrical.solar.2.panelPower", 50.0, old},
	)
	b := readBuiltins(t)
	b.want("builtin:solar.power", 100, 0)
	b.want("builtin:solar.silent", 1, 0)
}

var testAnchor = anchorWatchData{Lat: -20.0, Lon: 149.0, RadiusMeters: 40}

func TestFloorplanAnchor(t *testing.T) {
	position := map[string]any{"latitude": -20.0001, "longitude": 149.0}
	builtinBoat(t, builtinLeaf{"navigation.position", position, old}, builtinLeaf{"navigation.speedOverGround", 1.0, 0})

	b := readBuiltins(t)
	b.want("builtin:anchor.set", 0, old)
	b.missing("builtin:anchor.distance", "builtin:anchor.radius")

	withAnchorWatch(t, &testAnchor)
	b = readBuiltins(t)
	b.want("builtin:anchor.set", 1, old)
	b.want("builtin:anchor.radius", 40, old)
	b.want("builtin:anchor.distance", haversineMeters(-20, 149, -20.0001, 149), old)

	gnssValidationMu.Lock()
	lastGNSSValidationStatus = "critical"
	gnssValidationMu.Unlock()
	b = readBuiltins(t)
	b.missing("builtin:anchor.distance")
	b.want("builtin:anchor.radius", 40, old)

	// A watch that could not be read is not "not anchored".
	withAnchorWatch(t, nil)
	withAnchorWatchLoadErr(t, "parse error")
	readBuiltins(t).missing("builtin:anchor.set", "builtin:anchor.distance", "builtin:anchor.radius")
}

func TestFloorplanBuiltinsOnlyWhenSomeTileUsesThem(t *testing.T) {
	builtinBoat(t, builtinLeaf{"environment.depth.belowTransducer", 4.5, 0})
	withPages(t, floorplanWidget("", builtinReading("depth")))
	values := buildGaugeValuesPayload()["values"].(map[string]any)
	if len(values) != 1 || values["builtin:depth"] != 4.5 {
		t.Fatalf("got %v", values)
	}
	withPages(t)
	if values := buildGaugeValuesPayload()["values"].(map[string]any); len(values) != 0 {
		t.Fatalf("got %v", values)
	}
	if paths := gaugeBoundPaths(); len(paths) != 0 {
		t.Fatalf("built-ins are not bound paths: %v", paths)
	}
}
