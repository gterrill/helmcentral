package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

// "New on the boat" (ADR 0313): an optional setup step that lists sources the
// boat has reported steadily and no item owns.

var gearNow = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// gearRecord is a record of signature paths, each first and last seen the given
// durations before gearNow.
func gearRecord(spans map[string][2]time.Duration) sourceRecord {
	rec := sourceRecord{Last: map[string]time.Time{}, First: map[string]time.Time{}, Now: gearNow}
	for path, s := range spans {
		rec.First[path] = gearNow.Add(-s[0])
		rec.Last[path] = gearNow.Add(-s[1])
	}
	return rec
}

func gearStep(t *testing.T, vessel vesselView, disc discoveryResponse, in newGearInput) setupStep {
	t.Helper()
	return stepByID(t, buildSetupStatusWith(vessel, disc, setupMate{}, &in), "new_gear")
}

func gearPaths(step setupStep) []string {
	var out []string
	if step.NewGear != nil {
		for _, s := range step.NewGear.Sources {
			out = append(out, s.Path)
		}
	}
	return out
}

func wantGear(t *testing.T, step setupStep, want ...string) {
	t.Helper()
	if got := strings.Join(gearPaths(step), ","); got != strings.Join(want, ",") {
		t.Fatalf("listed %q, want %q (step %+v)", got, strings.Join(want, ","), step)
	}
}

const switchPath = "electrical.switches.gx.gxInternalRelay2"

func TestNewGearIsAnOptionalStepThatNeverHoldsSetupOpen(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{switchPath + ".state": {time.Hour, time.Minute}})
	s := buildSetupStatusWith(setupBoatComplete(), connectedDiscovery(), setupMate{}, &newGearInput{Record: rec})
	step := stepByID(t, s, "new_gear")
	if !step.Optional || step.State != setupTodo || !step.Announce {
		t.Fatalf("step = %+v", step)
	}
	if !s.Complete {
		t.Fatal("an optional step never holds setup open")
	}
	// Without the input the step is not listed: the existing callers are unchanged.
	for _, st := range buildSetupStatus(setupBoatComplete(), connectedDiscovery(), setupMate{}).Steps {
		if st.ID == "new_gear" {
			t.Fatal("buildSetupStatus lists the step")
		}
	}
}

// Test 2: a flapping source's whole span counts, so gaps do not reset it.
func TestNewGearListsAFlappingSourceOnceItsSpanPassesTenMinutes(t *testing.T) {
	path := switchPath + ".state"
	young := gearRecord(map[string][2]time.Duration{path: {9 * time.Minute, 0}})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: young}))
	old := gearRecord(map[string][2]time.Duration{path: {11 * time.Minute, time.Minute}})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: old}), switchPath)
}

// Test 3: a source that reported for 30 seconds and stopped is never listed.
func TestNewGearNeverListsAThirtySecondSource(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		switchPath + ".state": {3 * time.Hour, 3*time.Hour - 30*time.Second},
	})
	step := gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec})
	wantGear(t, step)
	if step.State != setupDone {
		t.Fatalf("nothing to answer is done: %+v", step)
	}
}

// Test 4: a renumbered instance is a new path with a new first.
func TestNewGearListsARenumberedInstanceAfterTenMinutes(t *testing.T) {
	items := []sourceItem{{ID: "e1", Name: "Starboard engine", Source: "propulsion.1", Group: sourceEngine, Instance: "1"}}
	fresh := gearRecord(map[string][2]time.Duration{
		"propulsion.1.revolutions": {30 * 24 * time.Hour, 24 * time.Hour},
		"propulsion.2.revolutions": {4 * time.Minute, 0},
	})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: fresh, Items: items}))
	later := gearRecord(map[string][2]time.Duration{
		"propulsion.1.revolutions": {30 * 24 * time.Hour, 24 * time.Hour},
		"propulsion.2.revolutions": {11 * time.Minute, 0},
	})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: later, Items: items}), "propulsion.2")
}

