package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

const (
	hwTestRelay = "electrical.switches.gx.gxInternalRelay2.state"
	hwTestShore = "electrical.chargers.0.chargingMode"
	hwTestSoc   = "electrical.batteries.1.capacity.stateOfCharge"
)

// hwRig is a controller over a fake boat: a map of readings, a relay that
// follows or ignores writes, and a recorded list of writes.
type hwRig struct {
	t       *testing.T
	c       *hotWaterController
	samples map[string]telemetrySample
	wiring  hwWiring

	mu        sync.Mutex
	puts      []bool
	putErr    error
	followPut bool // the relay takes the value of each write
	gate      chan struct{}
	now       time.Time
}

func newHWRig(t *testing.T) *hwRig {
	t.Helper()
	r := &hwRig{t: t, followPut: true, now: hwNoon, samples: map[string]telemetrySample{}}
	r.wiring = hwWiring{RelayPath: hwTestRelay, ShorePath: hwTestShore, ShoreLabel: "The shore charger", SocPath: hwTestSoc}
	r.setRelay(false)
	r.setStage(hwTestShore, "off")
	r.samples[hwTestSoc] = telemetrySample{Present: true, Value: 0.8, Age: time.Second, AgeKnown: true}
	store := newTestHotWaterStore(t)
	r.c = &hotWaterController{
		store:        store,
		read:         func() telemetryReader { return fakeTelemetry{Samples: r.copySamples()} },
		wiring:       func() (hwWiring, error) { return r.wiring, nil },
		writable:     func(string) (bool, error) { return true, nil },
		nameOf:       func(string) string { return "" },
		location:     func(telemetryReader) *time.Location { return time.UTC },
		problemSince: map[string]time.Time{},
		raised:       map[string]hwProblem{},
		raisedAt:     map[string]time.Time{},
		owned:        map[string]bool{},
	}
	r.c.put = func(path string, want bool) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		if path != hwTestRelay {
			r.t.Errorf("wrote to %q", path)
		}
		r.puts = append(r.puts, want)
		if r.gate != nil {
			r.mu.Unlock()
			<-r.gate
			r.mu.Lock()
		}
		if r.putErr != nil {
			return r.putErr
		}
		return nil
	}
	// Today's morning run is done, so it doesn't start these tests.
	if err := store.saveState(hwSaved{Mode: hwModeAuto, MorningDate: "2026-12-01", MorningEnd: hwNoon.Add(-time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *hwRig) copySamples() map[string]telemetrySample {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]telemetrySample, len(r.samples))
	for k, v := range r.samples {
		out[k] = v
	}
	return out
}

func (r *hwRig) setRelay(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.samples[hwTestRelay] = telemetrySample{Present: true, Value: on, Age: time.Second, AgeKnown: true}
}

func (r *hwRig) setStage(path, stage string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var v any = stage
	if stage == "" {
		v = nil
	}
	r.samples[path] = telemetrySample{Present: true, Value: v, Age: time.Second, AgeKnown: true}
}

func (r *hwRig) putCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.puts)
}

// tick moves the clock a second and runs one pass, returning its alarm events.
func (r *hwRig) tick() []alarmEvent {
	r.now = r.now.Add(time.Second)
	events := r.c.tick(r.now)
	r.c.wg.Wait()
	return events
}

func (r *hwRig) advance(d time.Duration) (events []alarmEvent) {
	end := r.now.Add(d)
	for r.now.Before(end) {
		events = append(events, r.tick()...)
	}
	return events
}

func hasAlarm(events []alarmEvent, kind, title string) bool {
	for _, e := range events {
		if e.Kind == kind && e.Rule.Label == title {
			return true
		}
	}
	return false
}

func TestHotWaterWritesAndConfirmsOnEcho(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	if r.putCount() != 1 || !r.puts[0] {
		t.Fatalf("shore arriving writes the relay on: %v", r.puts)
	}
	r.tick() // no echo yet: no second write
	if r.putCount() != 1 {
		t.Fatalf("a pending write is not repeated: %v", r.puts)
	}
	r.setRelay(true)
	r.tick()
	st, err := r.c.status()
	if err != nil || st.State != "on" || st.Reason != "shore" || st.Mode != hwModeAuto {
		t.Fatalf("status after echo: %+v %v", st, err)
	}
	found := false
	for _, e := range st.Events {
		if e.Kind == "on" && strings.Contains(e.Text, "shore power") {
			found = true
		}
		if e.Kind == "outside" {
			t.Fatalf("our own write read as an outside switch: %+v", e)
		}
	}
	if !found {
		t.Fatalf("the confirmed switch-on is logged with its reason: %+v", st.Events)
	}
}

