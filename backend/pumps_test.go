package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// The tank pump controller, tested through the seams it is given: no boat,
// no SignalK, a clock the test moves. Every tick is one second of both clocks.

const (
	pumpTestItem   = "pump-1"
	pumpTestItem2  = "pump-2"
	pumpTestSource = "electrical.switches.czone.macerator-pump-port"
	pumpTestSrc2   = "electrical.switches.pump-two"
	pumpTestTank   = "tanks.blackWater.0"
	pumpTestTank2  = "tanks.blackWater.1"
)

var pumpTestWall = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

type pumpPut struct {
	path string
	want bool
	at   time.Duration
}

type pumpRig struct {
	t *testing.T
	c *pumpController

	mu      sync.Mutex
	mono    time.Duration
	wall    time.Time
	cfgs    []pumpConfig
	cfgErr  error
	reading map[string]pumpSwitchReading
	levels  map[string]int
	puts    []pumpPut
	events  []alarmEvent
	// putResult answers the nth put (1-based); the default is a final 200.
	putResult func(n int, want bool) switchPutResult
	// follow makes the switch read what a successful put asked for.
	follow bool
	// lag is how many ticks after a put's answer the switch's reading follows
	// it: the stream is never instant.
	lag   int
	tickN int
	pend  []pumpPend
	// currentOn is the current the switch draws while on.
	currentOn float64
	// gate holds the nth put until its channel is closed.
	gate    map[int]chan struct{}
	entered chan int
	// canSwitch is the answer to "does SignalK take commands for it".
	canSwitch bool
	refuse    error
	store     *pumpStore
	extraWG   []*pumpController
}

func pumpTestConfig() pumpConfig {
	return pumpConfig{
		ItemID: pumpTestItem, Name: "Macerator port", TankItemID: "tank-1", TankName: "Black water PORT",
		TankID: "blackWater.0", TankSource: pumpTestTank, Switch: pumpTestSource, LimitS: 120,
	}
}

func newTestPumpStore(t *testing.T) *pumpStore {
	t.Helper()
	s, err := newPumpStore(t.TempDir() + "/helmcentral.sqlite")
	if err != nil {
		t.Fatalf("newPumpStore: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func pumpFreshReading(on bool, withCurrent bool, amps float64) pumpSwitchReading {
	return pumpSwitchReading{
		Connected: true, Present: true, On: on, Heard: time.Second, HeardKnown: true,
		HasCurrent: withCurrent, Current: amps,
	}
}

func newPumpRig(t *testing.T) *pumpRig {
	t.Helper()
	r := &pumpRig{
		t: t, mono: 100 * time.Second, wall: pumpTestWall, follow: true, currentOn: 7.8, canSwitch: true,
		reading: map[string]pumpSwitchReading{pumpTestSource: pumpFreshReading(false, true, 0)},
		levels:  map[string]int{pumpTestTank: 45},
		gate:    map[int]chan struct{}{},
		entered: make(chan int, 64),
		cfgs:    []pumpConfig{pumpTestConfig()},
		store:   newTestPumpStore(t),
	}
	r.c = r.newController()
	return r
}

func (r *pumpRig) newController() *pumpController {
	c := newPumpController()
	c.store = r.store
	c.pumps = func() ([]pumpConfig, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return append([]pumpConfig(nil), r.cfgs...), r.cfgErr
	}
	c.read = func(source string) pumpSwitchReading {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.reading[source]
	}
	c.level = func(tank string) (int, bool) {
		r.mu.Lock()
		defer r.mu.Unlock()
		v, ok := r.levels[tank]
		return v, ok
	}
	c.writable = func(string) (bool, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.canSwitch, nil
	}
	c.refuse = func(string, bool) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.refuse
	}
	c.emit = func(e alarmEvent, _ time.Time) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.events = append(r.events, e)
	}
	c.mono = func() time.Duration {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.mono
	}
	c.wall = func() time.Time {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.wall
	}
	c.put = func(ctx context.Context, path string, want bool) switchPutResult {
		r.mu.Lock()
		r.puts = append(r.puts, pumpPut{path: path, want: want, at: r.mono})
		n := len(r.puts)
		gate := r.gate[n]
		res := switchPutResult{Done: true, Status: 200}
		if r.putResult != nil {
			res = r.putResult(n, want)
		}
		r.mu.Unlock()
		select {
		case r.entered <- n:
		default:
		}
		if gate != nil {
			<-gate
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.follow && res.Done && res.Status >= 200 && res.Status < 300 {
			source := strings.TrimSuffix(path, ".state")
			if r.lag > 0 {
				r.pend = append(r.pend, pumpPend{due: r.tickN + r.lag, source: source, on: want})
			} else {
				r.applyFollowLocked(source, want)
			}
		}
		return res
	}
	return c
}

// restart is a new process on the same database and the same boat: the
// monotonic clock starts again, the wall clock carries on.
func (r *pumpRig) restart(down time.Duration) {
	r.t.Helper()
	r.mu.Lock()
	r.mono = 0
	r.wall = r.wall.Add(down)
	r.mu.Unlock()
	r.c = r.newController()
}

type pumpPend struct {
	due    int
	source string
	on     bool
}

func (r *pumpRig) applyFollowLocked(source string, want bool) {
	cur := r.reading[source]
	cur.On = want
	cur.Current = 0
	if want {
		cur.Current = r.currentOn
	}
	r.reading[source] = cur
}

// idle runs n quiet ticks, so a switch has read off for a long while.
func (r *pumpRig) idle(n int) {
	r.t.Helper()
	r.advance(time.Duration(n) * time.Second)
}

func (r *pumpRig) stepNoWait() {
	r.t.Helper()
	r.mu.Lock()
	r.mono += time.Second
	r.wall = r.wall.Add(time.Second)
	r.tickN++
	kept := r.pend[:0]
	for _, p := range r.pend {
		if p.due <= r.tickN {
			r.applyFollowLocked(p.source, p.on)
		} else {
			kept = append(kept, p)
		}
	}
	r.pend = kept
	r.mu.Unlock()
	r.c.step()
}

func (r *pumpRig) step() {
	r.t.Helper()
	r.stepNoWait()
	r.c.wg.Wait()
}

// waitPut blocks until the nth PUT has been sent.
func (r *pumpRig) waitPut(n int) {
	r.t.Helper()
	for got := range r.entered {
		if got >= n {
			return
		}
	}
}

func (r *pumpRig) advanceNoWait(d time.Duration) {
	r.t.Helper()
	for end := r.now() + d; r.now() < end; {
		r.stepNoWait()
	}
}

func (r *pumpRig) advance(d time.Duration) {
	r.t.Helper()
	for end := r.now() + d; r.now() < end; {
		r.step()
	}
}

func (r *pumpRig) now() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.mono
}

