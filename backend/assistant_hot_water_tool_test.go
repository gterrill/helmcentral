package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hotWaterToolDeps(r *hwRig) assistantToolDeps {
	return assistantToolDeps{
		hotWater: func() (hotWaterStatus, hotWaterSettings, error) {
			st, err := r.c.status()
			if err != nil {
				return st, hotWaterSettings{}, err
			}
			set, err := r.c.store.loadSettings()
			return st, set, err
		},
		vesselState: func() (vesselStateData, error) { return vesselStateData{}, nil },
	}
}

func runHotWaterTool(t *testing.T, d assistantToolDeps) hotWaterToolResult {
	t.Helper()
	out, _, err := d.execute(context.Background(), "hot_water_status", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("hot_water_status: %v", err)
	}
	var res hotWaterToolResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("result is not JSON: %v\n%s", err, out)
	}
	return res
}

func TestHotWaterStatusToolIsAReadTool(t *testing.T) {
	tool := lookupMateTool("hot_water_status")
	if tool == nil {
		t.Fatal("hot_water_status is not registered")
	}
	if tool.effect != effectReads {
		t.Fatalf("effect = %v, want effectReads", tool.effect)
	}
	if !tool.reaches(audienceMCP) {
		t.Fatal("an outside assistant may read the heater")
	}
	if tool.reaches(audienceAlarmReview) || tool.reaches(audienceWatchReview) {
		t.Fatal("a review has no use for the heater and is not granted it")
	}
}

func TestHotWaterStatusToolOnShore(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.setStage(hwTestShore, "bulk")
	r.tick()
	r.setRelay(true)
	r.tick()
	res := runHotWaterTool(t, hotWaterToolDeps(r))
	if res.Heater != "on" || res.Mode != "Auto" || !res.OnShore {
		t.Fatalf("heater/mode/shore: %+v", res)
	}
	if !strings.Contains(res.Reason, "shore power") {
		t.Fatalf("reason in plain words: %q", res.Reason)
	}
	if len(res.RecentChanges) == 0 || res.RecentChanges[0].Source != "Auto" || !strings.Contains(res.RecentChanges[0].What, "shore power") {
		t.Fatalf("recent changes: %+v", res.RecentChanges)
	}
	if res.RecentChanges[0].At == "" || strings.Contains(res.RecentChanges[0].At, "T12:") {
		t.Fatalf("times are boat-time labels, not RFC3339: %q", res.RecentChanges[0].At)
	}
	if res.Settings.FloorPercent != 50 || res.Settings.MorningTime != "07:00" || res.Settings.OnAfterMinutes != 5 {
		t.Fatalf("settings that explain why: %+v", res.Settings)
	}
	if res.Problems == nil {
		t.Fatal("problems is an empty list, not null")
	}
}

func TestHotWaterStatusToolManualOnSaysUntilWhen(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	if err := r.c.setMode(hwModeOn, 60, r.now); err != nil {
		t.Fatal(err)
	}
	r.tick()
	res := runHotWaterTool(t, hotWaterToolDeps(r))
	if !strings.HasPrefix(res.Mode, "On by hand until ") {
		t.Fatalf("mode: %q", res.Mode)
	}
	if res.ModeUntil == "" {
		t.Fatalf("mode_until missing: %+v", res)
	}
}

func TestHotWaterStatusToolManualOff(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	if err := r.c.setMode(hwModeOff, 0, r.now); err != nil {
		t.Fatal(err)
	}
	r.tick()
	res := runHotWaterTool(t, hotWaterToolDeps(r))
	if res.Mode != "Off by hand" {
		t.Fatalf("mode: %q", res.Mode)
	}
	if res.RecentChanges[0].Source != "Helm" {
		t.Fatalf("a press is made at the helm: %+v", res.RecentChanges)
	}
}

func TestHotWaterStatusToolReportsProblems(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.samples[hwTestShore] = telemetrySample{}
	r.advance(2 * time.Minute)
	res := runHotWaterTool(t, hotWaterToolDeps(r))
	if len(res.Problems) == 0 || res.Problems[0].Title == "" {
		t.Fatalf("a missing shore reading is a problem: %+v", res)
	}
}

func TestHotWaterStatusToolNotSetUpSaysSo(t *testing.T) {
	r := newHWRig(t)
	r.wiring.RelayPath = ""
	r.tick()
	res := runHotWaterTool(t, hotWaterToolDeps(r))
	if res.Heater != "not set up" {
		t.Fatalf("heater: %q", res.Heater)
	}
	if !strings.Contains(res.Reason, "Settings > Hot water") || strings.Contains(res.Reason, "Roles") {
		t.Fatalf("reason names where to set it up: %q", res.Reason)
	}
}

func TestHotWaterStatusToolNotWiredFails(t *testing.T) {
	_, _, err := assistantToolDeps{}.execute(context.Background(), "hot_water_status", json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), "hot_water_status") {
		t.Fatalf("an unwired tool says so: %v", err)
	}
}

func TestHotWaterStatusToolIsInThePrompt(t *testing.T) {
	prompt := buildAssistantSystemPrompt(basePromptContext())
	if !strings.Contains(prompt, "hot_water_status") {
		t.Fatal("the prompt does not tell Mate to use hot_water_status")
	}
	if !strings.Contains(prompt, "the hot water heater") || !strings.Contains(prompt, "You can never operate the boat") {
		t.Fatal("the never-operate line must name the heater and stay")
	}
}

