package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// hot_water_status tells Mate why the hot water heater is on or off. It only
// reads: the heater is run by the controller in hot_water.go and switched from
// the Hot Water tile, never by Mate.

// hotWaterToolRecentChanges is how many of the latest log lines the tool gives.
const hotWaterToolRecentChanges = 5

type hotWaterToolChange struct {
	At     string `json:"at"`
	What   string `json:"what"`
	Source string `json:"source"`
}

type hotWaterToolProblem struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// hotWaterToolSettings are the settings that decide the "why". Times are
// minutes, the floor is percent of the house bank, the morning time is on the
// boat's clock.
type hotWaterToolSettings struct {
	FloorPercent      float64 `json:"floor_percent"`
	MorningTime       string  `json:"morning_time"`
	MorningRunMinutes int     `json:"morning_run_minutes"`
	OnAfterMinutes    int     `json:"on_after_minutes"`
	OffAfterMinutes   int     `json:"off_after_minutes"`
	MinOffMinutes     int     `json:"min_off_minutes"`
	ManualRunMinutes  int     `json:"manual_run_minutes"`
	ShoreGoneSeconds  int     `json:"shore_gone_seconds"`
	StaleAfterMinutes int     `json:"stale_after_minutes"`
}

type hotWaterToolResult struct {
	// Heater is the relay's own reading, "on" or "off", or "unknown" when it
	// cannot be read, "not set up" or "starting".
	Heater string `json:"heater"`
	// Mode is "Auto", "On by hand until <time>", "Off by hand", the same two
	// "Switched ... outside Helmcentral" when the relay was flipped elsewhere,
	// or "not known yet" while Helmcentral is starting.
	Mode string `json:"mode"`
	// ModeUntil is when a manual On ends, as a boat-time label.
	ModeUntil string `json:"mode_until,omitempty"`
	// Reason is why the heater is as it is. During a manual mode it is the
	// mode itself; AutoWould then says what Auto would do.
	Reason        string                `json:"reason"`
	AutoWould     string                `json:"auto_would,omitempty"`
	OnShore       bool                  `json:"on_shore"`
	Problems      []hotWaterToolProblem `json:"problems"`
	RecentChanges []hotWaterToolChange  `json:"recent_changes"`
	Settings      hotWaterToolSettings  `json:"settings"`
	Note          string                `json:"note"`
}

const hotWaterToolNote = "Read only: Mate cannot switch the heater. To change it the operator uses the Hot Water tile (1 h, 2 h, Off, Auto)."

// hotWaterEventSource says who made a change, the way the tile's log does.
func hotWaterEventSource(e hotWaterEvent) string {
	switch e.Kind {
	case "manual_on", "manual_off":
		return "Helm"
	case "outside":
		return "Outside Helmcentral"
	case "write_failed":
		return "Fault"
	case "settings":
		return "Settings"
	case "mode_auto":
		if strings.HasPrefix(e.Text, "Back on Auto") {
			return "Helm"
		}
		return "Auto"
	case "on", "off":
		if strings.Contains(strings.ToLower(e.Text), "by hand") {
			return "Helm"
		}
		return "Auto"
	}
	return "Auto"
}

// hotWaterEventWhat is a log line without the "On: " and "Off: " inside it.
func hotWaterEventWhat(text string) string {
	for _, sep := range []string{". On: ", ". Off: "} {
		if i := strings.Index(text, sep); i >= 0 {
			return text[:i] + " - " + text[i+len(sep):]
		}
	}
	return text
}