func (r *pumpRig) setReading(source string, f func(*pumpSwitchReading)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur := r.reading[source]
	f(&cur)
	r.reading[source] = cur
}

func (r *pumpRig) setOn(on bool) {
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) {
		p.On = on
		p.Current = 0
		if on {
			p.Current = r.currentOn
		}
	})
}

func (r *pumpRig) setStale() {
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Heard = 2 * time.Minute })
}

func (r *pumpRig) setFreshAgain() {
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Heard = time.Second })
}

func (r *pumpRig) putWants() []bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []bool
	for _, p := range r.puts {
		out = append(out, p.want)
	}
	return out
}

func (r *pumpRig) putCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.puts)
}

func (r *pumpRig) view() pumpView {
	r.t.Helper()
	return r.viewOf(pumpTestItem)
}

func (r *pumpRig) viewOf(id string) pumpView {
	r.t.Helper()
	views, errText := r.c.views()
	if errText != "" {
		r.t.Fatalf("views: %s", errText)
	}
	for _, v := range views {
		if v.ItemID == id {
			return v
		}
	}
	r.t.Fatalf("no pump %s in %+v", id, views)
	return pumpView{}
}

func (r *pumpRig) start() (pumpView, int, string) {
	r.t.Helper()
	return r.c.start(pumpTestItem)
}

func (r *pumpRig) stop() (pumpView, int, string) {
	r.t.Helper()
	return r.c.stop(pumpTestItem)
}

// runningPump starts the pump, lets the switch follow, and ticks it into the
// running phase.
func (r *pumpRig) runningPump() {
	r.t.Helper()
	if _, code, msg := r.start(); code != http.StatusAccepted {
		r.t.Fatalf("start: %d %s", code, msg)
	}
	r.c.wg.Wait()
	r.step()
	if v := r.view(); v.State != "on" || v.Run == nil {
		r.t.Fatalf("not running: %+v", v)
	}
}

func (r *pumpRig) alarmEvents(kind string) []alarmEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []alarmEvent
	for _, e := range r.events {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func (r *pumpRig) history() []pumpRunRecord {
	r.t.Helper()
	runs, code := r.c.history(pumpTestItem)
	if code != http.StatusOK {
		r.t.Fatalf("history: %d", code)
	}
	return runs
}

// ----- starting -----

func TestStartSavesTheRunBeforeTheOnePutAndStartsTheLimitClock(t *testing.T) {
	r := newPumpRig(t)
	var savedBeforePut int
	inner := r.c.put
	r.c.put = func(ctx context.Context, path string, want bool) switchPutResult {
		rows, err := r.store.openRuns()
		if err != nil {
			t.Errorf("open runs: %v", err)
		}
		savedBeforePut = len(rows)
		return inner(ctx, path, want)
	}
	view, code, msg := r.start()
	if code != http.StatusAccepted || msg != "" {
		t.Fatalf("start: %d %q", code, msg)
	}
	r.c.wg.Wait()
	if savedBeforePut != 1 {
		t.Fatalf("the run must be saved before the start PUT, saw %d rows", savedBeforePut)
	}
	if view.State != "starting" || view.Run == nil || view.Run.StartedBy != "helmcentral" || view.Run.StopsInS == nil || *view.Run.StopsInS != 120 {
		t.Fatalf("starting view: %+v", view)
	}
	if got := r.putWants(); len(got) != 1 || !got[0] {
		t.Fatalf("one start PUT: %v", got)
	}
	if r.puts[0].path != pumpTestSource+".state" {
		t.Fatalf("PUT path %q", r.puts[0].path)
	}
	r.step()
	v := r.view()
	if v.State != "on" || !v.Pumping || !v.HasCurrent || v.CurrentA == nil || *v.CurrentA != 7.8 || *v.Run.StopsInS != 119 {
		t.Fatalf("running view: %+v", v)
	}
	if v.TankID != "blackWater.0" || v.TankName != "Black water PORT" || v.LimitS != 120 || !v.CanSwitch {
		t.Fatalf("identity: %+v", v)
	}
}

func TestStartThatCannotBeSavedSendsNothing(t *testing.T) {
	r := newPumpRig(t)
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	_, code, msg := r.start()
	if code != http.StatusInternalServerError || msg != "Couldn't save the run, so the pump wasn't started. See Settings > Logs." {
		t.Fatalf("%d %q", code, msg)
	}
	r.c.wg.Wait()
	if r.putCount() != 0 {
		t.Fatalf("no save, no start: %v", r.putWants())
	}
}

func TestStartIsRefusedWhenTheSwitchReadsOnCannotBeReadOrTakesNoCommands(t *testing.T) {
	cases := []struct {
		name  string
		setup func(r *pumpRig)
	}{
		{"reads on", func(r *pumpRig) { r.setOn(true) }},
		{"stale", func(r *pumpRig) { r.setStale() }},
		{"disconnected", func(r *pumpRig) {
			r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Connected = false })
		}},
		{"never published", func(r *pumpRig) {
			r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Present = false })
		}},
		{"takes no commands", func(r *pumpRig) { r.canSwitch = false }},
		{"refused as a generator relay", func(r *pumpRig) { r.refuse = errTestGeneratorRelay }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newPumpRig(t)
			tc.setup(r)
			_, code, msg := r.start()
			r.c.wg.Wait()
			if code != http.StatusConflict || msg == "" || r.putCount() != 0 {
				t.Fatalf("%d %q, puts %v", code, msg, r.putWants())
			}
			if rows, _ := r.store.openRuns(); len(rows) != 0 {
				t.Fatalf("a refused start leaves no run: %+v", rows)
			}
		})
	}
}

