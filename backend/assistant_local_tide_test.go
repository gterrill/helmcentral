package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ── the prompt: where a return ends ──────────────────────────────────────

func TestAssistantSystemPromptParts_SaysTheBoatIsMooredOrAnchoredHere(t *testing.T) {
	cases := []struct {
		status string
		usable bool
		want   string
	}{
		{"moored", true, "The boat is moored at this position."},
		{"anchored", true, "The boat is anchored at this position."},
		{"at-anchor", true, "The boat is anchored at this position."},
		{"motoring", true, ""},
		{"", true, ""},
		{"moored", false, ""},
	}
	for _, c := range cases {
		pc := basePromptContext()
		pc.Status = c.status
		pc.Latitude, pc.Longitude = -20.1, 149.1
		if !c.usable {
			pc.Latitude, pc.Longitude = -1, -1
		}
		stable, live := assistantSystemPromptParts(pc)
		if c.want == "" {
			if strings.Contains(live, "at this position") {
				t.Errorf("status %q usable %v: unwanted moored line in:\n%s", c.status, c.usable, live)
			}
			continue
		}
		pos := strings.Index(live, "Position: ")
		line := strings.Index(live, c.want)
		if pos < 0 || line < pos {
			t.Errorf("status %q: want %q after the position line, got:\n%s", c.status, c.want, live)
		}
		if strings.Contains(stable, c.want) {
			t.Errorf("status %q: the moored line must be in the live part", c.status)
		}
	}
}

func TestCollectAssistantPromptContext_CarriesTheVesselStatus(t *testing.T) {
	settingsPath := writeAssistantPromptSettings(t)
	resetGNSSPositionValidationState()
	t.Cleanup(resetGNSSPositionValidationState)
	withGlobalSnapshot(t, snapshotWithSelfValues(map[string]any{"navigation.state": "moored"}))

	if pc := collectAssistantPromptContext(settingsPath, time.Now()); pc.Status != "moored" {
		t.Fatalf("Status = %q, want moored", pc.Status)
	}
}

// A position the boat's own check refuses is not where the boat lies: the prompt
// says why it may be wrong instead of calling it the berth.
func TestAssistantSystemPromptParts_ADoubtfulPositionIsNotTheBerth(t *testing.T) {
	for _, status := range []string{"moored", "anchored", "motoring"} {
		pc := basePromptContext()
		pc.Status = status
		pc.Latitude, pc.Longitude = -20.1, 149.1
		pc.PositionDoubt = "the last fix arrived 12 minutes ago"
		stable, live := assistantSystemPromptParts(pc)
		want := "The position may be wrong: the last fix arrived 12 minutes ago. Do not take it as the boat's berth or anchorage."
		pos, line := strings.Index(live, "Position: "), strings.Index(live, want)
		if pos < 0 || line < pos || strings.Contains(live, "at this position") {
			t.Errorf("status %q: want %q after the position line and no moored line, got:\n%s", status, want, live)
		}
		if strings.Contains(stable, "may be wrong: the last fix") {
			t.Errorf("status %q: the doubt must be in the live part", status)
		}
	}
	// With no position at all there is nothing to doubt.
	pc := basePromptContext()
	pc.Status, pc.PositionDoubt = "moored", "the GNSS fix is flagged unreliable"
	pc.Latitude, pc.Longitude = -1, -1
	if _, live := assistantSystemPromptParts(pc); strings.Contains(live, "may be wrong") || !strings.Contains(live, "Position unknown") {
		t.Errorf("no position: %s", live)
	}
}

func TestPositionDoubtFollowsBoatPosition(t *testing.T) {
	for _, c := range []struct {
		name  string
		state vesselStateData
		want  string
	}{
		{"fresh", vesselStateData{Latitude: -20.1, Longitude: 149.1, PositionLastUpdateAge: 1}, ""},
		{"stale", vesselStateData{Latitude: -20.1, Longitude: 149.1, PositionLastUpdateAge: 720}, "the last fix arrived 12 minutes ago"},
		{"no timestamp", vesselStateData{Latitude: -20.1, Longitude: 149.1, PositionLastUpdateAge: -1}, "the fix gives no timestamp, so its age is unknown"},
		{"flagged", vesselStateData{Latitude: -20.1, Longitude: 149.1, PositionLastUpdateAge: 1, GNSSCriticalAlert: true, GNSSValidationReason: "position jump"}, "the GNSS fix is flagged unreliable: position jump"},
	} {
		if got := positionDoubt(c.state); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if _, _, missing := boatPosition(c.state); (missing == "") != (c.want == "") {
			t.Errorf("%s: boatPosition says %q", c.name, missing)
		}
	}
}

