package main

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// The heater is not left running on a switch Helmcentral has stopped managing:
// an upgrade that drops the stored relay path, deleting the heater item, and
// giving the heater another switch (ADR 0311).

type leftOnPuts struct {
	mu   sync.Mutex
	list []string
	err  error
	// follow, when set, is what a switch that obeys does with an accepted write.
	follow func(path string, want bool)
}

func (p *leftOnPuts) record(path string, want bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	word := "off"
	if want {
		word = "on"
	}
	p.list = append(p.list, path+" "+word)
	if p.err == nil && p.follow != nil {
		p.follow(path, want)
	}
	return p.err
}

func (p *leftOnPuts) all() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.list...)
}

func newLeftOnRig(t *testing.T) (*hwRig, *leftOnPuts) {
	t.Helper()
	r := newHWRig(t)
	puts := &leftOnPuts{}
	puts.follow = func(path string, want bool) {
		if path == hwTestRelay {
			r.setRelay(want)
		}
	}
	r.c.put = puts.record
	return r, puts
}

const hwOtherRelay = "electrical.switches.gx.gxInternalRelay1.state"

// letGoWhileOn arranges a heater that is on and then given switch to (empty
// for none). The next tick is the one that lets the old switch go.
func letGoWhileOn(r *hwRig, to string) {
	r.setRelay(true)
	r.tick()
	r.wiring.RelayPath = to
}

// The answer to an Off that was sent for an older request, one the switch was
// dropped from or let go of again since, is not the current request's answer.
func TestAnOffAnsweringForADroppedAndQueuedAgainSwitchIsIgnored(t *testing.T) {
	r, _ := newLeftOnRig(t)
	c := r.c
	now := r.now
	c.mu.Lock()
	c.queueOffLocked(hwTestRelay, now)
	old := c.pendingOff[hwTestRelay]
	delete(c.pendingOff, hwTestRelay) // the heater used it again
	c.queueOffLocked(hwTestRelay, now)
	fresh := c.pendingOff[hwTestRelay]
	c.wg.Add(1)
	c.mu.Unlock()
	if old == fresh {
		t.Fatal("a switch let go of again has its own state")
	}
	c.doOff(hwTestRelay, old) // the older request answers: accepted
	c.mu.Lock()
	defer c.mu.Unlock()
	if !fresh.accepted.IsZero() || fresh.everAccepted || fresh.failed != "" {
		t.Fatalf("the older Off's answer must not touch the new request: %+v", fresh)
	}
}

func TestUpgradeSwitchesOffAHeaterLeftOnByTheOldPath(t *testing.T) {
	r, puts := newLeftOnRig(t)
	saved, err := r.c.store.loadState()
	if err != nil {
		t.Fatal(err)
	}
	saved.WriteWant, saved.WriteAt = true, hwNoon.Add(-time.Hour).Unix()
	if err := r.c.store.saveState(saved); err != nil {
		t.Fatal(err)
	}
	// After the upgrade the role holds no heater, and the old path is only remembered.
	r.setRelay(true)
	r.wiring.RelayPath, r.wiring.LegacyRelayPath = "", hwTestRelay
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("the old relay must be switched off once: %v", got)
	}
}

func TestUpgradeLeavesAnOffHeaterAlone(t *testing.T) {
	r, puts := newLeftOnRig(t)
	r.wiring.RelayPath, r.wiring.LegacyRelayPath = "", hwTestRelay
	r.tick()
	if got := puts.all(); len(got) != 0 {
		t.Fatalf("the last command was not On, so nothing is sent: %v", got)
	}
}

func TestDeletingTheHeaterWhileOnSwitchesItOff(t *testing.T) {
	r, puts := newLeftOnRig(t)
	letGoWhileOn(r, "")
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("puts: %v", got)
	}
}

func TestMovingTheHeaterToAnotherSwitchWhileOnSwitchesTheOldOneOff(t *testing.T) {
	r, puts := newLeftOnRig(t)
	letGoWhileOn(r, hwOtherRelay)
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("the old switch goes off, the new one is not written: %v", got)
	}
}

// A relay that looked off still gets its one Off: the reading may be stale or
// an On may be on its way, and one extra Off to an off relay costs nothing.
func TestChangingTheSwitchOfAnOffHeaterStillSendsOneOff(t *testing.T) {
	r, puts := newLeftOnRig(t)
	r.tick()
	r.wiring.RelayPath = ""
	r.advance(5 * time.Second)
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("puts: %v", got)
	}
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("an accepted Off and a reading of off end the wait: %v", pending)
	}
}