var errTestGeneratorRelay = &testError{"the start relay of a generator"}

type testError struct{ s string }

func (e *testError) Error() string { return e.s }

func TestStartOfAnItemThatIsNotAControllablePumpIs404(t *testing.T) {
	r := newPumpRig(t)
	if _, code, _ := r.c.start("nope"); code != http.StatusNotFound {
		t.Fatalf("start: %d", code)
	}
	if _, code, _ := r.c.stop("nope"); code != http.StatusNotFound {
		t.Fatalf("stop: %d", code)
	}
}

func TestTwoSimultaneousStartsSendOnePutWithOneStopTime(t *testing.T) {
	r := newPumpRig(t)
	r.gate[1] = make(chan struct{})
	var wg sync.WaitGroup
	codes := make([]int, 8)
	views := make([]pumpView, 8)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			views[i], codes[i], _ = r.start()
		}(i)
	}
	wg.Wait()
	<-r.entered
	close(r.gate[1])
	r.c.wg.Wait()
	accepted, already := 0, 0
	for i, code := range codes {
		switch code {
		case http.StatusAccepted:
			accepted++
		case http.StatusOK:
			already++
		default:
			t.Fatalf("start %d: %d", i, code)
		}
		if *views[i].Run.StopsInS != 120 {
			t.Fatalf("every caller sees the same stop time: %+v", views[i].Run)
		}
	}
	if accepted != 1 || already != 7 || r.putCount() != 1 {
		t.Fatalf("accepted %d already %d puts %d", accepted, already, r.putCount())
	}
}

func TestAStopPressedWhileAStartIsStillCheckingStopsTheStartGoingOut(t *testing.T) {
	r := newPumpRig(t)
	inCheck := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	r.c.writable = func(string) (bool, error) {
		first := false
		once.Do(func() { first = true })
		if first {
			close(inCheck)
			<-release
		}
		return true, nil
	}
	type answer struct {
		code int
		msg  string
	}
	done := make(chan answer, 1)
	go func() {
		_, code, msg := r.start()
		done <- answer{code, msg}
	}()
	<-inCheck
	if _, code, msg := r.stop(); code != http.StatusOK {
		t.Fatalf("stop with nothing running and the switch off: %d %q", code, msg)
	}
	close(release)
	got := <-done
	r.c.wg.Wait()
	if got.code != http.StatusConflict || got.msg != "Stop was pressed, so the pump wasn't started." {
		t.Fatalf("start after a stop: %d %q", got.code, got.msg)
	}
	if r.putCount() != 0 {
		t.Fatalf("nothing may be sent: %v", r.putWants())
	}
	if rows, _ := r.store.openRuns(); len(rows) != 0 {
		t.Fatalf("no run may be saved: %+v", rows)
	}
}

func TestStartIsNeverRetriedAndALateOnIsStillLimited(t *testing.T) {
	r := newPumpRig(t)
	r.follow = false
	r.putResult = func(n int, want bool) switchPutResult {
		if n == 1 {
			return switchPutResult{Done: true, Status: 504, Message: "no answer from the display"}
		}
		return switchPutResult{Done: true, Status: 200}
	}
	start := r.now()
	if _, code, _ := r.start(); code != http.StatusAccepted {
		t.Fatal(code)
	}
	r.c.wg.Wait()
	r.advance(20 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("a start is never retried: %v", r.putWants())
	}
	v := r.view()
	if v.State != "starting" || v.Message != "Couldn't confirm the start. Check the pump. If it comes on late, Helmcentral will still stop it." || v.MessageTone != "error" {
		t.Fatalf("unconfirmed start: %+v", v)
	}
	r.setOn(true) // twenty seconds late
	r.advance(2 * time.Second)
	if v := r.view(); v.State != "on" || v.Run == nil || v.Run.StopsInS == nil {
		t.Fatalf("a late on is a limited run: %+v", v)
	}
	r.advance(start + 120*time.Second - r.now() - time.Second)
	if r.putCount() != 1 {
		t.Fatalf("not yet at the limit: %v", r.putWants())
	}
	r.advance(time.Second)
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("stopped at the original limit: %v", got)
	}
}

func TestStartThatNeverComesOnClosesAsUnconfirmedAtItsStopTime(t *testing.T) {
	r := newPumpRig(t)
	r.follow = false
	r.putResult = func(int, bool) switchPutResult { return switchPutResult{Done: true, Status: 504} }
	r.start()
	r.c.wg.Wait()
	r.advance(119 * time.Second)
	if v := r.view(); v.State != "starting" {
		t.Fatalf("still waiting: %+v", v)
	}
	// A stop goes out at the limit, so the run closes after its three-second hold.
	r.advance(6 * time.Second)
	if v := r.view(); v.State != "off" || v.Run != nil {
		t.Fatalf("closed: %+v", v)
	}
	runs := r.history()
	if len(runs) != 1 || runs[0].End != "unconfirmed" {
		t.Fatalf("history: %+v", runs)
	}
	if rows, _ := r.store.openRuns(); len(rows) != 0 {
		t.Fatalf("row left: %+v", rows)
	}
}