func TestCollectAssistantPromptContext_CarriesThePositionDoubt(t *testing.T) {
	settingsPath := writeAssistantPromptSettings(t)
	resetGNSSPositionValidationState()
	t.Cleanup(resetGNSSPositionValidationState)
	seedSelfTree(t, trustedSignalKPayload(-25.2939, 152.9103))
	want := func() string {
		state, err := fetchSignalKVesselState()
		if err != nil {
			t.Fatal(err)
		}
		return positionDoubt(state)
	}()
	pc := collectAssistantPromptContext(settingsPath, time.Now())
	if want == "" || pc.PositionDoubt != want {
		t.Errorf("PositionDoubt = %q, want %q", pc.PositionDoubt, want)
	}
}

func TestAssistantSystemPromptParts_AReturnEndsWhereTheTripBegan(t *testing.T) {
	stable, _ := assistantSystemPromptParts(basePromptContext())
	for _, want := range []string{
		"ends where the trip began",
		"estimate_passage and get_tides",
		"only when the operator says home marina or names it",
		"ask which marina",
		"the day after tomorrow",
		"weekday and date",
	} {
		if !strings.Contains(stable, want) {
			t.Errorf("the stable part does not say %q", want)
		}
	}
	if strings.Contains(stable, "When they mention the marina, the stay or being there") {
		t.Error("the plans rule still claims every mention of the marina for the plan's stop")
	}
}

// ── get_tides: the learned timing at the boat's own berth ────────────────

const (
	localTideLat = -18.2231125
	localTideLon = 146.21240833333334
)

// localTideDeps is a boat moored at localTideLat/Lon with a ready calibration
// against "Middle Island" that runs `later` minutes later, and get_tides
// resolving that same station with the extremes given. The boat's clock and the
// station's are Australia/Brisbane (UTC+10).
func localTideDeps(t *testing.T, later int, extremes ...tideExtremePoint) assistantToolDeps {
	t.Helper()
	d := lowWaterStatusDeps(t)
	provider := &stubTideProvider{
		id:       "bom",
		stations: []tideStation{{StationID: "MID", Name: "Middle Island", Lat: localTideLat, Lon: localTideLon, Timezone: "Australia/Brisbane"}},
		result:   tideChartResult{Extremes: extremes, CurrentHeightM: 1.8, Direction: "Rising"},
	}
	d.tides = func() (tideProvider, string, error) { return provider, "bom", nil }
	d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
		return func(tideTodayResponse, float64, time.Time) *calibrationResult {
			res := readyEstimate(2.4, 0.2, 2.1, 0.2)
			res.Est.Fit.OffsetMin = -later
			res.Est.Fit.K = 1.0
			res.Source = "bom/MID"
			return res
		}
	}
	return d
}

// localTideExtreme is a low water at the hour and minute, station time, on the
// day after the test clock's.
func localTideExtreme(t *testing.T, hour, minute int) tideExtremePoint {
	t.Helper()
	loc := queenslandLoc(t)
	n := vesselStatusTestNow.In(loc)
	return tideExtremePoint{Time: time.Date(n.Year(), n.Month(), n.Day()+1, hour, minute, 0, 0, loc), HeightM: 0.4}
}

func runTidesAt(t *testing.T, d assistantToolDeps, lat, lon float64) (assistantGetTidesResult, string) {
	t.Helper()
	raw, _, err := d.execute(context.Background(), "get_tides", json.RawMessage(fmt.Sprintf(`{"lat":%f,"lon":%f}`, lat, lon)))
	if err != nil {
		t.Fatalf("get_tides: %v", err)
	}
	var out assistantGetTidesResult
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, raw)
	}
	return out, raw
}

