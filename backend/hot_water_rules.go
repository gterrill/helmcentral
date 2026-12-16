package main

import (
	"fmt"
	"strings"
	"time"
)

/*
The hot water heater's rules, with no clock and no I/O. decideHotWater takes
what the controller read (hot_water.go), the operator's settings, the state
carried from the last tick and the time, and says whether the relay should be
on and why. The controller does the reading, the writing and the alarms; this
file decides.

The rules are agreed in docs/adr/0307. In short: shore power runs the heater;
off shore the charging sources do, after five minutes of absorption or float
and until ten minutes with none; a morning run at 07:00 boat time; a floor on
the house bank that cuts everything off shore; and a manual On, Off and Auto
over the top of all of it.
*/

const (
	hwModeAuto = "auto"
	hwModeOn   = "on"
	hwModeOff  = "off"
)

// hwConfig is every time and threshold the operator can change.
type hwConfig struct {
	// OnAfter is how long a charging source must stay in absorption or float
	// before the heater comes on off shore, and OffAfter how long none must
	// before it goes off.
	OnAfter  time.Duration
	OffAfter time.Duration
	// MinOff is the rest after any automatic off, so the heater is never
	// switched back on straight away.
	MinOff time.Duration
	// MorningMinutes is the morning run's start, in minutes after midnight on
	// the boat's clock. MorningRun is how long it runs.
	MorningMinutes int
	MorningRun     time.Duration
	// FloorPct is the house bank charge at or below which the heater is cut
	// off shore.
	FloorPct float64
	// ManualRun is how long a press of On runs.
	ManualRun time.Duration
	// ShoreGone is how long the shore charger must be out of its charging
	// stages before the boat counts as off shore.
	ShoreGone time.Duration
	// StaleAfter is how old a reading's own timestamp may be before it counts
	// as missing.
	StaleAfter time.Duration
}

func defaultHotWaterConfig() hwConfig {
	return hwConfig{
		OnAfter:        5 * time.Minute,
		OffAfter:       10 * time.Minute,
		MinOff:         15 * time.Minute,
		MorningMinutes: 7 * 60,
		MorningRun:     time.Hour,
		FloorPct:       50,
		ManualRun:      time.Hour,
		ShoreGone:      60 * time.Second,
		StaleAfter:     10 * time.Minute,
	}
}

// hwRelay is the relay the operator chose, as the controller found it.
type hwRelay struct {
	// Set is false until the operator chooses a relay in Roles.
	Set bool
	// Path identifies the relay, so choosing another is not a switch change.
	Path string
	// SupportsPut is what the server says about the relay's metadata.
	// PutUnknown is true while that hasn't been answered (the server can't be
	// reached): an unanswered check is neither yes nor no.
	SupportsPut bool
	PutUnknown  bool
	// Known is false when the relay's state can't be read.
	Known bool
	On    bool
	// OnCircuit says the heater's item is a circuit. Name is the item's name,
	// for the alarm.
	OnCircuit bool
	// OnPump says the heater's item is a pump, which the heater rules never switch.
	OnPump bool
	Name   string
}

// hwReading is one charge-mode reading with the age of its own timestamp.
type hwReading struct {
	Present  bool
	Stage    string // "" when the value is null
	Age      time.Duration
	AgeKnown bool
}

// hwSource is one charging source: its path, the name the operator knows
// it by, and what it reads.
type hwSource struct {
	ID      string
	Label   string
	Reading hwReading
	// Unresolved is a watched solar item that gives no source to read: Why says
	// so, to finish "<Label> ...". It holds the charging rule off.
	Unresolved bool
	Why        string
}

// hwSoc is the house bank's charge in percent.
type hwSoc struct {
	Present  bool
	Pct      float64
	Age      time.Duration
	AgeKnown bool
}

// hwInput is one tick's readings.
type hwInput struct {
	Relay hwRelay
	// Shore is the shore charger, nil when the boat has none chosen.
	Shore *hwSource
	// Sources are the GX solar chargers the operator chose to watch.
	Sources []hwSource
	// Alternators are the alternators from Roles.
	Alternators []hwSource
	Soc         hwSoc
	// Pending is the state of a write sent and not yet seen on the relay, nil
	// when none is in flight. A relay change while it is set is our own.
	Pending *bool
}

