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
// giving the heater another switch (ADR 0310).

type leftOnPuts struct {
	mu   sync.Mutex
	list []string
	err  error
}

func (p *leftOnPuts) record(path string, want bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	word := "off"
	if want {
		word = "on"
	}
	p.list = append(p.list, path+" "+word)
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
	r.c.put = puts.record
	return r, puts
}

const hwOtherRelay = "electrical.switches.gx.gxInternalRelay1.state"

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
	r.setRelay(true)
	r.tick()
	r.wiring.RelayPath = ""
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("puts: %v", got)
	}
}

func TestMovingTheHeaterToAnotherSwitchWhileOnSwitchesTheOldOneOff(t *testing.T) {
	r, puts := newLeftOnRig(t)
	r.setRelay(true)
	r.tick()
	r.wiring.RelayPath = hwOtherRelay
	r.tick()
	if got := puts.all(); len(got) != 1 || got[0] != hwTestRelay+" off" {
		t.Fatalf("the old switch goes off, the new one is not written: %v", got)
	}
}

func TestChangingTheSwitchOfAnOffHeaterSendsNothing(t *testing.T) {
	r, puts := newLeftOnRig(t)
	r.tick()
	r.wiring.RelayPath = ""
	r.tick()
	if got := puts.all(); len(got) != 0 {
		t.Fatalf("puts: %v", got)
	}
}

// restart is a new controller over the same store, as after a backend restart.
func restart(r *hwRig) *hotWaterController {
	old := r.c
	return &hotWaterController{
		store: old.store, read: old.read, wiring: old.wiring, writable: old.writable, put: old.put,
		nameOf: old.nameOf, location: old.location,
		problemSince: map[string]time.Time{}, raised: map[string]hwProblem{}, raisedAt: map[string]time.Time{}, owned: map[string]bool{},
	}
}

func TestAFailedSwitchOffIsKeptAcrossARestartUntilItSucceeds(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.err = errors.New("SignalK is not answering")
	r.setRelay(true)
	r.tick()
	r.wiring.RelayPath = ""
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
	if failedTries < 2 {
		t.Fatalf("each tick tries again: %v", puts.all())
	}

	// Restart: the new controller knows nothing but the store.
	r.c = restart(r)
	events := append(r.tick(), r.tick()...)
	if !hasAlarm(events, alarmEventRaised, "Hot Water Heater May Still Be On") || len(r.c.active()) != 1 {
		t.Fatalf("the alarm is not up again after the restart while the Off is unconfirmed: %+v", events)
	}
	if len(puts.all()) <= failedTries {
		t.Fatal("the restarted controller did not try the Off again")
	}

	// SignalK answers: the Off succeeds, the pending record and the alarm go.
	puts.mu.Lock()
	puts.err = nil
	puts.mu.Unlock()
	events = append(r.tick(), r.tick()...)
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
	r.setRelay(true)
	r.tick()
	r.wiring.RelayPath = ""
	r.tick()
	r.tick()
	r.setRelay(false) // someone switched it off by hand
	r.tick()
	if pending, _ := r.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("a switch that reads Off is no longer pending: %v", pending)
	}

	r2, puts2 := newLeftOnRig(t)
	puts2.err = errors.New("down")
	r2.setRelay(true)
	r2.tick()
	r2.wiring.RelayPath = hwOtherRelay
	r2.tick()
	r2.wiring.RelayPath = hwTestRelay // chosen as the heater again
	r2.tick()
	if pending, _ := r2.c.store.loadPendingOff(); len(pending) != 0 {
		t.Fatalf("the heater's own switch is not pending: %v", pending)
	}
}

func TestAFailedSwitchOffRaisesAnAlarmNamingTheOldSwitch(t *testing.T) {
	r, puts := newLeftOnRig(t)
	puts.err = errors.New("SignalK is not answering")
	r.setRelay(true)
	r.tick()
	r.wiring.RelayPath = ""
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
