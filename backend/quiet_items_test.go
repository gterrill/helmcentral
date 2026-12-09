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

// ── PR 7b: a part that runs with its item ───────────────────────────────────

// A part whose profile says it runs with its item is judged by the item's
// running state, not by the key-off window. These tests build the input from
// source health with the real silentSources and engineStates, so the window and
// the engine's own off/lost judgement are the ones production uses.

const (
	rwEngineSource = "propulsion.0"
	rwAltSource    = "electrical.alternator.0"
	rwGenSource    = "electrical.generator.1"
	rwACSource     = "electrical.ac.3"
)

func rwDevice(source string, last time.Time) sourceHealth {
	return sourceHealth{Source: source, First: quietTestNow.Add(-48 * time.Hour), Last: last, Count: 1000}
}

func rwEngineDevice(source string, last time.Time) sourceHealth {
	h := rwDevice(source, last)
	h.EngineBound = true
	h.EngineLast = map[string]time.Time{"0": last}
	return h
}

// rwFixture is an engine with an alternator that runs with it, the alternator's
// profile flagged, the engine on its own gateway "can0" next to a live tank
// sender (the witness), the alternator behind a gateway of its choosing.
type rwFixture struct {
	refs     []equipmentRef
	runsWith map[string]bool
	health   []sourceHealth
	devices  map[string][]string
	ignored  map[string]bool
	gen      generatorReadings
	since    map[string]time.Time // parent id -> running since
}

func newRWFixture(altDevice string) *rwFixture {
	return &rwFixture{
		refs: []equipmentRef{
			{ID: "eng", Name: "Port engine", Source: rwEngineSource, Group: sourceEngine, ProfileID: "generic.engine"},
			{ID: "alt", Name: "Port alternator", Source: rwAltSource, Group: sourceAlternator, ProfileID: "generic.alternator", PartOf: "eng"},
		},
		runsWith: map[string]bool{"generic.alternator": true},
		devices:  map[string][]string{rwAltSource: {altDevice}},
	}
}

func (f *rwFixture) input(now time.Time) quietItemInput {
	silent := silentSources(f.health, now, 0, f.ignored, acSourceState{})
	var alive []string
	for _, h := range f.health {
		if now.Sub(h.Last) <= sourceQuietThreshold(h) {
			alive = append(alive, h.Source)
		}
	}
	return quietItemInput{
		Refs: f.refs, Silent: silent, Alive: alive, Devices: f.devices, LastMessage: now,
		Health: f.health, Ignored: f.ignored, RunsWith: f.runsWith, RunningSince: f.since,
		Running: partsParentRunning(f.refs, f.runsWith, runningInput{
			Engines:        engineStates(f.health, now, 0),
			GeneratorState: f.gen.state,
			RealPower:      f.gen.power,
		}),
	}
}

func (f *rwFixture) verdict(t *testing.T, now time.Time, item string) quietVerdict {
	t.Helper()
	return quietVerdictFor(t, judgeQuietItems(f.input(now), now), item, f.group(item))
}

func (f *rwFixture) group(item string) string {
	for _, r := range f.refs {
		if r.ID == item {
			return string(r.Group)
		}
	}
	return ""
}

// generatorReadings is a stand-in for the snapshot reads of a generator.
type generatorReadings struct {
	states map[string]string  // source -> state text; absent means no readable state
	powers map[string]float64 // AC source -> real power; absent means none
}

func (g generatorReadings) state(source string) (string, bool) {
	s, ok := g.states[source]
	return s, ok
}

func (g generatorReadings) power(source string) (float64, bool) {
	w, ok := g.powers[source]
	return w, ok
}

func TestPartRunsWithItemIsQuietTenMinutesAfterKeyOff(t *testing.T) {
	f := newRWFixture("can0.alt")
	keyOff := quietTestNow.Add(-10 * time.Minute)
	f.health = []sourceHealth{
		rwEngineDevice("can0.engine", keyOff),
		rwDevice("can0.alt", keyOff.Add(-5*time.Second)),
		rwDevice("can0.tank", quietTestNow),
	}
	v := f.verdict(t, quietTestNow, "alt")
	if v.Quiet {
		t.Fatalf("the engine is off, so its alternator raises nothing: %+v", v)
	}
}