// A restart before an Off was accepted forgets nothing it needs: a reading of
// off proves nothing, because an On may have landed meanwhile, so an Off goes
// out first and only then does the switch leave the list.
func TestARestartBeforeAnOffWasAcceptedSendsAnOffEvenIfTheSwitchReadsOff(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.err = errors.New("SignalK is not answering")
	letGoWhileOn(r, "")
	r.tick()
	r.tick()
	if len(puts.all()) != 1 {
		t.Fatalf("one failed try so far: %v", puts.all())
	}
	r.c = restart(r)
	puts.mu.Lock()
	puts.err = nil
	puts.mu.Unlock()
	r.setRelay(false)
	r.tick()
	if got := puts.all(); len(got) != 2 || got[1] != hwTestRelay+" off" {
		t.Fatalf("a reading of off before any accepted Off must not drop the switch: %v", got)
	}
	r.tick()
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("an accepted Off and a reading of off end the wait: %v", pending)
	}
}

// A heater that was off and whose On was refused leaves nothing running: when
// its Off is refused too, the switch reads off, so there is nothing to alarm.
func TestARefusedOnThenARefusedOffWithTheSwitchReadingOffRaisesNoAlarm(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.err = errors.New("status 403")
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick() // the On is refused
	r.wiring.RelayPath = ""
	var events []alarmEvent
	for i := 0; i < 4; i++ {
		events = append(events, r.tick()...)
	}
	if got := puts.all(); len(got) < 2 || got[len(got)-1] != hwTestRelay+" off" {
		t.Fatalf("the let-go switch still gets an Off: %v", got)
	}
	if hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") {
		t.Fatalf("the switch reads off, so it is not still on: %+v", events)
	}
}

// Switched on by hand and then unreadable: nothing says it is off, so it is
// sent an Off, and the alarm rises if that can't be confirmed.
func TestAnOnByHandWithNoReadingGetsAnOffAndAnAlarmIfItCannotBeConfirmed(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.follow = nil
	r.setRelay(true)
	r.tick()
	r.mu.Lock()
	delete(r.samples, hwTestRelay)
	r.mu.Unlock()
	r.wiring.RelayPath = ""
	var events []alarmEvent
	events = append(events, r.tick()...)
	events = append(events, r.advance(hotWaterEchoTimeout+5*time.Second)...)
	if got := puts.all(); len(got) == 0 || got[0] != hwTestRelay+" off" {
		t.Fatalf("an Off goes out: %v", got)
	}
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") {
		t.Fatalf("the Off can't be confirmed, so the alarm rises: %+v", events)
	}
}

// The heater moves A, B, A, B. The second let-go of A is a new request: the Off
// accepted the first time says nothing about what the switch did since.
func TestAHeaterMovedAwayBackAndAwayAgainNeedsANewOff(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.follow = nil
	letGoWhileOn(r, hwOtherRelay)
	r.tick() // A is let go: Off accepted, but the switch stays on
	r.setRelay(false)
	r.wiring.RelayPath = hwTestRelay
	r.tick() // A is the heater's again
	r.wiring.RelayPath = hwOtherRelay
	r.tick()
	r.tick()
	var offs int
	for _, p := range puts.all() {
		if p == hwTestRelay+" off" {
			offs++
		}
	}
	if offs != 2 {
		t.Fatalf("the second let-go sends its own Off: %v", puts.all())
	}
}

// restart is a new controller over the same store, as after a backend restart.
func restart(r *hwRig) *hotWaterController {
	old := r.c
	return &hotWaterController{
		now:   old.now,
		store: old.store, read: old.read, wiring: old.wiring, writable: old.writable, put: old.put,
		nameOf: old.nameOf, location: old.location,
		problemSince: map[string]time.Time{}, raised: map[string]hwProblem{}, raisedAt: map[string]time.Time{}, owned: map[string]bool{},
	}
}

