package main

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func newTestHotWaterStore(t *testing.T) *hotWaterStore {
	t.Helper()
	s, err := newHotWaterStore(filepath.Join(t.TempDir(), "helmcentral.sqlite"))
	if err != nil {
		t.Fatalf("newHotWaterStore: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestHotWaterStoreStartsAuto(t *testing.T) {
	s := newTestHotWaterStore(t)
	v, err := s.loadState()
	if err != nil || v.Mode != hwModeAuto {
		t.Fatalf("new install: %+v %v", v, err)
	}
	set, err := s.loadSettings()
	if err != nil || set != defaultHotWaterSettings() {
		t.Fatalf("new install settings: %+v %v", set, err)
	}
}

func TestHotWaterStateRoundTrip(t *testing.T) {
	s := newTestHotWaterStore(t)
	at := time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)
	st := hwState{
		Mode: hwModeOff, ModeSource: "outside", OverrideUntil: at.Add(time.Hour), OverrideMinutes: 120, OffSawLow: true, OffOnShore: true,
		LastAutoOff: at, MorningDate: "2026-12-01", MorningEnd: at.Add(time.Hour),
	}
	w := hwWriteRecord{Want: true, At: at, BackoffUntil: at.Add(time.Minute), BackoffDelay: time.Minute}
	if err := s.saveState(savedOf(st, w)); err != nil {
		t.Fatal(err)
	}
	got, err := s.loadState()
	if err != nil {
		t.Fatal(err)
	}
	gotSt, gotW := got.state()
	if gotSt != st || gotW != w {
		t.Fatalf("round trip:\n got %+v %+v\nwant %+v %+v", gotSt, gotW, st, w)
	}
	// Saving again replaces the one row.
	st.Mode = hwModeAuto
	if err := s.saveState(savedOf(st, w)); err != nil {
		t.Fatal(err)
	}
	got, _ = s.loadState()
	if got.Mode != hwModeAuto {
		t.Fatalf("second save: %+v", got)
	}
}

func TestHotWaterEventsAreTrimmedAndNewestFirst(t *testing.T) {
	s := newTestHotWaterStore(t)
	at := time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)
	for i := 0; i < hotWaterEventsKept+20; i++ {
		if err := s.addEvent(at.Add(time.Duration(i)*time.Second), "on", fmt.Sprintf("event %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.recentEvents(1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != hotWaterEventsKept || got[0].Text != fmt.Sprintf("event %d", hotWaterEventsKept+19) {
		t.Fatalf("kept %d, newest %q", len(got), got[0].Text)
	}
}

func TestHotWaterSettingsValidateAndRoundTrip(t *testing.T) {
	s := newTestHotWaterStore(t)
	h := defaultHotWaterSettings()
	h.MorningTime = "06:30"
	h.FloorPercent = 40
	if f, m := h.validate(); f != "" {
		t.Fatalf("valid settings refused: %s %s", f, m)
	}
	if err := s.saveSettings(h); err != nil {
		t.Fatal(err)
	}
	got, err := s.loadSettings()
	if err != nil || got != h {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if c := got.config(); c.MorningMinutes != 6*60+30 || c.FloorPct != 40 || c.OnAfter != 5*time.Minute {
		t.Fatalf("config: %+v", c)
	}
	for field, mutate := range map[string]func(*hotWaterSettings){
		"morning_time":     func(h *hotWaterSettings) { h.MorningTime = "7am" },
		"floor_percent":    func(h *hotWaterSettings) { h.FloorPercent = 101 },
		"on_after_minutes": func(h *hotWaterSettings) { h.OnAfterMinutes = 0 },
	} {
		bad := defaultHotWaterSettings()
		mutate(&bad)
		if f, _ := bad.validate(); f != field {
			t.Fatalf("%s: validate named %q", field, f)
		}
	}
}

func TestHotWaterStoreAddsOverrideMinutesToAnOlderTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hw.sqlite")
	s, err := newHotWaterStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`ALTER TABLE hot_water_state DROP COLUMN override_minutes`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = newHotWaterStore(path)
	if err != nil {
		t.Fatalf("reopen an older table: %v", err)
	}
	defer s.Close()
	if err := s.saveState(hwSaved{Mode: hwModeOn, OverrideUntil: 100, OverrideMinutes: 60}); err != nil {
		t.Fatal(err)
	}
	got, err := s.loadState()
	if err != nil || got.OverrideMinutes != 60 {
		t.Fatalf("got %+v %v", got, err)
	}
}