// Test 5: a source an item used to own has an old first, so it is listed at once.
func TestNewGearListsAFreedSourceAtOnce(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{"electrical.batteries.3.voltage": {40 * 24 * time.Hour, 0}})
	owned := []sourceItem{{ID: "b", Name: "Bow thruster", Source: "electrical.batteries.3", Group: sourceBattery, Instance: "3"}}
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec, Items: owned}))
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec}), "electrical.batteries.3")
}

// Test 6: a relay under two paths. The one an item owns is not listed, the other is.
func TestNewGearListsTheSecondPathOfOneRelayAndIgnoreHandlesIt(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		"electrical.switches.venus-0.state":             {3 * time.Hour, 0},
		"electrical.switches.gx.gxInternalRelay1.state": {3 * time.Hour, 0},
	})
	items := []sourceItem{{ID: "h", Name: "Hot water heater", Source: "electrical.switches.venus-0", Group: sourceSwitch, Instance: "venus-0"}}
	step := gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec, Items: items})
	wantGear(t, step, "electrical.switches.gx.gxInternalRelay1")
	ignored := map[string]bool{"electrical.switches.gx.gxInternalRelay1": true}
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec, Items: items, Ignored: ignored}))
}

// A switch whose id is a dotted prefix of an item's switch could be read as the
// item's own, so it is not offered.
func TestNewGearDoesNotOfferASwitchOverlappingAnItem(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{"electrical.switches.bank.1.3.state": {3 * time.Hour, 0}})
	items := []sourceItem{{ID: "c", Name: "Circuit", Source: "electrical.switches.bank.1", Group: sourceSwitch, Instance: "bank.1"}}
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec, Items: items}))
}

// Test 8: SignalK disconnected. The list stays and the answers are blocked.
func TestNewGearKeepsTheListAndBlocksAnswersWhileSignalKIsDown(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{switchPath + ".state": {3 * time.Hour, 20 * time.Minute}})
	up := gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec})
	if up.NewGear.AnswersBlocked != "" {
		t.Fatalf("connected: %q", up.NewGear.AnswersBlocked)
	}
	down := gearStep(t, vesselView{}, discoveryResponse{Connected: false}, newGearInput{Record: rec})
	wantGear(t, down, switchPath)
	if down.State != setupTodo || !strings.Contains(down.NewGear.AnswersBlocked, "SignalK") {
		t.Fatalf("disconnected: %+v", down)
	}
}

// Test 9: a record that cannot be read blocks the step and says why.
func TestNewGearBlocksWithTheReasonWhenTheRecordCannotBeRead(t *testing.T) {
	rec := sourceRecord{Err: errors.New("disk I/O error"), Now: gearNow}
	step := gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec})
	if step.State != setupBlocked || !strings.Contains(step.Detail, "disk I/O error") {
		t.Fatalf("step = %+v", step)
	}
	wantGear(t, step)
	if step.Announce {
		t.Fatal("a blocked step is not announced on the dashboard line")
	}
}

// Test 11: a switch that never reported a state is never offered.
func TestNewGearNeverOffersASwitchWithNoState(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		"electrical.switches.bank.1.3.name": {3 * time.Hour, 0},
		"electrical.switches.venus-0.meta":  {3 * time.Hour, 0},
	})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec}))
}

// A source that only carries something other than its kind's signature (a stray
// exhaust temperature on propulsion.0) is not an engine to offer.
func TestNewGearOnlyOffersSourcesThatCarryTheirSignature(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{"propulsion.0.exhaustTemperature": {3 * time.Hour, 0}})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec}))
}