func TestAFailedSwitchOffIsKeptAcrossARestartUntilItSucceeds(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.err = errors.New("SignalK is not answering")
	letGoWhileOn(r, "")
	r.tick()
	r.tick()
	r.tick()
	if len(r.c.active()) != 1 {
		t.Fatalf("no alarm while the Off fails: %+v", r.c.active())
	}
	pending, err := r.c.store.loadPendingOff()
	if err != nil || len(pending) != 1 || pending[0] != hwTestRelay {
		t.Fatalf("the failed Off is kept in the store: %v %v", pending, err)
	}
	failedTries := len(puts.all())
	if failedTries != 1 {
		t.Fatalf("the first try is at once and the next waits out the backoff: %v", puts.all())
	}
	r.advance(hotWaterWriteBackoffFirst + time.Second)
	if len(puts.all()) != 2 {
		t.Fatalf("the second try follows the first backoff: %v", puts.all())
	}
	failedTries = len(puts.all())

	// Restart: the new controller knows nothing but the store, and tries at once.
	r.c = restart(r)
	events := append(r.tick(), r.tick()...)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") || len(r.c.active()) != 1 {
		t.Fatalf("the alarm is not up again after the restart while the Off is unconfirmed: %+v", events)
	}
	if len(puts.all()) != failedTries+1 {
		t.Fatalf("the restarted controller did not try the Off at once: %v", puts.all())
	}

	// SignalK answers: the Off succeeds, the pending record and the alarm go.
	puts.mu.Lock()
	puts.err = nil
	puts.mu.Unlock()
	events = r.advance(hotWaterWriteBackoffFirst + 5*time.Second)
	if !hasAlarm(events, alarmEventCleared, "Hot Water Heater May Still Be On") {
		t.Fatalf("the alarm did not clear: %+v", events)
	}
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("pending after success: %v", pending)
	}
	if len(r.c.active()) != 0 {
		t.Fatalf("still raised: %+v", r.c.active())
	}
	sent := len(puts.all())
	r.tick()
	if len(puts.all()) != sent {
		t.Fatal("kept sending Off after it succeeded")
	}
}

func TestAPendingOffEndsWhenTheSwitchReadsOffOrIsTheHeaterAgain(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.err = errors.New("down")
	letGoWhileOn(r, "")
	r.tick()
	r.tick()
	r.setRelay(false) // someone switched it off by hand
	r.tick()
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 1 {
		t.Fatalf("a reading of off alone does not end the wait: no Off was accepted: %v", pending)
	}
	if len(r.c.active()) != 0 {
		t.Fatalf("no alarm while the switch reads off: %+v", r.c.active())
	}
	puts.mu.Lock()
	puts.err = nil
	puts.mu.Unlock()
	r.advance(hotWaterWriteBackoffFirst + 5*time.Second)
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("an accepted Off and a reading of off end the wait: %v", pending)
	}

	r2, puts2 := newLeftOnRig(t)
	puts2.err = errors.New("down")
	letGoWhileOn(r2, hwOtherRelay)
	r2.tick()
	r2.wiring.RelayPath = hwTestRelay // chosen as the heater again
	r2.tick()
	// The switch it came back to is not pending; the one it left now is.
	if pending, _ := r2.c.store.loadPendingOff(); len(pending) != 1 || pending[0] != hwOtherRelay {
		t.Fatalf("the heater's own switch is not pending: %v", pending)
	}
}

func TestAFailedSwitchOffRaisesAnAlarmNamingTheOldSwitch(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.err = errors.New("SignalK is not answering")
	letGoWhileOn(r, "")
	var events []alarmEvent
	events = append(events, r.tick()...)
	events = append(events, r.tick()...)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") {
		t.Fatalf("no alarm raised: %+v", events)
	}
	var body string
	for _, a := range r.c.active() {
		body = a.Message
	}
	if !strings.Contains(body, "gx.gxInternalRelay2") || !strings.Contains(body, "may still be on") {
		t.Fatalf("the alarm names the old switch and says it may be on: %q", body)
	}
}

