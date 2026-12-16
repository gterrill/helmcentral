package main

import (
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"
)

// Review fixes for the tank pumps: the stop at the limit, a start whose
// answer is late, the alarm's wording, a start answered 409, the switch lookup
// and the level read after a run.

// mustSeePut waits for the nth PUT to go out, and fails rather than hangs.
func (r *pumpRig) mustSeePut(n int) {
	r.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case got := <-r.entered:
			if got >= n {
				return
			}
		case <-timeout:
			r.t.Fatalf("put %d never went out: %v", n, r.putWants())
		}
	}
}

// newPendingStartRig starts a pump whose start answer is held, with a switch
// that only changes when the test says so. The start is answered with
// startStatus when the test closes gate 1; every other PUT is answered 200.
func newPendingStartRig(t *testing.T, startStatus int) *pumpRig {
	t.Helper()
	r := newPumpRig(t)
	r.follow = false
	r.idle(10)
	r.gate[1] = make(chan struct{})
	r.putResult = func(n int, want bool) switchPutResult {
		if n == 1 {
			return switchPutResult{Done: true, Status: startStatus}
		}
		return switchPutResult{Done: true, Status: 200}
	}
	if _, code, msg := r.start(); code != http.StatusAccepted {
		t.Fatalf("start: %d %s", code, msg)
	}
	r.mustSeePut(1)
	return r
}

// finishPendingStart reads the switch off, lets the start's answer arrive and
// runs on until the run has closed.
func (r *pumpRig) finishPendingStart() {
	r.t.Helper()
	r.setOn(false)
	close(r.gate[1])
	r.c.wg.Wait()
	r.advance(8 * time.Second)
}

func (r *pumpRig) openRows() int {
	r.t.Helper()
	rows, err := r.store.openRuns()
	if err != nil {
		r.t.Fatalf("open rows: %v", err)
	}
	return len(rows)
}

const reviewNeverSeenOn = "Helmcentral never saw the switch come on, so the pump probably didn't start. Check it."

// ----- 1: the stop at the limit -----

func TestAnUnconfirmedStartStillGetsAStopAtItsLimitAndEndsUnconfirmed(t *testing.T) {
	r := newPumpRig(t)
	r.follow = false
	r.putResult = func(n int, want bool) switchPutResult {
		if n == 1 {
			return switchPutResult{Done: true, Status: 504}
		}
		return switchPutResult{Done: true, Status: 200}
	}
	start := r.now()
	r.start()
	r.c.wg.Wait()
	r.advance(start + 119*time.Second - r.now())
	if v := r.view(); v.State != "starting" || v.Message != pumpUnconfirmedMessage {
		t.Fatalf("waiting: %+v", v)
	}
	if r.putCount() != 1 {
		t.Fatalf("nothing before the limit: %v", r.putWants())
	}
	r.advance(time.Second)
	if got := r.putWants(); len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("a stop goes out at the limit even though the switch reads off: %v", got)
	}
	if v := r.view(); v.State != "stopping" || v.Run == nil {
		t.Fatalf("the stopping phase closes it after its hold: %+v", v)
	}
	r.advance(5 * time.Second)
	v := r.view()
	if v.Run != nil || v.State != "off" {
		t.Fatalf("closed: %+v", v)
	}
	if v.Message != reviewNeverSeenOn || v.MessageTone != "error" {
		t.Fatalf("the promise to stop a late pump no longer holds: %q %q", v.Message, v.MessageTone)
	}
	runs := r.history()
	if len(runs) != 1 || runs[0].End != "unconfirmed" {
		t.Fatalf("history: %+v", runs)
	}
	if r.putCount() != 2 {
		t.Fatalf("one stop: %v", r.putWants())
	}
	if r.openRows() != 0 {
		t.Fatal("nothing is left saved")
	}
}

func TestAStartSignalKConfirmedThatNeverReadsOnEndsAtTheTimeLimit(t *testing.T) {
	r := newPumpRig(t)
	r.follow = false // the answer is 200 and the switch never follows
	r.start()
	r.c.wg.Wait()
	r.advance(125 * time.Second)
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("a stop at the limit: %v", got)
	}
	runs := r.history()
	if len(runs) != 1 || runs[0].End != "time_limit" {
		t.Fatalf("history: %+v", runs)
	}
}