func TestPartRunsWithItemIsSilentAfter120SecondsWhileTheParentRuns(t *testing.T) {
	cases := []struct {
		silentFor time.Duration
		want      bool
	}{{119 * time.Second, false}, {121 * time.Second, true}}
	for _, c := range cases {
		f := newRWFixture("can0.alt")
		f.health = []sourceHealth{
			rwEngineDevice("can0.engine", quietTestNow.Add(-time.Second)),
			rwDevice("can0.alt", quietTestNow.Add(-c.silentFor)),
			rwDevice("can0.tank", quietTestNow),
		}
		v := f.verdict(t, quietTestNow, "alt")
		if v.Quiet != c.want {
			t.Errorf("silent %v: quiet %v, want %v", c.silentFor, v.Quiet, c.want)
		}
		if c.want && v.Body != "Port alternator has stopped sending while Port engine is running." {
			t.Errorf("body %q", v.Body)
		}
		if c.want && (len(v.SilentDevices) != 1 || v.SilentDevices[0] != "can0.alt") {
			t.Errorf("silent devices %v", v.SilentDevices)
		}
	}
}

func TestPartRunsWithItemIgnoresItsOwnLongHistoryOfOffGaps(t *testing.T) {
	f := newRWFixture("can0.alt")
	alt := rwDevice("can0.alt", quietTestNow.Add(-121*time.Second))
	// Mostly off: a 43 minute scaled threshold, as 7a would use.
	alt.First, alt.Count = quietTestNow.Add(-10*24*time.Hour), 3000
	f.health = []sourceHealth{rwEngineDevice("can0.engine", quietTestNow.Add(-time.Second)), alt, rwDevice("can0.tank", quietTestNow)}
	if sourceQuietThreshold(alt) < 30*time.Minute {
		t.Fatalf("setup: threshold %v should be long", sourceQuietThreshold(alt))
	}
	if v := f.verdict(t, quietTestNow, "alt"); !v.Quiet {
		t.Fatalf("fixed 120 s applies while the engine runs: %+v", v)
	}
}

func TestPartRunsWithItemIsPartialWhenAnotherDeviceStillSends(t *testing.T) {
	f := newRWFixture("can0.alt")
	f.devices[rwAltSource] = []string{"can0.alt", "can0.alt2"}
	f.health = []sourceHealth{
		rwEngineDevice("can0.engine", quietTestNow.Add(-time.Second)),
		rwDevice("can0.alt", quietTestNow.Add(-300*time.Second)),
		rwDevice("can0.alt2", quietTestNow),
		rwDevice("can0.tank", quietTestNow),
	}
	v := f.verdict(t, quietTestNow, "alt")
	if !v.Quiet || !v.Partial || v.Body != "Some of Port alternator's readings have stopped while Port engine is running." {
		t.Fatalf("%+v", v)
	}
}

// rwDriveQuietRule feeds the verdict of item "alt" to the alarm engine, one tick
// a second, with the 60 s dwell the quiet rule has. health builds the source
// health at second s. It fails the test if the rule ever raises, and reports
// whether the verdict was 1 at any tick.
func rwDriveQuietRule(t *testing.T, seconds int, health func(now time.Time, s int) []sourceHealth) (sawQuiet bool) {
	t.Helper()
	f := newRWFixture("can0.alt")
	rule := alarmRule{ID: "quiet:alt:alternator", Path: quietItemPath("alt", "alternator"), Op: alarmOpAbove, Value: 0.5, DwellSeconds: 60, State: alarmStateWarn, Enabled: true}
	engine := newAlarmEngine()
	for s := 0; s <= seconds; s++ {
		now := quietTestNow.Add(time.Duration(s) * time.Second)
		f.health = health(now, s)
		v := f.verdict(t, now, "alt")
		sawQuiet = sawQuiet || v.Quiet
		value := 0.0
		if v.Quiet {
			value = 1
		}
		read := func(path string) alarmSample {
			if path == rule.Path {
				return alarmSample{Value: value, Present: true, LastSeen: now}
			}
			return alarmSample{}
		}
		for _, ev := range engine.evaluate([]alarmRule{rule}, read, now) {
			t.Fatalf("raised at +%ds: %+v", s, ev)
		}
	}
	return sawQuiet
}