func TestGetTides_GivesTheTimesHereAtTheBoatsBerth(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	late := localTideExtreme(t, 23, 45)
	out, raw := runTidesAt(t, localTideDeps(t, 30, low, late), localTideLat, localTideLon)

	lt := out.LocalTide
	if lt == nil || !lt.Ready || lt.TideMinutesLater == nil || *lt.TideMinutesLater != 30 ||
		lt.TidePercentOfStation == nil || *lt.TidePercentOfStation != 100 || lt.HoursOfReadings == nil || *lt.HoursOfReadings != 4 ||
		lt.NotReadyWhy != "" || lt.HereTimesLeftOut != "" {
		t.Fatalf("local_tide: %s", raw)
	}
	if len(out.Extremes) != 2 {
		t.Fatalf("extremes: %s", raw)
	}
	loc := queenslandLoc(t)
	for i, e := range []tideExtremePoint{low, late} {
		here := e.Time.Add(30 * time.Minute)
		if out.Extremes[i].HereTime != boatDayClock(here, loc) || out.Extremes[i].HereISO != here.UTC().Format(time.RFC3339) {
			t.Errorf("extreme %d: here %q %q, want %q", i, out.Extremes[i].HereTime, out.Extremes[i].HereISO, boatDayClock(here, loc))
		}
	}
	// 11.45 PM and half an hour is the next day's 12.15 AM.
	if day := func(s string) string { return strings.Join(strings.Fields(s)[:3], " ") }; day(out.Extremes[1].HereTime) == day(out.Extremes[1].Time) || !strings.HasSuffix(out.Extremes[1].HereTime, "12.15 AM") {
		t.Errorf("the label's day did not change: %q then %q", out.Extremes[1].Time, out.Extremes[1].HereTime)
	}
	for _, want := range []string{"here_time", "sounder", "tidal stream atlas", "slack"} {
		if !strings.Contains(out.Reading, want) {
			t.Errorf("the reading does not say %q: %q", want, out.Reading)
		}
	}
}

func TestGetTides_AnEarlierTideHere(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	out, raw := runTidesAt(t, localTideDeps(t, -25, low), localTideLat, localTideLon)
	want := low.Time.Add(-25 * time.Minute).UTC().Format(time.RFC3339)
	if out.LocalTide == nil || *out.LocalTide.TideMinutesLater != -25 || out.Extremes[0].HereISO != want {
		t.Errorf("%s", raw)
	}
}

func TestGetTides_NotReadyGivesTheReasonAndNoTimesHere(t *testing.T) {
	d := localTideDeps(t, 30, localTideExtreme(t, 9, 0))
	d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
		return func(tideTodayResponse, float64, time.Time) *calibrationResult {
			return &calibrationResult{HoursOfReadings: 1.5, StationName: "Middle Island", Err: tideCalErr(tideCalTooScattered, "")}
		}
	}
	out, raw := runTidesAt(t, d, localTideLat, localTideLon)
	lt := out.LocalTide
	if lt == nil || lt.Ready || lt.NotReadyWhy != calibrationNotReadyWhy[tideCalTooScattered] || lt.HoursOfReadings == nil || *lt.HoursOfReadings != 1.5 ||
		lt.TideMinutesLater != nil || out.Extremes[0].HereTime != "" {
		t.Errorf("%s", raw)
	}
}

func TestGetTides_AnotherStationGivesNoTimesHereAndSaysWhy(t *testing.T) {
	d := localTideDeps(t, 30, localTideExtreme(t, 9, 0))
	d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
		return func(tideTodayResponse, float64, time.Time) *calibrationResult {
			res := readyEstimate(2.4, 0.2, 2.1, 0.2)
			res.StationName, res.Source = "Another Station", "bom/ANO"
			return res
		}
	}
	out, raw := runTidesAt(t, d, localTideLat, localTideLon)
	if out.LocalTide == nil || !strings.Contains(out.LocalTide.HereTimesLeftOut, "Another Station") || out.Extremes[0].HereTime != "" || out.Extremes[0].HereISO != "" {
		t.Errorf("%s", raw)
	}
}

