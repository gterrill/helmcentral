package main

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// Faults that only show when the switch's reading lags its answer and the
// pump has been idle for a while: a stop must never be dropped, and a pump
// Helmcentral started must never be on with no run to limit it.

func TestAStopWhileTheStartIsOutIsNeverDropped(t *testing.T) {
	for _, lag := range []int{1, 2} {
		r := newPumpRig(t)
		r.lag = lag
		r.idle(10)
		r.gate[1] = make(chan struct{})
		r.start()
		<-r.entered
		if _, code, _ := r.stop(); code != http.StatusAccepted {
			t.Fatalf("lag %d: stop: %d", lag, code)
		}
		close(r.gate[1])
		r.c.wg.Wait()
		if got := r.putWants(); len(got) != 2 || !got[0] || got[1] {
			t.Fatalf("lag %d: start then stop: %v", lag, got)
		}
		r.advance(12 * time.Second)
		if v := r.view(); v.Run != nil || v.State != "off" {
			t.Fatalf("lag %d: %+v", lag, v)
		}
		runs := r.history()
		if len(runs) != 1 || runs[0].StartedBy != "helmcentral" {
			t.Fatalf("lag %d: one run of ours, not a run begun at the switch: %+v", lag, runs)
		}
		if len(r.alarmEvents(alarmEventRaised)) != 0 || r.putCount() != 2 {
			t.Fatalf("lag %d: %v %+v", lag, r.putWants(), r.events)
		}
	}
}

func TestAStopRightAfterTheStartsAnswerIsNeverDropped(t *testing.T) {
	for _, lag := range []int{1, 2} {
		r := newPumpRig(t)
		r.lag = lag
		r.idle(10)
		r.start()
		r.c.wg.Wait()
		if _, code, _ := r.stop(); code != http.StatusAccepted {
			t.Fatalf("lag %d: stop: %d", lag, code)
		}
		r.c.wg.Wait()
		if got := r.putWants(); len(got) != 2 || !got[0] || got[1] {
			t.Fatalf("lag %d: start then stop: %v", lag, got)
		}
		r.advance(12 * time.Second)
		if v := r.view(); v.Run != nil || v.State != "off" {
			t.Fatalf("lag %d: %+v", lag, v)
		}
		runs := r.history()
		if len(runs) != 1 || runs[0].StartedBy != "helmcentral" {
			t.Fatalf("lag %d: %+v", lag, runs)
		}
		if r.putCount() != 2 || len(r.alarmEvents(alarmEventRaised)) != 0 {
			t.Fatalf("lag %d: %v %+v", lag, r.putWants(), r.events)
		}
	}
}

func TestAConfirmedStartThenStopClosesOnceWithOneHistoryRow(t *testing.T) {
	for _, lag := range []int{1, 2} {
		r := newPumpRig(t)
		r.lag = lag
		r.idle(10)
		r.start()
		r.c.wg.Wait()
		r.advance(time.Duration(lag+1) * time.Second)
		if v := r.view(); v.State != "on" || v.Run == nil {
			t.Fatalf("lag %d: %+v", lag, v)
		}
		r.stop()
		r.c.wg.Wait()
		r.advance(12 * time.Second)
		if v := r.view(); v.Run != nil || v.State != "off" {
			t.Fatalf("lag %d: %+v", lag, v)
		}
		runs := r.history()
		if len(runs) != 1 || runs[0].End != "stopped" || r.putCount() != 2 {
			t.Fatalf("lag %d: %+v %v", lag, runs, r.putWants())
		}
	}
}

func TestAStopThatWasNeverSentIsSentOnceThePumpReadsOn(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	c := r.c
	c.mu.Lock()
	run := c.runs[pumpTestItem]
	run.phase, run.stopReason = pumpPhaseStopping, pumpEndStopped
	run.firstStop, run.firstStopAt = c.mono(), c.wall()
	c.mu.Unlock()
	r.advance(5 * time.Second)
	if got := r.putWants(); len(got) < 2 || got[1] {
		t.Fatalf("a run in stopping with no stop sent gets one: %v", got)
	}
}

// ----- a start that was never confirmed -----