func TestADefiniteRefusalOfTheStartEndsTheRunWithAnError(t *testing.T) {
	for _, tc := range []struct {
		status int
		want   string
	}{
		{403, "SignalK refused the command. Check the login under Settings > SignalK, and that this switch may be controlled."},
		{401, "SignalK refused the command. Check the login under Settings > SignalK, and that this switch may be controlled."},
		{503, "The switch isn't connected, so the pump wasn't started."},
	} {
		r := newPumpRig(t)
		r.follow = false
		status := tc.status
		r.putResult = func(int, bool) switchPutResult { return switchPutResult{Done: true, Status: status} }
		r.start()
		r.c.wg.Wait()
		v := r.view()
		if v.Run != nil || v.State != "off" || v.Message != tc.want || v.MessageTone != "error" {
			t.Fatalf("%d: %+v", tc.status, v)
		}
		if rows, _ := r.store.openRuns(); len(rows) != 0 {
			t.Fatalf("%d left a run: %+v", tc.status, rows)
		}
		r.advance(10 * time.Second)
		if r.putCount() != 1 {
			t.Fatalf("%d: refused start sends nothing more: %v", tc.status, r.putWants())
		}
	}
}

func TestStartWhileRunningReturnsTheSameRunWithNoSecondCommand(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(5 * time.Second)
	view, code, _ := r.start()
	if code != http.StatusOK || r.putCount() != 1 || *view.Run.StopsInS != 114 {
		t.Fatalf("%d puts %d stops_in %v", code, r.putCount(), *view.Run.StopsInS)
	}
}

// ----- the limit and stopping -----

func TestTheTimeLimitStopsThePumpAndTheRunClosesOnceOffHasHeldThreeSeconds(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(118 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("early stop: %v", r.putWants())
	}
	r.advance(2 * time.Second)
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("stop at the limit: %v", got)
	}
	if v := r.view(); v.State != "stopping" {
		t.Fatalf("stopping: %+v", v)
	}
	r.advance(2 * time.Second)
	if v := r.view(); v.State != "stopping" {
		t.Fatalf("off has not held 3 s: %+v", v)
	}
	r.advance(3 * time.Second)
	v := r.view()
	if v.State != "off" || v.Run != nil || v.StillOn {
		t.Fatalf("closed: %+v", v)
	}
	if v.Message != "Stopped. It reached its time limit, so Helmcentral switched it off." || v.MessageTone != "info" {
		t.Fatalf("message: %q %q", v.Message, v.MessageTone)
	}
	runs := r.history()
	if len(runs) != 1 || runs[0].End != "time_limit" || runs[0].StartedBy != "helmcentral" || runs[0].DurationS < 119 || runs[0].DurationS > 122 {
		t.Fatalf("history: %+v", runs)
	}
	if len(r.alarmEvents(alarmEventRaised)) != 0 {
		t.Fatal("a clean stop raises no alarm")
	}
}

func TestAnOperatorStopSendsOnePutAndASecondStopWhileOffIs200(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(10 * time.Second)
	view, code, _ := r.stop()
	r.c.wg.Wait()
	if code != http.StatusAccepted || view.State != "stopping" {
		t.Fatalf("%d %+v", code, view)
	}
	if _, code, _ := r.stop(); code != http.StatusOK {
		t.Fatalf("a second press while stopping: %d", code)
	}
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 2 {
		t.Fatalf("one stop PUT: %v", got)
	}
	r.advance(5 * time.Second)
	if _, code, _ := r.stop(); code != http.StatusOK {
		t.Fatalf("already off: %d", code)
	}
	r.c.wg.Wait()
	if r.putCount() != 2 {
		t.Fatalf("no command for an off pump: %v", r.putWants())
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "stopped" {
		t.Fatalf("%+v", runs)
	}
}

func TestStopIsNeverBlockedBySwitchSupport(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.canSwitch = false
	if _, code, _ := r.stop(); code != http.StatusAccepted {
		t.Fatalf("stop: %d", code)
	}
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("%v", got)
	}
}

func TestStopPressedWhileTheStartIsUnansweredWaitsForTheAnswerThenStops(t *testing.T) {
	r := newPumpRig(t)
	r.gate[1] = make(chan struct{})
	r.start()
	<-r.entered
	if _, code, _ := r.stop(); code != http.StatusAccepted {
		t.Fatalf("stop: %d", code)
	}
	r.stepNoWait()
	if r.putCount() != 1 {
		t.Fatalf("the stop waits for the start's answer: %v", r.putWants())
	}
	close(r.gate[1])
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("start then stop: %v", got)
	}
}

func TestNoStopRetryBeforeTheAnswerPlusThreeSecondsAndNotOnStaleState(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false // the switch ignores the stop
	r.gate[2] = make(chan struct{})
	r.stop()
	r.waitPut(2)
	r.advanceNoWait(5 * time.Second)
	if r.putCount() != 2 {
		t.Fatalf("no retry while the stop is unanswered: %v", r.putWants())
	}
	r.mu.Lock()
	answerAt := r.mono
	r.mu.Unlock()
	close(r.gate[2])
	r.c.wg.Wait()
	r.advance(2 * time.Second)
	if r.putCount() != 2 {
		t.Fatalf("no retry before the answer plus 3 s: %v at %v answer %v", r.putWants(), r.now(), answerAt)
	}
	r.advance(time.Second)
	if r.putCount() != 3 {
		t.Fatalf("one retry at the answer plus 3 s: %v", r.putWants())
	}

	// Stale readings never justify a retry.
	r2 := newPumpRig(t)
	r2.runningPump()
	r2.follow = false
	r2.stop()
	r2.c.wg.Wait()
	r2.setStale()
	r2.advance(40 * time.Second)
	if r2.putCount() != 2 {
		t.Fatalf("no retry on stale state: %v", r2.putWants())
	}
	r2.setFreshAgain()
	r2.advance(2 * time.Second)
	if r2.putCount() != 2 {
		t.Fatalf("fresh readings must show on for 3 s first: %v", r2.putWants())
	}
	r2.advance(2 * time.Second)
	if r2.putCount() != 3 {
		t.Fatalf("retry after 3 s of fresh on: %v", r2.putWants())
	}
}