func TestGetTides_NoLocalTideAwayFromTheBoatOrUnderWay(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	// About 1.1 km north of the boat.
	out, raw := runTidesAt(t, localTideDeps(t, 30, low), localTideLat+0.01, localTideLon)
	if out.LocalTide != nil || out.Extremes[0].HereTime != "" {
		t.Errorf("away from the boat: %s", raw)
	}
	// About 330 m: one marina.
	out, raw = runTidesAt(t, localTideDeps(t, 30, low), localTideLat+0.003, localTideLon)
	if out.LocalTide == nil {
		t.Errorf("330 m from the boat: %s", raw)
	}

	d := localTideDeps(t, 30, low)
	state, err := d.vesselState()
	if err != nil {
		t.Fatal(err)
	}
	state.Status = "motoring"
	d.vesselState = func() (vesselStateData, error) { return state, nil }
	out, raw = runTidesAt(t, d, localTideLat, localTideLon)
	if out.LocalTide != nil || out.Extremes[0].HereTime != "" {
		t.Errorf("under way: %s", raw)
	}

	// No calibration held here: the calibrator answers nil.
	d = localTideDeps(t, 30, low)
	d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
		return func(tideTodayResponse, float64, time.Time) *calibrationResult { return nil }
	}
	out, raw = runTidesAt(t, d, localTideLat, localTideLon)
	if out.LocalTide != nil {
		t.Errorf("no calibration: %s", raw)
	}
}

func TestGetTides_SaysWhenTheCalibrationCouldNotBeRead(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	cases := map[string]func(*assistantToolDeps){
		"no vessel state": func(d *assistantToolDeps) {
			d.vesselState = func() (vesselStateData, error) { return vesselStateData{}, errors.New("SignalK is down") }
		},
		"margin unreadable": func(d *assistantToolDeps) {
			d.anchorSettings = func() (anchorageBoatSettings, error) { return anchorageBoatSettings{}, errors.New("bad settings") }
		},
		"no depth": func(d *assistantToolDeps) {
			state, _ := d.vesselState()
			state.DepthLastUpdateAge = -1
			d.vesselState = func() (vesselStateData, error) { return state, nil }
		},
		"check not wired": func(d *assistantToolDeps) { d.tileTide = nil },
	}
	why := map[string]string{
		"no vessel state":   "SignalK is down",
		"margin unreadable": "bad settings",
		"no depth":          "no fresh depth reading",
		"check not wired":   "not wired",
	}
	for name, breakIt := range cases {
		d := localTideDeps(t, 30, low)
		breakIt(&d)
		out, raw := runTidesAt(t, d, localTideLat, localTideLon)
		if len(out.Extremes) != 1 || out.LocalTide == nil || out.LocalTide.Ready ||
			!strings.Contains(out.LocalTide.NotReadyWhy, "could not be read") || !strings.Contains(out.LocalTide.NotReadyWhy, why[name]) ||
			out.Extremes[0].HereTime != "" || !strings.Contains(out.Reading, "local_tide") {
			t.Errorf("%s: %s", name, raw)
		}
	}
}

func TestGetTides_AWatchLeftBehindSpeaksForNoPlace(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	for _, c := range []struct {
		north float64
		want  bool
	}{{0.01, false}, {0.001, true}} {
		d := localTideDeps(t, 30, low)
		d.anchorWatch = func() (anchorWatchData, bool, string) {
			return anchorWatchData{Lat: localTideLat + c.north, Lon: localTideLon}, true, ""
		}
		out, raw := runTidesAt(t, d, localTideLat, localTideLon)
		if (out.LocalTide != nil) != c.want || (out.Extremes[0].HereTime != "") != c.want {
			t.Errorf("watch %g degrees off, want local_tide %v: %s", c.north, c.want, raw)
		}
	}
}