func hotWaterLiteralDeps(st hotWaterStatus) assistantToolDeps {
	return assistantToolDeps{
		hotWater: func() (hotWaterStatus, hotWaterSettings, error) {
			return st, defaultHotWaterSettings(), nil
		},
		vesselState: func() (vesselStateData, error) { return vesselStateData{}, nil },
	}
}

func TestHotWaterStatusToolOutsideSwitchWording(t *testing.T) {
	t.Setenv("BOAT_ZONE_FILE", filepath.Join(t.TempDir(), "boat_zone.json"))
	resetBoatZoneState() // no fix has ever been seen
	t.Cleanup(resetBoatZoneState)
	until := time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC)
	st := hotWaterStatus{State: "on", Mode: hwModeOn, ModeSource: "outside", OverrideUntil: &until, Text: "On: shore power", relayKnown: true, relayOn: true,
		Problems: []hwProblem{}, Events: []hotWaterEvent{}}
	res := runHotWaterTool(t, hotWaterLiteralDeps(st))
	if !strings.HasPrefix(res.Mode, "Switched on outside Helmcentral until ") || res.Reason != res.Mode {
		t.Fatalf("mode %q reason %q", res.Mode, res.Reason)
	}
	if !strings.HasSuffix(res.ModeUntil, " UTC") || !strings.HasSuffix(res.Mode, res.ModeUntil) {
		t.Fatalf("until label carries the no-fix UTC rule: mode %q until %q", res.Mode, res.ModeUntil)
	}
	st = hotWaterStatus{State: "off", Mode: hwModeOff, ModeSource: "outside", OnShore: true, Text: "On: shore power", relayKnown: true,
		Problems: []hwProblem{}, Events: []hotWaterEvent{}}
	res = runHotWaterTool(t, hotWaterLiteralDeps(st))
	if res.Mode != "Switched off outside Helmcentral" || res.Reason != "Switched off outside Helmcentral - press Auto to resume" {
		t.Fatalf("mode %q reason %q", res.Mode, res.Reason)
	}
}

func TestHotWaterStatusToolReasonFollowsManualMode(t *testing.T) {
	st := hotWaterStatus{State: "off", Mode: hwModeOff, Text: "On: the batteries are charging", relayKnown: true,
		Problems: []hwProblem{}, Events: []hotWaterEvent{}}
	res := runHotWaterTool(t, hotWaterLiteralDeps(st))
	if res.Reason != "Off by hand" {
		t.Fatalf("reason must match the mode, got %q", res.Reason)
	}
	if !strings.Contains(res.AutoWould, "the batteries are charging") || !strings.Contains(res.AutoWould, "presses Auto") {
		t.Fatalf("auto_would: %q", res.AutoWould)
	}
	st.Mode, st.Text = hwModeAuto, "Off: nothing is charging"
	res = runHotWaterTool(t, hotWaterLiteralDeps(st))
	if res.AutoWould != "" || res.Reason != "Off: nothing is charging" {
		t.Fatalf("in Auto the reason is the controller's: %+v", res)
	}
}

func TestHotWaterStatusToolKnownRelayWhenNotWritable(t *testing.T) {
	prob := hwProblem{ID: "hot-water-no-put", Title: "Hot Water Switch Unavailable", Body: "The relay doesn't take commands."}
	st := hotWaterStatus{State: "unavailable", Mode: hwModeAuto, Text: "Off: the relay doesn't take commands", relayKnown: true, relayOn: true,
		Problems: []hwProblem{prob}, Events: []hotWaterEvent{}}
	res := runHotWaterTool(t, hotWaterLiteralDeps(st))
	if res.Heater != "on" || len(res.Problems) != 1 {
		t.Fatalf("a readable relay is reported: %+v", res)
	}
	st.relayKnown = false
	res = runHotWaterTool(t, hotWaterLiteralDeps(st))
	if res.Heater != "unknown" {
		t.Fatalf("an unreadable relay is unknown: %q", res.Heater)
	}
}

func TestHotWaterStatusToolStartingHasNoMode(t *testing.T) {
	st := hotWaterStatus{State: "starting", Mode: hwModeAuto, Problems: []hwProblem{}, Events: []hotWaterEvent{}}
	res := runHotWaterTool(t, hotWaterLiteralDeps(st))
	if res.Heater != "starting" || res.Mode != "not known yet" || res.ModeUntil != "" {
		t.Fatalf("starting: %+v", res)
	}
}

func TestHotWaterForMateFailsWithNoStore(t *testing.T) {
	old := globalHotWater
	globalHotWater = newHotWaterController()
	defer func() { globalHotWater = old }()
	if _, _, err := hotWaterForMate(); err == nil {
		t.Fatal("a missing store is an error, not an inactive heater")
	}
}

func TestHotWaterStatusProblemsAreSortedByID(t *testing.T) {
	r := newHWRig(t)
	r.tick()
	r.c.mu.Lock()
	for _, id := range []string{"hot-water-c", "hot-water-a", "hot-water-b", "hot-water-d"} {
		r.c.raised[id] = hwProblem{ID: id}
	}
	r.c.mu.Unlock()
	for i := 0; i < 20; i++ {
		st, _ := r.c.status()
		for j := 1; j < len(st.Problems); j++ {
			if st.Problems[j-1].ID > st.Problems[j].ID {
				t.Fatalf("not sorted: %+v", st.Problems)
			}
		}
	}
}
