package main

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// A command of ours may still land on a switch after it was let go of and
// chosen again. The relay following it is our own command, not a hand on the
// switch (ADR 0311).

func TestAnOnStillOutWhenTheHeaterMovesAwayAndBackIsNotOutsideWhenItLands(t *testing.T) {
	r := newHWRig(t)
	g := &putGate{release: make(chan struct{})}
	r.c.put = g.put
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now) // the On goes out and hangs
	r.wiring.RelayPath = hwOtherRelay
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now) // the heater moves away
	r.wiring.RelayPath = hwTestRelay
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now) // and back, with the On still out
	close(g.release)
	r.c.wg.Wait()
	r.setRelay(true) // the On lands
	r.tick()
	r.tick()
	if got := outsideEvents(t, r); len(got) != 0 {
		t.Fatalf("the On Helmcentral sent is not an outside switch: %+v", got)
	}
	if r.c.st.Mode != hwModeAuto {
		t.Fatalf("mode: %q", r.c.st.Mode)
	}
	// The rules govern from here: the charger is gone, so the heater goes off.
	r.setStage(hwTestShore, "off")
	r.advance(5 * time.Minute)
	if n := countPuts(g.all(), hwTestRelay+" off"); n == 0 {
		t.Fatalf("the rules must send their Off: %v", g.all())
	}
}

// newLateRig is the left-on rig with the shore charger charging, so the rules
// want the heater on and send nothing of their own while a switch reads on.
func newLateRig(t *testing.T) (*hwRig, *leftOnPuts) {
	t.Helper()
	r, puts := newLeftOnRig(t)
	r.setStage(hwTestShore, "bulk")
	return r, puts
}

func TestAnOffThatTimedOutAndLandsAfterTheSwitchIsChosenAgainIsNotOutside(t *testing.T) {
	r, puts := newLateRig(t)
	puts.follow = nil
	puts.err = errors.New("dial tcp: i/o timeout")
	letGoWhileOn(r, "")
	r.tick() // the Off errors: the outcome is unknown
	puts.mu.Lock()
	puts.err = nil
	puts.mu.Unlock()
	r.wiring.RelayPath = hwTestRelay
	r.tick() // chosen again, still reading on
	r.setRelay(false)
	r.tick() // the Off lands
	r.tick()
	if got := outsideEvents(t, r); len(got) != 0 {
		t.Fatalf("the Off Helmcentral sent is not an outside switch: %+v", got)
	}
	if r.c.st.Mode != hwModeAuto {
		t.Fatalf("mode: %q", r.c.st.Mode)
	}
}

func TestAnOffAcceptedHalfAMinuteAgoAndLandingAfterTheSwitchIsChosenAgainIsNotOutside(t *testing.T) {
	r, puts := newLateRig(t)
	puts.follow = nil
	letGoWhileOn(r, "")
	r.tick() // the Off is accepted
	r.advance(31 * time.Second)
	r.wiring.RelayPath = hwTestRelay
	r.tick()
	r.setRelay(false)
	r.tick()
	r.tick()
	if got := outsideEvents(t, r); len(got) != 0 {
		t.Fatalf("the Off Helmcentral sent is not an outside switch: %+v", got)
	}
	if r.c.st.Mode != hwModeAuto {
		t.Fatalf("mode: %q", r.c.st.Mode)
	}
}

func TestAFlipAfterARefusedOffIsOutside(t *testing.T) {
	r, puts := newLateRig(t)
	puts.follow = nil
	puts.err = errors.New("status 403")
	letGoWhileOn(r, "")
	r.tick() // the Off is refused
	puts.mu.Lock()
	puts.err = nil
	puts.mu.Unlock()
	r.wiring.RelayPath = hwTestRelay
	r.tick()
	r.setRelay(false)
	r.tick()
	if got := outsideEvents(t, r); len(got) != 1 {
		t.Fatalf("nothing of ours was on its way, so this is a hand on the switch: %+v", got)
	}
}

func TestAFlipLongAfterAnOffWasSentIsOutside(t *testing.T) {
	r, puts := newLateRig(t)
	puts.follow = nil
	letGoWhileOn(r, "")
	r.tick() // the Off is accepted
	r.wiring.RelayPath = hwTestRelay
	r.setNow(r.now.Add(hotWaterLateEchoWindow + time.Minute))
	r.tick()
	r.setRelay(false)
	r.tick()
	if got := outsideEvents(t, r); len(got) != 1 {
		t.Fatalf("the command is too old to be the cause: %+v", got)
	}
}

// ----- the restart gap -----