func TestGetTides_AWaterThatComesHereInTheWindowIsKept(t *testing.T) {
	// The window is today and the two days after, on the station's clock.
	lastNight := localTideExtreme(t, -25, 15) // yesterday 11.15 PM
	lateLast := localTideExtreme(t, -24, -15) // yesterday 11.45 PM
	afterEnd := localTideExtreme(t, 48, 15)   // 12.15 AM on the fourth day
	endInside := localTideExtreme(t, 47, 45)  // 11.45 PM on the third day
	listed := func(later int) []string {
		out, raw := runTidesAt(t, localTideDeps(t, later, lastNight, lateLast, endInside, afterEnd), localTideLat, localTideLon)
		if out.LocalTide == nil {
			t.Fatalf("no local_tide: %s", raw)
		}
		var got []string
		for _, e := range out.Extremes {
			got = append(got, e.ISO)
		}
		return got
	}
	iso := func(es ...tideExtremePoint) []string {
		var out []string
		for _, e := range es {
			out = append(out, e.Time.UTC().Format(time.RFC3339))
		}
		return out
	}
	// Half an hour later: 11.45 PM yesterday comes here today, and the station
	// times already in the window stay.
	if got, want := listed(30), iso(lateLast, endInside); !slices.Equal(got, want) {
		t.Errorf("30 later: %v, want %v", got, want)
	}
	// Half an hour earlier: 12.15 AM on the fourth day comes here on the third.
	if got, want := listed(-30), iso(endInside, afterEnd); !slices.Equal(got, want) {
		t.Errorf("30 earlier: %v, want %v", got, want)
	}
}

func TestGetTides_GivesTheDirectionHere(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	cases := []struct {
		name string
		high *tideCalPrediction
		want string
	}{
		{"local high before the low", &tideCalPrediction{ValueM: 3, At: keppelLow.Add(-6 * time.Hour)}, "Rising"},
		{"local high after the low", &tideCalPrediction{ValueM: 3, At: keppelLow.Add(6 * time.Hour)}, "Falling"},
		{"no local high", nil, ""},
	}
	for _, c := range cases {
		d := localTideDeps(t, 30, low)
		d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
			return func(tideTodayResponse, float64, time.Time) *calibrationResult {
				res := readyEstimate(2.4, 0.2, 2.1, 0.2)
				res.Source = "bom/MID"
				if c.high != nil {
					res.Est.HighHere, res.Est.HighDeepest = c.high, c.high
				}
				return res
			}
		}
		out, raw := runTidesAt(t, d, localTideLat, localTideLon)
		if out.LocalTide == nil || out.LocalTide.DirectionHere != c.want {
			t.Errorf("%s: want direction_here %q: %s", c.name, c.want, raw)
			continue
		}
		if !strings.Contains(out.Reading, "now is the station's") || strings.Contains(out.Reading, "direction_here") != (c.want != "") {
			t.Errorf("%s: reading %q", c.name, out.Reading)
		}
	}
}

func TestGetTides_AModelledTideNeverSaysStation(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	modelled := func(res func() *calibrationResult) (assistantGetTidesResult, string) {
		d := localTideDeps(t, 30, low)
		stub := &positionTideStub{stubTideProvider: &stubTideProvider{id: "open-meteo", result: tideChartResult{Extremes: []tideExtremePoint{low}, Direction: "Rising"}}, datum: tideDatumMeanSeaLevel}
		d.tides = func() (tideProvider, string, error) { return positionTideAdapter{stub}, "open-meteo", nil }
		d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
			return func(tideTodayResponse, float64, time.Time) *calibrationResult { return res() }
		}
		return runTidesAt(t, d, localTideLat, localTideLon)
	}
	ready := func(source string) func() *calibrationResult {
		return func() *calibrationResult {
			res := readyEstimate(2.4, 0.2, 2.1, 0.2)
			res.StationName, res.StationIsPoint, res.Source = "", true, source
			return res
		}
	}
	// The rounded position in the id differs from the one asked about.
	for name, res := range map[string]func() *calibrationResult{
		"ready": ready("open-meteo/-18.20,146.20"),
		"not ready": func() *calibrationResult {
			return &calibrationResult{StationIsPoint: true, Err: tideCalErr(tideCalTooScattered, "")}
		},
		"left out": ready("other/-18.20,146.20"),
	} {
		out, raw := modelled(res)
		if out.LocalTide == nil || strings.Contains(out.Reading, "station's") || strings.Contains(out.Reading, "from the station") ||
			!strings.Contains(out.Reading, "the tide model's") {
			t.Errorf("%s: %s", name, raw)
		}
		if name == "ready" && (out.Extremes[0].HereTime == "" || !strings.Contains(out.Reading, "difference from the tide model")) {
			t.Errorf("a ready model calibration: %s", raw)
		}
		if name == "left out" && out.Extremes[0].HereTime != "" {
			t.Errorf("another provider's model: %s", raw)
		}
	}
}