// The alternator stops 5 s before the engine. For a few seconds the engine
// still reads running while the alternator has been silent over 120 s: the
// verdict goes to 1 briefly, and the 60 s dwell never lets it raise.
func TestAlternatorStoppingJustBeforeTheEngineIsNeverRaised(t *testing.T) {
	saw := rwDriveQuietRule(t, 3*3600, func(now time.Time, s int) []sourceHealth {
		return []sourceHealth{
			rwEngineDevice("can0.engine", quietTestNow.Add(5*time.Second)),
			rwDevice("can0.alt", quietTestNow),
			rwDevice("can0.tank", now),
		}
	})
	if !saw {
		t.Fatal("setup: the verdict should have been 1 for a few seconds")
	}
}

// The engine has just started and the alternator has been silent since
// yesterday; it reports within 60 s of the start.
func TestEngineJustStartedWithTheAlternatorSilentSinceYesterdayRaisesNothing(t *testing.T) {
	saw := rwDriveQuietRule(t, 600, func(now time.Time, s int) []sourceHealth {
		alt := quietTestNow.Add(-24 * time.Hour)
		if s >= 45 {
			alt = now
		}
		return []sourceHealth{
			rwEngineDevice("can0.engine", now),
			rwDevice("can0.alt", alt),
			rwDevice("can0.tank", now),
		}
	})
	if !saw {
		t.Fatal("setup: the alternator is silent over 120 s beside a running engine for 45 s")
	}
}

func TestLostEngineWithItsAlternatorBehindTheSameDeadGatewayIsRaised(t *testing.T) {
	f := newRWFixture("can0.alt")
	dead := quietTestNow.Add(-3 * time.Hour)
	f.health = []sourceHealth{
		rwEngineDevice("can0.engine", dead),
		rwDevice("can0.alt", dead.Add(-3*time.Second)),
		rwDevice("can0.tank", dead.Add(-2*time.Second)), // the whole gateway died
	}
	if st := engineStates(f.health, quietTestNow, 0)["0"].State; st != engineStateLost {
		t.Fatalf("setup: engine %q, want lost", st)
	}
	if v := f.verdict(t, quietTestNow, "alt"); !v.Quiet || v.Body != "Port alternator has stopped sending." {
		t.Fatalf("a lost engine leaves the part on the 7a rule, and the window does not excuse it: %+v", v)
	}
}

func TestLostEngineWithTheAlternatorOnAnotherLiveConnectionRaisesNothing(t *testing.T) {
	f := newRWFixture("can1.alt")
	dead := quietTestNow.Add(-10 * time.Minute)
	f.health = []sourceHealth{
		rwEngineDevice("can0.engine", dead),
		rwDevice("can0.tank", dead),
		rwDevice("can1.alt", quietTestNow),
	}
	if v := f.verdict(t, quietTestNow, "alt"); v.Quiet {
		t.Fatalf("%+v", v)
	}
}

func TestEngineOffWithNoWitnessCountsAsOff(t *testing.T) {
	f := newRWFixture("can1.alt")
	keyOff := quietTestNow.Add(-10 * time.Minute)
	f.health = []sourceHealth{rwEngineDevice("can0.engine", keyOff), rwDevice("can1.alt", keyOff.Add(-time.Second))}
	if info := engineStates(f.health, quietTestNow, 0)["0"]; info.State != engineStateOff || info.Witnessed {
		t.Fatalf("setup: %+v", info)
	}
	if v := f.verdict(t, quietTestNow, "alt"); v.Quiet {
		t.Fatalf("%+v", v)
	}
}

