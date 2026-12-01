package main

import (
	"strings"
	"testing"
	"time"
)

// hwSim drives decideHotWater the way the controller does: one decision per
// tick, the decision's state carried forward, and a requested change written
// on one tick and echoed by the relay on the next, with the write pending
// while it travels.
type hwSim struct {
	t       *testing.T
	cfg     hwConfig
	st      hwState
	now     time.Time
	loc     *time.Location
	in      hwInput
	relay   bool
	pending *bool
	last    hwDecision
}

const (
	hwSpare   = "voltage/current limited"
	hwTracker = "MPPT tracker active"
)

// hwNoon is the sim's start: noon boat time, well after the morning run.
var hwNoon = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func hwFresh(stage string) hwReading {
	return hwReading{Present: true, Stage: stage, Age: time.Second, AgeKnown: true}
}

func newHWSim(t *testing.T) *hwSim {
	t.Helper()
	s := &hwSim{t: t, cfg: defaultHotWaterConfig(), now: hwNoon, loc: time.UTC}
	s.in = hwInput{
		Relay:   hwRelay{Set: true, Path: "electrical.switches.a.state", SupportsPut: true, Known: true},
		Soc:     hwSoc{Present: true, Pct: 80, Age: time.Second, AgeKnown: true},
		Sources: []hwSource{{ID: "electrical.solar.288.operationMode", Label: "Solar charger", Reading: hwFresh("off")}},
	}
	// Today's morning run is already done, so a test about something else is
	// not started by it.
	s.st.MorningDate = "2026-12-01"
	s.tick() // the first tick of a run is special; a test starts after it
	return s
}

func (s *hwSim) tick() hwDecision {
	s.in.Relay.On = s.relay
	s.in.Pending = s.pending
	d := decideHotWater(s.in, s.cfg, s.st, s.now, s.loc)
	s.st = d.State
	s.last = d
	if s.pending != nil {
		s.pending = nil
	} else if d.Want != s.relay {
		w := d.Want
		s.pending = &w
		s.relay = w
	}
	return d
}

// advance moves the clock and ticks once a second until it arrives, so timers
// see every second the controller would.
func (s *hwSim) advance(d time.Duration) hwDecision {
	end := s.now.Add(d)
	var last hwDecision
	for s.now.Before(end) {
		s.now = s.now.Add(time.Second)
		last = s.tick()
	}
	return last
}

func (s *hwSim) stage(i int, stage string) {
	s.in.Sources[i].Reading = hwFresh(stage)
	s.tick()
}

func (s *hwSim) wantNow(want bool, reason string) {
	s.t.Helper()
	if s.last.Want != want || (reason != "" && s.last.Reason != reason) {
		s.t.Fatalf("at %s: want=%v reason=%q, got want=%v reason=%q (%s)", s.now.Format("15:04:05"), want, reason, s.last.Want, s.last.Reason, s.last.Text)
	}
}

func (s *hwSim) problem(id string) *hwProblem {
	for i := range s.last.Problems {
		if strings.HasPrefix(s.last.Problems[i].ID, id) {
			return &s.last.Problems[i]
		}
	}
	return nil
}

func (s *hwSim) hasEvent(kind string) bool {
	for _, e := range s.last.Events {
		if e.Kind == kind {
			return true
		}
	}
	return false
}

// setMode applies an operator press the way the route does.
func (s *hwSim) setMode(mode string) {
	s.t.Helper()
	st, _ := applyHotWaterMode(s.st, mode, s.last, s.cfg, s.now)
	s.st = st
	s.tick()
}

func (s *hwSim) onShore() {
	s.in.Shore = &hwSource{ID: "electrical.chargers.0.chargingMode", Label: "Shore charger", Reading: hwFresh("bulk")}
	s.tick()
}

// runChargingOn brings the heater on through the charging rule.
func runChargingOn(s *hwSim) {
	s.t.Helper()
	s.stage(0, hwSpare)
	s.advance(5 * time.Minute)
	s.wantNow(true, "charging")
	s.advance(2 * time.Second) // let the relay follow
}