func TestGetTides_TheSameTideIsTheProviderAndStationNotTheName(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	for _, c := range []struct {
		name, source string
		same         bool
	}{
		{"Middle Island", "bom/MID", true},
		{"Middle Island (renamed)", "bom/MID", true},
		{"Middle Island", "bom/OTHER", false},
		{"Middle Island", "noaa/MID", false},
		{"Middle Island", "", false},
	} {
		d := localTideDeps(t, 30, low)
		d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
			return func(tideTodayResponse, float64, time.Time) *calibrationResult {
				res := readyEstimate(2.4, 0.2, 2.1, 0.2)
				res.StationName, res.Source = c.name, c.source
				return res
			}
		}
		out, raw := runTidesAt(t, d, localTideLat, localTideLon)
		if out.LocalTide == nil || (out.LocalTide.HereTimesLeftOut == "") != c.same || (out.Extremes[0].HereTime != "") != c.same {
			t.Errorf("%q from %q, want same %v: %s", c.name, c.source, c.same, raw)
		}
	}
}

func TestCalibrationCarriesItsSource(t *testing.T) {
	curve := loadKeppelCurve(t)
	store := newTestPassageStore(t)
	now := keppelDrop.Add(3 * time.Hour)
	for _, r := range readingsUntil(keppelMinutes(t, curve), now) {
		if err := store.appendTideCalReading(keppelDrop, r); err != nil {
			t.Fatal(err)
		}
	}
	globalTideCalRecorder.reset()
	resetTideCalState(t)
	fitAndPublish(t, keppelWatch(), store)
	res := publishedCalibrator(watchSubject(keppelWatch()))(keppelTide(), keppelMarginM, now)
	if res.Source != "bom/mi" {
		t.Fatalf("calibrationResult.Source = %q", res.Source)
	}
	if got := applyStation(2.22, res, keppelMarginM); got.Calibration.Source != "bom/mi" {
		t.Errorf("lowWaterCalibration.Source = %q", got.Calibration.Source)
	}
}

func TestGetTides_GivesTheRangeOfOffsetsTheReadingsAllow(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	run := func(best int, others ...int) (assistantGetTidesResult, string) {
		d := localTideDeps(t, best, low)
		d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
			return func(tideTodayResponse, float64, time.Time) *calibrationResult {
				res := readyEstimate(2.4, 0.2, 2.1, 0.2)
				res.Source = "bom/MID"
				fit := res.Est.Fit
				fit.OffsetMin = -best
				fit.Members = []*tideCalMember{fit.tideCalMember}
				for _, later := range others {
					fit.Members = append(fit.Members, &tideCalMember{OffsetMin: -later})
				}
				return res
			}
		}
		return runTidesAt(t, d, localTideLat, localTideLon)
	}
	for _, c := range []struct {
		best     int
		others   []int
		min, max int
		words    string
	}{
		{30, []int{20, 35}, 20, 35, "between 20 and 35 minutes later"},
		{-30, []int{-20, -35}, -35, -20, "between 20 and 35 minutes earlier"},
		{5, []int{-10}, -10, 5, "anywhere from 10 minutes earlier to 5 minutes later"},
		{30, nil, 30, 30, ""},
	} {
		out, raw := run(c.best, c.others...)
		lt := out.LocalTide
		if lt == nil || lt.TideMinutesLaterMin == nil || lt.TideMinutesLaterMax == nil || *lt.TideMinutesLaterMin != c.min || *lt.TideMinutesLaterMax != c.max {
			t.Errorf("best %d others %v: %s", c.best, c.others, raw)
			continue
		}
		about := strings.Contains(out.Reading, `"about"`)
		if about != (c.words != "") || !strings.Contains(out.Reading, c.words) {
			t.Errorf("best %d others %v: reading %q", c.best, c.others, out.Reading)
		}
	}
	// The page's JSON does not change, at the limit of the search or not.
	atLimit := readyEstimate(2.4, 0.2, 2.1, 0.2)
	atLimit.Est.Fit.OffsetMin = -90
	if b, err := json.Marshal(applyStation(2.4, atLimit, 0.5)); err != nil || !strings.Contains(string(b), `"later_min":90`) || strings.Contains(string(b), "imit") {
		t.Errorf("%v %s", err, b)
	}
	res := readyEstimate(2.4, 0.2, 2.1, 0.2)
	res.Source = "bom/MID"
	b, err := json.Marshal(applyStation(2.4, res, 0.5))
	if err != nil || strings.Contains(string(b), "bom/MID") || strings.Contains(string(b), "minutes_later") || strings.Contains(string(b), "Source") {
		t.Errorf("%v %s", err, b)
	}
}