func newUnconfirmedRig(t *testing.T) *pumpRig {
	t.Helper()
	r := newPumpRig(t)
	r.follow = false
	r.putResult = func(n int, want bool) switchPutResult {
		if n == 1 {
			return switchPutResult{Done: true, Status: 504}
		}
		return switchPutResult{Done: true, Status: 200}
	}
	r.idle(10)
	r.start()
	r.c.wg.Wait()
	r.advance(5 * time.Second)
	return r
}

// Stop on an unconfirmed start sends the stop and closes after the normal
// hold. Helmcentral keeps no memory of that start: a pump that comes on after
// it is a run begun at the switch, which Helmcentral does not limit, and Stop
// on that run works like Stop on any other.
func TestAStopOnAnUnconfirmedStartClosesAndAPumpThatComesOnAfterItIsARunBegunAtTheSwitch(t *testing.T) {
	r := newUnconfirmedRig(t)
	if _, code, _ := r.stop(); code != http.StatusAccepted {
		t.Fatalf("stop: %d", code)
	}
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("the stop goes out: %v", got)
	}
	r.advance(4 * time.Second)
	if v := r.view(); v.Run != nil || v.State != "off" {
		t.Fatalf("closed so the operator can start again: %+v", v)
	}
	r.setOn(true) // the display's start arrives late, inside the original limit
	r.advance(3 * time.Second)
	v := r.view()
	if v.Run == nil || v.Run.StartedBy != "switch" || v.Run.StopsInS != nil || v.State != "on" {
		t.Fatalf("a run begun at the switch, with no limit: %+v", v)
	}
	if r.putCount() != 2 {
		t.Fatalf("nothing stops it by itself: %v", r.putWants())
	}
	if _, code, _ := r.stop(); code != http.StatusAccepted {
		t.Fatalf("stop on the run begun at the switch: %d", code)
	}
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 3 || got[2] {
		t.Fatalf("the stop goes out: %v", got)
	}
	r.setOn(false)
	r.advance(6 * time.Second)
	if v := r.view(); v.Run != nil || v.State != "off" {
		t.Fatalf("%+v", v)
	}
}

// ----- alarm edges -----

func TestNoAlarmIsRaisedWhileAFreshOffIsStillBeingHeld(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.gate[2] = make(chan struct{})
	r.stop()
	r.waitPut(2)
	r.advanceNoWait(9 * time.Second)
	close(r.gate[2])
	r.c.wg.Wait() // answered at 9 s, and the switch reads off
	r.advance(time.Second)
	if len(r.alarmEvents(alarmEventRaised)) != 0 {
		t.Fatalf("it reads off and the hold is running: %+v", r.events)
	}
	r.advance(4 * time.Second)
	if v := r.view(); v.Run != nil || len(r.alarmEvents(alarmEventRaised)) != 0 {
		t.Fatalf("%+v %+v", v, r.events)
	}
}

// A pump that has read off for the full hold is off: only its save is pending,
// so no alarm is raised for it, a standing one clears, and the close is retried.
func TestAnOffThatHeldButCannotBeSavedRaisesNoAlarm(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.advance(2 * time.Second)
	r.setOn(false)
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	r.advance(20 * time.Second)
	if len(r.alarmEvents(alarmEventRaised)) != 0 || len(r.c.active()) != 0 {
		t.Fatalf("it is off and only the save is pending: %+v", r.events)
	}
	if v := r.view(); v.StillOn {
		t.Fatalf("%+v", v)
	}
}

func TestAStandingAlarmClearsWhenOffHoldsEvenIfTheCloseCannotBeSaved(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.advance(12 * time.Second)
	if len(r.alarmEvents(alarmEventRaised)) != 1 {
		t.Fatalf("still on for 10 s raises: %+v", r.events)
	}
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	r.setOn(false)
	r.advance(6 * time.Second)
	if len(r.alarmEvents(alarmEventCleared)) != 1 || len(r.c.active()) != 0 {
		t.Fatalf("off has held: the alarm clears: %+v", r.events)
	}
	r.setOn(true)
	r.advance(2 * time.Second)
	if len(r.alarmEvents(alarmEventRaised)) != 2 {
		t.Fatalf("it reads on again before the save works: the normal rules apply: %+v", r.events)
	}
}