func TestStopRetriesOnceBeforeTheAlarmThenEveryThirtySecondsForAsLongAsItReadsOn(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	first := r.now()
	r.advance(3 * time.Second)
	if r.putCount() != 3 {
		t.Fatalf("the first retry at 3 s: %v", r.putWants())
	}
	r.advance(6 * time.Second)
	if len(r.alarmEvents(alarmEventRaised)) != 0 {
		t.Fatalf("no alarm before 10 s: %+v", r.events)
	}
	r.advance(time.Second)
	raised := r.alarmEvents(alarmEventRaised)
	if r.now() != first+10*time.Second || len(raised) != 1 {
		t.Fatalf("alarm 10 s after the first stop: %+v", r.events)
	}
	ev := raised[0]
	if ev.Rule.Label != "Pump Still On" || ev.Status.Message != "Macerator port is still on after Helmcentral told it to stop. Stop it at its own switch." ||
		ev.Status.State != alarmStateAlarm || ev.Status.ItemID != pumpTestItem || ev.Source != alarmSourceRule {
		t.Fatalf("alarm: %+v", ev)
	}
	if v := r.view(); !v.StillOn {
		t.Fatalf("still_on: %+v", v)
	}
	r.advance(22 * time.Second)
	if r.putCount() != 3 {
		t.Fatalf("not again inside 30 s: %v", r.putWants())
	}
	r.advance(time.Second)
	if r.putCount() != 4 {
		t.Fatalf("every 30 s: %v", r.putWants())
	}
	r.advance(30 * time.Second)
	if r.putCount() != 5 {
		t.Fatalf("and again: %v", r.putWants())
	}
	// Off holds for 3 seconds: the alarm clears and the retries stop.
	r.setOn(false)
	r.advance(2 * time.Second)
	if len(r.alarmEvents(alarmEventCleared)) != 0 {
		t.Fatal("off has not held 3 s")
	}
	r.advance(2 * time.Second)
	if len(r.alarmEvents(alarmEventCleared)) != 1 {
		t.Fatalf("cleared: %+v", r.events)
	}
	if v := r.view(); v.StillOn || v.Run != nil || len(r.c.active()) != 0 {
		t.Fatalf("closed: %+v", v)
	}
	r.advance(60 * time.Second)
	if r.putCount() != 5 {
		t.Fatalf("no retry after off: %v", r.putWants())
	}
}

func TestADisplayStopCrossingOursRestartsThePumpAndItIsStoppedAgain(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(10 * time.Second)
	r.stop()
	r.c.wg.Wait() // our stop switches it off
	r.advance(time.Second)
	r.setOn(true) // the display's own stop press toggled it back on
	r.advance(2 * time.Second)
	if v := r.view(); v.State != "stopping" || v.Run == nil {
		t.Fatalf("an on before off held 3 s is our toggle, not a new run: %+v", v)
	}
	if r.putCount() != 2 {
		t.Fatalf("not yet: %v", r.putWants())
	}
	r.advance(2 * time.Second)
	if got := r.putWants(); len(got) != 3 || got[2] {
		t.Fatalf("stopped again after 3 s of fresh on: %v", got)
	}
	r.advance(6 * time.Second)
	if v := r.view(); v.State != "off" || v.Run != nil {
		t.Fatalf("closed: %+v", v)
	}
}

func TestOffForOneSecondThenOnDoesNotCloseARunningRun(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.setOn(false)
	r.step()
	r.setOn(true)
	r.advance(6 * time.Second)
	if v := r.view(); v.Run == nil || v.State != "on" {
		t.Fatalf("closed by a blip: %+v", v)
	}
	if len(r.history()) != 0 {
		t.Fatal("no history for an open run")
	}
}

func TestOffForThreeSecondsMeansItWasStoppedAtTheSwitch(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(10 * time.Second)
	r.setOn(false)
	r.advance(2 * time.Second)
	if v := r.view(); v.Run == nil {
		t.Fatalf("3 s not yet: %+v", v)
	}
	r.advance(2 * time.Second)
	if v := r.view(); v.Run != nil || v.State != "off" {
		t.Fatalf("closed: %+v", v)
	}
	runs := r.history()
	if len(runs) != 1 || runs[0].End != "switch" || runs[0].StartedBy != "helmcentral" {
		t.Fatalf("history: %+v", runs)
	}
	if r.putCount() != 1 {
		t.Fatalf("nothing to stop: %v", r.putWants())
	}
}

// ----- no current -----

func TestNoCurrentForEightSecondsOnAPumpThatNeverDrewIsDidntStart(t *testing.T) {
	r := newPumpRig(t)
	r.currentOn = 0
	r.start()
	r.c.wg.Wait()
	r.step() // on is read here; the eight seconds start now
	r.advance(6 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("not at 7 s: %v", r.putWants())
	}
	r.advance(time.Second)
	if r.putCount() != 1 {
		t.Fatalf("not at 7 s: %v", r.putWants())
	}
	r.advance(time.Second)
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("stopped at 8 s: %v", got)
	}
	r.advance(5 * time.Second)
	v := r.view()
	want := "Didn't start. The switch came on but the pump drew no current, so Helmcentral switched it off. The tank may be too low to pump."
	if v.Message != want || v.MessageTone != "error" || v.Run != nil {
		t.Fatalf("%+v", v)
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "no_current" {
		t.Fatalf("%+v", runs)
	}
}

func TestACurrentThatStopsForEightSecondsSwitchesThePumpOffWithAnInfoMessage(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(10 * time.Second)
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Current = 0 }) // the tank ran dry
	r.advance(8 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("not at 7 s: %v", r.putWants())
	}
	if v := r.view(); v.Pumping || v.State != "on" {
		t.Fatalf("on but not pumping: %+v", v)
	}
	r.advance(time.Second)
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("stopped: %v", got)
	}
	r.advance(5 * time.Second)
	v := r.view()
	if v.Message != "Stopped. The pump stopped drawing current, so Helmcentral switched it off." || v.MessageTone != "info" {
		t.Fatalf("%q %q", v.Message, v.MessageTone)
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "no_current" {
		t.Fatalf("%+v", runs)
	}
}

func TestStaleCurrentNeverCountsTowardsNoCurrent(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Current = 0; p.Heard = 2 * time.Minute })
	r.advance(60 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("a stale reading is not evidence: %v", r.putWants())
	}
	if v := r.view(); v.State != "unknown" || v.Pumping || v.CurrentA != nil {
		t.Fatalf("%+v", v)
	}
}