// hwState is carried from tick to tick. The first group is stored (the
// controller writes it to the database when it changes); the second lives in
// memory only, so a restart starts the timers again.
type hwState struct {
	Mode          string
	ModeSource    string // "operator" or "outside"
	OverrideUntil time.Time
	// OverrideMinutes is the length asked for when the manual On began, so the
	// tile can say which button it was after a reload.
	OverrideMinutes int
	// OffSawLow and OffOnShore belong to a manual Off. OffOnShore says it was
	// pressed on shore. OffSawLow says the schedule has been seen not wanting
	// the heater since the press, so its next want is the edge that ends the
	// hold.
	OffSawLow  bool
	OffOnShore bool
	// LastAutoOff is when the heater was last switched off by the rules.
	LastAutoOff time.Time
	// MorningDate is the boat date the morning run was handled for, and
	// MorningEnd when the run ends (the start time if it was skipped or cut).
	MorningDate string
	MorningEnd  time.Time

	Started     bool
	ChargeOn    bool
	ChargeSince time.Time
	NoneSince   time.Time
	ShoreOn     bool
	ShoreSeen   time.Time
	RelaySeen   bool
	RelayOn     bool
	RelayPath   string
	// RelayNoOff is whether that switch was a circuit's or a pump's, which is
	// never sent an Off when the heater leaves it.
	RelayNoOff bool
}

type hwEvent struct {
	Kind string
	Text string
}

// hwProblem is something for the operator to hear about. The controller
// raises an alarm while it stays in the decision and clears it when it goes.
type hwProblem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type hwDecision struct {
	// Want is whether the relay should be on.
	Want bool
	// Reason is a short code, Text the sentence the tile shows.
	Reason string
	Text   string
	// Inactive is true while the heater isn't set up, so nothing is acted on.
	// NoWrite is true when the rules run but the relay can't be written (it
	// doesn't take commands, or that isn't known), so nothing is sent.
	Inactive      bool
	NoWrite       bool
	Mode          string
	OverrideUntil time.Time
	// Wants is whether the schedule (shore, morning run, charging) wants the
	// heater, whatever the mode. Shore says the boat is on shore power.
	Wants bool
	Shore bool
	// ScheduleSeen says Wants was worked out this tick. The early returns for
	// an unreadable relay or shore charger leave it false.
	ScheduleSeen bool
	// Events are things that happened this tick: a mode change, a morning
	// run, an outside switch.
	Events   []hwEvent
	Problems []hwProblem
	State    hwState
}

// hwCircuitProblem is the alarm of a heater whose item is a circuit.
func hwCircuitProblem(r hwRelay) hwProblem {
	name := r.Name
	if name == "" {
		name = "The hot water heater"
	}
	return hwProblem{
		ID:    "hot-water-circuit",
		Title: "Hot Water Heater On A Circuit",
		Body:  name + " is a circuit, and switching it would switch everything on it. Helmcentral leaves it alone.",
	}
}

// hwPumpProblem is the alarm of a heater whose item is a pump. The pump control
// leaves the heater's item out too, so nothing switches it until this is put right.
func hwPumpProblem(r hwRelay) hwProblem {
	name := r.Name
	if name == "" {
		name = "The hot water heater"
	}
	return hwProblem{
		ID:    "hot-water-pump",
		Title: "Hot Water Heater Is A Pump",
		Body:  name + " is a pump, so Helmcentral doesn't switch it as the heater. If it is running, stop it at its own switch. Then change its kind back, or choose another switch under Settings > Hot water.",
	}
}

// hwItemProblem is the alarm for a heater item whose kind rules out switching
// it, and false when the kind is fine.
func hwItemProblem(r hwRelay) (hwProblem, bool) {
	switch {
	case r.OnCircuit:
		return hwCircuitProblem(r), true
	case r.OnPump:
		return hwPumpProblem(r), true
	}
	return hwProblem{}, false
}

func hwStage(r hwReading) string { return strings.ToLower(strings.TrimSpace(r.Stage)) }