func TestEchoTimeoutAlarm(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick() // writes on; the relay never follows
	events := r.advance(hotWaterEchoTimeout)
	if hasAlarm(events, alarmEventRaised, "Hot Water Switch Not Responding") {
		t.Fatalf("raised before the timeout")
	}
	events = r.advance(5 * time.Second)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Switch Not Responding") {
		t.Fatalf("no alarm after the echo timeout: %+v", events)
	}
	if len(r.c.active()) != 1 {
		t.Fatalf("the alarm stands: %+v", r.c.active())
	}
	// Backed off: no second write for 30 s from the failure.
	before := r.putCount()
	r.advance(20 * time.Second)
	if r.putCount() != before {
		t.Fatalf("wrote again inside the backoff")
	}
	r.advance(15 * time.Second)
	if r.putCount() != before+1 {
		t.Fatalf("no retry after the backoff: %v", r.puts)
	}
	// The relay finally follows: the alarm clears.
	r.setRelay(true)
	events = r.tick()
	if !hasAlarm(events, alarmEventCleared, "Hot Water Switch Not Responding") {
		t.Fatalf("alarm not cleared by a confirmed write: %+v", events)
	}
}

func TestPutRefusedAlarm(t *testing.T) {
	r := newHWRig(t)
	r.putErr = errors.New("signalk returned status 401: Unauthorized")
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()           // the write goes out and fails on its own goroutine
	events := r.tick() // the next pass raises it
	if !hasAlarm(events, alarmEventRaised, "Hot Water Switch Refused") {
		t.Fatalf("a refused write raises at once: %+v", events)
	}
	for _, a := range r.c.active() {
		if strings.Contains(a.Message, "electrical.") || strings.Contains(a.Message, "401") {
			t.Fatalf("alarm text carries internals: %q", a.Message)
		}
	}
	// And a different failure is the other wording.
	r = newHWRig(t)
	r.putErr = errors.New("dial tcp: connection refused")
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	events = r.tick()
	if !hasAlarm(events, alarmEventRaised, "Hot Water Switch Not Responding") {
		t.Fatalf("a failed write raises: %+v", events)
	}
}

func TestHotWaterInactiveUntilRelayChosen(t *testing.T) {
	r := newHWRig(t)
	r.wiring.RelayPath = ""
	r.setStage(hwTestShore, "bulk")
	r.advance(10 * time.Second)
	if r.putCount() != 0 {
		t.Fatalf("wrote with no relay chosen: %v", r.puts)
	}
	st, _ := r.c.status()
	if st.State != "not_set_up" {
		t.Fatalf("state %q", st.State)
	}
	if err := r.c.setMode(hwModeOn, 0, r.now); !errors.Is(err, errHotWaterNotSetUp) {
		t.Fatalf("a press with no relay: %v", err)
	}
}

func TestHotWaterRelayWithoutPutSupportNeverWritten(t *testing.T) {
	r := newHWRig(t)
	r.c.writable = func(string) (bool, error) { return false, nil }
	r.setStage(hwTestShore, "bulk")
	r.advance(10 * time.Second)
	if r.putCount() != 0 {
		t.Fatalf("wrote to a relay that doesn't accept writes: %v", r.puts)
	}
}

func TestHotWaterOutsideSwitchLoggedAndKept(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.setRelay(true) // somebody flips it
	r.tick()
	st, _ := r.c.status()
	if st.Mode != hwModeOn || st.ModeSource != "outside" || st.OverrideUntil == nil {
		t.Fatalf("status: %+v", st)
	}
	logged := false
	for _, e := range st.Events {
		if e.Kind == "outside" && strings.Contains(e.Text, "outside Helmcentral") {
			logged = true
		}
	}
	if !logged || r.putCount() != 0 {
		t.Fatalf("logged=%v writes=%v", logged, r.puts)
	}
}

func TestHotWaterModeSurvivesRestart(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	if err := r.c.setMode(hwModeOn, 0, r.now); err != nil {
		t.Fatal(err)
	}
	r.tick()
	r.setRelay(true)
	r.tick()

	// A new controller over the same database picks the override up.
	restarted := newHotWaterController()
	restarted.store, restarted.read, restarted.wiring = r.c.store, r.c.read, r.c.wiring
	restarted.writable, restarted.put, restarted.nameOf, restarted.location = r.c.writable, r.c.put, r.c.nameOf, r.c.location
	restarted.tick(r.now.Add(time.Second))
	if restarted.st.Mode != hwModeOn || restarted.st.OverrideUntil.IsZero() {
		t.Fatalf("override lost across a restart: %+v", restarted.st)
	}
}