func TestPartsWhoseParentCannotBeReadStayOnTheSevenARule(t *testing.T) {
	longAgo := quietTestNow.Add(-3 * time.Hour)
	engine := func(id string) equipmentRef {
		return equipmentRef{ID: id, Name: "Engine", Source: rwEngineSource, Group: sourceEngine}
	}
	cases := []struct {
		name   string
		parent equipmentRef
		health []sourceHealth
	}{
		{"a battery", equipmentRef{ID: "p", Name: "House bank", Source: "electrical.batteries.1", Group: sourceBattery}, nil},
		{"the Vessel", equipmentRef{ID: alarmVesselItemID, Name: "Pikorua"}, nil},
		{"an engine item with no source", equipmentRef{ID: "p", Name: "Engine"}, nil},
		{"an engine with no state entry", engine("p"), nil},
		{"a generator with no state", equipmentRef{ID: "p", Name: "Generator", Source: rwGenSource, Group: sourceGenerator}, nil},
	}
	for _, c := range cases {
		f := newRWFixture("can0.alt")
		c.parent.ID = "p"
		f.refs[0] = c.parent
		f.refs[1].PartOf = "p"
		f.health = append(c.health, rwDevice("can0.alt", longAgo), rwDevice("can0.tank", quietTestNow))
		v := f.verdict(t, quietTestNow, "alt")
		if !v.Quiet || v.Body != "Port alternator has stopped sending." {
			t.Errorf("%s: the part is watched like any other: %+v", c.name, v)
		}
	}
}

func TestPartOfAGeneratorWhoseStateDeviceIsQuietStaysWatched(t *testing.T) {
	f := newRWFixture("can0.alt")
	f.refs[0] = equipmentRef{ID: "eng", Name: "Generator", Source: rwGenSource, Group: sourceGenerator, Extras: map[string]string{string(sourceAC): rwACSource}}
	f.health = []sourceHealth{rwDevice("can0.alt", quietTestNow.Add(-3*time.Hour)), rwDevice("can0.tank", quietTestNow)}
	// The supplier reports no readable state when the device is quiet.
	f.gen = generatorReadings{}
	if v := f.verdict(t, quietTestNow, "alt"); !v.Quiet || v.Body != "Port alternator has stopped sending." {
		t.Fatalf("%+v", v)
	}
}

func TestStarterBatteryUnderAnEngineThatIsOffIsStillRaised(t *testing.T) {
	f := newRWFixture("can0.alt")
	f.refs = []equipmentRef{
		{ID: "eng", Name: "Port engine", Source: rwEngineSource, Group: sourceEngine},
		{ID: "bat", Name: "Starter battery", Source: "electrical.batteries.5", Group: sourceBattery, ProfileID: "generic.battery", PartOf: "eng"},
	}
	f.runsWith = map[string]bool{"generic.alternator": true}
	f.devices = map[string][]string{"electrical.batteries.5": {"can0.bmv"}}
	keyOff := quietTestNow.Add(-10 * time.Minute)
	f.health = []sourceHealth{
		rwEngineDevice("can0.engine", keyOff),
		rwDevice("can0.bmv", quietTestNow.Add(-3*time.Hour)),
		rwDevice("can0.tank", quietTestNow),
	}
	if v := f.verdict(t, quietTestNow, "bat"); !v.Quiet {
		t.Fatalf("a part whose profile does not say it runs with the item is watched: %+v", v)
	}
}