// A best offset at the edge of the search says only that the tide is at least
// that far off, and one the readings merely allow there says they have not
// settled. Neither is a measurement, so neither gives a time here.
func TestGetTides_AnOffsetAtTheLimitOfTheSearchGivesNoTimesHere(t *testing.T) {
	low := localTideExtreme(t, 9, 0)
	limit := int(tideCalOffsetSearchSpan / time.Minute)
	for _, c := range []struct {
		name   string
		best   int
		others []int
		want   string // empty: a measurement
	}{
		{"best at the limit", limit, nil, "the tide here runs at least 90 minutes later than the station's, and its exact timing is not known"},
		{"best at the limit, earlier", -limit, nil, "the tide here runs at least 90 minutes earlier than the station's, and its exact timing is not known"},
		{"best at the limit, 70 still possible", limit, []int{85, 70}, "the tide here runs at least 70 minutes later than the station's, and its exact timing is not known"},
		{"best at the limit, 70 earlier still possible", -limit, []int{-85, -70}, "the tide here runs at least 70 minutes earlier than the station's, and its exact timing is not known"},
		{"best at the limit, the station's own time still possible", limit, []int{40, 0}, "the readings do not settle yet how far the tide here runs from the station's"},
		{"only a possible offset at the limit", 40, []int{10, limit}, "the readings do not settle yet how far the tide here runs from the station's"},
		{"only a possible offset at the early limit", 5, []int{-limit}, "the readings do not settle yet how far the tide here runs from the station's"},
		{"a minute inside the limit", limit - 1, []int{limit - 5}, ""},
	} {
		d := localTideDeps(t, c.best, low)
		d.calibrateLowWater = func(vesselStateData, anchorWatchData, bool) lowWaterCalibrator {
			return func(tideTodayResponse, float64, time.Time) *calibrationResult {
				res := readyEstimate(2.4, 0.2, 2.1, 0.2)
				res.Source = "bom/MID"
				high := tideCalPrediction{ValueM: 3, At: keppelLow.Add(6 * time.Hour)}
				res.Est.HighHere, res.Est.HighDeepest = &high, &high
				fit := res.Est.Fit
				fit.OffsetMin = -c.best
				fit.Members = []*tideCalMember{fit.tideCalMember}
				for _, later := range c.others {
					fit.Members = append(fit.Members, &tideCalMember{OffsetMin: -later})
				}
				return res
			}
		}
		out, raw := runTidesAt(t, d, localTideLat, localTideLon)
		lt := out.LocalTide
		if lt == nil || !lt.Ready || lt.HereTimesLeftOut != c.want {
			t.Errorf("%s: want here_times_left_out %q: %s", c.name, c.want, raw)
			continue
		}
		measured := c.want == ""
		if (out.Extremes[0].HereTime != "") != measured || (out.Extremes[0].HereISO != "") != measured || (lt.DirectionHere != "") != measured ||
			(lt.TideMinutesLater != nil) != measured || (lt.TideMinutesLaterMin != nil) != measured || (lt.TideMinutesLaterMax != nil) != measured || (lt.TidePercentOfStation != nil) != measured {
			t.Errorf("%s: want times and figures here %v: %s", c.name, measured, raw)
		}
		if strings.Contains(out.Reading, "already measured") != measured || strings.Contains(out.Reading, "here_times_left_out") == measured {
			t.Errorf("%s: reading %q", c.name, out.Reading)
		}
	}
}