func TestChargingOnAfter5MinOfAbsorption(t *testing.T) {
	s := newHWSim(t)
	s.stage(0, hwSpare)
	s.advance(4*time.Minute + 59*time.Second)
	s.wantNow(false, "")
	s.advance(time.Second)
	s.wantNow(true, "charging")
}

func TestChargingOffAfter10MinWithNone(t *testing.T) {
	s := newHWSim(t)
	runChargingOn(s)
	s.stage(0, "off")
	s.advance(9*time.Minute + 50*time.Second)
	s.wantNow(true, "")
	s.advance(10 * time.Second)
	s.wantNow(false, "")
}

func TestStageFlickerResetsTimer(t *testing.T) {
	s := newHWSim(t)
	s.stage(0, hwSpare)
	s.advance(4 * time.Minute)
	s.stage(0, hwTracker)
	s.advance(time.Second)
	s.stage(0, hwSpare)
	s.advance(4 * time.Minute)
	s.wantNow(false, "")
	s.advance(time.Minute + time.Second)
	s.wantNow(true, "charging")

	// The same flicker while on resets the ten minutes.
	s.stage(0, "off")
	s.advance(9 * time.Minute)
	s.stage(0, hwSpare)
	s.advance(time.Second)
	s.stage(0, "off")
	s.advance(9 * time.Minute)
	s.wantNow(true, "")
}

func TestMinOffBlocksReOn(t *testing.T) {
	s := newHWSim(t)
	runChargingOn(s)
	s.stage(0, "off")
	s.advance(10 * time.Minute)
	s.wantNow(false, "")
	offAt := s.now
	s.advance(2 * time.Second) // relay follows
	s.stage(0, hwSpare)
	s.advance(5 * time.Minute) // 5 minutes after the off
	s.wantNow(false, "min_off")
	s.advance(offAt.Add(15*time.Minute - time.Second).Sub(s.now))
	s.wantNow(false, "min_off")
	s.advance(2 * time.Second)
	s.wantNow(true, "charging")
}

func TestMorningRunAboveFloor(t *testing.T) {
	s := newHWSim(t)
	s.st.MorningDate = ""
	s.now = time.Date(2026, 12, 1, 6, 59, 0, 0, time.UTC)
	s.tick()
	s.wantNow(false, "")
	s.advance(time.Minute)
	s.wantNow(true, "morning")
	if want := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC); !s.st.MorningEnd.Equal(want) {
		t.Fatalf("end time stored at start: got %s want %s", s.st.MorningEnd, want)
	}
	s.advance(59 * time.Minute)
	s.wantNow(true, "morning")
	s.advance(time.Minute)
	s.wantNow(false, "")
}

func TestMorningRunSkippedAtFloor(t *testing.T) {
	s := newHWSim(t)
	s.st.MorningDate = ""
	s.in.Soc.Pct = 45
	s.now = time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)
	s.tick()
	s.wantNow(false, "floor")
	if !s.hasEvent("morning_skipped") {
		t.Fatalf("a skipped run is logged: %+v", s.last.Events)
	}
	s.in.Soc.Pct = 80
	s.advance(30 * time.Minute)
	s.wantNow(false, "")
}

func TestFloorCutsAtExactly50(t *testing.T) {
	for _, tc := range []struct {
		pct  float64
		want bool
	}{{50, false}, {49.9, false}, {50.1, true}, {51, true}} {
		s := newHWSim(t)
		s.setMode("on")
		s.in.Soc.Pct = tc.pct
		s.advance(2 * time.Second)
		if s.last.Want != tc.want {
			t.Fatalf("soc %.1f: want %v got %v (%s)", tc.pct, tc.want, s.last.Want, s.last.Reason)
		}
	}
}

func TestMorningRunWhileChargingOn(t *testing.T) {
	s := newHWSim(t)
	s.st.MorningDate = ""
	s.now = time.Date(2026, 12, 1, 6, 40, 0, 0, time.UTC)
	s.tick()
	s.stage(0, hwSpare)
	s.advance(20 * time.Minute) // charging wants on from 06:45; morning starts at 07:00
	s.wantNow(true, "")
	s.advance(time.Hour) // past the end of the morning run at 08:00
	s.wantNow(true, "charging")
}