func TestRunsWithItemWithNoParentIsExcusedAtKeyOffByTheWindow(t *testing.T) {
	f := newRWFixture("can0.alt")
	f.refs[1].PartOf = ""
	keyOff := quietTestNow.Add(-10 * time.Minute)
	f.health = []sourceHealth{
		rwEngineDevice("can0.engine", keyOff),
		rwDevice("can0.alt", keyOff.Add(-5*time.Second)),
		rwDevice("can0.tank", quietTestNow),
	}
	if v := f.verdict(t, quietTestNow, "alt"); v.Quiet {
		t.Fatalf("the 60 s window still excuses it: %+v", v)
	}
}

func TestMissingOrUnloadableProfileCountsAsFlagFalse(t *testing.T) {
	for _, profile := range []string{"", "nobody.knows"} {
		f := newRWFixture("can0.alt")
		f.refs[1].ProfileID = profile
		f.runsWith = map[string]bool{"generic.alternator": true}
		f.health = []sourceHealth{
			rwEngineDevice("can0.engine", quietTestNow.Add(-time.Second)),
			rwDevice("can0.alt", quietTestNow.Add(-3*time.Hour)),
			rwDevice("can0.tank", quietTestNow),
		}
		// The engine runs, the part is silent 10 minutes. Flag false: judged by
		// the silent set, which (alternator silent, not near any key-off) holds it,
		// with the plain body and not the "while running" one.
		v := f.verdict(t, quietTestNow, "alt")
		if !v.Quiet || strings.Contains(v.Body, "while") {
			t.Errorf("profile %q: %+v", profile, v)
		}
	}
}

func TestOnlyTheDirectParentCountsForAPartOfAPart(t *testing.T) {
	f := newRWFixture("can0.alt")
	// engine <- bracket (battery, not readable) <- alternator. The engine is off
	// but the alternator's direct parent is the bracket.
	f.refs = []equipmentRef{
		{ID: "eng", Name: "Port engine", Source: rwEngineSource, Group: sourceEngine},
		{ID: "mid", Name: "Bracket", Source: "electrical.batteries.5", Group: sourceBattery, PartOf: "eng"},
		{ID: "alt", Name: "Port alternator", Source: rwAltSource, Group: sourceAlternator, ProfileID: "generic.alternator", PartOf: "mid"},
	}
	keyOff := quietTestNow.Add(-10 * time.Minute)
	f.health = []sourceHealth{
		rwEngineDevice("can0.engine", keyOff),
		rwDevice("can0.alt", quietTestNow.Add(-3*time.Hour)),
		rwDevice("can0.tank", quietTestNow),
	}
	if v := f.verdict(t, quietTestNow, "alt"); !v.Quiet {
		t.Fatalf("the grandparent is not asked: %+v", v)
	}
}

func TestPartWhoseDevicesAreIgnoredRaisesNothingWhileTheParentRuns(t *testing.T) {
	f := newRWFixture("can0.alt")
	f.ignored = map[string]bool{"can0.alt": true}
	f.health = []sourceHealth{
		rwEngineDevice("can0.engine", quietTestNow.Add(-time.Second)),
		rwDevice("can0.alt", quietTestNow.Add(-time.Hour)),
		rwDevice("can0.tank", quietTestNow),
	}
	if v := f.verdict(t, quietTestNow, "alt"); v.Quiet {
		t.Fatalf("%+v", v)
	}
}