func TestASwitchWithNoCurrentReadingHasNoAutoOffAndNeverShowsPumping(t *testing.T) {
	r := newPumpRig(t)
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.HasCurrent = false })
	r.currentOn = 0
	r.runningPump()
	r.advance(60 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("no current leaf, no no-current stop: %v", r.putWants())
	}
	v := r.view()
	if v.State != "on" || v.Pumping || v.HasCurrent || v.CurrentA != nil {
		t.Fatalf("%+v", v)
	}
	r.advance(60 * time.Second)
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("the time limit still stops it: %v", got)
	}
}

// ----- a run begun at the switch -----

func TestARunBegunAtTheSwitchIsNeverLimitedNorSwitchedOffByUs(t *testing.T) {
	r := newPumpRig(t)
	r.step() // off seen
	r.setOn(true)
	r.step()
	v := r.view()
	if v.State != "on" || v.Run == nil || v.Run.StartedBy != "switch" || v.Run.StopsInS != nil || v.Run.ElapsedS == nil {
		t.Fatalf("%+v", v)
	}
	r.advance(15 * time.Minute)
	if r.putCount() != 0 {
		t.Fatalf("never touched: %v", r.putWants())
	}
	if rows, _ := r.store.openRuns(); len(rows) != 0 {
		t.Fatalf("no row for a run we don't limit: %+v", rows)
	}
	// A start is refused, a stop works.
	if _, code, _ := r.start(); code != http.StatusConflict {
		t.Fatalf("start: %d", code)
	}
	if _, code, _ := r.stop(); code != http.StatusAccepted {
		t.Fatalf("stop: %d", code)
	}
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 1 || got[0] {
		t.Fatalf("one stop: %v", got)
	}
	r.advance(6 * time.Second)
	if v := r.view(); v.Run != nil || v.State != "off" {
		t.Fatalf("%+v", v)
	}
	runs := r.history()
	if len(runs) != 1 || runs[0].StartedBy != "switch" || runs[0].End != "stopped" {
		t.Fatalf("%+v", runs)
	}
}

func TestARunBegunAtTheSwitchThatDrewNoCurrentIsNotRecorded(t *testing.T) {
	r := newPumpRig(t)
	r.currentOn = 0
	r.step()
	r.setOn(true)
	r.advance(20 * time.Second)
	r.setOn(false)
	r.advance(6 * time.Second)
	if runs := r.history(); len(runs) != 0 {
		t.Fatalf("%+v", runs)
	}
}

func TestARunBegunAtTheSwitchIsRecordedWhenItDrewCurrentAndEndsAtSwitch(t *testing.T) {
	r := newPumpRig(t)
	r.step()
	r.setOn(true)
	r.advance(20 * time.Second)
	r.setOn(false)
	r.advance(6 * time.Second)
	runs := r.history()
	if len(runs) != 1 || runs[0].StartedBy != "switch" || runs[0].End != "switch" || runs[0].DurationS < 18 || runs[0].DurationS > 22 {
		t.Fatalf("%+v", runs)
	}
}

func TestAPumpAlreadyOnWhenHelmcentralFirstLooksIsNotRecorded(t *testing.T) {
	r := newPumpRig(t)
	r.setOn(true)
	r.step()
	if v := r.view(); v.Run == nil || v.Run.ElapsedS != nil {
		t.Fatalf("a start we did not see has no elapsed time: %+v", v)
	}
	r.advance(10 * time.Second)
	r.setOn(false)
	r.advance(6 * time.Second)
	if runs := r.history(); len(runs) != 0 {
		t.Fatalf("%+v", runs)
	}
}

// ----- the stream and the network -----

func TestADroppedStreamRaisesTheMayStillBeOnAlarmAndItClearsOnceOffIsRead(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Connected = false })
	r.advance(10 * time.Second)
	raised := r.alarmEvents(alarmEventRaised)
	if len(raised) != 1 || raised[0].Rule.Label != "Pump May Still Be On" ||
		raised[0].Status.Message != "Helmcentral can't read Macerator port's switch after telling it to stop. Check it at its own switch." {
		t.Fatalf("%+v", r.events)
	}
	if v := r.view(); !v.StillOn || v.State != "stopping" {
		t.Fatalf("%+v", v)
	}
	// The stream returns and the switch reads off.
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Connected = true; p.On = false; p.Current = 0 })
	r.advance(2 * time.Second)
	if len(r.alarmEvents(alarmEventCleared)) != 0 {
		t.Fatal("not until off holds 3 s")
	}
	r.advance(2 * time.Second)
	if len(r.alarmEvents(alarmEventCleared)) != 1 || r.view().StillOn {
		t.Fatalf("%+v", r.events)
	}
}

func TestOffIsConfirmedByThreeSecondsOfFreshOffAfterTheAnswerEvenFromAQuietPublisher(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	// A switch that publishes only on change sent its off before SignalK
	// finished the request, and says nothing more.
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.On = false; p.Current = 0; p.Heard = 30 * time.Second })
	r.advance(2 * time.Second)
	if v := r.view(); v.Run == nil {
		t.Fatalf("off has not held 3 s after the answer: %+v", v)
	}
	r.advance(2 * time.Second)
	if v := r.view(); v.Run != nil || v.StillOn {
		t.Fatalf("%+v", v)
	}
	r.advance(30 * time.Second)
	if len(r.alarmEvents(alarmEventRaised)) != 0 {
		t.Fatalf("a good stop raises no alarm: %+v", r.events)
	}
}