// A 202 from SignalK says the command is pending, not that the switch moved.
func TestAnAcceptedOffIsFollowedUntilTheSwitchReadsOff(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.follow = nil // the switch is slow: it takes the command and stays on
	letGoWhileOn(r, "")
	r.tick()
	events := r.advance(hotWaterEchoTimeout - 5*time.Second)
	if len(puts.all()) != 1 {
		t.Fatalf("an accepted Off is not sent again while it is awaited: %v", puts.all())
	}
	if hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") {
		t.Fatal("alarm raised before the switch had time to follow")
	}
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 1 {
		t.Fatalf("an accepted Off is not yet confirmed: %v", pending)
	}
	events = r.advance(10 * time.Second)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") {
		t.Fatalf("the switch never read off, so the alarm is raised: %+v", events)
	}
	r.advance(hotWaterWriteBackoffFirst + time.Second)
	if len(puts.all()) != 2 {
		t.Fatalf("after the failure it tries again with backoff: %v", puts.all())
	}
	r.setRelay(false)
	events = r.advance(3 * time.Second)
	if !hasAlarm(events, alarmEventCleared, "Hot Water Heater May Still Be On") || len(r.c.active()) != 0 {
		t.Fatalf("the alarm clears once the switch reads off: %+v", events)
	}
}

func TestAnUnreadableSwitchAfterAnAcceptedOffIsAFailureNotASuccess(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.follow = nil
	letGoWhileOn(r, "")
	r.tick()
	r.mu.Lock()
	delete(r.samples, hwTestRelay)
	r.mu.Unlock()
	events := r.advance(hotWaterEchoTimeout + 2*time.Second)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") {
		t.Fatalf("an Off that can't be seen is not confirmed: %+v", events)
	}
}

func TestEachPendingSwitchOffBacksOffWithDoubling(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.err = errors.New("down")
	letGoWhileOn(r, "")
	r.advance(20 * time.Second)
	if len(puts.all()) != 1 {
		t.Fatalf("no retry inside the first backoff: %v", puts.all())
	}
	r.advance(15 * time.Second)
	if len(puts.all()) != 2 {
		t.Fatalf("one retry after the first backoff: %v", puts.all())
	}
	r.advance(hotWaterWriteBackoffFirst + 5*time.Second)
	if len(puts.all()) != 2 {
		t.Fatalf("the second backoff is longer: %v", puts.all())
	}
	r.advance(hotWaterWriteBackoffFirst)
	if len(puts.all()) != 3 {
		t.Fatalf("a third try after 60 s: %v", puts.all())
	}
}

// putGate is a fake switch that holds an On until released.
type putGate struct {
	mu      sync.Mutex
	list    []string
	release chan struct{}
	onErr   error
}

func (g *putGate) put(path string, want bool) error {
	word := "off"
	if want {
		word = "on"
		<-g.release
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.list = append(g.list, path+" "+word)
	if want {
		return g.onErr
	}
	return nil
}

func (g *putGate) all() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.list...)
}

func TestAnOnStillInFlightWhenTheSwitchChangesIsFollowedByAnOff(t *testing.T) {
	r := newHWRig(t)
	g := &putGate{release: make(chan struct{})}
	r.c.put = g.put
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now) // the On goes out and hangs
	r.wiring.RelayPath = hwOtherRelay
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now) // the heater moves while the On is out
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now)
	if got := g.all(); len(got) != 0 {
		t.Fatalf("no Off goes out while the On to that switch is still out: %v", got)
	}
	close(g.release)
	r.c.wg.Wait()
	if r.c.write.Want {
		t.Fatal("the late On was recorded against the new switch")
	}
	r.tick() // the stale reading says off: that must not end the wait
	r.tick()
	r.tick()
	got := g.all()
	if len(got) != 2 || got[0] != hwTestRelay+" on" || got[1] != hwTestRelay+" off" {
		t.Fatalf("the old switch must get an Off after the late On: %v", got)
	}
}

func TestAnOnGivenUpOnCountsAsOnWhenTheSwitchChanges(t *testing.T) {
	r := newHWRig(t)
	g := &putGate{release: make(chan struct{}), onErr: errors.New("dial tcp: i/o timeout")}
	close(g.release)
	r.c.put = g.put
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick() // the On fails with an unknown outcome
	r.wiring.RelayPath = hwOtherRelay
	r.tick()
	r.tick()
	got := g.all()
	if len(got) != 2 || got[1] != hwTestRelay+" off" {
		t.Fatalf("an On that may have landed gets an Off: %v", got)
	}
}