func TestALateOnDuringTheStopAtTheLimitStillEndsAsTheTimeLimit(t *testing.T) {
	r := newPumpRig(t)
	r.follow = false
	r.putResult = func(n int, want bool) switchPutResult {
		if n == 1 {
			return switchPutResult{Done: true, Status: 504}
		}
		return switchPutResult{Done: true, Status: 200}
	}
	start := r.now()
	r.start()
	r.c.wg.Wait()
	r.advance(start + 120*time.Second - r.now())
	r.setOn(true) // the pump did start after all
	r.advance(time.Second)
	r.setOn(false)
	r.advance(8 * time.Second)
	runs := r.history()
	if len(runs) != 1 || runs[0].End != "time_limit" {
		t.Fatalf("the switch was read on, so the pump did start: %+v", runs)
	}
}

// ----- 2: a start that has acted but is not yet answered -----

func TestTheLimitStopsAPumpThatReadsOnWhileItsStartIsUnanswered(t *testing.T) {
	r := newPendingStartRig(t, 200)
	start := r.now()
	r.setOn(true)
	r.advanceNoWait(time.Second)
	if v := r.view(); v.State != "on" {
		t.Fatalf("it reads on, so the run is running: %+v", v)
	}
	r.advanceNoWait(start + 119*time.Second - r.now())
	if r.putCount() != 1 {
		t.Fatalf("not yet: %v", r.putWants())
	}
	r.stepNoWait()
	r.mustSeePut(2)
	r.setOn(false)
	r.advanceNoWait(6 * time.Second)
	r.finishPendingStart()
	if got := r.putWants(); len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("exactly one stop: %v", got)
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "time_limit" {
		t.Fatalf("history: %+v", runs)
	}
}

func TestNoCurrentStopsAPumpThatReadsOnWhileItsStartIsUnanswered(t *testing.T) {
	r := newPendingStartRig(t, 200)
	r.currentOn = 0
	r.setOn(true)
	r.advanceNoWait(9 * time.Second)
	r.mustSeePut(2)
	r.setOn(false)
	r.finishPendingStart()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("exactly one stop: %v", got)
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "no_current" {
		t.Fatalf("history: %+v", runs)
	}
}

func TestStopStopsAPumpThatReadsOnWhileItsStartIsUnanswered(t *testing.T) {
	for _, name := range []string{"after the tick saw it on", "before the tick saw it on"} {
		r := newPendingStartRig(t, 200)
		r.setOn(true)
		if name == "after the tick saw it on" {
			r.advanceNoWait(time.Second)
			if _, code, _ := r.stop(); code != http.StatusAccepted {
				t.Fatalf("%s: stop %d", name, code)
			}
		} else {
			r.stop()
			if r.putCount() != 1 {
				t.Fatalf("%s: waits for the next tick: %v", name, r.putWants())
			}
			r.stepNoWait()
		}
		r.mustSeePut(2)
		r.setOn(false)
		r.finishPendingStart()
		if got := r.putWants(); len(got) != 2 || got[1] {
			t.Fatalf("%s: exactly one stop: %v", name, got)
		}
		if runs := r.history(); len(runs) != 1 || runs[0].End != "stopped" {
			t.Fatalf("%s: history: %+v", name, runs)
		}
	}
}

func TestStopPressedBeforeAnythingReadsOnWaitsForTheAnswerOrAnOnReading(t *testing.T) {
	// The answer comes first.
	r := newPendingStartRig(t, 200)
	r.stop()
	r.advanceNoWait(5 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("it waits: %v", r.putWants())
	}
	close(r.gate[1])
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("then it stops: %v", got)
	}
	// An on reading comes first.
	r = newPendingStartRig(t, 200)
	r.stop()
	r.advanceNoWait(5 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("it waits: %v", r.putWants())
	}
	r.setOn(true)
	r.stepNoWait()
	r.mustSeePut(2)
	r.setOn(false)
	r.finishPendingStart()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("exactly one stop: %v", got)
	}
}

func TestThePassingOfTheLimitWithNoOnReadingWaitsForTheStartsAnswer(t *testing.T) {
	r := newPendingStartRig(t, 504)
	r.advanceNoWait(130 * time.Second)
	if r.putCount() != 1 {
		t.Fatalf("nothing to do until the answer: %v", r.putWants())
	}
	close(r.gate[1])
	r.c.wg.Wait()
	r.step()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("then the stop goes: %v", got)
	}
	r.advance(8 * time.Second)
	if runs := r.history(); len(runs) != 1 || runs[0].End != "unconfirmed" {
		t.Fatalf("history: %+v", runs)
	}
}