func TestAHeaterSwitchChangedWhileStoppedGetsAnOffAtStart(t *testing.T) {
	for name, to := range map[string]string{"another switch": hwOtherRelay, "none": ""} {
		t.Run(name, func(t *testing.T) {
			r, puts := newLateRig(t)
			puts.err = errors.New("SignalK is not answering")
			r.setRelay(true)
			r.tick() // the heater runs on its switch, and that is stored
			r.c = restart(r)
			r.wiring.RelayPath = to
			events := append(r.tick(), r.tick()...)
			if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
				t.Fatalf("the old switch gets an Off after the restart: %v", got)
			}
			if pending, _ := r.c.store.loadPendingOff(); len(pending) != 1 || pending[0] != hwTestRelay {
				t.Fatalf("the Off is stored: %v", pending)
			}
			if !hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") {
				t.Fatalf("the alarm rules apply as usual: %+v", events)
			}
		})
	}
}

// Roles that can't be read hold the check back, they don't lose it.
func TestARestartGapOffWaitsForTheRolesToBeReadable(t *testing.T) {
	r, puts := newLateRig(t)
	r.setRelay(true)
	r.tick()
	r.c = restart(r)
	r.wiring.RelayPath = hwOtherRelay
	good := r.c.wiring
	r.c.wiring = func() (hwWiring, error) { return hwWiring{}, errors.New("settings.yaml is unreadable") }
	r.tick()
	if got := puts.all(); len(got) != 0 {
		t.Fatalf("nothing is sent while the roles can't be read: %v", got)
	}
	r.c.wiring = good
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("the Off goes out once the roles can be read: %v", got)
	}
}

func TestARestartWithTheSameSwitchSendsNothing(t *testing.T) {
	r, puts := newLateRig(t)
	r.setRelay(true)
	r.tick()
	r.c = restart(r)
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 0 {
		t.Fatalf("puts: %v", got)
	}
}

func TestAHeaterClearedWhileRunningIsNotSwitchedOffAgainByALaterRestart(t *testing.T) {
	r, puts := newLateRig(t)
	letGoWhileOn(r, "")
	r.tick() // let go: the Off is accepted and the relay follows
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 {
		t.Fatalf("one Off: %v", got)
	}
	r.c = restart(r)
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 {
		t.Fatalf("the restart must not queue the switch again: %v", got)
	}
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("pending: %v", pending)
	}
}