func TestUpgradeSwitchesOffAHeaterTurnedOnByHandBeforeTheUpgrade(t *testing.T) {
	r, puts := newLeftOnRig(t)
	saved, err := r.c.store.loadState()
	if err != nil {
		t.Fatal(err)
	}
	// On at its own switch, with a timer that ran out long ago.
	saved.Mode, saved.ModeSource, saved.OverrideUntil = hwModeOn, "outside", hwNoon.Add(-48*time.Hour).Unix()
	if err := r.c.store.saveState(saved); err != nil {
		t.Fatal(err)
	}
	r.setRelay(true)
	r.wiring.RelayPath, r.wiring.LegacyRelayPath = "", hwTestRelay
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("a heater left on by hand is switched off: %v", got)
	}
	// Once only: a restart finds nothing to do, even if the relay is reused.
	r.c = restart(r)
	r.setRelay(true)
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 {
		t.Fatalf("the switch-off must not repeat after a restart: %v", got)
	}
}

// offGate is a fake switch whose Off hangs until released; an On returns at once.
type offGate struct {
	mu      sync.Mutex
	list    []string
	entered chan struct{}
	release chan struct{}
}

func (g *offGate) put(path string, want bool) error {
	word := "off"
	if want {
		word = "on"
	} else {
		g.entered <- struct{}{}
		<-g.release
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.list = append(g.list, path+" "+word)
	return nil
}

func (g *offGate) all() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.list...)
}

func countPuts(list []string, want string) int {
	n := 0
	for _, p := range list {
		if p == want {
			n++
		}
	}
	return n
}

// An On must not race an Off to the same switch: an Off that lands after the On
// would undo it.
func TestAnOnWaitsForAnOffToTheSameSwitchStillOut(t *testing.T) {
	r := newHWRig(t)
	g := &offGate{entered: make(chan struct{}, 4), release: make(chan struct{})}
	r.c.put = g.put
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick() // the On goes out
	r.setRelay(true)
	r.tick() // confirmed
	r.wiring.RelayPath = ""
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now) // let go: the Off goes out and hangs
	<-g.entered
	r.setRelay(false)
	r.wiring.RelayPath = hwTestRelay // chosen as the heater again
	for i := 0; i < 4; i++ {
		r.setNow(r.now.Add(time.Second))
		r.c.tick(r.now)
	}
	time.Sleep(100 * time.Millisecond) // a write that was wrongly sent would be recorded by now
	if n := countPuts(g.all(), hwTestRelay+" on"); n != 1 {
		t.Fatalf("no new On while the Off to that switch is still out: %v", g.all())
	}
	close(g.release)
	r.c.wg.Wait()
	r.tick()
	r.tick()
	if n := countPuts(g.all(), hwTestRelay+" on"); n != 2 {
		t.Fatalf("the On goes out once the Off has returned: %v", g.all())
	}
}

func outsideEvents(t *testing.T, r *hwRig) []hotWaterEvent {
	t.Helper()
	st, err := r.c.status()
	if err != nil {
		t.Fatal(err)
	}
	var out []hotWaterEvent
	for _, e := range st.Events {
		if e.Kind == "outside" {
			out = append(out, e)
		}
	}
	return out
}

// Letting a switch go forgets what it last read, so choosing it again starts
// fresh and its off reading is not taken for a hand on the switch.
func TestChoosingASwitchAgainAfterItsOffForgetsWhatItLastSaw(t *testing.T) {
	r, _ := newLeftOnRig(t)
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	r.tick() // on, and the relay follows
	r.wiring.RelayPath = ""
	r.tick() // let go: the Off is accepted and the relay follows
	r.tick() // reads off: the wait ends
	r.setStage(hwTestShore, "off")
	r.wiring.RelayPath = hwTestRelay
	r.tick()
	r.tick()
	if got := outsideEvents(t, r); len(got) != 0 {
		t.Fatalf("choosing the switch again is not an outside switch: %+v", got)
	}
	if r.c.st.Mode != hwModeAuto {
		t.Fatalf("mode after choosing the switch again: %q", r.c.st.Mode)
	}
}

// The Off Helmcentral sent may land after the switch is chosen again; the relay
// going off then is its own Off, not somebody's hand.
func TestAnOffLandingAfterTheSwitchIsChosenAgainIsNotOutside(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.follow = nil
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	r.setRelay(true)
	r.tick()
	r.wiring.RelayPath = ""
	r.tick() // the Off is accepted; the switch still reads on
	r.wiring.RelayPath = hwTestRelay
	r.tick() // chosen again, still reading on
	r.setRelay(false)
	r.tick() // the Off lands
	r.tick()
	if got := outsideEvents(t, r); len(got) != 0 {
		t.Fatalf("the Off Helmcentral sent is not an outside switch: %+v", got)
	}
}