func TestALateRefusalOrUnconfirmedAnswerNeverUndoesAStopOrAConfirmedOn(t *testing.T) {
	for _, status := range []int{http.StatusConflict, http.StatusGatewayTimeout, http.StatusServiceUnavailable, http.StatusForbidden} {
		// The stop has begun.
		r := newPendingStartRig(t, status)
		r.setOn(true)
		r.advanceNoWait(time.Second)
		if _, code, _ := r.stop(); code != http.StatusAccepted {
			t.Fatalf("%d: stop %d", status, code)
		}
		r.mustSeePut(2)
		r.setOn(false)
		close(r.gate[1])
		r.c.wg.Wait()
		v := r.view()
		if v.Run == nil || v.State != "stopping" || v.Message != "" {
			t.Fatalf("%d: the stop in progress stands and says nothing: %+v", status, v)
		}
		r.advance(8 * time.Second)
		if got := r.putWants(); len(got) != 2 || got[1] {
			t.Fatalf("%d: exactly one stop: %v", status, got)
		}
		runs := r.history()
		if len(runs) != 1 || runs[0].End != "stopped" {
			t.Fatalf("%d: history: %+v", status, runs)
		}
		if v := r.view(); v.Message != "" || v.Run != nil {
			t.Fatalf("%d: %+v", status, v)
		}

		if status == http.StatusConflict {
			continue // a part-on start is stopped, read on or not: see the 409 tests
		}

		// The switch was read on, and nobody has pressed stop.
		r = newPendingStartRig(t, status)
		start := r.now()
		r.setOn(true)
		r.advanceNoWait(2 * time.Second)
		close(r.gate[1])
		r.c.wg.Wait()
		v = r.view()
		if v.Run == nil || v.State != "on" || v.Message != "" {
			t.Fatalf("%d: the run stays, quietly: %+v", status, v)
		}
		if rows, _ := r.store.openRuns(); len(rows) != 1 {
			t.Fatalf("%d: the saved run stays: %+v", status, rows)
		}
		r.advance(start + 119*time.Second - r.now())
		if r.putCount() != 1 {
			t.Fatalf("%d: %v", status, r.putWants())
		}
		r.step()
		if got := r.putWants(); len(got) != 2 || got[1] {
			t.Fatalf("%d: the limit still stops it: %v", status, got)
		}
	}
}

// ----- 3: the alarm's wording -----

func TestAStandingStillOnAlarmIsNotRewordedWhenThePumpGoesOff(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.advance(10 * time.Second)
	raised := r.alarmEvents(alarmEventRaised)
	if len(raised) != 1 || raised[0].Rule.Label != "Pump Still On" {
		t.Fatalf("raised: %+v", r.events)
	}
	r.setOn(false)
	r.advance(6 * time.Second)
	if n := len(r.alarmEvents(alarmEventChanged)); n != 0 {
		t.Fatalf("a fresh off is a reading, not a doubt: %d changes %+v", n, r.events)
	}
	if len(r.alarmEvents(alarmEventCleared)) != 1 || r.view().StillOn {
		t.Fatalf("cleared once off held: %+v", r.events)
	}
}

func TestAnUnreadableSwitchStillGetsTheMayWordingAndAFreshOnTakesItBack(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.follow = false
	r.stop()
	r.c.wg.Wait()
	r.advance(10 * time.Second)
	r.setStale()
	r.advance(time.Second)
	changed := r.alarmEvents(alarmEventChanged)
	if len(changed) != 1 || changed[0].Rule.Label != "Pump May Still Be On" {
		t.Fatalf("May wording: %+v", r.events)
	}
	r.setFreshAgain()
	r.advance(time.Second)
	changed = r.alarmEvents(alarmEventChanged)
	if len(changed) != 2 || changed[1].Rule.Label != "Pump Still On" {
		t.Fatalf("a fresh on is certain again: %+v", r.events)
	}
}

// ----- 4: a start answered 409 -----

func refusedStartRig(t *testing.T) *pumpRig {
	t.Helper()
	r := newPumpRig(t)
	r.idle(10)
	r.follow = false
	r.putResult = func(_ int, want bool) switchPutResult {
		if want {
			return switchPutResult{Done: true, Status: http.StatusConflict}
		}
		return switchPutResult{Done: true, Status: http.StatusOK}
	}
	r.start()
	r.c.wg.Wait()
	return r
}