func TestMorningRunOncePerBoatDate(t *testing.T) {
	s := newHWSim(t)
	s.st.MorningDate = ""
	s.now = time.Date(2026, 12, 1, 6, 59, 0, 0, time.UTC)
	s.tick()
	s.advance(time.Minute)
	s.wantNow(true, "morning")
	s.advance(time.Hour + time.Minute)
	s.wantNow(false, "")
	s.advance(3 * time.Hour)
	s.wantNow(false, "")
	// The next boat date runs again.
	s.now = time.Date(2026, 12, 2, 6, 59, 59, 0, time.UTC)
	s.tick()
	s.wantNow(false, "")
	s.advance(time.Second)
	s.wantNow(true, "morning")
}

func TestMorningRunZoneJumpSkipsSeven(t *testing.T) {
	brisbane, err := time.LoadLocation("Australia/Brisbane")
	if err != nil {
		t.Skip("no tz database")
	}
	plus11, err := time.LoadLocation("Etc/GMT-11")
	if err != nil {
		t.Skip("no tz database")
	}
	s := newHWSim(t)
	s.st.MorningDate = ""
	s.now = time.Date(2026, 12, 1, 20, 30, 0, 0, time.UTC) // 06:30 on 2 Dec in Brisbane
	s.loc = brisbane
	s.tick()
	s.wantNow(false, "")
	// The boat crosses into a zone an hour ahead: local time jumps from
	// 06:30 to 07:30 and never shows 07:00.
	s.loc = plus11
	s.tick()
	s.wantNow(true, "morning")
}

func TestMorningRunCatchUpAfterRestart(t *testing.T) {
	// A restart at 07:40 with no run recorded for the date starts it.
	var st hwState
	in := hwInput{
		Relay: hwRelay{Set: true, SupportsPut: true, Known: true},
		Soc:   hwSoc{Present: true, Pct: 80, Age: time.Second, AgeKnown: true},
	}
	now := time.Date(2026, 12, 1, 7, 40, 0, 0, time.UTC)
	d := decideHotWater(in, defaultHotWaterConfig(), st, now, time.UTC)
	if !d.Want || d.Reason != "morning" {
		t.Fatalf("catch-up: got want=%v reason=%q", d.Want, d.Reason)
	}
	// A restart mid-run, with the stored end still ahead, carries on to it.
	st = hwState{MorningDate: "2026-12-01", MorningEnd: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)}
	in.Relay.On = true
	d = decideHotWater(in, defaultHotWaterConfig(), st, now, time.UTC)
	if !d.Want || d.Reason != "morning" {
		t.Fatalf("mid-run restart: got want=%v reason=%q", d.Want, d.Reason)
	}
	end := decideHotWater(in, defaultHotWaterConfig(), st, time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC), time.UTC)
	if end.Want {
		t.Fatalf("the stored end time still applies after a restart")
	}
}

func TestRestartMidOverride(t *testing.T) {
	cfg := defaultHotWaterConfig()
	until := hwNoon.Add(30 * time.Minute)
	st := hwState{Mode: hwModeOn, ModeSource: "operator", OverrideUntil: until, MorningDate: "2026-12-01"}
	in := hwInput{
		Relay: hwRelay{Set: true, SupportsPut: true, Known: true, On: true},
		Soc:   hwSoc{Present: true, Pct: 80, Age: time.Second, AgeKnown: true},
	}
	d := decideHotWater(in, cfg, st, hwNoon, time.UTC)
	if !d.Want || d.Reason != "manual_on" || d.Mode != hwModeOn {
		t.Fatalf("override survives a restart: want=%v reason=%q mode=%q", d.Want, d.Reason, d.Mode)
	}
	d = decideHotWater(in, cfg, st, until, time.UTC)
	if d.Want || d.Mode != hwModeAuto {
		t.Fatalf("override ends at its stored time: want=%v mode=%q", d.Want, d.Mode)
	}
}