func (d assistantToolDeps) executeHotWaterStatus(ctx context.Context, _ json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if d.hotWater == nil {
		return "", errors.New("hot_water_status: the hot water heater is not wired in")
	}
	st, set, err := d.hotWater()
	if err != nil {
		return "", fmt.Errorf("hot_water_status: %w", err)
	}
	bt := d.boatTime()
	res := hotWaterToolResult{
		Problems:      []hotWaterToolProblem{},
		RecentChanges: []hotWaterToolChange{},
		Note:          hotWaterToolNote,
		OnShore:       st.OnShore,
		Reason:        st.Text,
		Settings: hotWaterToolSettings{
			FloorPercent: set.FloorPercent, MorningTime: set.MorningTime, MorningRunMinutes: set.MorningRunMinutes,
			OnAfterMinutes: set.OnAfterMinutes, OffAfterMinutes: set.OffAfterMinutes, MinOffMinutes: set.MinOffMinutes,
			ManualRunMinutes: set.ManualRunMinutes, ShoreGoneSeconds: set.ShoreGoneSeconds, StaleAfterMinutes: set.StaleAfterMinutes,
		},
	}
	outside := st.ModeSource == "outside"
	switch st.State {
	case "not_set_up":
		res.Heater = "not set up"
		res.Reason = "The heater's switch isn't chosen yet, so Helmcentral leaves the heater alone. The operator chooses it under Settings > Hot water, or with Set up on the Hot Water tile. Once chosen, the heater is an equipment item called by the name the operator gave it."
		res.Mode = "Auto"
	case "starting":
		res.Heater = "starting"
		res.Mode = "not known yet"
		res.Reason = "Helmcentral has only just started and hasn't read the heater yet."
	default:
		// The relay's own reading comes first: a heater that can't be
		// switched is still on or off, and the problem says why.
		switch {
		case !st.relayKnown:
			res.Heater = "unknown"
		case st.relayOn:
			res.Heater = "on"
		default:
			res.Heater = "off"
		}
		switch st.Mode {
		case hwModeOn:
			lead := "On by hand"
			if outside {
				lead = "Switched on outside Helmcentral"
			}
			res.Mode = lead
			if st.OverrideUntil != nil {
				res.ModeUntil = bt.DayClock(*st.OverrideUntil)
				res.Mode = lead + " until " + res.ModeUntil
			}
			res.Reason = res.Mode
		case hwModeOff:
			res.Mode = "Off by hand"
			if outside {
				res.Mode = "Switched off outside Helmcentral"
			}
			res.Reason = res.Mode
			if st.OnShore {
				res.Reason += " - press Auto to resume"
			}
		default:
			res.Mode = "Auto"
		}
		if st.Mode == hwModeOn || st.Mode == hwModeOff {
			res.AutoWould = "If the operator presses Auto: " + st.Text
		}
	}
	for _, p := range st.Problems {
		res.Problems = append(res.Problems, hotWaterToolProblem{Title: p.Title, Body: p.Body})
	}
	for i, e := range st.Events {
		if i >= hotWaterToolRecentChanges {
			break
		}
		res.RecentChanges = append(res.RecentChanges, hotWaterToolChange{
			At: bt.DayClock(e.At.In(time.UTC)), What: hotWaterEventWhat(e.Text), Source: hotWaterEventSource(e),
		})
	}
	out, err := json.Marshal(res)
	if err != nil {
		return "", fmt.Errorf("hot_water_status: %w", err)
	}
	return string(out), nil
}

var mateToolHotWaterStatus = mateTool{
	name:      "hot_water_status",
	effect:    effectReads,
	audiences: audienceMCPOnly,
	function: openRouterFunctionDef{
		Description: "Say whether the hot water heater is on or off and why. Returns the heater's state, its mode (Auto, " +
			"On by hand until a time, or Off by hand), the reason in plain words, whether the boat is on shore power, any " +
			"problems (a missing reading, a relay that isn't answering), the last few changes with who made them (Auto, " +
			"Helm, Outside Helmcentral, Fault or Settings), and the settings that decide the answer: the house bank floor, " +
			"the morning run and the timers (morning_time is a 24-hour setting, such as 07:00). During a manual mode, reason is the mode and auto_would says what Auto would do once the operator presses Auto. Use it for \"why is the hot water off?\" and \"will the heater come on?\"; answer " +
			"from its reason and settings and never guess. Times are boat-time labels: quote them as given. When the heater " +
			"is not set up, say so and where it is chosen. This tool only reads. You cannot switch the heater: tell the " +
			"operator to use the Hot Water tile.",
		Parameters: json.RawMessage(`{"type": "object", "properties": {}}`),
	},
	execute: plainTool(assistantToolDeps.executeHotWaterStatus),
	subject: fixedSubject("the hot water heater"),
	describe: func(args json.RawMessage) string {
		return "Checking the hot water heater…"
	},
}

// hotWaterForMate reads the running controller's status and the saved
// settings. A missing store is an error, not an idle heater.
func hotWaterForMate() (hotWaterStatus, hotWaterSettings, error) {
	if globalHotWater == nil || globalHotWater.store == nil {
		return hotWaterStatus{}, hotWaterSettings{}, errors.New("the hot water heater's store did not load")
	}
	st, err := globalHotWater.status()
	if err != nil {
		return st, hotWaterSettings{}, err
	}
	set, err := globalHotWater.store.loadSettings()
	return st, set, err
}