func TestHotWaterRoutes(t *testing.T) {
	r := newHWRig(t)
	prev := globalHotWater
	globalHotWater = r.c
	t.Cleanup(func() { globalHotWater = prev })
	r.tick()
	r.tick() // the first tick starts the check of the relay; the second has its answer

	e := echo.New()
	call := func(method, path, body string, h echo.HandlerFunc) (int, map[string]any) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		if err := h(e.NewContext(req, rec)); err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	if code, out := call(http.MethodGet, "/api/hot-water", "", getHotWaterHandler); code != 200 || out["state"] != "off" || out["mode"] != "auto" {
		t.Fatalf("status: %d %+v", code, out)
	}
	if code, _ := call(http.MethodPut, "/api/hot-water/mode", `{"mode":"toast"}`, putHotWaterModeHandler); code != 400 {
		t.Fatalf("bad mode: %d", code)
	}
	if code, out := call(http.MethodPut, "/api/hot-water/mode", `{"mode":"on"}`, putHotWaterModeHandler); code != 200 || out["mode"] != "on" {
		t.Fatalf("mode on: %d %+v", code, out)
	}
	if code, out := call(http.MethodPut, "/api/hot-water/mode", `{"mode":"on","minutes":120}`, putHotWaterModeHandler); code != 200 || out["mode"] != "on" {
		t.Fatalf("mode on for 2 h: %d %+v", code, out)
	} else if until, _ := time.Parse(time.RFC3339, out["override_until"].(string)); until.Sub(time.Now()) < 119*time.Minute || until.Sub(time.Now()) > 121*time.Minute {
		t.Fatalf("override runs from now for the minutes asked: %v", out["override_until"])
	}
	for name, body := range map[string]string{
		"zero":           `{"mode":"on","minutes":0}`,
		"negative":       `{"mode":"on","minutes":-5}`,
		"too long":       `{"mode":"on","minutes":481}`,
		"minutes on off": `{"mode":"off","minutes":60}`,
	} {
		if code, out := call(http.MethodPut, "/api/hot-water/mode", body, putHotWaterModeHandler); code != 400 || out["field"] != "minutes" {
			t.Fatalf("%s: %d %+v", name, code, out)
		}
	}
	if code, out := call(http.MethodGet, "/api/hot-water/settings", "", getHotWaterSettingsHandler); code != 200 || out["morning_time"] != "07:00" || out["floor_percent"] != float64(50) {
		t.Fatalf("settings defaults: %d %+v", code, out)
	}
	if code, out := call(http.MethodPut, "/api/hot-water/settings", `{"morning_time":"25:00"}`, putHotWaterSettingsHandler); code != 400 || out["field"] != "morning_time" {
		t.Fatalf("bad settings: %d %+v", code, out)
	}
	if code, out := call(http.MethodPut, "/api/hot-water/settings", `{"floor_percent":40,"morning_time":"06:30"}`, putHotWaterSettingsHandler); code != 200 || out["floor_percent"] != float64(40) || out["manual_run_minutes"] != float64(60) {
		t.Fatalf("settings save: %d %+v", code, out)
	}
	if r.c.cfg.FloorPct != 40 || r.c.cfg.MorningMinutes != 6*60+30 {
		t.Fatalf("saved settings reach the rules: %+v", r.c.cfg)
	}
	if code, _ := call(http.MethodPut, "/api/hot-water/settings", `{"bogus":1}`, putHotWaterSettingsHandler); code != 400 {
		t.Fatalf("unknown field: %d", code)
	}
}