func TestManualOnExpires(t *testing.T) {
	s := newHWSim(t)
	s.setMode("on")
	s.wantNow(true, "manual_on")
	s.advance(59*time.Minute + 50*time.Second)
	s.wantNow(true, "manual_on")
	s.advance(10 * time.Second)
	s.wantNow(false, "")
	if s.last.Mode != hwModeAuto {
		t.Fatalf("mode after the hour: %q", s.last.Mode)
	}
}

func TestManualOnCutByFloorOffShore(t *testing.T) {
	s := newHWSim(t)
	s.setMode("on")
	s.advance(2 * time.Second)
	s.in.Soc.Pct = 49
	s.advance(time.Second)
	s.wantNow(false, "floor")
	if s.last.Mode != hwModeAuto || !s.hasEvent("floor_cut") {
		t.Fatalf("the cut ends the manual run and is logged: mode=%q events=%+v", s.last.Mode, s.last.Events)
	}
	s.in.Soc.Pct = 80
	s.advance(time.Minute)
	s.wantNow(false, "")

	// On shore the floor does not apply.
	s = newHWSim(t)
	s.onShore()
	s.in.Soc.Pct = 30
	s.setMode("on")
	s.advance(time.Minute)
	s.wantNow(true, "manual_on")
}

func TestManualOnIgnoresMinOff(t *testing.T) {
	s := newHWSim(t)
	s.st.LastAutoOff = s.now.Add(-time.Minute)
	s.setMode("on")
	s.wantNow(true, "manual_on")
}

func TestManualOffHoldsUntilScheduleEdge(t *testing.T) {
	// Pressed while charging wants it on: held until charging goes off and on.
	s := newHWSim(t)
	runChargingOn(s)
	s.setMode("off")
	s.wantNow(false, "manual_off")
	s.advance(30 * time.Minute)
	s.wantNow(false, "manual_off") // still wanted, still held
	s.stage(0, "off")
	s.advance(10*time.Minute + 5*time.Second) // charging rule goes off
	s.wantNow(false, "manual_off")
	s.stage(0, hwSpare)
	s.advance(4 * time.Minute)
	s.wantNow(false, "manual_off")
	s.advance(time.Minute + 5*time.Second)
	s.wantNow(true, "charging")
	if s.last.Mode != hwModeAuto {
		t.Fatalf("the hold is released: mode %q", s.last.Mode)
	}

	// Pressed while nothing wants it: the next morning run releases it.
	s = newHWSim(t)
	s.setMode("off")
	s.wantNow(false, "manual_off")
	s.now = time.Date(2026, 12, 2, 6, 59, 59, 0, time.UTC)
	s.tick()
	s.wantNow(false, "manual_off")
	s.advance(time.Second)
	s.wantNow(true, "morning")
}

func TestManualOffOnShoreHoldsUntilAuto(t *testing.T) {
	s := newHWSim(t)
	s.onShore()
	s.advance(2 * time.Second)
	s.wantNow(true, "shore")
	s.setMode("off")
	s.wantNow(false, "manual_off")
	s.advance(3 * time.Hour)
	s.wantNow(false, "manual_off")
	s.setMode("auto")
	s.wantNow(true, "shore")
}

func TestManualOffOnShoreHoldsUntilShoreDrops(t *testing.T) {
	s := newHWSim(t)
	s.onShore()
	s.setMode("off")
	s.advance(10 * time.Minute)
	s.wantNow(false, "manual_off")
	s.in.Shore.Reading = hwFresh("off")
	s.advance(59 * time.Second)
	s.wantNow(false, "manual_off")
	s.advance(2 * time.Second)
	s.wantNow(false, "")
	if s.last.Mode != hwModeAuto {
		t.Fatalf("shore dropping hands back to Auto: mode %q", s.last.Mode)
	}
}

func TestShoreArrivalEndsOffShoreManualOff(t *testing.T) {
	s := newHWSim(t)
	s.setMode("off")
	s.advance(time.Hour)
	s.wantNow(false, "manual_off")
	s.onShore()
	s.wantNow(true, "shore")
	if s.last.Mode != hwModeAuto {
		t.Fatalf("mode %q", s.last.Mode)
	}
}

