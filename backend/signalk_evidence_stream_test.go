package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// hidden is a source the main stream last carried an hour ago, losing its path
// to another source, that the evidence stream heard at heard.
func hidden(source string, now, heard time.Time) sourceHealth {
	return sourceHealth{Source: source, First: now.Add(-48 * time.Hour), Last: now.Add(-time.Hour), Heard: heard, Count: 100000}
}

func evidenceDelta(context, source, stamp string) signalKDelta {
	return signalKDelta{Context: context, Updates: []signalKUpdate{{
		SourceRef: source, Timestamp: stamp,
		Values: []signalKValue{{Path: "electrical.batteries.0.voltage", Value: 13.2}},
	}}}
}

func stampOf(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000Z") }

func TestAHiddenSourceHeardRecentlyIsNotSilent(t *testing.T) {
	now := anomalyDetectorTestNow
	sources := []sourceHealth{hidden("can0.a", now, now.Add(-10*time.Second))}
	if got := silentSources(sources, now, time.Second, nil, acSourceState{}); len(got) != 0 {
		t.Fatalf("heard 10 s ago: %v", got)
	}
	// It stays quiet for the trust gate: the leaf it lost is stale.
	if got := quietSources(sources, now, time.Second, nil); len(got) != 1 {
		t.Fatalf("quietSources must ignore Heard: %v", got)
	}
}

func TestASourceNeitherStreamHasHeardIsSilentAndHeardNeverLengthensTheThreshold(t *testing.T) {
	now := anomalyDetectorTestNow
	old := hidden("can0.a", now, now.Add(-10*time.Minute))
	if got := silentSources([]sourceHealth{old}, now, time.Second, nil, acSourceState{}); len(got) != 1 {
		t.Fatalf("both old: %v", got)
	}
	// Count 30 over 29 s of main-stream sightings, then heard for two days
	// behind another source: the threshold is still the 120 s floor.
	first := now.Add(-48 * time.Hour)
	s := sourceHealth{Source: "can0.b", First: first, Last: first.Add(29 * time.Second), Heard: now.Add(-3 * time.Minute), Count: 30}
	if got := sourceQuietThreshold(s); got != silentSourceQuietFor {
		t.Fatalf("threshold %v", got)
	}
	if got := silentSources([]sourceHealth{s}, now, time.Second, nil, acSourceState{}); len(got) != 1 {
		t.Fatalf("heard 3 min ago: %v", got)
	}
}

func TestNoteSourcesHeardChangesNothingButHeard(t *testing.T) {
	now := anomalyDetectorTestNow
	snapshot := newAnomalyTestSnapshot()
	snapshot.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{{
		SourceRef: "can0.a", Timestamp: stampOf(now.Add(-time.Minute)),
		Values: []signalKValue{{Path: "propulsion.0.revolutions", Value: 20.0}},
	}}}, now.Add(-time.Minute))
	before := snapshot.sourcesFor("vessels.self")["can0.a"]
	tree := snapshot.treeFor("vessels.self")
	_, lastMessage := snapshot.status()
	_, lastSelf := snapshot.selfStatus()

	d := evidenceDelta("vessels.self", "can0.a", stampOf(now))
	d.Updates[0].Values = append(d.Updates[0].Values, signalKValue{Path: "propulsion.0.revolutions", Value: 30.0})
	snapshot.noteSourcesHeard(d, now)

	after := snapshot.sourcesFor("vessels.self")["can0.a"]
	if !after.Heard.Equal(now) {
		t.Fatalf("Heard %v, want %v", after.Heard, now)
	}
	before.Heard = after.Heard
	if !reflect.DeepEqual(before, after) {
		t.Errorf("entry changed: %+v to %+v", before, after)
	}
	if !reflect.DeepEqual(tree, snapshot.treeFor("vessels.self")) {
		t.Errorf("the tree changed")
	}
	connected, gotMessage := snapshot.status()
	_, gotSelf := snapshot.selfStatus()
	if connected || !gotMessage.Equal(lastMessage) || !gotSelf.Equal(lastSelf) {
		t.Errorf("connected %v lastMessage %v lastSelfMessage %v", connected, gotMessage, gotSelf)
	}
	if !snapshot.evidenceLastHeard().Equal(now) {
		t.Errorf("evidence arrival %v", snapshot.evidenceLastHeard())
	}

	// An older stamp does not move Heard back.
	snapshot.noteSourcesHeard(evidenceDelta("vessels.self", "can0.a", stampOf(now.Add(-time.Hour))), now)
	if got := snapshot.sourcesFor("vessels.self")["can0.a"].Heard; !got.Equal(now) {
		t.Errorf("Heard moved back to %v", got)
	}
}