func TestAnOlderSavedStateWithNoRelayPathStillLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hw.sqlite")
	s, err := newHotWaterStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.saveState(hwSaved{Mode: hwModeOn, OverrideUntil: 100, OverrideMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`ALTER TABLE hot_water_state DROP COLUMN relay_path`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = newHotWaterStore(path)
	if err != nil {
		t.Fatalf("reopen an older table: %v", err)
	}
	defer s.Close()
	got, err := s.loadState()
	if err != nil || got.Mode != hwModeOn || got.OverrideMinutes != 60 || got.RelayPath != "" {
		t.Fatalf("got %+v %v", got, err)
	}
}

// ----- a pending-off write that fails -----

// failPendingOffWrites makes every write to the pending-off table fail.
func failPendingOffWrites(t *testing.T, r *hwRig) {
	t.Helper()
	if _, err := r.c.store.db.Exec(`CREATE TRIGGER hw_test_no_pending BEFORE INSERT ON hot_water_pending_off
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
}

func TestALetGoOffIsNotSentBeforeItIsStoredAndIsRetriedUntilItIs(t *testing.T) {
	r, puts := newLateRig(t)
	r.setRelay(true)
	r.tick()
	failPendingOffWrites(t, r)
	r.wiring.RelayPath = hwOtherRelay
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 0 {
		t.Fatalf("nothing is sent before the path is stored: %v", got)
	}
	r.c.mu.Lock()
	if len(r.c.pendingOff) != 0 {
		t.Fatalf("an unstored path is held in memory: %v", r.c.pendingOff)
	}
	if r.c.relayPath != hwTestRelay {
		t.Fatalf("the old switch is kept so the next tick tries again: %q", r.c.relayPath)
	}
	r.c.mu.Unlock()
	if n := len(offEvents(t, r)); n != 0 {
		t.Fatalf("no event while the store fails: %d", n)
	}
	if _, err := r.c.store.db.Exec(`DROP TRIGGER hw_test_no_pending`); err != nil {
		t.Fatal(err)
	}
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("once stored the Off goes out: %v", got)
	}
	if n := len(offEvents(t, r)); n != 1 {
		t.Fatalf("one event once queued: %d", n)
	}
}

func TestTheUpgradeSwitchOffWaitsForTheStoreAndTriesAgain(t *testing.T) {
	r, puts := newLeftOnRig(t)
	saved, err := r.c.store.loadState()
	if err != nil {
		t.Fatal(err)
	}
	saved.WriteWant, saved.WriteAt = true, hwNoon.Add(-time.Hour).Unix()
	if err := r.c.store.saveState(saved); err != nil {
		t.Fatal(err)
	}
	failPendingOffWrites(t, r)
	r.setRelay(true)
	r.wiring.RelayPath, r.wiring.LegacyRelayPath = "", hwTestRelay
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 0 {
		t.Fatalf("nothing is sent before the path is stored: %v", got)
	}
	if r.c.startChecked {
		t.Fatal("the upgrade check must be tried again")
	}
	if !r.c.write.Want {
		t.Fatal("the saved state is kept")
	}
	if _, err := r.c.store.db.Exec(`DROP TRIGGER hw_test_no_pending`); err != nil {
		t.Fatal(err)
	}
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("the Off goes out once stored: %v", got)
	}
}

func TestARestartGapOffWaitsForTheStoreAndTriesAgain(t *testing.T) {
	r, puts := newLateRig(t)
	r.setRelay(true)
	r.tick()
	r.c = restart(r)
	failPendingOffWrites(t, r)
	r.wiring.RelayPath = hwOtherRelay
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 0 {
		t.Fatalf("nothing is sent before the path is stored: %v", got)
	}
	if _, err := r.c.store.db.Exec(`DROP TRIGGER hw_test_no_pending`); err != nil {
		t.Fatal(err)
	}
	r.tick()
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("the Off goes out once stored: %v", got)
	}
}

func offEvents(t *testing.T, r *hwRig) []hotWaterEvent {
	t.Helper()
	st, err := r.c.status()
	if err != nil {
		t.Fatal(err)
	}
	var out []hotWaterEvent
	for _, e := range st.Events {
		if e.Kind == "off" {
			out = append(out, e)
		}
	}
	return out
}

// ----- a command the relay has followed is forgotten -----

func TestAConfirmedOffIsForgottenSoAHandFlipLaterIsOutside(t *testing.T) {
	r, _ := newLateRig(t)
	letGoWhileOn(r, hwOtherRelay)
	r.tick() // the Off goes out and the relay follows
	r.tick() // and is confirmed
	r.tick()
	r.setRelay(true) // by hand, while it is nobody's heater switch
	r.wiring.RelayPath = hwTestRelay
	r.tick()          // chosen again, reading on
	r.setRelay(false) // by hand again, well inside ten minutes
	r.tick()
	r.tick()
	if got := outsideEvents(t, r); len(got) == 0 {
		t.Fatalf("an Off already confirmed is not the cause of this flip: %+v", got)
	}
}

func TestAnOnConfirmedWhileItsPutIsStillOpenIsNotAdoptedWhenTheAnswerComes(t *testing.T) {
	r := newHWRig(t)
	g := &putGate{release: make(chan struct{})}
	r.c.put = g.put
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now) // the On goes out and hangs
	r.setRelay(true)
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now)   // the relay followed: confirmed
	r.setRelay(false) // by hand
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now)
	if got := outsideEvents(t, r); len(got) != 1 {
		t.Fatalf("the hand-off: %+v", got)
	}
	close(g.release)
	r.c.wg.Wait()    // the PUT answers
	r.setRelay(true) // by hand
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now)
	r.setNow(r.now.Add(time.Second))
	r.c.tick(r.now)
	if got := outsideEvents(t, r); len(got) != 2 {
		t.Fatalf("the hand-on is a manual On, not the late echo of our On: %+v", got)
	}
}

// ----- a stale pending-off list is saved again -----

func TestARetryOffThatCouldNotSaveTheShorterListSavesItOnALaterTick(t *testing.T) {
	r, _ := newLateRig(t)
	letGoWhileOn(r, hwOtherRelay)
	r.tick() // the Off goes out; the relay follows
	if _, err := r.c.store.db.Exec(`CREATE TRIGGER hw_test_no_delete BEFORE DELETE ON hot_water_pending_off
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	r.tick() // confirmed off: the path is dropped, the save fails
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 1 {
		t.Fatalf("the failing store still holds the path: %v", pending)
	}
	if _, err := r.c.store.db.Exec(`DROP TRIGGER hw_test_no_delete`); err != nil {
		t.Fatal(err)
	}
	r.tick()
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("the stale list must be saved again: %v", pending)
	}
}