func TestShoreDropHandsToChargingRule(t *testing.T) {
	// No charging source: the heater goes off once shore has been gone 60 s.
	s := newHWSim(t)
	s.onShore()
	s.advance(2 * time.Second)
	s.wantNow(true, "shore")
	s.in.Shore.Reading = hwFresh("off")
	s.advance(59 * time.Second)
	s.wantNow(true, "shore")
	s.advance(2 * time.Second)
	s.wantNow(false, "")

	// A source already in absorption keeps it on; the charging rule starts
	// from what it sees, not from a fresh five minutes.
	s = newHWSim(t)
	s.onShore()
	s.advance(2 * time.Second)
	s.stage(0, hwSpare)
	s.in.Shore.Reading = hwFresh("off")
	s.advance(2 * time.Minute)
	s.wantNow(true, "charging")
}

func TestOwnPutEchoNotOutside(t *testing.T) {
	s := newHWSim(t)
	runChargingOn(s)
	s.advance(10 * time.Second)
	if s.last.Mode != hwModeAuto || s.hasEvent("outside") || s.st.Mode != hwModeAuto {
		t.Fatalf("own write read as an outside switch: mode=%q events=%+v", s.last.Mode, s.last.Events)
	}
	s.wantNow(true, "charging")
}

func TestOutsideSwitchDetected(t *testing.T) {
	s := newHWSim(t)
	s.relay = true // someone flips the relay with no write pending
	s.tick()
	if s.last.Mode != hwModeOn || !s.hasEvent("outside") || s.st.ModeSource != "outside" {
		t.Fatalf("outside on: mode=%q events=%+v", s.last.Mode, s.last.Events)
	}
	if want := s.now.Add(time.Hour); !s.st.OverrideUntil.Equal(want) {
		t.Fatalf("outside on runs the manual hour: %s want %s", s.st.OverrideUntil, want)
	}
	s.wantNow(true, "manual_on")

	s = newHWSim(t)
	runChargingOn(s)
	s.relay = false // switched off by hand while charging wants it
	s.tick()
	if s.last.Mode != hwModeOff || !s.hasEvent("outside") {
		t.Fatalf("outside off: mode=%q events=%+v", s.last.Mode, s.last.Events)
	}
	s.wantNow(false, "manual_off")
}

func TestStaleMpptWithFreshAlternatorFloat(t *testing.T) {
	s := newHWSim(t)
	s.in.Sources[0].Reading = hwReading{Present: true, Stage: hwSpare, Age: time.Hour, AgeKnown: true}
	s.in.Alternators = []hwSource{{ID: "electrical.alternator.1.chargingMode", Label: "Port alternator", Reading: hwFresh("float")}}
	s.advance(15 * time.Minute)
	s.wantNow(false, "")
	p := s.problem("hot-water-source")
	if p == nil || !strings.Contains(p.Body, "Solar charger") {
		t.Fatalf("a stale source is named in the alarm: %+v", s.last.Problems)
	}
}

func TestAlternatorNullIsNotCharging(t *testing.T) {
	s := newHWSim(t)
	// Null with an hours-old stamp (engines off) and a missing path are both
	// "not charging", and neither alarms.
	s.in.Alternators = []hwSource{
		{ID: "electrical.alternator.1.chargingMode", Label: "Port alternator", Reading: hwReading{Present: true, Stage: "", Age: 6 * time.Hour, AgeKnown: true}},
		{ID: "electrical.alternator.2.chargingMode", Label: "Starboard alternator", Reading: hwReading{}},
	}
	s.advance(15 * time.Minute)
	s.wantNow(false, "")
	if len(s.last.Problems) != 0 {
		t.Fatalf("null alternator alarms: %+v", s.last.Problems)
	}
	// A fresh non-null stage still counts.
	s.in.Alternators[0].Reading = hwFresh("absorption")
	s.tick()
	s.advance(5 * time.Minute)
	s.wantNow(true, "charging")
}

func TestShoreChargerStorageIsShore(t *testing.T) {
	for _, stage := range []string{"bulk", "absorption", "float", "storage"} {
		s := newHWSim(t)
		s.in.Shore = &hwSource{ID: "electrical.chargers.0.chargingMode", Label: "Shore charger", Reading: hwFresh(stage)}
		s.tick()
		s.wantNow(true, "shore")
	}
	s := newHWSim(t)
	s.in.Shore = &hwSource{ID: "electrical.chargers.0.chargingMode", Label: "Shore charger", Reading: hwFresh("off")}
	s.tick()
	s.wantNow(false, "")
}