// Nothing closes an alarm log entry left open by a restart (the log only
// closes the newest open row of a rule when a cleared event arrives), so a
// restored stopping run that closes before it raises sends one cleared event
// when its entry is still open.
func TestARestoredRunThatClosesBeforeRaisingClearsAnOpenAlarmEntry(t *testing.T) {
	for _, tc := range []struct {
		name string
		open bool
		want int
	}{{"entry open", true, 1}, {"no entry open", false, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPumpRig(t)
			r.runningPump()
			r.follow = false
			r.stop()
			r.c.wg.Wait()
			r.advance(2 * time.Second)
			r.setOn(false)
			r.restart(30 * time.Second)
			asked := 0
			r.c.alarmOpen = func(ruleID string) bool {
				asked++
				if ruleID != "pump-still-on-"+notifyKey(pumpTestItem) {
					t.Errorf("asked about %q", ruleID)
				}
				return tc.open
			}
			r.advance(30 * time.Second)
			if len(r.alarmEvents(alarmEventRaised)) != 0 {
				t.Fatalf("%+v", r.events)
			}
			cleared := r.alarmEvents(alarmEventCleared)
			if len(cleared) != tc.want {
				t.Fatalf("cleared events: %d, want %d: %+v", len(cleared), tc.want, r.events)
			}
			if tc.want == 1 && cleared[0].Rule.ID != "pump-still-on-"+notifyKey(pumpTestItem) {
				t.Fatalf("%+v", cleared[0])
			}
			if asked > 1 {
				t.Fatalf("asked %d times", asked)
			}
		})
	}
}

func TestARunThatNeverRestartedSendsNoClearedEventWhenItCloses(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.c.alarmOpen = func(string) bool { t.Error("the log is not asked"); return true }
	r.stop()
	r.c.wg.Wait()
	r.advance(10 * time.Second)
	if len(r.alarmEvents(alarmEventCleared)) != 0 {
		t.Fatalf("%+v", r.events)
	}
}

// ----- the switch lookup -----

func TestAStalledSwitchLookupDelaysNeitherTheStopNorTheStream(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.advance(40 * time.Second)
	gate := make(chan struct{})
	var calls int32
	r.c.writable = func(string) (bool, error) {
		atomic.AddInt32(&calls, 1)
		<-gate
		return true, nil
	}
	done := make(chan struct{})
	go func() {
		for i := 0; i < 3; i++ {
			r.c.views()
		}
		r.c.stop(pumpTestItem)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a stalled lookup held up the stream or the stop")
	}
	// The refresh runs on its own goroutine: wait for it to have begun.
	deadline := time.Now().Add(5 * time.Second)
	for atomic.LoadInt32(&calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("one refresh at a time: %d", n)
	}
	close(gate)
	r.c.wg.Wait() // the refresh ends
}

// ----- smaller things -----

func TestAStaleReadingForgetsThatTheSwitchWasSeenOff(t *testing.T) {
	r := newPumpRig(t)
	r.step() // off seen
	r.setStale()
	r.step()
	r.setFreshAgain()
	r.setOn(true)
	r.step()
	if v := r.view(); v.Run == nil || v.Run.StartedBy != "switch" || v.Run.ElapsedS != nil {
		t.Fatalf("a run begun during a gap has an unknown start: %+v", v)
	}
}

func TestTheRunIsSavedAgainWhenThePumpFirstDrawsCurrent(t *testing.T) {
	r := newPumpRig(t)
	r.currentOn = 0
	r.start()
	r.c.wg.Wait()
	r.step()
	rows, _ := r.store.openRuns()
	if len(rows) != 1 || rows[0].Drew {
		t.Fatalf("%+v", rows)
	}
	r.setReading(pumpTestSource, func(p *pumpSwitchReading) { p.Current = 7 })
	r.step()
	rows, _ = r.store.openRuns()
	if len(rows) != 1 || !rows[0].Drew {
		t.Fatalf("a restart needs to know it drew: %+v", rows)
	}
}