// hwChargingStage is an alternator's spare charge: absorption or float.
func hwChargingStage(stage string) bool { return stage == "absorption" || stage == "float" }

// hwSolarSpare is a solar charger's spare charge. The GX says "voltage/current
// limited" when the battery management is holding the charger back, which only
// happens when the bank has all it wants. "MPPT tracker active" and "off" are
// not spare.
func hwSolarSpare(mode string) bool { return mode == "voltage/current limited" }

func hwShoreStage(stage string) bool {
	switch stage {
	case "bulk", "absorption", "float", "storage":
		return true
	}
	return false
}

// hwDuration says a length of time the way the operator would.
func hwDuration(d time.Duration) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch {
	case d%time.Hour == 0 && d >= time.Hour:
		return plural(int(d/time.Hour), "hour")
	case d%time.Minute == 0 && d >= time.Minute:
		return plural(int(d/time.Minute), "minute")
	}
	return plural(int(d/time.Second), "second")
}

// decideHotWater is the whole rule set for one tick. It never reads a clock
// or touches anything: now and loc (the boat's zone) come in, and the new
// state comes out in the decision.
func decideHotWater(in hwInput, cfg hwConfig, st hwState, now time.Time, loc *time.Location) hwDecision {
	if st.Mode == "" {
		st.Mode = hwModeAuto
	}
	if loc == nil {
		loc = time.UTC
	}
	d := hwDecision{State: st}
	s := &d.State
	d.Mode = s.Mode

	switch {
	case !in.Relay.Set:
		d.Inactive, d.Reason, d.Text = true, "not_set_up", "Not set up"
		return d
	case !in.Relay.Known:
		d.Reason, d.Text = "relay_unreadable", "The relay's state can't be read"
		d.Problems = append(d.Problems, hwProblem{
			ID:    "hot-water-relay",
			Title: "Hot Water Relay Missing",
			Body:  "The hot water relay's state can't be read, so the heater is left as it is.",
		})
		if p, bad := hwItemProblem(in.Relay); bad {
			d.NoWrite = true
			d.Problems = append(d.Problems, p)
		}
		return d
	}

	if s.RelayPath != in.Relay.Path {
		// A different relay: what the last one did says nothing about this one.
		s.RelayPath, s.RelaySeen, s.RelayOn = in.Relay.Path, false, false
	}
	if p, bad := hwItemProblem(in.Relay); bad {
		// The heater's item is a circuit, which one switch would take everything
		// on with it, or a pump, which must never run with no time limit. The relay
		// path is kept, and neither is sent an Off when the heater leaves it.
		d.NoWrite = true
		d.Problems = append(d.Problems, p)
	} else if !in.Relay.SupportsPut {
		d.NoWrite = true
		body := "The hot water heater switch doesn't accept commands from Helmcentral, so the heater is left as it is."
		if in.Relay.PutUnknown {
			body = "SignalK can't be reached to check the hot water heater switch, so Helmcentral can't switch the heater."
		}
		d.Problems = append(d.Problems, hwProblem{ID: "hot-water-unavailable", Title: "Hot Water Switch Unavailable", Body: body})
	}

	first := !s.Started
	s.Started = true
	wasShore := s.ShoreOn
	fresh := func(r hwReading) bool { return r.AgeKnown && r.Age <= cfg.StaleAfter }

	// The house bank.
	socOK := in.Soc.Present && in.Soc.AgeKnown && in.Soc.Age <= cfg.StaleAfter
	below := socOK && in.Soc.Pct <= cfg.FloorPct
	if !socOK {
		d.Problems = append(d.Problems, hwProblem{
			ID:    "hot-water-soc",
			Title: "House Bank Reading Missing",
			Body:  "The house bank's charge can't be read, so the hot water heater stays off away from shore power.",
		})
	}

	// The charging sources. A source that doesn't report, or reports too long
	// ago, holds the charging rule off and is named.
	anyBad, charging := false, false
	for _, src := range in.Sources {
		if src.Unresolved {
			anyBad = true
			d.Problems = append(d.Problems, hwUnresolvedSolarProblem(src))
			continue
		}
		stage := hwStage(src.Reading)
		if !src.Reading.Present || stage == "" || !fresh(src.Reading) {
			anyBad = true
			d.Problems = append(d.Problems, hwSourceProblem(src))
			continue
		}
		if hwSolarSpare(stage) {
			charging = true
		}
	}
	for _, alt := range in.Alternators {
		stage := hwStage(alt.Reading)
		if !alt.Reading.Present || stage == "" {
			continue // null or absent: not charging
		}
		if !fresh(alt.Reading) {
			anyBad = true
			d.Problems = append(d.Problems, hwSourceProblem(alt))
			continue
		}
		if hwChargingStage(stage) {
			charging = true
		}
	}

	// A relay change nobody here asked for is somebody's hand on the switch.
	// It is read before anything can return, so a hold-off can't undo it
	// unrecorded.
	outsideSwitch := func(wants bool) {
		if in.Pending != nil || !s.RelaySeen || s.RelayOn == in.Relay.On {
			return
		}
		s.ModeSource = "outside"
		if in.Relay.On {
			s.Mode, s.OverrideUntil, s.OverrideMinutes = hwModeOn, now.Add(cfg.ManualRun), int(cfg.ManualRun/time.Minute)
			d.Events = append(d.Events, hwEvent{"outside", "The heater was switched on outside Helmcentral. It stays on for " + hwDuration(cfg.ManualRun) + "."})
		} else {
			s.Mode, s.OverrideUntil = hwModeOff, time.Time{}
			s.OffOnShore, s.OffSawLow = s.ShoreOn, !wants
			d.Events = append(d.Events, hwEvent{"outside", "The heater was switched off outside Helmcentral. It stays off."})
		}
	}

	// Shore power, with the 60-second grace before it counts as gone.
	if in.Shore != nil {
		r := in.Shore.Reading
		stage := hwStage(r)
		if !r.Present || stage == "" || !fresh(r) {
			d.Problems = append(d.Problems, hwProblem{
				ID:    "hot-water-shore",
				Title: "Shore Charger Reading Missing",
				Body:  fmt.Sprintf("%s isn't reporting, so the hot water heater is held off.", hwLabel(*in.Shore)),
			})
			d.Shore = s.ShoreOn
			outsideSwitch(false)
			s.RelaySeen, s.RelayOn = true, in.Relay.On
			hwFinish(&d, in, now, false, "shore_unreadable", "Off: the shore charger can't be read", loc)
			return d
		}
		if hwShoreStage(stage) {
			s.ShoreOn, s.ShoreSeen = true, now
		} else if s.ShoreOn && now.Sub(s.ShoreSeen) >= cfg.ShoreGone {
			s.ShoreOn = false
		}
	} else {
		s.ShoreOn = false
	}
	d.Shore = s.ShoreOn

	// The charging rule, off shore only. It starts from what it sees on the
	// first tick and when shore power leaves, so neither waits five minutes.
	if s.ShoreOn {
		s.ChargeOn, s.ChargeSince, s.NoneSince = false, time.Time{}, time.Time{}
	} else {
		verdict := charging && !anyBad
		switch {
		case first || wasShore:
			s.ChargeOn, s.ChargeSince, s.NoneSince = verdict, time.Time{}, time.Time{}
		case !s.ChargeOn:
			if verdict {
				if s.ChargeSince.IsZero() {
					s.ChargeSince = now
				}
				if now.Sub(s.ChargeSince) >= cfg.OnAfter {
					s.ChargeOn, s.NoneSince = true, time.Time{}
				}
			} else {
				s.ChargeSince = time.Time{}
			}
		default:
			if verdict {
				s.NoneSince = time.Time{}
			} else {
				if s.NoneSince.IsZero() {
					s.NoneSince = now
				}
				if now.Sub(s.NoneSince) >= cfg.OffAfter {
					s.ChargeOn, s.ChargeSince, s.NoneSince = false, time.Time{}, time.Time{}
				}
			}
		}
		if anyBad {
			s.ChargeOn, s.ChargeSince, s.NoneSince = false, time.Time{}, time.Time{}
		}
	}

	// The morning run: once per boat date, started when the boat's clock
	// reaches the time (late if the program wasn't running, or the clock
	// jumped past it, but never past the end of its window).
	local := now.In(loc)
	date := local.Format("2006-01-02")
	at := time.Date(local.Year(), local.Month(), local.Day(), cfg.MorningMinutes/60, cfg.MorningMinutes%60, 0, 0, loc)
	// Only inside its own window: a restart at 07:20 runs until 08:00, and one
	// at or after 08:00 doesn't run that day, nor count as a skip.
	windowEnd := at.Add(cfg.MorningRun)
	if s.MorningDate != date && !now.Before(at) && now.Before(windowEnd) {
		switch {
		case s.ShoreOn || (socOK && !below):
			s.MorningDate, s.MorningEnd = date, windowEnd
			d.Events = append(d.Events, hwEvent{"morning_start", fmt.Sprintf("Morning run started, until %s.", boatClock(windowEnd, loc))})
		case socOK && below:
			s.MorningDate, s.MorningEnd = date, now
			d.Events = append(d.Events, hwEvent{"morning_skipped", fmt.Sprintf("Morning run skipped: the house bank is at %.0f%%.", in.Soc.Pct)})
		}
	}
	morning := !s.MorningEnd.IsZero() && now.Before(s.MorningEnd)

	wants := s.ShoreOn || morning || s.ChargeOn
	d.Wants, d.ScheduleSeen = wants, true
	wantReason, wantText := "idle", "Off: nothing is charging"
	switch {
	case s.ShoreOn:
		wantReason, wantText = "shore", "On: shore power"
	case morning:
		wantReason, wantText = "morning", "On: morning run until "+boatClock(s.MorningEnd, loc)
	case s.ChargeOn:
		wantReason, wantText = "charging", "On: the batteries are charging"
	}

	toAuto := func(kind, text string) {
		s.Mode, s.ModeSource, s.OverrideUntil = hwModeAuto, "", time.Time{}
		s.OffSawLow, s.OffOnShore = false, false
		d.Events = append(d.Events, hwEvent{kind, text})
	}

	outsideSwitch(wants)
	s.RelaySeen, s.RelayOn = true, in.Relay.On

	// A manual On ends with its hour. A manual Off ends at the schedule's next
	// off-to-on, or, on shore, when shore power goes or Auto is pressed.
	switch s.Mode {
	case hwModeOn:
		if !now.Before(s.OverrideUntil) {
			toAuto("mode_auto", "The manual run ended. The heater is back on Auto.")
		}
	case hwModeOff:
		switch {
		case s.OffOnShore:
			if !s.ShoreOn {
				toAuto("mode_auto", "Shore power has gone, so the heater is back on Auto.")
			}
		case s.ShoreOn:
			toAuto("mode_auto", "Shore power arrived, so the heater is back on Auto.")
		case !wants:
			s.OffSawLow = true
		case s.OffSawLow:
			toAuto("mode_auto", "The heater is back on Auto.")
		}
	}

	// Off shore the house bank decides first.
	if !s.ShoreOn {
		if !socOK {
			hwFinish(&d, in, now, false, "soc_unreadable", "Off: the house bank's charge can't be read", loc)
			return d
		}
		if below {
			if s.Mode == hwModeOn {
				toAuto("floor_cut", fmt.Sprintf("The manual run was cut: the house bank is at %.0f%%.", in.Soc.Pct))
			}
			if morning {
				s.MorningEnd = now
				d.Events = append(d.Events, hwEvent{"floor_cut", fmt.Sprintf("The morning run was cut: the house bank is at %.0f%%.", in.Soc.Pct)})
			}
			if in.Relay.On {
				d.Problems = append(d.Problems, hwProblem{
					ID:    "hot-water-failsafe",
					Title: "Hot Water Heater On Low",
					Body:  fmt.Sprintf("The hot water heater is on with the house bank at %.0f%%.", in.Soc.Pct),
				})
			}
			hwFinish(&d, in, now, false, "floor", fmt.Sprintf("Off: the house bank is at %.0f%%", in.Soc.Pct), loc)
			return d
		}
	}

	switch s.Mode {
	case hwModeOn:
		hwFinish(&d, in, now, true, "manual_on", "On: switched on by hand until "+boatClock(s.OverrideUntil, loc), loc)
	case hwModeOff:
		hwFinish(&d, in, now, false, "manual_off", "Off: switched off by hand", loc)
	default:
		switch {
		case !wants:
			hwFinish(&d, in, now, false, wantReason, wantText, loc)
		case !in.Relay.On && !s.ShoreOn && !s.LastAutoOff.IsZero() && now.Before(s.LastAutoOff.Add(cfg.MinOff)):
			hwFinish(&d, in, now, false, "min_off", "Off: resting until "+boatClock(s.LastAutoOff.Add(cfg.MinOff), loc), loc)
		default:
			hwFinish(&d, in, now, true, wantReason, wantText, loc)
		}
	}
	return d
}