func TestShoreFlicker60s(t *testing.T) {
	s := newHWSim(t)
	s.onShore()
	s.advance(2 * time.Second)
	s.in.Shore.Reading = hwFresh("off")
	s.advance(30 * time.Second)
	s.wantNow(true, "shore")
	s.in.Shore.Reading = hwFresh("float")
	s.advance(time.Second)
	s.in.Shore.Reading = hwFresh("off")
	s.advance(50 * time.Second) // the 60 s starts over from the float reading
	s.wantNow(true, "shore")
	s.advance(11 * time.Second)
	s.wantNow(false, "")
}

func TestShoreChargerMissingAlarms(t *testing.T) {
	s := newHWSim(t)
	s.in.Shore = &hwSource{ID: "electrical.chargers.0.chargingMode", Label: "Shore charger", Reading: hwReading{}}
	s.tick()
	s.wantNow(false, "shore_unreadable")
	if s.problem("hot-water-shore") == nil {
		t.Fatalf("missing shore charger raises an alarm: %+v", s.last.Problems)
	}
	// A stale one is the same.
	s.in.Shore.Reading = hwReading{Present: true, Stage: "bulk", Age: time.Hour, AgeKnown: true}
	s.tick()
	s.wantNow(false, "shore_unreadable")
}

func TestRelayRoleUnsetInactive(t *testing.T) {
	s := newHWSim(t)
	s.in.Relay = hwRelay{}
	s.stage(0, hwSpare)
	s.in.Shore = &hwSource{ID: "x", Label: "Shore charger", Reading: hwFresh("bulk")}
	d := s.tick()
	if !d.Inactive || d.Want || d.Reason != "not_set_up" || len(d.Events) != 0 {
		t.Fatalf("unset relay: %+v", d)
	}
}

func TestRelayNoPutSupport(t *testing.T) {
	s := newHWSim(t)
	s.in.Relay.SupportsPut = false
	s.in.Shore = &hwSource{ID: "x", Label: "Shore charger", Reading: hwFresh("bulk")}
	d := s.tick()
	// Not "not set up": the rules still run, nothing is written, and the
	// operator is told why.
	if d.Inactive || !d.Want || d.Reason != "shore" || !d.NoWrite {
		t.Fatalf("relay that cannot be written: %+v", d)
	}
	p := s.problem("hot-water-unavailable")
	if p == nil || p.Title != "Hot Water Switch Unavailable" || !strings.Contains(p.Body, "doesn't accept commands") {
		t.Fatalf("problem: %+v", s.last.Problems)
	}
}

func TestRelayPutUnknownIsNotFalse(t *testing.T) {
	s := newHWSim(t)
	s.in.Relay.SupportsPut, s.in.Relay.PutUnknown = false, true
	d := s.tick()
	p := s.problem("hot-water-unavailable")
	if d.Inactive || !d.NoWrite || p == nil || !strings.Contains(p.Body, "can't be reached") {
		t.Fatalf("unanswered check: %+v", d)
	}
}

func TestRelayUnavailableKeepsFailSafe(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		s := newHWSim(t)
		s.in.Relay.SupportsPut, s.in.Relay.PutUnknown = false, unknown
		s.relay = true
		s.in.Soc.Pct = 40
		s.tick()
		if s.problem("hot-water-failsafe") == nil || s.last.Want {
			t.Fatalf("unknown=%v: fail-safe lost: %+v", unknown, s.last)
		}
	}
}

func TestRelayRoleChangeNotOutside(t *testing.T) {
	s := newHWSim(t)
	s.in.Relay.Path = "electrical.switches.b.state"
	s.relay = true // the new relay happens to be on
	s.tick()
	if s.last.Mode != hwModeAuto || s.hasEvent("outside") {
		t.Fatalf("a new relay role read as an outside switch: %+v", s.last)
	}
}