// SignalK answered that the start worked, so a stop that also worked ends it:
// somebody who then starts the pump at its switch is left alone.
func TestAConfirmedStartThenStopLeavesNoRunBehind(t *testing.T) {
	r := newPumpRig(t)
	r.idle(10)
	r.lag = 60 // our reading never catches up with this short run
	r.start()
	r.c.wg.Wait()
	r.stop()
	r.c.wg.Wait()
	r.advance(5 * time.Second)
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	if len(r.c.runs) != 0 {
		t.Fatalf("runs %d", len(r.c.runs))
	}
}

// The words about the last run are not about the one somebody starts next at
// the switch.
func TestARunBegunAtTheSwitchClearsTheLastMessage(t *testing.T) {
	r := newPumpRig(t)
	r.idle(10)
	r.start()
	r.c.wg.Wait()
	r.advance(130 * time.Second)
	if v := r.view(); v.Message == "" {
		t.Fatalf("the limit leaves a message: %+v", v)
	}
	r.setOn(true)
	r.advance(time.Second)
	if v := r.view(); v.Run == nil || v.Message != "" {
		t.Fatalf("%+v", v)
	}
}

// The unconfirmed-start words are about a pump that may not have come on: once
// it reads on they are wrong, so they go.
func TestTheUnconfirmedStartMessageGoesOnceThePumpReadsOn(t *testing.T) {
	r := newUnconfirmedRig(t)
	if v := r.view(); v.Message != pumpUnconfirmedMessage || v.Run == nil || v.State != "starting" {
		t.Fatalf("the message stands while nothing reads on: %+v", v)
	}
	r.setOn(true)
	r.step()
	if v := r.view(); v.Message != "" || v.State != "on" || v.Run == nil {
		t.Fatalf("it came on: the message goes: %+v", v)
	}
}

func TestAnotherMessageStaysWhenTheStartingPumpReadsOn(t *testing.T) {
	r := newUnconfirmedRig(t)
	r.c.mu.Lock()
	r.c.setMessageLocked(pumpTestItem, "Something else.", "info", r.c.mono())
	r.c.mu.Unlock()
	r.setOn(true)
	r.step()
	if v := r.view(); v.Message != "Something else." {
		t.Fatalf("%+v", v)
	}
}

// ----- an item that changes under a run -----

const lostSwitchWords = "Helmcentral lost this pump's old switch, so it can't tell whether the pump went off. Check it."

// switchRunOnTheOldSwitch gives a run begun at the switch on the test switch.
func switchRunOnTheOldSwitch(t *testing.T) *pumpRig {
	t.Helper()
	r := newPumpRig(t)
	r.idle(3)
	r.setOn(true)
	r.step()
	if v := r.view(); v.Run == nil || v.Run.StartedBy != "switch" {
		t.Fatalf("a run begun at the switch: %+v", v)
	}
	return r
}

func (r *pumpRig) runOf(id string) *pumpRun {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	return r.c.runs[id]
}

func (r *pumpRig) messageOf(id string) (pumpMessage, bool) {
	r.c.mu.Lock()
	defer r.c.mu.Unlock()
	m, ok := r.c.msgs[id]
	return m, ok
}

func TestARunBegunAtTheSwitchIsDroppedWhenTheItemsSwitchIsCorrected(t *testing.T) {
	r := switchRunOnTheOldSwitch(t)
	r.mu.Lock()
	r.cfgs[0].Switch = pumpTestSrc2
	r.reading[pumpTestSrc2] = pumpFreshReading(false, true, 0)
	r.mu.Unlock()
	r.step()
	if run := r.runOf(pumpTestItem); run != nil {
		t.Fatalf("the run was begun on a switch the item no longer names: %+v", run)
	}
	if n, _ := r.store.countRuns(pumpTestItem); n != 0 || r.putCount() != 0 {
		t.Fatalf("no history, no command: %d %v", n, r.putWants())
	}
	if m, ok := r.messageOf(pumpTestItem); ok {
		t.Fatalf("no message: %+v", m)
	}
	if rows, _ := r.store.openRuns(); len(rows) != 0 {
		t.Fatalf("%+v", rows)
	}
	if v := r.view(); v.Run != nil || v.State != "off" {
		t.Fatalf("%+v", v)
	}
}