func TestHotWaterRolesValidation(t *testing.T) {
	good := vesselRoles{HotWaterRelay: hwTestRelay, SolarChargersToWatch: []string{"288", "electrical.solar.289.operationMode"}}
	if err := validateVesselRoles(normalizeVesselRoles(good), nil, nil); err != nil {
		t.Fatalf("good roles refused: %v", err)
	}
	for name, r := range map[string]vesselRoles{
		"traversal":    {HotWaterRelay: "electrical.switches.gx..state"},
		"dotdot":       {HotWaterRelay: "electrical.switches...x.state"},
		"not a switch": {HotWaterRelay: "electrical.batteries.1.voltage"},
		"bad solar":    {SolarChargersToWatch: []string{"propulsion.0.state"}},
		"old stage":    {SolarChargersToWatch: []string{"electrical.converter.36.0.operatingState"}},
		"too many":     {SolarChargersToWatch: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13"}},
		"slash":        {HotWaterRelay: "electrical.switches.a/b.state"},
	} {
		if err := validateVesselRoles(normalizeVesselRoles(r), nil, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	dup := normalizeVesselRoles(vesselRoles{SolarChargersToWatch: []string{" 288 ", "288", ""}})
	if len(dup.SolarChargersToWatch) != 1 {
		t.Fatalf("sources not normalised: %q", dup.SolarChargersToWatch)
	}
}

func raisedTitles(c *hotWaterController) string {
	var out []string
	for _, a := range c.active() {
		out = append(out, a.Label)
	}
	return strings.Join(out, ",")
}

func TestLateEchoAfterTimeoutNotOutside(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick() // writes on; no echo
	r.advance(hotWaterEchoTimeout + 5*time.Second)
	if !strings.Contains(raisedTitles(r.c), "Not Responding") {
		t.Fatalf("no timeout alarm: %s", raisedTitles(r.c))
	}
	r.setRelay(true) // the late echo
	events := r.tick()
	st, _ := r.c.status()
	for _, e := range st.Events {
		if e.Kind == "outside" {
			t.Fatalf("late echo logged as outside: %+v", e)
		}
	}
	if st.Mode != hwModeAuto || !hasAlarm(events, alarmEventCleared, "Hot Water Switch Not Responding") {
		t.Fatalf("mode=%q events=%+v", st.Mode, events)
	}
}

func TestLateEchoOfTheOtherValueIsOutside(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	r.advance(hotWaterEchoTimeout + 5*time.Second)
	r.setStage(hwTestShore, "off")
	r.advance(2 * time.Minute)
	r.setRelay(true) // someone switches it on, which is not what we wrote lately
	r.tick()
	st, _ := r.c.status()
	if st.Mode != hwModeOff && st.Mode != hwModeOn {
		t.Fatalf("expected a manual mode, got %q", st.Mode)
	}
}

func TestFailedWriteAlarmClearsWhenRelayMatchesRules(t *testing.T) {
	r := newHWRig(t)
	r.putErr = errors.New("dial tcp: refused")
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	r.tick()
	if !strings.Contains(raisedTitles(r.c), "Not Responding") {
		t.Fatalf("alarm not raised: %s", raisedTitles(r.c))
	}
	r.setStage(hwTestShore, "off") // the rules no longer want it on; the relay is off
	events := r.advance(2 * time.Minute)
	if !hasAlarm(events, alarmEventCleared, "Hot Water Switch Not Responding") {
		t.Fatalf("alarm stuck: %s", raisedTitles(r.c))
	}
}

func TestFailedWriteAlarmClearsOnOutsideSwitch(t *testing.T) {
	r := newHWRig(t)
	r.putErr = errors.New("dial tcp: refused")
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	r.tick()
	r.setRelay(true) // switched by hand
	events := r.tick()
	if !hasAlarm(events, alarmEventCleared, "Hot Water Switch Not Responding") {
		t.Fatalf("alarm stuck after a hand switch: %s", raisedTitles(r.c))
	}
}

func TestFailedWriteAlarmClearsWhenRelayRoleRemoved(t *testing.T) {
	r := newHWRig(t)
	r.putErr = errors.New("dial tcp: refused")
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	r.tick()
	r.wiring.RelayPath = ""
	events := r.tick()
	if !hasAlarm(events, alarmEventCleared, "Hot Water Switch Not Responding") {
		t.Fatalf("alarm stuck after the role was removed: %s", raisedTitles(r.c))
	}
}

func TestRelayUnavailableAlarmsAndRecovers(t *testing.T) {
	r := newHWRig(t)
	answered := false
	r.c.writable = func(string) (bool, error) {
		if !answered {
			return false, errors.New("connection refused")
		}
		return true, nil
	}
	r.tick()
	r.setStage(hwTestShore, "bulk")
	events := r.advance(hotWaterProblemDwell + 5*time.Second)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Switch Unavailable") {
		t.Fatalf("no unavailable alarm: %+v", events)
	}
	if r.putCount() != 0 {
		t.Fatalf("wrote while the relay's support was unknown: %v", r.puts)
	}
	st, _ := r.c.status()
	if st.State == "not_set_up" {
		t.Fatalf("looks like not set up: %+v", st)
	}
	answered = true
	events = r.advance(2 * time.Minute)
	if !hasAlarm(events, alarmEventCleared, "Hot Water Switch Unavailable") || r.putCount() < 1 {
		t.Fatalf("no recovery: puts=%v events=%+v", r.puts, events)
	}
}

func TestTickDoesNotWaitForTheWritableCheck(t *testing.T) {
	r := newHWRig(t)
	release := make(chan struct{})
	r.c.writable = func(string) (bool, error) { <-release; return true, nil }
	done := make(chan struct{})
	go func() { r.c.tick(r.now.Add(time.Second)); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("tick blocked on the writable check")
	}
	close(release)
	r.c.wg.Wait()
}

func TestSlowFailedWriteNotCountedTwice(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.gate = make(chan struct{})
	r.putErr = errors.New("dial tcp: i/o timeout")
	r.now = r.now.Add(time.Second)
	r.c.tick(r.now) // the write goes out and hangs
	r.now = r.now.Add(hotWaterEchoTimeout + time.Second)
	r.c.tick(r.now) // the echo timeout counts it once
	close(r.gate)
	r.c.wg.Wait() // the slow failure arrives
	if d := r.c.write.BackoffDelay; d != hotWaterWriteBackoffFirst {
		t.Fatalf("backoff counted twice: %s", d)
	}
}

func TestHotWaterManualOnDuration(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	if err := r.c.setMode(hwModeOn, 120, r.now); err != nil {
		t.Fatal(err)
	}
	if want := r.now.Add(2 * time.Hour); !r.c.st.OverrideUntil.Equal(want) {
		t.Fatalf("until %s want %s", r.c.st.OverrideUntil, want)
	}
	if err := r.c.setMode(hwModeOn, 0, r.now); err != nil {
		t.Fatal(err)
	}
	if want := r.now.Add(r.c.cfg.ManualRun); !r.c.st.OverrideUntil.Equal(want) {
		t.Fatalf("omitted minutes use the manual-On setting: %s want %s", r.c.st.OverrideUntil, want)
	}
}

func TestHotWaterStatusSaysHowLongTheManualOnIsAfterARestart(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	if err := r.c.setMode(hwModeOn, 120, r.now); err != nil {
		t.Fatal(err)
	}
	r.tick()
	r.setRelay(true)
	r.tick()
	if st, _ := r.c.status(); st.OverrideMinutes != 120 {
		t.Fatalf("override_minutes %d", st.OverrideMinutes)
	}
	restarted := newHotWaterController()
	restarted.store, restarted.read, restarted.wiring = r.c.store, r.c.read, r.c.wiring
	restarted.writable, restarted.put, restarted.nameOf, restarted.location = r.c.writable, r.c.put, r.c.nameOf, r.c.location
	restarted.tick(r.now.Add(time.Second))
	if st, _ := restarted.status(); st.OverrideMinutes != 120 {
		t.Fatalf("after a restart override_minutes %d", st.OverrideMinutes)
	}
}

func TestHotWaterOutsideOnReportsTheManualOnSetting(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.setRelay(true)
	r.tick()
	if st, _ := r.c.status(); st.OverrideMinutes != 60 {
		t.Fatalf("override_minutes %d", st.OverrideMinutes)
	}
}

// TestHotWaterRoutes_OnlyAdminChangesSettings runs the real hot water route
// tiers with the handlers swapped for a stub: the settings save is admin only,
// while the tile's mode buttons stay open to a write-tier user.
func TestHotWaterRoutes_OnlyAdminChangesSettings(t *testing.T) {
	setupAuthMiddlewareTest(t, "signalk")
	sessions := newTestSessionStore(t)
	routes := hotWaterRoutes()
	for i := range routes {
		routes[i].Handler = noopOKHandler
	}
	e := echo.New()
	registerAPIRoutes(e, sessions, routes)

	cases := []struct {
		method, path, role string
		want               int
	}{
		{http.MethodPut, "/api/hot-water/settings", roleReadwrite, http.StatusForbidden},
		{http.MethodPut, "/api/hot-water/settings", roleReadonly, http.StatusForbidden},
		{http.MethodPut, "/api/hot-water/settings", roleAdmin, http.StatusOK},
		{http.MethodPut, "/api/hot-water/mode", roleReadwrite, http.StatusOK},
		{http.MethodPut, "/api/hot-water/mode", roleReadonly, http.StatusForbidden},
		{http.MethodGet, "/api/hot-water/settings", roleReadonly, http.StatusOK},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: mustSessionToken(t, sessions, tc.role)})
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s %s as %s: got %d, want %d", tc.method, tc.path, tc.role, rec.Code, tc.want)
		}
	}
}
