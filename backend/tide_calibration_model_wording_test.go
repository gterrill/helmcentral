package main

import (
	"strings"
	"testing"
	"time"
)

// A tide that comes from the position model is flagged on the verdict, with or
// without a calibration, so the page and Mate stop calling it a station.
func TestLowWaterFlagsAPositionTide(t *testing.T) {
	state := vesselStateData{Depth: 4, DepthLastUpdateAge: 2, DraftM: 1.2}
	margin := func() (float64, error) { return 0.5, nil }
	origRegistry, origOrder := tideProviderRegistry, tideProviderOrder
	tideProviderRegistry, tideProviderOrder = map[string]tideProvider{}, nil
	t.Cleanup(func() { tideProviderRegistry, tideProviderOrder = origRegistry, origOrder })
	registerTideProvider(newMSLStub(lwNow))
	for provider, want := range map[string]bool{"open-meteo": true, "": false} {
		tide := func() (tideTodayResponse, error) {
			return *lwTide(func(r *tideTodayResponse) { r.Provider = provider }), nil
		}
		got, err := buildLowWater(state, tide, margin, nil, lwNow)
		if err != nil || got.Status != lowWaterOK {
			t.Fatalf("%q: %+v, %v", provider, got, err)
		}
		if got.TideIsPoint != want {
			t.Errorf("provider %q: TideIsPoint = %v, want %v", provider, got.TideIsPoint, want)
		}
	}
}

func TestMateWhyNamesTheTideModelForAPosition(t *testing.T) {
	for _, code := range []string{tideCalTooFewReadings, tideCalImplausibleFit, tideCalNoTideCurve} {
		station := calibrationWhy(code, false)
		model := calibrationWhy(code, true)
		if !strings.Contains(station, "station") {
			t.Errorf("%s: station wording lost: %q", code, station)
		}
		if strings.Contains(model, "station") || !strings.Contains(model, "tide model") {
			t.Errorf("%s: model wording = %q", code, model)
		}
	}
	for _, code := range []string{tideCalTooScattered, tideCalNoRecentReading, tideCalNoClearanceSet} {
		if calibrationWhy(code, true) != calibrationNotReadyWhy[code] {
			t.Errorf("%s changed for a position", code)
		}
	}
}

func TestMateCalibrationUsesModelWordingForAPosition(t *testing.T) {
	c := &lowWaterCalibration{NotReady: tideCalImplausibleFit, StationIsPoint: true}
	out, err := assistantToolDeps{}.vesselStatusCalibrationFor(c, func(*float64) (*statusValue, error) { return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.NotReadyWhy, "station") || !strings.Contains(out.NotReadyWhy, "tide model") {
		t.Errorf("why = %q", out.NotReadyWhy)
	}
}

// Minutes at the end of the search are no measurement, so get_vessel_status does
// not quote them, and says what is known instead, as get_tides does.
func TestMateCalibrationQuotesNoTimingFromTheLimitOfTheSearch(t *testing.T) {
	none := func(*float64) (*statusValue, error) { return nil, nil }
	deps := lowWaterStatusDeps(t)
	limit, k := 90, 0.9
	c := &lowWaterCalibration{Ready: true, HighTideTime: "2026-12-28T15:02:00Z", StationMatchNote: "it runs 90% of its range", K: &k, KHalfWidth: &k, TideMinutesLater: &limit, TideMinutesLaterMin: &limit, TideMinutesLaterMax: &limit, TimingAtLimit: tideTimingAtLimit}
	out, err := deps.vesselStatusCalibrationFor(c, none)
	if err != nil {
		t.Fatal(err)
	}
	if out.TideMinutesLater != nil || out.TidePercentOfStation != nil || out.TidePercentHalfWidth != nil || out.TimingUnknownWhy != timingLeftOutWhy(c) || out.HighTideTime != "" || out.StationMatchNote != "" {
		t.Errorf("at the limit: %+v", out)
	}
	c.TimingAtLimit = ""
	if out, err = deps.vesselStatusCalibrationFor(c, none); err != nil || out.TideMinutesLater == nil || out.TidePercentOfStation == nil || out.HighTideTime == "" || out.StationMatchNote == "" || out.TimingUnknownWhy != "" {
		t.Errorf("measured: %+v %v", out, err)
	}
}

// The next low's time is the station's moved by the calibrated minutes, so with
// no measured minutes get_vessel_status gives no time for it either.
func TestVesselStatusGivesNoLowTideTimeFromTheLimitOfTheSearch(t *testing.T) {
	d := lowWaterStatusDeps(t)
	for later, want := range map[int]bool{30: true, int(tideCalOffsetSearchSpan / time.Minute): false} {
		d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
			return func(tideTodayResponse, float64, time.Time) *calibrationResult {
				res := readyEstimate(2.4, 0.2, 2.1, 0.2)
				res.Est.Fit.OffsetMin = -later
				return res
			}
		}
		state, err := d.vesselState()
		if err != nil {
			t.Fatal(err)
		}
		out, why, err := d.vesselStatusLowWaterFor(t.Context(), state, anchorWatchData{}, false, "metric", d.now())
		if err != nil || why != "" || out.DepthAtLow == nil || (out.LowTideTime != "") != want {
			t.Errorf("%d later: low_tide_time %q, want one %v (%q %v)", later, out.LowTideTime, want, why, err)
		}
	}
}