func TestACorrectedSwitchThatReadsOnOpensANewRunTheSameTick(t *testing.T) {
	r := switchRunOnTheOldSwitch(t)
	r.mu.Lock()
	r.cfgs[0].Switch = pumpTestSrc2
	r.reading[pumpTestSrc2] = pumpFreshReading(true, true, 7)
	r.mu.Unlock()
	r.step()
	run := r.runOf(pumpTestItem)
	if run == nil || run.cfg.Switch != pumpTestSrc2 || run.startedBy != pumpBySwitch || run.phase != pumpPhaseRunning {
		t.Fatalf("a new run on the corrected switch: %+v", run)
	}
	if n, _ := r.store.countRuns(pumpTestItem); n != 0 || r.putCount() != 0 {
		t.Fatalf("%d %v", n, r.putWants())
	}
}

func TestARunBegunAtTheSwitchIsDroppedWhenTheItemIsDeletedAndItsSavedRowGoes(t *testing.T) {
	r := switchRunOnTheOldSwitch(t)
	r.c.mu.Lock()
	run := r.c.runs[pumpTestItem]
	if err := r.store.saveOpenRun(r.c.openRowLocked(run)); err != nil {
		r.c.mu.Unlock()
		t.Fatal(err)
	}
	r.c.mu.Unlock()
	if rows, _ := r.store.openRuns(); len(rows) != 1 {
		t.Fatalf("a saved row to delete: %+v", rows)
	}
	r.mu.Lock()
	r.cfgs = nil
	r.mu.Unlock()
	r.step()
	if r.runOf(pumpTestItem) != nil {
		t.Fatal("the run stays after its item is deleted")
	}
	if rows, _ := r.store.openRuns(); len(rows) != 0 {
		t.Fatalf("%+v", rows)
	}
	if n, _ := r.store.countRuns(pumpTestItem); n != 0 || r.putCount() != 0 {
		t.Fatalf("%d %v", n, r.putWants())
	}
	if _, ok := r.messageOf(pumpTestItem); ok {
		t.Fatal("no message")
	}
}

func TestARunBegunAtTheSwitchStaysWhenTheItemListCannotBeRead(t *testing.T) {
	r := switchRunOnTheOldSwitch(t)
	r.mu.Lock()
	r.cfgErr = &testError{"could not read the equipment items"}
	r.mu.Unlock()
	r.advance(5 * time.Second)
	if r.runOf(pumpTestItem) == nil {
		t.Fatal("a list error changes nothing")
	}
}

func TestOurOwnRunKeepsItsSwitchThroughAChangeAndItsLimitStopGoesThere(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.mu.Lock()
	r.cfgs[0].Switch = pumpTestSrc2
	r.reading[pumpTestSrc2] = pumpFreshReading(false, true, 0)
	r.mu.Unlock()
	r.advance(10 * time.Second)
	run := r.runOf(pumpTestItem)
	if run == nil || run.cfg.Switch != pumpTestSource || run.phase != pumpPhaseRunning {
		t.Fatalf("our run keeps its pinned switch: %+v", run)
	}
	if r.putCount() != 1 {
		t.Fatalf("%v", r.putWants())
	}
	r.advance(120 * time.Second)
	got := r.puts[len(r.puts)-1]
	if got.want || got.path != pumpTestSource+".state" || len(r.puts) != 2 {
		t.Fatalf("the limit stop goes to the old switch: %+v", r.puts)
	}
}

// stoppingOnAStaleSwitch is a run of ours whose stop went out and whose switch
// has gone quiet, so nothing can show it off.
func stoppingOnAStaleSwitch(t *testing.T) *pumpRig {
	t.Helper()
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.setStale()
	return r
}

func (r *pumpRig) renameTheSwitch() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfgs[0].Switch = pumpTestSrc2
	r.reading[pumpTestSrc2] = pumpFreshReading(false, true, 0)
}