func TestAStopThatCannotBeAnsweredStillOutlastsTheReadingAndTheAlarmNamesBothPumps(t *testing.T) {
	r := newPumpRig(t)
	second := pumpTestConfig()
	second.ItemID, second.Name, second.Switch, second.TankSource, second.TankID = pumpTestItem2, "Macerator starboard", pumpTestSrc2, pumpTestTank2, "blackWater.1"
	r.cfgs = append(r.cfgs, second)
	r.reading[pumpTestSrc2] = pumpFreshReading(false, true, 0)
	r.levels[pumpTestTank2] = 50
	r.follow = false
	r.start()
	r.c.wg.Wait()
	r.c.start(pumpTestItem2)
	r.c.wg.Wait()
	r.setOn(true)
	r.setReading(pumpTestSrc2, func(p *pumpSwitchReading) { p.On = true; p.Current = 7 })
	r.step()
	r.stop()
	r.c.stop(pumpTestItem2)
	r.c.wg.Wait()
	r.advance(10 * time.Second)
	raised := r.alarmEvents(alarmEventRaised)
	if len(raised) != 2 {
		t.Fatalf("%+v", r.events)
	}
	titles := map[string]bool{}
	for _, e := range raised {
		titles[e.Rule.Label] = true
	}
	if !titles["Macerator port Still On"] || !titles["Macerator starboard Still On"] {
		t.Fatalf("with both pumps alarming the title uses the item's name: %v", titles)
	}
	if raised[0].Rule.ID == raised[1].Rule.ID || raised[0].Rule.Path == raised[1].Rule.Path {
		t.Fatalf("one alarm per pump: %+v", raised)
	}
}

func TestBothPumpsRunIndependently(t *testing.T) {
	r := newPumpRig(t)
	second := pumpTestConfig()
	second.ItemID, second.Name, second.Switch, second.TankSource, second.TankID, second.LimitS = pumpTestItem2, "Macerator starboard", pumpTestSrc2, pumpTestTank2, "blackWater.1", 30
	r.cfgs = append(r.cfgs, second)
	r.reading[pumpTestSrc2] = pumpFreshReading(false, true, 0)
	r.start()
	r.c.start(pumpTestItem2)
	r.c.wg.Wait()
	r.step()
	if a, b := r.viewOf(pumpTestItem), r.viewOf(pumpTestItem2); a.State != "on" || b.State != "on" || *b.Run.StopsInS != 29 || *a.Run.StopsInS != 119 {
		t.Fatalf("%+v %+v", a, b)
	}
	r.advance(29 * time.Second)
	if got := r.puts[len(r.puts)-1]; got.want || got.path != pumpTestSrc2+".state" {
		t.Fatalf("the short limit stops the second pump alone: %+v", r.puts)
	}
	if v := r.viewOf(pumpTestItem); v.State != "on" || v.Run == nil {
		t.Fatalf("the first carries on: %+v", v)
	}
	r.c.stop(pumpTestItem2) // already stopping: no second command
	r.c.wg.Wait()
	r.advance(90 * time.Second)
	if v := r.viewOf(pumpTestItem); v.State == "on" {
		t.Fatalf("limit reached for the first too: %+v", v)
	}
}

func TestTheStopGoesToTheOriginalSwitchWhenTheItemIsDeletedOrMovedMidRun(t *testing.T) {
	for _, name := range []string{"deleted", "switch moved"} {
		t.Run(name, func(t *testing.T) {
			r := newPumpRig(t)
			r.runningPump()
			if name == "deleted" {
				r.cfgs = nil
			} else {
				r.cfgs[0].Switch = "electrical.switches.somewhere-else"
				r.reading["electrical.switches.somewhere-else"] = pumpFreshReading(false, true, 0)
			}
			r.advance(125 * time.Second)
			got := r.puts[len(r.puts)-1]
			if got.want || got.path != pumpTestSource+".state" {
				t.Fatalf("the row holds the path, so the stop still happens there: %+v", r.puts)
			}
			r.advance(5 * time.Second)
			if rows, _ := r.store.openRuns(); len(rows) != 0 {
				t.Fatalf("%+v", rows)
			}
		})
	}
}

func TestAPumpWhoseItemsCannotBeListedIsReportedAndItsRunIsStillStopped(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.cfgErr = &testError{"could not read the equipment items"}
	if _, errText := r.c.views(); errText == "" {
		t.Fatal("the stream says why the pumps can't be listed")
	}
	r.advance(125 * time.Second)
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("%v", got)
	}
}

// ----- the clocks -----

func TestTheLimitRunsOnTheMonotonicClockNotTheWallClock(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(30 * time.Second)
	r.mu.Lock()
	r.wall = r.wall.Add(6 * time.Hour)
	r.mu.Unlock()
	r.advance(30 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("a wall clock jump forward must not stop the pump early: %v", r.putWants())
	}
	r.mu.Lock()
	r.wall = r.wall.Add(-12 * time.Hour)
	r.mu.Unlock()
	r.advance(50 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("a wall clock jump back must not extend the limit: %v at %v", r.putWants(), r.now())
	}
	r.advance(8 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("not yet: %v", r.putWants())
	}
	r.advance(time.Second)
	if r.putCount() != 2 {
		t.Fatalf("stopped at 120 s of monotonic time: %v", r.putWants())
	}
}

// ----- restarts -----

func TestARestartKeepsTheOriginalStopTime(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(40 * time.Second) // 41 s into the run
	r.restart(20 * time.Second) // down for 20 s: 61 s in
	r.step()
	if v := r.view(); v.State != "on" || v.Run == nil || v.Run.StartedBy != "helmcentral" {
		t.Fatalf("%+v", v)
	}
	if r.putCount() != 1 {
		t.Fatalf("%v", r.putWants())
	}
	stops := *r.view().Run.StopsInS
	if stops < 56 || stops > 60 {
		t.Fatalf("about 59 s left, got %d", stops)
	}
	r.advance(time.Duration(stops-1) * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("early: %v", r.putWants())
	}
	r.advance(2 * time.Second)
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("%v", got)
	}
}

func TestARestartAfterTheLimitStopsTheRunAtOnce(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.restart(5 * time.Minute)
	r.step()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("stopped on the first step: %v", got)
	}
}

func TestAWallClockEarlierThanTheStartCountsAsPassed(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.restart(-3 * time.Hour)
	r.step()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("stopped at once: %v", got)
	}
}