func TestShoreUnreadableHandSwitchNotUndone(t *testing.T) {
	s := newHWSim(t)
	s.in.Shore = &hwSource{ID: "x", Label: "Shore charger", Reading: hwReading{}}
	s.tick()
	s.relay = true // somebody switches it on while the shore reading is gone
	s.pending = nil
	s.tick()
	s.wantNow(false, "shore_unreadable")
	if s.st.Mode != hwModeOn || !s.hasEvent("outside") {
		t.Fatalf("hand switch not recorded: mode=%q events=%+v", s.st.Mode, s.last.Events)
	}
}

func TestFailSafeRelayOnBelowFloor(t *testing.T) {
	s := newHWSim(t)
	s.relay = true
	s.in.Soc.Pct = 40
	s.pending = nil
	s.tick()
	s.wantNow(false, "floor")
	if s.problem("hot-water-failsafe") == nil {
		t.Fatalf("relay on below the floor off shore raises the fail-safe: %+v", s.last.Problems)
	}
	// Shore: no floor, no fail-safe.
	s = newHWSim(t)
	s.onShore()
	s.advance(2 * time.Second)
	s.in.Soc.Pct = 40
	s.tick()
	if s.problem("hot-water-failsafe") != nil {
		t.Fatalf("fail-safe on shore")
	}
}

func TestSocUnreadableOffShoreHoldsOff(t *testing.T) {
	s := newHWSim(t)
	s.setMode("on")
	s.in.Soc = hwSoc{}
	s.advance(time.Second)
	s.wantNow(false, "soc_unreadable")
	if s.problem("hot-water-soc") == nil {
		t.Fatalf("unreadable house bank alarms: %+v", s.last.Problems)
	}
}

func TestFirstStartAppliesImmediately(t *testing.T) {
	cfg := defaultHotWaterConfig()
	base := hwInput{
		Relay: hwRelay{Set: true, SupportsPut: true, Known: true},
		Soc:   hwSoc{Present: true, Pct: 80, Age: time.Second, AgeKnown: true},
		Shore: &hwSource{ID: "x", Label: "Shore charger", Reading: hwFresh("float")},
		Sources: []hwSource{
			{ID: "electrical.solar.288.operationMode", Label: "Solar charger", Reading: hwFresh(hwSpare)},
		},
	}
	st := hwState{MorningDate: "2026-12-01"}

	// Shore is there: on at once.
	d := decideHotWater(base, cfg, st, hwNoon, time.UTC)
	if !d.Want || d.Reason != "shore" {
		t.Fatalf("shore on first tick: %+v", d)
	}
	// Off shore, a source already in absorption: on at once, no five minutes.
	off := base
	off.Shore = nil
	d = decideHotWater(off, cfg, st, hwNoon, time.UTC)
	if !d.Want || d.Reason != "charging" {
		t.Fatalf("charging on first tick: %+v", d)
	}
	// Min-off is respected across the restart.
	st.LastAutoOff = hwNoon.Add(-5 * time.Minute)
	d = decideHotWater(off, cfg, st, hwNoon, time.UTC)
	if d.Want || d.Reason != "min_off" {
		t.Fatalf("min-off across a restart: %+v", d)
	}
}

func TestMorningRunNoCatchUpAfterWindow(t *testing.T) {
	cfg := defaultHotWaterConfig()
	in := hwInput{
		Relay: hwRelay{Set: true, SupportsPut: true, Known: true},
		Soc:   hwSoc{Present: true, Pct: 80, Age: time.Second, AgeKnown: true},
	}
	// A restart at 07:20 runs until 08:00, not for another hour.
	at := time.Date(2026, 12, 1, 7, 20, 0, 0, time.UTC)
	d := decideHotWater(in, cfg, hwState{}, at, time.UTC)
	if !d.Want || !d.State.MorningEnd.Equal(time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)) {
		t.Fatalf("07:20 restart: want=%v end=%s", d.Want, d.State.MorningEnd)
	}
	// At or after 08:00 there is no run, and it is not logged as a skip.
	for _, pct := range []float64{80, 40} {
		in.Soc.Pct = pct
		d = decideHotWater(in, cfg, hwState{}, time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC), time.UTC)
		if d.Want || d.State.MorningDate != "" || len(d.Events) != 0 {
			t.Fatalf("08:00 restart at %.0f%%: want=%v date=%q events=%+v", pct, d.Want, d.State.MorningDate, d.Events)
		}
	}
}