func TestNoteSourcesHeardNeverCreatesAnEntry(t *testing.T) {
	now := anomalyDetectorTestNow
	snapshot := newAnomalyTestSnapshot()
	snapshot.noteSourcesHeard(evidenceDelta("vessels.self", "can0.new", stampOf(now)), now)
	if got := snapshot.sourcesFor("vessels.self"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	if tree := snapshot.treeFor("vessels.self"); tree != nil {
		t.Fatalf("tree %+v", tree)
	}
}

func TestEvidenceWithAnUnusableTimestampGivesNoVeto(t *testing.T) {
	now := anomalyDetectorTestNow
	cases := map[string]string{
		"replayed":    stampOf(now.Add(-time.Hour)),
		"missing":     "",
		"unparseable": "yesterday",
		"future":      stampOf(now.Add(6 * time.Second)),
	}
	for name, stamp := range cases {
		snapshot := newAnomalyTestSnapshot()
		feedQuietSource(snapshot, "can0.a", "electrical.batteries.0.voltage", now.Add(-time.Hour))
		snapshot.noteSourcesHeard(evidenceDelta("vessels.self", "can0.a", stamp), now)
		got := silentSources(sourceHealthFor(snapshot, "vessels.self"), now, time.Second, nil, acSourceState{})
		if len(got) != 1 {
			t.Errorf("%s: %v, want can0.a silent", name, got)
		}
		if name != "replayed" && !snapshot.sourcesFor("vessels.self")["can0.a"].Heard.IsZero() {
			t.Errorf("%s: Heard was set", name)
		}
	}
}

func TestAHiddenSourceThatDiesWithShorePowerIsExcused(t *testing.T) {
	now := shoreOffNow()
	for name, c := range map[string]struct {
		died time.Time
		want int
	}{
		"with the shore": {shoreOffSwitchover().Add(-6 * time.Second), 0},
		"later":          {shoreOffSwitchover().Add(2 * time.Minute), 1},
	} {
		sources := shoreOffSources(now)
		sources[0].Last = now.Add(-2 * time.Hour)
		sources[0].Heard = c.died
		got := silentSources(sources, now, time.Second, nil, onBatteryAt(shoreOffSwitchover()))
		if len(got) != c.want {
			t.Errorf("%s: %v, want %d", name, got, c.want)
		}
	}
}

func TestAHiddenSourceThatDiesAtKeyOffIsExcused(t *testing.T) {
	now := anomalyDetectorTestNow
	keyOff := now.Add(-10 * time.Minute)
	for name, c := range map[string]struct {
		died time.Time
		want int
	}{
		"at key-off": {keyOff.Add(-5 * time.Second), 0},
		"later":      {keyOff.Add(5 * time.Minute), 1},
	} {
		sources := []sourceHealth{
			rwEngineDevice("can0.engine", keyOff),
			rwDevice("can0.tank", now),
			hidden("can1.alt", now, c.died),
		}
		got := silentSources(sources, now, time.Second, nil, acSourceState{})
		if len(got) != c.want {
			t.Errorf("%s: %v, want %d", name, got, c.want)
		}
		// A hidden engine computer marks the key-off by when it was last heard.
		sources[0] = hidden("can0.engine", now, keyOff)
		sources[0].EngineBound = true
		if got := silentSources(sources, now, time.Second, nil, acSourceState{}); len(got) != c.want {
			t.Errorf("%s, hidden engine: %v, want %d", name, got, c.want)
		}
	}
}

// A gateway that also sends a reading another source wins is still heard after
// the key-off. The key-off is when its engine data stopped, not now.
func TestAnEngineSourceStillHeardAfterKeyOffExcusesItsCompanions(t *testing.T) {
	now := anomalyDetectorTestNow
	keyOff := now.Add(-10 * time.Minute)
	engine := hidden("can0.engine", now, now.Add(-10*time.Second))
	engine.Last, engine.EngineBound = keyOff, true
	tank := hidden("can0.tank", now, now)
	tank.Last = now
	alternator := hidden("can1.alt", now, time.Time{})
	alternator.Last = keyOff.Add(-5 * time.Second)
	if got := silentSources([]sourceHealth{engine, tank, alternator}, now, time.Second, nil, acSourceState{}); len(got) != 0 {
		t.Errorf("went off with the engine: %v", got)
	}
	alternator.Last = keyOff.Add(5 * time.Minute)
	if got := silentSources([]sourceHealth{engine, tank, alternator}, now, time.Second, nil, acSourceState{}); len(got) != 1 {
		t.Errorf("died later: %v", got)
	}
}

func TestEvidenceDoesNotChangeEngineStatesOrTheRunningInput(t *testing.T) {
	now := anomalyDetectorTestNow
	snapshot := newAnomalyTestSnapshot()
	stop := now.Add(-4 * time.Minute)
	feedQuietValue(snapshot, "can0.eng", "propulsion.0.revolutions", 20.0, stop)
	feedQuietValue(snapshot, "venus.gen", "electrical.generator.1.state", "running", stop)
	feedQuietValue(snapshot, "venus.ac", "electrical.ac.3.phase.A.realPower", 1800.0, stop)
	applyNumeric(snapshot, "vessels.self", "navigation.speedOverGround", 5, now)

	states := func() (map[string]engineStateInfo, runState, runState) {
		health := sourceHealthFor(snapshot, snapshot.selfContext())
		_, last := snapshot.status()
		in := snapshotRunningInput(snapshot, health, now, now.Sub(last))
		return engineStates(health, now, now.Sub(last)), itemRunning(rwAnomalyGen, in), itemRunning(rwAnomalyEngine, in)
	}
	engines, gen, eng := states()
	for _, source := range []string{"can0.eng", "venus.gen", "venus.ac"} {
		snapshot.noteSourcesHeard(evidenceDelta("vessels.self", source, stampOf(now)), now)
	}
	if snapshot.sourcesFor("vessels.self")["can0.eng"].Heard.IsZero() {
		t.Fatal("setup: Heard not set")
	}
	engines2, gen2, eng2 := states()
	if !reflect.DeepEqual(engines, engines2) || gen != gen2 || eng != eng2 {
		t.Errorf("changed: %+v %v %v to %+v %v %v", engines, gen, eng, engines2, gen2, eng2)
	}
}

func TestPartSilentHonoursHeard(t *testing.T) {
	now := anomalyDetectorTestNow
	health := map[string]sourceHealth{
		"can0.heard": hidden("can0.heard", now, now.Add(-10*time.Second)),
		"can0.dead":  hidden("can0.dead", now, now.Add(-time.Hour)),
	}
	silent, alive := partSilent([]string{"can0.heard", "can0.dead"}, health, nil, time.Time{}, now)
	if !reflect.DeepEqual(silent, []string{"can0.dead"}) || alive != 1 {
		t.Fatalf("silent %v alive %d", silent, alive)
	}
}

func TestAHiddenDeviceCountsAsAliveForItsItem(t *testing.T) {
	now := anomalyDetectorTestNow
	withQuietRefs(t, []equipmentRef{quietFuelTank}, nil)
	snapshot := newAnomalyTestSnapshot()
	stop := now.Add(-4 * time.Minute)
	feedQuietSource(snapshot, "can0.a", "tanks.fuel.0.currentLevel", stop)
	feedQuietSource(snapshot, "can0.b", "tanks.fuel.0.capacity", stop)
	snapshot.noteSourcesHeard(evidenceDelta("vessels.self", "can0.b", stampOf(now)), now)
	reading := quietReading(snapshot)
	got := reading.Evidence[quietItemPath("tank", "tank")]
	if got != "Some of Diesel tank's readings have stopped." {
		t.Fatalf("%q", got)
	}
}

func TestA0183SiblingOnlyHeardCountsAsSending(t *testing.T) {
	namer := newSensorNamer(newAnomalyTestSnapshot(), vesselView{}, nil)
	health := vesperHealth(vesperTalkers...)
	for i := range health {
		if health[i].Source == "Vesper_Cortex.GN" {
			health[i].Heard = entryNow.Add(-10 * time.Second)
		}
	}
	got := namer.silentSourceEntries([]string{"Vesper_Cortex.AI"}, health, entryNow)
	if len(got) != 1 || !got[0].Partial {
		t.Fatalf("%+v, want one partial entry", got)
	}
}

func TestSilentVerdictWithoutTheEvidenceStreamIsLoggedOncePerEpisode(t *testing.T) {
	withQuietRefs(t, nil, nil)
	buf := captureMotionLog(t)
	now := anomalyDetectorTestNow
	snapshot := newAnomalyTestSnapshot()
	feedQuietSource(snapshot, "can0.a", "electrical.batteries.0.voltage", now.Add(-4*time.Minute))
	trackers := newAnomalyTrackers()
	settings := filepath.Join(t.TempDir(), "none.yaml")
	lines := func() int { return strings.Count(buf.String(), "without the SignalK evidence stream") }
	tick := func(at time.Time) {
		t.Helper()
		applyNumeric(snapshot, "vessels.self", "navigation.speedOverGround", 5, at)
		reading := computeAnomalyReading(snapshot, settings, trackers, &twinSteadinessTrackers{}, at)
		if reading.Values[anomalySensorSilentSourceCountPath] != 1 {
			t.Fatalf("the silent source is raised: %v", reading.Values)
		}
	}
	evidence := func(at time.Time) {
		snapshot.noteSourcesHeard(evidenceDelta("vessels.self", "test", stampOf(at)), at)
	}

	tick(now)
	tick(now.Add(time.Second))
	if lines() != 1 || !strings.Contains(buf.String(), "can0.a") {
		t.Fatalf("never heard: %q", buf.String())
	}
	evidence(now.Add(2 * time.Second))
	tick(now.Add(2 * time.Second))
	tick(now.Add(32 * time.Second)) // exactly two periods: not yet down
	if lines() != 1 {
		t.Fatalf("evidence live: %q", buf.String())
	}
	tick(now.Add(33 * time.Second))
	tick(now.Add(34 * time.Second))
	if lines() != 2 {
		t.Fatalf("evidence stopped: %q", buf.String())
	}
}

// The log follows what is raised, not what silentSources lists: a part beside a
// running parent is judged by its own rule, and one whose parent is off raises
// nothing.
func TestThePartsRaisedWithoutTheEvidenceStreamAreTheOnesLogged(t *testing.T) {
	withRunsWithProfiles(t, "generic.alternator")
	withQuietRefs(t, []equipmentRef{rwAnomalyEngine, rwAnomalyAlt}, nil)
	now := anomalyDetectorTestNow
	run := func(engine, alt time.Time, altGap time.Duration) (float64, string) {
		buf := captureMotionLog(t)
		snapshot := newAnomalyTestSnapshot()
		feedQuietSource(snapshot, "can0.eng", "propulsion.0.revolutions", engine)
		feedQuietSource(snapshot, "can0.tank", "tanks.fuel.0.currentLevel", now)
		for i := 40; i >= 0; i-- {
			at := alt.Add(-time.Duration(i) * altGap)
			snapshot.applyDelta(signalKDelta{Context: "vessels.self", Updates: []signalKUpdate{{
				SourceRef: "can0.alt", Source: map[string]any{"type": "NMEA2000"}, Timestamp: stampOf(at),
				Values: []signalKValue{{Path: "electrical.alternator.0.current", Value: 0.5}},
			}}}, at)
		}
		reading := quietReadingRunningFor(snapshot, "eng")
		return reading.Values[quietItemPath("alt", "alternator")], buf.String()
	}
	// A minute between updates: silentSources waits ten, the running rule two.
	if raised, logged := run(now, now.Add(-4*time.Minute), time.Minute); raised != 1 || !strings.Contains(logged, "can0.alt") {
		t.Errorf("beside a running engine: raised %v, log %q", raised, logged)
	}
	// Silent well after the key-off, but its engine is off.
	if raised, logged := run(now.Add(-20*time.Minute), now.Add(-4*time.Minute), 10*time.Second); raised != 0 || strings.Contains(logged, "evidence stream") {
		t.Errorf("engine off: raised %v, log %q", raised, logged)
	}
}

func TestEvidenceClientURLAndSubscription(t *testing.T) {
	client := newSignalKEvidenceClient(newSignalKSnapshot(), writeTestSettings(t, "boat.local", 3000))
	streamURL, _, err := client.resolveURLs()
	if err != nil {
		t.Fatal(err)
	}
	if streamURL != "ws://boat.local:3000/signalk/v1/stream?subscribe=none&sourcePolicy=all" {
		t.Errorf("url %q", streamURL)
	}
	if client.name != "signalk evidence stream" {
		t.Errorf("name %q", client.name)
	}
	raw, err := json.Marshal(client.subscription())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"context":"vessels.self","subscribe":[{"path":"*","policy":"fixed","period":15000}]}`
	if string(raw) != want {
		t.Errorf("subscription %s", raw)
	}
}

func TestEvidenceReconnectKeepsHeardAndLeavesConnectedAlone(t *testing.T) {
	for _, connected := range []bool{true, false} {
		now := time.Now().UTC().Truncate(time.Second)
		snapshot := newAnomalyTestSnapshot()
		applyNumeric(snapshot, "vessels.self", "electrical.batteries.0.voltage", 13, now.Add(-time.Minute))
		snapshot.setConnected(connected)
		stub := newStreamStub(func(ctx context.Context, c *websocket.Conn, index int) {
			_, _, _ = c.Read(ctx)
			if index == 1 {
				frame, _ := json.Marshal(evidenceDelta("vessels.self", "test", stampOf(now)))
				_ = writeFrame(ctx, c, string(frame))
				return // drop the connection
			}
			<-ctx.Done()
		})

		client := newSignalKEvidenceClient(snapshot, "")
		client.minBackoff, client.maxBackoff = time.Millisecond, 5*time.Millisecond
		client.resolveURLs = func() (string, string, error) { return stub.wsURL(), "", nil }
		client.acquireToken = func(string) (string, error) { return "", nil }
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { client.run(ctx); close(done) }()

		waitFor(t, 2*time.Second, "a second connection with Heard kept", func() bool {
			return stub.connections() >= 2 && snapshot.sourcesFor("vessels.self")["test"].Heard.Equal(now)
		})
		if got, _ := snapshot.status(); got != connected {
			t.Errorf("connected %v, want %v", got, connected)
		}
		cancel()
		<-done
		stub.close()
		if got, _ := snapshot.status(); got != connected {
			t.Errorf("after close: connected %v, want %v", got, connected)
		}
	}
}

// The boat: four chargers publish the same battery paths, and the main stream
// carries only the winner once the others have sent their first values.
func TestFourChargersOnOneBatteryPathRaiseNoSilentAlarm(t *testing.T) {
	const self = "vessels.urn:mrn:signalk:uuid:abc"
	withQuietRefs(t, nil, nil)
	now := anomalyDetectorTestNow
	start := now.Add(-10 * time.Minute)
	snapshot := newSignalKSnapshot()
	snapshot.setSelfContext(self)
	sources := []string{"YachtDevices.38", "YachtDevices.39", "YachtDevices.41", "YachtDevices.42"}
	main := func(source, path string, at time.Time) {
		snapshot.applyDelta(signalKDelta{Context: self, Updates: []signalKUpdate{{
			SourceRef: source, Source: map[string]any{"type": "NMEA2000"}, Timestamp: stampOf(at),
			Values: []signalKValue{{Path: path, Value: 13.2}},
		}}}, at)
	}
	for i := 0; i < 40; i++ {
		for _, source := range sources[1:] {
			main(source, "electrical.chargers."+source[len(source)-2:]+".operatingState", start.Add(time.Duration(i)*1500*time.Millisecond))
		}
	}
	// run carries both streams from one time to the next.
	run := func(from, to time.Time, heard []string) {
		for at := from; at.Before(to); at = at.Add(1500 * time.Millisecond) {
			main(sources[0], "electrical.batteries.0.voltage", at)
			main(sources[0], "electrical.batteries.1.voltage", at)
			if at.Sub(start)%(15*time.Second) == 0 {
				for _, source := range heard {
					snapshot.noteSourcesHeard(evidenceDelta(self, source, stampOf(at)), at)
				}
			}
		}
	}
	silent := func(at time.Time) anomalyReading {
		return computeAnomalyReading(snapshot, filepath.Join(t.TempDir(), "none.yaml"), newAnomalyTrackers(), &twinSteadinessTrackers{}, at)
	}

	run(start, now, sources)
	if got := silent(now); got.Values[anomalySensorSilentSourceCountPath] != 0 {
		t.Fatalf("all four sending: %v", got.Evidence)
	}
	run(now, now.Add(time.Minute), sources[:3])
	if got := silent(now.Add(time.Minute)); got.Values[anomalySensorSilentSourceCountPath] != 0 {
		t.Fatalf("inside the threshold: %v", got.Evidence)
	}
	run(now.Add(time.Minute), now.Add(3*time.Minute), sources[:3])
	got := silent(now.Add(3 * time.Minute))
	if got.Values[anomalySensorSilentSourceCountPath] != 1 || got.Evidence[anomalySensorSilentSourceCountPath] != "YachtDevices.42" {
		t.Fatalf("one stopped: %v %v", got.Values, got.Evidence)
	}
}