func TestARestartDuringAnUnansweredStartStillLimitsALateOn(t *testing.T) {
	r := newPumpRig(t)
	r.gate[1] = make(chan struct{})
	old := r.c
	r.start()
	<-r.entered
	r.restart(5 * time.Second) // the old process never heard the answer
	r.step()
	if v := r.view(); v.State != "starting" || v.Run == nil {
		t.Fatalf("%+v", v)
	}
	r.setOn(true)
	r.advance(2 * time.Second)
	if v := r.view(); v.State != "on" || v.Run == nil || v.Run.StopsInS == nil {
		t.Fatalf("%+v", v)
	}
	r.advance(125 * time.Second)
	if got := r.putWants(); got[len(got)-1] {
		t.Fatalf("stopped at its original time: %v", got)
	}
	close(r.gate[1])
	old.wg.Wait()
}

func TestARestartDuringStoppingKeepsRetryingAndTheAlarmSurvives(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.advance(2 * time.Second)
	r.restart(30 * time.Second) // more than 10 s since the first stop
	r.step()
	if len(r.alarmEvents(alarmEventRaised)) != 0 {
		t.Fatalf("a restarted process gets 10 s before it raises: %+v", r.events)
	}
	before := r.putCount()
	r.advance(4 * time.Second)
	if r.putCount() != before+1 {
		t.Fatalf("still on for 3 s: it is stopped again: %v", r.putWants())
	}
	r.advance(7 * time.Second)
	raised := r.alarmEvents(alarmEventRaised)
	if len(raised) != 1 || raised[0].Rule.Label != "Pump Still On" {
		t.Fatalf("the alarm is raised for a pump still on: %+v", r.events)
	}
}

func TestARestartDuringStoppingWithThePumpOffRaisesNoAlarm(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.advance(2 * time.Second)
	r.setOn(false)
	r.restart(30 * time.Second)
	r.advance(30 * time.Second)
	if len(r.alarmEvents(alarmEventRaised)) != 0 {
		t.Fatalf("%+v", r.events)
	}
	if v := r.view(); v.Run != nil || v.State != "off" {
		t.Fatalf("%+v", v)
	}
}

func TestARestartDuringStoppingWithTheStreamDownRaisesTheMayStillBeOnAlarm(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.restart(30 * time.Second)
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Connected = false })
	r.advance(12 * time.Second)
	raised := r.alarmEvents(alarmEventRaised)
	if len(raised) != 1 || raised[0].Rule.Label != "Pump May Still Be On" {
		t.Fatalf("%+v", r.events)
	}
}

// ----- tank levels and history -----

func TestHistoryHoldsTheLevelBeforeAndTheLevelTwentySecondsAfterOff(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.stop()
	r.c.wg.Wait()
	r.mu.Lock()
	r.levels[pumpTestTank] = 20 // the level lags the pump
	r.mu.Unlock()
	r.advance(10 * time.Second)
	runs := r.history()
	if len(runs) != 1 || runs[0].LevelBefore == nil || *runs[0].LevelBefore != 45 || runs[0].LevelAfter != nil {
		t.Fatalf("the level after is not read yet: %+v", runs)
	}
	r.mu.Lock()
	r.levels[pumpTestTank] = 12
	r.mu.Unlock()
	r.advance(15 * time.Second)
	runs = r.history()
	if runs[0].LevelAfter == nil || *runs[0].LevelAfter != 12 {
		t.Fatalf("%+v", runs[0])
	}
}

func TestAMissingTankLevelStillStartsAndLeavesTheLevelsNull(t *testing.T) {
	r := newPumpRig(t)
	r.levels = map[string]int{}
	r.runningPump()
	r.stop()
	r.c.wg.Wait()
	r.advance(30 * time.Second)
	runs := r.history()
	if len(runs) != 1 || runs[0].LevelBefore != nil || runs[0].LevelAfter != nil {
		t.Fatalf("%+v", runs)
	}
}

func TestHistoryKeepsEveryRunAndListsTheLatestTwentyNewestFirst(t *testing.T) {
	r := newPumpRig(t)
	for i := 0; i < 25; i++ {
		if _, err := insertPumpRun(r.store.db, pumpRunRow{
			ItemID: pumpTestItem, StartedAt: pumpTestWall.Add(time.Duration(i) * time.Minute), DurationS: i,
			StartedBy: "helmcentral", End: "stopped",
		}); err != nil {
			t.Fatal(err)
		}
	}
	runs := r.history()
	if len(runs) != 20 || runs[0].DurationS != 24 || runs[19].DurationS != 5 {
		t.Fatalf("%d runs, first %+v last %+v", len(runs), runs[0], runs[len(runs)-1])
	}
	if n, _ := r.store.countRuns(pumpTestItem); n != 25 {
		t.Fatalf("all runs are kept: %d", n)
	}
}

func TestHistoryOfAnItemWithNeitherAPumpNorRunsIs404(t *testing.T) {
	r := newPumpRig(t)
	if _, code := r.c.history("nope"); code != http.StatusNotFound {
		t.Fatalf("%d", code)
	}
}

// ----- the loop -----

func TestTheLoopStopsCleanlyWhenItsContextEndsWithNoPutLeftRunning(t *testing.T) {
	r := newPumpRig(t)
	r.mu.Lock()
	r.mono = 0
	r.mu.Unlock()
	r.c.mono = func() time.Duration { return time.Duration(time.Now().UnixNano()) }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.c.loop(ctx, 5*time.Millisecond); close(done) }()
	r.start()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not return after its context ended")
	}
	r.c.wg.Wait()
}

func TestAPutThatBlocksNeverBlocksTheStep(t *testing.T) {
	r := newPumpRig(t)
	r.gate[1] = make(chan struct{})
	r.start()
	<-r.entered
	done := make(chan struct{})
	go func() {
		r.mu.Lock()
		r.mono += time.Second
		r.mu.Unlock()
		r.c.step()
		_ = r.c.active()
		_, _ = r.c.views()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a step waited on an unanswered PUT")
	}
	close(r.gate[1])
	r.c.wg.Wait()
}