const (
	reviewPartOnNow    = "Only part of this switch came on, so Helmcentral is switching it off."
	reviewPartOnClosed = "Only part of this switch came on, so Helmcentral switched it off."
)

// A 409 means part of a joined switch may have come on, so the start keeps its
// run and a stop goes out at once.
func TestAStartAnswered409KeepsItsRunSwitchesOffAtOnceAndEndsUnconfirmed(t *testing.T) {
	r := refusedStartRig(t)
	if got := r.putWants(); len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("start then one stop, at once: %v", got)
	}
	v := r.view()
	if v.Run == nil || v.State != "stopping" || v.Message != reviewPartOnNow || v.MessageTone != "error" {
		t.Fatalf("%+v", v)
	}
	if r.openRows() != 1 {
		t.Fatal("the run stays saved until it closes")
	}
	r.advance(5 * time.Second)
	v = r.view()
	if v.Run != nil || v.State != "off" || v.Message != reviewPartOnClosed || v.MessageTone != "error" {
		t.Fatalf("closed after its three second hold: %+v", v)
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "unconfirmed" || runs[0].StartedBy != "helmcentral" {
		t.Fatalf("history: %+v", runs)
	}
	if r.putCount() != 2 || r.openRows() != 0 || len(r.alarmEvents(alarmEventRaised)) != 0 {
		t.Fatalf("%v %d %+v", r.putWants(), r.openRows(), r.events)
	}
}

func TestAStartAnswered409StillEndsUnconfirmedWhenTheSwitchReadOnInBetween(t *testing.T) {
	r := refusedStartRig(t)
	r.setOn(true)
	r.advance(2 * time.Second)
	r.setOn(false)
	r.advance(8 * time.Second)
	v := r.view()
	if v.Run != nil || v.State != "off" || v.Message != reviewPartOnClosed || v.MessageTone != "error" {
		t.Fatalf("%+v", v)
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "unconfirmed" {
		t.Fatalf("history: %+v", runs)
	}
}

// The part that came on reads as the whole switch on, and may do so before the
// 409 arrives. The run must not be taken for a good one.
func TestAStartAnswered409AfterTheSwitchReadOnIsStoppedAtOnce(t *testing.T) {
	r := newPendingStartRig(t, http.StatusConflict)
	r.setOn(true)
	r.advanceNoWait(2 * time.Second)
	if v := r.view(); v.State != "on" {
		t.Fatalf("reads on before the answer: %+v", v)
	}
	close(r.gate[1])
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("one stop, at once: %v", got)
	}
	if v := r.view(); v.State != "stopping" || v.Message != reviewPartOnNow || v.MessageTone != "error" {
		t.Fatalf("%+v", v)
	}
	r.setOn(false)
	r.advance(8 * time.Second)
	if v := r.view(); v.Run != nil || v.Message != reviewPartOnClosed || r.putCount() != 2 {
		t.Fatalf("%+v %v", v, r.putWants())
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "unconfirmed" {
		t.Fatalf("history: %+v", runs)
	}
}

func TestAStopPressedWhileTheStartIsPendingAnd409SendsExactlyOneStop(t *testing.T) {
	r := newPendingStartRig(t, http.StatusConflict)
	if _, code, _ := r.stop(); code != http.StatusAccepted {
		t.Fatalf("stop: %d", code)
	}
	close(r.gate[1])
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("exactly one stop: %v", got)
	}
	if v := r.view(); v.Run == nil || v.State != "stopping" || v.Message != reviewPartOnNow {
		t.Fatalf("%+v", v)
	}
	r.advance(8 * time.Second)
	v := r.view()
	if v.Run != nil || v.Message != reviewPartOnClosed || r.putCount() != 2 {
		t.Fatalf("%+v %v", v, r.putWants())
	}
}

func TestTheStopAfter409IsSentEvenWhenTheSaveFails(t *testing.T) {
	r := newPendingStartRig(t, http.StatusConflict)
	if err := r.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	close(r.gate[1])
	r.c.wg.Wait()
	if got := r.putWants(); len(got) != 2 || got[1] {
		t.Fatalf("a stop is never held back for a failed save: %v", got)
	}
}