func TestShoreArrivalSkipsMinOff(t *testing.T) {
	s := newHWSim(t)
	s.st.LastAutoOff = s.now.Add(-time.Minute)
	s.onShore()
	s.wantNow(true, "shore")
}

// Times in the reason and the log are the 12-hour boat clock every other
// screen and Mate use, never 24-hour.
func TestReasonTextsUseTheBoatClock(t *testing.T) {
	s := newHWSim(t)
	s.st.MorningDate = ""
	s.now = time.Date(2026, 12, 1, 6, 59, 0, 0, time.UTC)
	s.tick()
	s.advance(time.Minute)
	if s.last.Text != "On: morning run until 8.00 AM" {
		t.Fatalf("morning reason: %q", s.last.Text)
	}

	s = newHWSim(t)
	s.st.MorningDate = ""
	s.now = time.Date(2026, 12, 1, 6, 59, 0, 0, time.UTC)
	s.now = time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)
	s.tick()
	found := false
	for _, e := range s.last.Events {
		if e.Kind == "morning_start" {
			found = true
			if e.Text != "Morning run started, until 8.00 AM." {
				t.Fatalf("morning_start text: %q", e.Text)
			}
		}
	}
	if !found {
		t.Fatalf("no morning_start in %+v", s.last.Events)
	}

	s = newHWSim(t)
	s.setMode(hwModeOn)
	if !strings.HasPrefix(s.last.Text, "On: switched on by hand until 1.00 PM") {
		t.Fatalf("manual reason: %q", s.last.Text)
	}

	s = newHWSim(t)
	runChargingOn(s)
	s.stage(0, "off")
	s.advance(10 * time.Minute)
	s.advance(2 * time.Second)
	s.stage(0, hwSpare)
	s.advance(5 * time.Minute)
	if !strings.HasPrefix(s.last.Text, "Off: resting until ") || !strings.HasSuffix(s.last.Text, " PM") {
		t.Fatalf("rest reason: %q", s.last.Text)
	}
}

func TestManualOffWithRelayUnreadableOnShoreHoldsOnShore(t *testing.T) {
	s := newHWSim(t)
	s.onShore()
	s.advance(2 * time.Second)
	s.in.Relay.Known = false
	s.tick()
	s.setMode("off")
	if !s.st.OffOnShore {
		t.Fatalf("Off pressed on shore must remember the shore: %+v", s.st)
	}
	s.in.Relay.Known = true
	s.advance(10 * time.Minute)
	s.wantNow(false, "manual_off")
	if s.last.Mode != hwModeOff {
		t.Fatalf("the Off was undone: mode %q", s.last.Mode)
	}
}

func TestManualOffWithRelayUnreadableOffShoreHoldsUntilScheduleOnAgain(t *testing.T) {
	s := newHWSim(t)
	s.in.Relay.Known = false
	s.tick()
	s.setMode("off")
	if s.st.OffSawLow {
		t.Fatalf("the schedule was not evaluated, so the low is not seen: %+v", s.st)
	}
	s.in.Relay.Known = true
	s.advance(10 * time.Minute)
	s.wantNow(false, "manual_off")
	if s.last.Mode != hwModeOff {
		t.Fatalf("the Off was undone: mode %q", s.last.Mode)
	}
}

func TestManualOffWithShoreUnreadableHoldsOnShoreAndDoesNotSeeLow(t *testing.T) {
	s := newHWSim(t)
	s.onShore()
	s.advance(2 * time.Second)
	s.in.Shore.Reading = hwReading{}
	s.tick()
	if s.last.Reason != "shore_unreadable" {
		t.Fatalf("setup: %q", s.last.Reason)
	}
	s.setMode("off")
	if !s.st.OffOnShore || s.st.OffSawLow {
		t.Fatalf("OffOnShore=%v OffSawLow=%v", s.st.OffOnShore, s.st.OffSawLow)
	}
}