// hwFinish records the answer. An off while the relay is on and the mode is
// Auto starts the rest.
func hwFinish(d *hwDecision, in hwInput, now time.Time, want bool, reason, text string, _ *time.Location) {
	d.Want, d.Reason, d.Text = want, reason, text
	d.Mode, d.OverrideUntil = d.State.Mode, d.State.OverrideUntil
	if !want && in.Relay.On && d.State.Mode == hwModeAuto {
		d.State.LastAutoOff = now
	}
}

func hwLabel(src hwSource) string {
	if l := strings.TrimSpace(src.Label); l != "" {
		return l
	}
	return "A charging source"
}

// hwUnresolvedSolarProblem is the standing problem of a watched solar item that
// has no solar source to read. Its id carries the item's id, so two such items
// are two problems.
func hwUnresolvedSolarProblem(src hwSource) hwProblem {
	// With no name to give, the card says "A watched solar charger" and never an id.
	subject := "A watched solar charger " + src.Why
	if l := strings.TrimSpace(src.Label); l != "" {
		subject = l + " is watched for spare solar but " + src.Why
	}
	return hwProblem{
		ID:    "hot-water-solar-item:" + strings.TrimPrefix(src.ID, "item:"),
		Title: "Hot Water Solar Charger Not Set",
		Body:  subject + ", so the heater runs only on shore power, the morning run or your say. Choose the solar chargers again under Settings > Hot water.",
	}
}