func TestAStoppingRunOnAVanishedSwitchStaysAlarmedWhileTheItemNamesItThenEnds(t *testing.T) {
	r := stoppingOnAStaleSwitch(t)
	r.advance(90 * time.Second)
	if r.runOf(pumpTestItem) == nil || len(r.c.active()) != 1 {
		t.Fatalf("the item still names the switch: the run stays and rings: %+v", r.events)
	}
	r.renameTheSwitch()
	r.step()
	if r.runOf(pumpTestItem) != nil {
		t.Fatal("the run ends once the item names another switch")
	}
	if len(r.c.active()) != 0 || len(r.alarmEvents(alarmEventCleared)) != 1 {
		t.Fatalf("the alarm clears: %+v", r.events)
	}
	m, ok := r.messageOf(pumpTestItem)
	if !ok || m.text != lostSwitchWords || m.tone != "error" {
		t.Fatalf("%+v", m)
	}
	runs := r.history()
	if len(runs) != 1 || runs[0].End != pumpEndUnconfirmed || runs[0].DurationS > 2 {
		t.Fatalf("the duration ends at the first stop: %+v", runs)
	}
	if _, code, msg := r.start(); code != http.StatusAccepted {
		t.Fatalf("start on the corrected switch: %d %s", code, msg)
	}
}

func TestAStoppingRunOnADeletedItemEndsOnlyAfterSixtySeconds(t *testing.T) {
	r := stoppingOnAStaleSwitch(t)
	r.mu.Lock()
	r.cfgs = nil
	r.mu.Unlock()
	r.advance(55 * time.Second)
	if r.runOf(pumpTestItem) == nil {
		t.Fatal("not yet")
	}
	r.advance(10 * time.Second)
	if r.runOf(pumpTestItem) != nil {
		t.Fatal("sixty seconds have passed")
	}
}

func TestAStoppingRunOnAVanishedSwitchEndsSixtySecondsAfterARestartToo(t *testing.T) {
	r := stoppingOnAStaleSwitch(t)
	r.advance(80 * time.Second)
	r.renameTheSwitch()
	r.restart(30 * time.Second)
	r.advance(55 * time.Second)
	if r.runOf(pumpTestItem) == nil {
		t.Fatal("sixty seconds since the restart have not passed")
	}
	r.advance(10 * time.Second)
	if r.runOf(pumpTestItem) != nil {
		t.Fatal("sixty seconds since the restart have passed")
	}
	runs := r.history()
	if len(runs) != 1 || runs[0].End != pumpEndUnconfirmed || runs[0].DurationS > 2 {
		t.Fatalf("%+v", runs)
	}
	if m, _ := r.messageOf(pumpTestItem); m.text != lostSwitchWords {
		t.Fatalf("%+v", m)
	}
}

func TestAStoppingRunOnAVanishedSwitchIsLeftAloneWhenItReadsFreshOrAStopIsOutOrTheListFails(t *testing.T) {
	t.Run("switch reads fresh", func(t *testing.T) {
		r := stoppingOnAStaleSwitch(t)
		r.setFreshAgain()
		r.setOn(true)
		r.renameTheSwitch()
		r.advance(120 * time.Second)
		if r.runOf(pumpTestItem) == nil {
			t.Fatal("it reads on: still stopping")
		}
	})
	t.Run("list error", func(t *testing.T) {
		r := stoppingOnAStaleSwitch(t)
		r.renameTheSwitch()
		r.mu.Lock()
		r.cfgErr = &testError{"could not read the equipment items"}
		r.mu.Unlock()
		r.advance(120 * time.Second)
		if r.runOf(pumpTestItem) == nil {
			t.Fatal("a list error changes nothing")
		}
	})
	t.Run("stop pending", func(t *testing.T) {
		r := newPumpRig(t)
		r.runningPump()
		r.follow = false
		r.gate[2] = make(chan struct{})
		r.stop()
		r.waitPut(2)
		r.setStale()
		r.renameTheSwitch()
		r.advanceNoWait(120 * time.Second)
		if r.runOf(pumpTestItem) == nil {
			t.Fatal("a put is pending")
		}
		close(r.gate[2])
		r.c.wg.Wait()
		r.step()
		if r.runOf(pumpTestItem) != nil {
			t.Fatal("answered: it ends")
		}
	})
}