// The mark is not saved: after a restart the stop goes on under the ordinary
// unconfirmed wording.
func TestARestartDuringTheStopAfter409UsesTheOrdinaryUnconfirmedWording(t *testing.T) {
	r := refusedStartRig(t)
	r.restart(2 * time.Second)
	r.step()
	if v := r.view(); v.Run == nil || v.State != "stopping" {
		t.Fatalf("%+v", v)
	}
	r.advance(8 * time.Second)
	v := r.view()
	if v.Run != nil || v.Message != reviewNeverSeenOn || v.MessageTone != "error" {
		t.Fatalf("%+v", v)
	}
	if runs := r.history(); len(runs) != 1 || runs[0].End != "unconfirmed" {
		t.Fatalf("history: %+v", runs)
	}
}

// ----- 5: can the switch be commanded -----

func TestCanSwitchReadsFalseOnlyOnADefiniteNo(t *testing.T) {
	r := newPumpRig(t)
	var mu sync.Mutex
	ok, err := false, errors.New("timed out")
	r.c.writable = func(string) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		return ok, err
	}
	set := func(o bool, e error) {
		mu.Lock()
		defer mu.Unlock()
		ok, err = o, e
	}
	path := pumpTestSource + ".state"
	if !r.c.canSwitch(path) {
		t.Fatal("never asked reads true")
	}
	r.c.wg.Wait()
	if !r.c.canSwitch(path) {
		t.Fatal("a failed first lookup is not a no")
	}
	r.c.wg.Wait()

	set(true, nil)
	r.idle(6) // a failed lookup is retried after 5 s
	r.c.canSwitch(path)
	r.c.wg.Wait()
	if !r.c.canSwitch(path) {
		t.Fatal("a yes")
	}

	set(false, errors.New("timed out"))
	r.idle(31)
	r.c.canSwitch(path)
	r.c.wg.Wait()
	if !r.c.canSwitch(path) {
		t.Fatal("a failed lookup keeps the last good answer")
	}

	set(false, nil)
	r.idle(6) // the failed lookup is retried after 5 s, not 30
	r.c.canSwitch(path)
	r.c.wg.Wait()
	if r.c.canSwitch(path) {
		t.Fatal("a definite no")
	}

	set(false, errors.New("timed out"))
	r.idle(31)
	r.c.canSwitch(path)
	r.c.wg.Wait()
	if r.c.canSwitch(path) {
		t.Fatal("a failed lookup keeps a last good no too")
	}
}

// ----- 6: the level after a run -----

func TestANewRunOnTheSameTankDropsThePendingLevelAfter(t *testing.T) {
	r := newPumpRig(t)
	r.runningPump()
	r.stop()
	r.c.wg.Wait()
	r.advance(5 * time.Second) // closed, its level is due in 20 s
	if len(r.history()) != 1 {
		t.Fatal("closed")
	}
	r.mu.Lock()
	r.levels[pumpTestTank] = 12
	r.mu.Unlock()
	if _, code, _ := r.start(); code != http.StatusAccepted {
		t.Fatalf("start again: %d", code)
	}
	r.c.wg.Wait()
	r.advance(30 * time.Second)
	runs := r.history()
	if len(runs) != 1 || runs[0].LevelAfter != nil {
		t.Fatalf("the next run's pumping is not the level after this one: %+v", runs)
	}
}

func TestACloseWithAnotherRunOnTheSameTankQueuesNoLevelAfter(t *testing.T) {
	r := newPumpRig(t)
	second := pumpTestConfig()
	second.ItemID, second.Name, second.Switch = pumpTestItem2, "Macerator starboard", pumpTestSrc2
	r.cfgs = append(r.cfgs, second) // the same tank
	r.reading[pumpTestSrc2] = pumpFreshReading(false, true, 0)
	r.start()
	r.c.start(pumpTestItem2)
	r.c.wg.Wait()
	r.step()
	r.stop()
	r.c.wg.Wait()
	r.advance(5 * time.Second)
	if len(r.history()) != 1 {
		t.Fatal("the first closed")
	}
	r.c.mu.Lock()
	queued := len(r.c.after)
	r.c.mu.Unlock()
	if queued != 0 {
		t.Fatalf("the other pump is still emptying that tank: %d", queued)
	}
	r.advance(30 * time.Second)
	if runs := r.history(); runs[0].LevelAfter != nil {
		t.Fatalf("%+v", runs)
	}
}