// With the boat's state unread, nobody can say the place asked about is the
// boat's berth, so the block says that and claims nothing.
func TestGetTides_AnUnreadStateDoesNotClaimTheBerth(t *testing.T) {
	d := localTideDeps(t, 30, localTideExtreme(t, 9, 0))
	d.vesselState = func() (vesselStateData, error) { return vesselStateData{}, errors.New("SignalK is down") }
	// About 300 nm north of the boat, and at it: the answer is the same.
	for _, lat := range []float64{localTideLat + 5, localTideLat} {
		out, raw := runTidesAt(t, d, lat, localTideLon)
		lt := out.LocalTide
		if lt == nil || lt.Ready || out.Extremes[0].HereTime != "" {
			t.Fatalf("%s", raw)
		}
		for _, want := range []string{"could not be checked whether this is the boat's own berth or anchorage", "SignalK is down"} {
			if !strings.Contains(lt.NotReadyWhy, want) {
				t.Errorf("not_ready_why does not say %q: %s", want, raw)
			}
		}
		if !strings.Contains(out.Reading, "could not be checked whether the place asked about is the boat's own berth or anchorage") ||
			!strings.Contains(out.Reading, "the times here are the station's") || strings.Contains(out.Reading, "learned at the boat's own berth") {
			t.Errorf("reading %q", out.Reading)
		}
	}
}

// Where the boat lies is get_vessel_status's to tell: a token that may not call
// it learns nothing of it from get_tides.
func TestMCPGetTides_LocalTideNeedsVesselStatus(t *testing.T) {
	store := newTestMCPStore(t)
	deps := localTideDeps(t, 30, localTideExtreme(t, 9, 0))
	svc := newMCPService(store, func() assistantToolDeps { return deps })
	e := echo.New()
	e.Any("/mcp", svc.Handle)
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	env := &mcpTestEnv{store: store, server: srv, deps: deps}

	for _, c := range []struct {
		tools []string
		want  bool
	}{
		{[]string{"get_tides", "get_vessel_status"}, true},
		{[]string{"get_tides"}, false},
	} {
		_, secret, err := store.CreateToken(strings.Join(c.tools, "+"), c.tools)
		if err != nil {
			t.Fatal(err)
		}
		res, err := env.connect(t, secret).CallTool(context.Background(), &mcp.CallToolParams{
			Name: "get_tides", Arguments: map[string]any{"lat": localTideLat, "lon": localTideLon},
		})
		if err != nil || res.IsError {
			t.Fatalf("%v: %v %+v", c.tools, err, res)
		}
		raw := res.Content[0].(*mcp.TextContent).Text
		for _, mark := range []string{"local_tide", "here_time", "here_iso", "berth"} {
			if strings.Contains(raw, mark) != c.want {
				t.Errorf("tools %v: %q present %v, want %v: %s", c.tools, mark, !c.want, c.want, raw)
			}
		}
	}
}

func TestGetTides_NilDepsGiveStationTimesOnly(t *testing.T) {
	full := localTideDeps(t, 30, localTideExtreme(t, 9, 0))
	bare := assistantToolDeps{now: full.now, tides: full.tides}
	out, raw := runTidesAt(t, bare, localTideLat, localTideLon)
	if out.LocalTide != nil || len(out.Extremes) != 1 {
		t.Errorf("%s", raw)
	}
	bare.calibrateLowWater = full.calibrateLowWater
	out, raw = runTidesAt(t, bare, localTideLat, localTideLon)
	if out.LocalTide != nil || len(out.Extremes) != 1 {
		t.Errorf("no vessel state wired: %s", raw)
	}
}