func hwSourceProblem(src hwSource) hwProblem {
	return hwProblem{
		ID:    "hot-water-source:" + src.ID,
		Title: "Hot Water Reading Missing",
		Body:  fmt.Sprintf("%s isn't reporting, so the hot water heater runs only on shore power, the morning run or your say.", hwLabel(src)),
	}
}

// applyHotWaterMode is a press of On, Off or Auto. last is the most recent
// decision, which says whether the schedule wants the heater and whether the
// boat is on shore, the two things a manual Off waits on.
func applyHotWaterMode(st hwState, mode string, last hwDecision, cfg hwConfig, now time.Time) (hwState, hwEvent) {
	st.ModeSource = "operator"
	switch mode {
	case hwModeOn:
		st.Mode, st.OverrideUntil, st.OverrideMinutes = hwModeOn, now.Add(cfg.ManualRun), int(cfg.ManualRun/time.Minute)
		st.OffSawLow, st.OffOnShore = false, false
		return st, hwEvent{"manual_on", "Switched on by hand for " + hwDuration(cfg.ManualRun) + "."}
	case hwModeOff:
		st.Mode, st.OverrideUntil = hwModeOff, time.Time{}
		// An unreadable relay stops the decision before it works out the
		// schedule, so the carried shore state stands in and the schedule is
		// not seen low unless this decision worked it out: the Off holds until it next turns on.
		st.OffOnShore, st.OffSawLow = st.ShoreOn, last.ScheduleSeen && !last.Wants
		return st, hwEvent{"manual_off", "Switched off by hand."}
	}
	st.Mode, st.ModeSource, st.OverrideUntil = hwModeAuto, "", time.Time{}
	st.OffSawLow, st.OffOnShore = false, false
	return st, hwEvent{"mode_auto", "Back on Auto."}
}