// A battery that is a charger's own input is not a battery to name.
func TestNewGearSkipsAChargerInputBattery(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		"electrical.batteries.1.voltage": {3 * time.Hour, 0},
		"electrical.batteries.2.voltage": {3 * time.Hour, 0},
	})
	disc := connectedDiscovery(discoveryGroup{Kind: "battery", Rows: []discoveryRow{
		{Source: "electrical.batteries.1", ChargerInput: true},
		{Source: "electrical.batteries.2"},
	}})
	wantGear(t, gearStep(t, vesselView{}, disc, newGearInput{Record: rec}), "electrical.batteries.2")
}

func TestNewGearOffersTheHeaterAnswerOnlyWhileTheHeaterIsNotSetUp(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{switchPath + ".state": {3 * time.Hour, 0}})
	step := gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec})
	if step.NewGear.HeaterSetUp {
		t.Fatal("no heater is set up")
	}
	set := gearStep(t, vesselView{RoleItems: map[string]string{"hot_water_heater": "h"}}, connectedDiscovery(), newGearInput{Record: rec})
	if !set.NewGear.HeaterSetUp {
		t.Fatal("the heater is set up, so the answer is not offered")
	}
}

func TestNewGearListsIgnoredPathsSoTheyCanBeRestored(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{switchPath + ".state": {3 * time.Hour, 0}})
	step := gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec, Ignored: map[string]bool{switchPath: true}})
	wantGear(t, step)
	if got := step.NewGear.Ignored; len(got) != 1 || got[0] != switchPath {
		t.Fatalf("ignored = %v", got)
	}
}

// A source the record has not seen within the listing lookback is not offered.
func TestNewGearDropsASourceNotSeenWithinTheLookback(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		"propulsion.old.revolutions": {sourceListLookback + 30*24*time.Hour, sourceListLookback + 24*time.Hour},
	})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec}))
}

// A source that went quiet while others keep reporting is not reporting now.
func TestNewGearDropsASourceSilentWhileOthersReport(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		"propulsion.port.revolutions":      {3 * time.Hour, 20 * time.Minute},
		"propulsion.starboard.revolutions": {3 * time.Hour, 0},
	})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec}), "propulsion.starboard")
	recent := gearRecord(map[string][2]time.Duration{
		"propulsion.port.revolutions":      {3 * time.Hour, 14 * time.Minute},
		"propulsion.starboard.revolutions": {3 * time.Hour, 0},
	})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: recent}), "propulsion.port", "propulsion.starboard")
}

// With the whole feed down, what was current when it stopped stays listed, and
// the step does not claim the sources are reporting now.
func TestNewGearKeepsTheListWhileTheWholeFeedIsDown(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		"propulsion.port.revolutions":      {5 * time.Hour, time.Hour},
		"propulsion.starboard.revolutions": {5 * time.Hour, time.Hour + 2*time.Minute},
	})
	step := gearStep(t, vesselView{}, discoveryResponse{Connected: false}, newGearInput{Record: rec})
	wantGear(t, step, "propulsion.port", "propulsion.starboard")
	if strings.Contains(step.Detail, "is reporting now") || !strings.Contains(step.Detail, "last sent data") {
		t.Fatalf("detail = %q", step.Detail)
	}
}

func TestNewGearSaysTheSourcesAreReportingNowWhileSignalKIsUp(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{"propulsion.port.revolutions": {3 * time.Hour, 0}})
	step := gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec})
	if !strings.Contains(step.Detail, "reporting now") {
		t.Fatalf("detail = %q", step.Detail)
	}
}