func TestADeadStreamGivesNoPartVerdicts(t *testing.T) {
	f := newRWFixture("can0.alt")
	f.health = []sourceHealth{rwEngineDevice("can0.engine", quietTestNow), rwDevice("can0.alt", quietTestNow.Add(-time.Hour))}
	in := f.input(quietTestNow)
	in.LastMessage = quietTestNow.Add(-time.Minute)
	if got := judgeQuietItems(in, quietTestNow); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// ── itemRunning ─────────────────────────────────────────────────────────────

func TestItemRunningForAGenerator(t *testing.T) {
	gen := equipmentRef{ID: "gen", Name: "Generator", Source: rwGenSource, Group: sourceGenerator,
		Extras: map[string]string{string(sourceAC): rwACSource}}
	state := func(s string) generatorReadings {
		return generatorReadings{states: map[string]string{rwGenSource: s}}
	}
	withPower := func(g generatorReadings, w float64) generatorReadings {
		g.powers = map[string]float64{rwACSource: w}
		return g
	}
	cases := []struct {
		name string
		g    generatorReadings
		want runState
	}{
		{"running", state("running"), runRunning},
		{"warm up", state("warm up"), runRunning},
		{"warm uo", state("warm uo"), runRunning},
		{"cool down", state("cool down"), runRunning},
		{"stopped, no AC meter reading (started at the panel?)", state("stopped"), runUnknown},
		{"stopped, fresh AC meter at 0", withPower(state("stopped"), 0), runOff},
		{"error", state("error"), runUnknown},
		{"no state leaf", generatorReadings{}, runUnknown},
		{"stopped with real power", withPower(state("stopped"), 1800), runRunning},
		{"error with real power", withPower(state("error"), 1800), runRunning},
		{"no state with real power", withPower(generatorReadings{}, 1800), runRunning},
	}
	for _, c := range cases {
		got := itemRunning(gen, runningInput{GeneratorState: c.g.state, RealPower: c.g.power})
		if got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// A generator with no AC meter can't show it is off.
	noMeter := gen
	noMeter.Extras = nil
	if got := itemRunning(noMeter, runningInput{GeneratorState: state("stopped").state, RealPower: withPower(state("stopped"), 0).power}); got != runUnknown {
		t.Errorf("stopped with no AC meter item: %v, want unknown", got)
	}
}

func TestItemRunningForAnEngine(t *testing.T) {
	eng := equipmentRef{ID: "e", Name: "E", Source: "propulsion.7", Group: sourceEngine}
	engines := map[string]engineStateInfo{
		"1": {State: engineStateRunning}, "2": {State: engineStateOff}, "3": {State: engineStateOff, Witnessed: true}, "4": {State: engineStateLost},
	}
	for id, want := range map[string]runState{"1": runRunning, "2": runOff, "3": runOff, "4": runUnknown, "9": runUnknown} {
		e := eng
		e.Source = "propulsion." + id
		if got := itemRunning(e, runningInput{Engines: engines}); got != want {
			t.Errorf("engine %s: %v, want %v", id, got, want)
		}
	}
	if got := itemRunning(equipmentRef{ID: "x"}, runningInput{Engines: engines}); got != runUnknown {
		t.Errorf("no source: %v", got)
	}
	bank := equipmentRef{ID: "b", Source: "electrical.batteries.1", Group: sourceBattery}
	if got := itemRunning(bank, runningInput{Engines: engines}); got != runUnknown {
		t.Errorf("battery: %v", got)
	}
}

// ── PR 7b review fixes ──────────────────────────────────────────────────────

func TestPartSilentSkipsPluginsAndDevicesNotYetWatched(t *testing.T) {
	f := newRWFixture("can0.alt")
	f.devices[rwAltSource] = []string{"regulator-plugin", "can0.new"}
	plugin := rwDevice("regulator-plugin", quietTestNow.Add(-time.Hour))
	plugin.Plugin = true
	few := rwDevice("can0.new", quietTestNow.Add(-time.Hour))
	few.Count = 5 // published only a few times
	f.health = []sourceHealth{rwEngineDevice("can0.engine", quietTestNow.Add(-time.Second)), plugin, few, rwDevice("can0.tank", quietTestNow)}
	if v := f.verdict(t, quietTestNow, "alt"); v.Quiet {
		t.Fatalf("a plugin and an unwatched device don't raise the part: %+v", v)
	}
	young := rwDevice("can0.young", quietTestNow.Add(-time.Hour))
	young.First = quietTestNow.Add(-2 * time.Minute) // seen for under the watch time
	f.devices[rwAltSource] = []string{"can0.young"}
	f.health = []sourceHealth{rwEngineDevice("can0.engine", quietTestNow.Add(-time.Second)), young}
	if v := f.verdict(t, quietTestNow, "alt"); v.Quiet {
		t.Fatalf("a device watched under 5 minutes doesn't raise the part: %+v", v)
	}
}

// The regulator's last reading dates from before the engine stopped. Silence is
// counted from the engine's start, so a part isn't raised for the time the
// engine was off.
func TestPartSilenceIsMeasuredFromTheParentStarting(t *testing.T) {
	start := quietTestNow
	cases := []struct {
		name      string
		firstAt   int // seconds after the start the regulator first sends; -1 never
		wantRaise bool
	}{
		{"first sends 70 s after the start", 70, false},
		{"never sends", -1, true},
	}
	for _, c := range cases {
		f := newRWFixture("can0.alt")
		f.since = map[string]time.Time{"eng": start}
		rule := alarmRule{ID: "quiet:alt:alternator", Path: quietItemPath("alt", "alternator"), Op: alarmOpAbove, Value: 0.5, DwellSeconds: 60, State: alarmStateWarn, Enabled: true}
		engine := newAlarmEngine()
		raisedAt := -1
		for s := 0; s <= 600 && raisedAt < 0; s++ {
			now := start.Add(time.Duration(s) * time.Second)
			alt := start.Add(-6 * time.Hour) // last sent before the engine stopped
			if c.firstAt >= 0 && s >= c.firstAt {
				alt = now
			}
			f.health = []sourceHealth{rwEngineDevice("can0.engine", now), rwDevice("can0.alt", alt), rwDevice("can0.tank", now)}
			value := 0.0
			if f.verdict(t, now, "alt").Quiet {
				value = 1
			}
			read := func(path string) alarmSample {
				if path == rule.Path {
					return alarmSample{Value: value, Present: true, LastSeen: now}
				}
				return alarmSample{}
			}
			if len(engine.evaluate([]alarmRule{rule}, read, now)) > 0 {
				raisedAt = s
			}
		}
		if c.wantRaise {
			// 120 s of silence after the start, then the 60 s dwell.
			if raisedAt < 180 || raisedAt > 185 {
				t.Errorf("%s: raised at +%d s, want about +180 s", c.name, raisedAt)
			}
		} else if raisedAt >= 0 {
			t.Errorf("%s: raised at +%d s", c.name, raisedAt)
		}
	}
}

func TestRunningSinceTrackerSetsClearsAndRestarts(t *testing.T) {
	tr := newRunningSinceTracker()
	t0 := quietTestNow
	got := tr.observe(map[string]runState{"eng": runRunning, "gen": runOff}, t0)
	if !got["eng"].Equal(t0) {
		t.Fatalf("first tick seen running is the start: %v", got)
	}
	if _, ok := got["gen"]; ok {
		t.Fatalf("an off parent has no running-since: %v", got)
	}
	got = tr.observe(map[string]runState{"eng": runRunning}, t0.Add(time.Hour))
	if !got["eng"].Equal(t0) {
		t.Fatalf("running-since holds while it keeps running: %v", got)
	}
	tr.observe(map[string]runState{"eng": runOff}, t0.Add(2*time.Hour))
	got = tr.observe(map[string]runState{"eng": runRunning}, t0.Add(3*time.Hour))
	if !got["eng"].Equal(t0.Add(3 * time.Hour)) {
		t.Fatalf("an off/on cycle resets it: %v", got)
	}
	tr.observe(map[string]runState{"eng": runUnknown}, t0.Add(4*time.Hour))
	got = tr.observe(map[string]runState{"eng": runRunning}, t0.Add(5*time.Hour))
	if !got["eng"].Equal(t0.Add(5 * time.Hour)) {
		t.Fatalf("unknown clears it too: %v", got)
	}
	// A restart: a fresh tracker takes the first tick it sees running.
	got = newRunningSinceTracker().observe(map[string]runState{"eng": runRunning}, t0.Add(6*time.Hour))
	if !got["eng"].Equal(t0.Add(6 * time.Hour)) {
		t.Fatalf("restart: %v", got)
	}
}