// The page reads the lists' lengths, and null there blanked the dashboard.
func TestNewGearSendsEmptyListsNotNullWhenNothingIsNew(t *testing.T) {
	body, err := json.Marshal(gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"sources":[]`, `"ignored":[]`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("step is %s, want %s in it", body, want)
		}
	}
}

// Instances sort by their own number, not by the path as text.
func TestNewGearSortsInstancesNumerically(t *testing.T) {
	rec := gearRecord(map[string][2]time.Duration{
		"electrical.batteries.10.voltage": {3 * time.Hour, 0},
		"electrical.batteries.2.voltage":  {3 * time.Hour, 0},
		"propulsion.10.revolutions":       {3 * time.Hour, 0},
		"propulsion.2.revolutions":        {3 * time.Hour, 0},
	})
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), newGearInput{Record: rec}),
		"propulsion.2", "propulsion.10", "electrical.batteries.2", "electrical.batteries.10")
}

// ----- the registry -----

func newGearRegistry(t *testing.T, store sourceRegistryPersister) *sourceRegistry {
	configured, fetch := unconfiguredSeed()
	return newSourceRegistry(store, configured, fetch)
}

// Test 1: a restart mid-window keeps first and last, so the window carries on.
func TestRegistryKeepsFirstAndLastAcrossARestart(t *testing.T) {
	store := newRegistryStore(t)
	path := "electrical.switches.venus-0.state"
	reg := newGearRegistry(t, store)
	snap := newAnomalyTestSnapshot()
	reportAt(snap, path, registryT0, 0)
	reg.tick(snap, registryT0)

	restarted := newGearRegistry(t, store)
	snap2 := newAnomalyTestSnapshot()
	restarted.tick(snap2, registryT0.Add(time.Minute))
	rec := restarted.record()
	if got := rec.First[path]; !got.Equal(registryT0) {
		t.Fatalf("first after a restart = %v, want %v", got, registryT0)
	}
	reportAt(snap2, path, registryT0.Add(11*time.Minute), 0)
	restarted.tick(snap2, registryT0.Add(11*time.Minute))
	rec = restarted.record()
	step := stepByID(t, buildSetupStatusWith(vesselView{}, connectedDiscovery(), setupMate{}, &newGearInput{Record: rec}), "new_gear")
	wantGear(t, step, "electrical.switches.venus-0")
}

func TestRegistryRecordsASwitchStateButNotItsOtherLeaves(t *testing.T) {
	store := newRegistryStore(t)
	reg := newGearRegistry(t, store)
	snap := newAnomalyTestSnapshot()
	reportAt(snap, "electrical.switches.bank.1.3.state", registryT0, 0)
	reportAt(snap, "electrical.switches.bank.1.3.name", registryT0, 0)
	reportAt(snap, "electrical.switches.bank.1.3.state.meta", registryT0, 0)
	reg.tick(snap, registryT0)
	rec := reg.record()
	if _, ok := rec.Last["electrical.switches.bank.1.3.state"]; !ok {
		t.Fatalf("the state leaf is recorded: %v", rec.Last)
	}
	if len(rec.Last) != 1 {
		t.Fatalf("only the state leaf is recorded: %v", rec.Last)
	}
	if _, ok := rec.First["electrical.switches.bank.1.3.state"]; !ok {
		t.Fatal("first is exposed")
	}
}

// Test 13 (c): for every group but switches a reading is dated by its own
// timestamp, so a value the gateway replays after a restart does not count as new.
func TestRegistryDoesNotCountAReplayedReadingAsSeenNow(t *testing.T) {
	store := newRegistryStore(t)
	reg := newGearRegistry(t, store)
	snap := newAnomalyTestSnapshot()
	reportAt(snap, "propulsion.port.revolutions", registryT0, 3*time.Hour)
	reportAt(snap, "propulsion.starboard.revolutions", registryT0, 8*time.Minute)
	reg.tick(snap, registryT0)
	rec := reg.record()
	if _, ok := rec.Last["propulsion.port.revolutions"]; ok {
		t.Error("a value three hours old was counted as seen")
	}
	if got := rec.Last["propulsion.starboard.revolutions"]; !got.Equal(registryT0.Add(-8 * time.Minute)) {
		t.Errorf("last is the reading's own time: %v", got)
	}
	if got := rec.First["propulsion.starboard.revolutions"]; !got.Equal(registryT0.Add(-8 * time.Minute)) {
		t.Errorf("first is the reading's own time: %v", got)
	}
}

// scanSwitch ticks the registry once a minute for the given minutes with the
// switch's reading carrying a three-hour-old timestamp.
func scanSwitch(reg *sourceRegistry, snap *signalKSnapshot, fromMin, toMin int) {
	for m := fromMin; m <= toMin; m++ {
		reg.tick(snap, registryT0.Add(time.Duration(m)*time.Minute))
	}
}

func switchGearListed(t *testing.T, reg *sourceRegistry) bool {
	t.Helper()
	step := stepByID(t, buildSetupStatusWith(vesselView{}, connectedDiscovery(), setupMate{}, &newGearInput{Record: reg.record()}), "new_gear")
	return len(gearPaths(step)) == 1
}

// A switch counts as seen on every scan it is present in the tree, whatever its
// reading's timestamp: a relay publishes only when it changes.
func TestRegistryCountsAPresentSwitchAsSeenOnEachScan(t *testing.T) {
	path := "electrical.switches.venus-0.state"
	reg := newGearRegistry(t, newRegistryStore(t))
	snap := newAnomalyTestSnapshot()
	reportAt(snap, path, registryT0, 3*time.Hour)
	scanSwitch(reg, snap, 0, 9)
	if switchGearListed(t, reg) {
		t.Fatal("listed after 9 minutes")
	}
	if got := reg.record().First[path]; !got.Equal(registryT0) {
		t.Fatalf("first is the first scan that saw it: %v", got)
	}
	scanSwitch(reg, snap, 10, 10)
	if !switchGearListed(t, reg) {
		t.Fatal("not listed after 10 minutes of scans")
	}
	if got := reg.record().Last[path]; !got.Equal(registryT0.Add(10 * time.Minute)) {
		t.Fatalf("last advances on every scan: %v", got)
	}
}

// A switch that leaves the tree stops advancing last.
func TestRegistryStopsAdvancingASwitchThatLeavesTheTree(t *testing.T) {
	path := "electrical.switches.venus-0.state"
	reg := newGearRegistry(t, newRegistryStore(t))
	snap := newAnomalyTestSnapshot()
	reportAt(snap, path, registryT0, 3*time.Hour)
	scanSwitch(reg, snap, 0, 3)
	gone := newAnomalyTestSnapshot()
	scanSwitch(reg, gone, 4, 12)
	if got := reg.record().Last[path]; !got.Equal(registryT0.Add(3 * time.Minute)) {
		t.Fatalf("last = %v, want the last scan that saw it", got)
	}
	if switchGearListed(t, reg) {
		t.Fatal("a switch seen for 3 minutes is listed")
	}
}

// Test 12: the InfluxDB seed sets first and last to the last logged time, so a
// seeded source that is not reporting has no span and is not listed. It is
// listed on its first live reading, because its first is old.
func TestSeededSourceHasNoSpanUntilItReportsAgain(t *testing.T) {
	store := newRegistryStore(t)
	logged := registryT0.Add(-5 * 24 * time.Hour)
	reg := newSourceRegistry(store, func() bool { return true }, func() (sourceHistory, error) {
		return sourceHistory{Last: map[string]time.Time{"propulsion.port.revolutions": logged}, Earliest: logged}, nil
	})
	snap := newAnomalyTestSnapshot()
	reg.tick(snap, registryT0)
	rec := reg.record()
	if !rec.First["propulsion.port.revolutions"].Equal(logged) || !rec.Last["propulsion.port.revolutions"].Equal(logged) {
		t.Fatalf("seed: first %v last %v", rec.First, rec.Last)
	}
	step := stepByID(t, buildSetupStatusWith(vesselView{}, connectedDiscovery(), setupMate{}, &newGearInput{Record: rec}), "new_gear")
	wantGear(t, step)

	reportAt(snap, "propulsion.port.revolutions", registryT0.Add(time.Minute), 0)
	reg.tick(snap, registryT0.Add(time.Minute))
	step = stepByID(t, buildSetupStatusWith(vesselView{}, connectedDiscovery(), setupMate{}, &newGearInput{Record: reg.record()}), "new_gear")
	wantGear(t, step, "propulsion.port")
}

func TestTrackedSourceOfPathTakesOnlyASwitchStateLeaf(t *testing.T) {
	if source, ok := trackedSourceOfPath("electrical.switches.bank.1.3.state"); !ok || source != "electrical.switches.bank.1.3" {
		t.Errorf("tracked: %q %v", source, ok)
	}
	for _, p := range []string{"electrical.switches.bank.1.3.name", "electrical.switches.bank.1.3", "navigation.speedOverGround"} {
		if _, ok := trackedSourceOfPath(p); ok {
			t.Errorf("%s is tracked", p)
		}
	}
}

// ----- the ignore list -----

func TestNewGearIgnoreListIsItsOwnAndSurvivesReopen(t *testing.T) {
	store := withTempIgnoreStore(t)
	if err := store.add(ignoredNewGearList, switchPath, gearNow); err != nil {
		t.Fatal(err)
	}
	if store.has(ignoredSensorsList, switchPath) || store.has(ignoredAlarmsList, switchPath) {
		t.Fatal("the new-gear list must not touch the sensor or alarm lists")
	}
	reopened, err := newAlarmIgnoreStore(store.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if !reopened.has(ignoredNewGearList, switchPath) {
		t.Fatal("the ignore did not survive a reopen")
	}
}

// Test 10: ignore, then un-ignore: listed again at once.
func TestNewGearIgnoreHandlersIgnoreAndRestoreByPath(t *testing.T) {
	withTempIgnoreStore(t)
	e := echo.New()
	e.POST("/api/setup/new-gear/ignored", ignoreNewGearHandler)
	e.DELETE("/api/setup/new-gear/ignored/:path", unignoreNewGearHandler)

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/setup/new-gear/ignored", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		e.ServeHTTP(rec, req)
		return rec
	}
	for i := 0; i < 2; i++ { // idempotent
		if rec := post(`{"path":"` + switchPath + `"}`); rec.Code != http.StatusOK {
			t.Fatalf("ignore %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	for _, bad := range []string{`{"path":""}`, `{"path":"navigation.speedOverGround"}`, `{"path":"electrical.switches.x.state"}`} {
		if rec := post(bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", bad, rec.Code)
		}
	}

	rec := gearRecord(map[string][2]time.Duration{switchPath + ".state": {3 * time.Hour, 0}})
	in := newGearInput{Record: rec, Ignored: newGearIgnoredPaths()}
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), in))

	del := httptest.NewRecorder()
	e.ServeHTTP(del, httptest.NewRequest(http.MethodDelete, "/api/setup/new-gear/ignored/"+switchPath, nil))
	if del.Code != http.StatusOK {
		t.Fatalf("restore: %d %s", del.Code, del.Body)
	}
	var body struct {
		Ignored []string `json:"ignored"`
	}
	if err := json.Unmarshal(del.Body.Bytes(), &body); err != nil || len(body.Ignored) != 0 {
		t.Fatalf("restore body: %s %v", del.Body, err)
	}
	in = newGearInput{Record: rec, Ignored: newGearIgnoredPaths()}
	wantGear(t, gearStep(t, vesselView{}, connectedDiscovery(), in), switchPath)
}

func TestNewGearRoutesAreAdminOnly(t *testing.T) {
	want := map[string]bool{"POST /api/setup/new-gear/ignored": false, "DELETE /api/setup/new-gear/ignored/:path": false}
	for _, r := range setupRoutes() {
		key := r.Method + " " + r.Path
		if _, ok := want[key]; ok {
			want[key] = true
			if r.Tier != tierAdmin {
				t.Errorf("%s tier = %v, want admin", key, r.Tier)
			}
		}
	}
	for key, found := range want {
		if !found {
			t.Errorf("%s is not in setupRoutes", key)
		}
	}
}
