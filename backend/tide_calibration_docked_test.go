package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

// The local tide calibration at a berth: with no anchor watch, a boat that is
// anchored or moored records into a docked stay.

const (
	berthLat = -23.1847
	berthLon = 150.9322
)

// dockT0 is a few hours ago, so the low-water answers, which judge a stay against
// the real clock, find it recent.
var dockT0 = time.Now().UTC().Truncate(time.Minute).Add(-6 * time.Hour)

// berthState is a boat lying at the berth with a good fix.
func berthState(status string, lat float64) vesselStateData {
	return vesselStateData{Status: status, Depth: 2.9, DepthLastUpdateAge: 2, DraftM: 1.2, Latitude: lat, Longitude: berthLon, PositionLastUpdateAge: 1}
}

// dockedEnv is a store, the Keppel chart and a clean recorder, with no watch.
func dockedEnv(t *testing.T) *passageStore {
	t.Helper()
	store := anchorTrailEnv(t)
	withKeppelChart(t)
	globalTideCalRecorder.reset()
	if _, active, _ := currentAnchorWatch(); active {
		t.Fatal("a watch is set at the start of the test")
	}
	return store
}

// feedAt gives the recorder a sample every ten seconds across n whole minutes
// from start, in the given state at the given place.
func feedAt(start time.Time, n int, status string, lat, lon, depth float64) {
	for m := 0; m < n; m++ {
		for s := 0; s < 60; s += 10 {
			state := vesselStateData{Status: status, Depth: depth, DepthLastUpdateAge: 1, Latitude: lat, Longitude: lon}
			recordTideCalibrationSample(state, start.Add(time.Duration(m)*time.Minute+time.Duration(s)*time.Second))
		}
	}
}

func dockedStays(t *testing.T, store *passageStore) []int64 {
	t.Helper()
	rows, err := store.db.Query(`SELECT set_at_ms FROM tide_calibration_docked_stays ORDER BY set_at_ms`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var ms int64
		if err := rows.Scan(&ms); err != nil {
			t.Fatal(err)
		}
		out = append(out, ms)
	}
	return out
}

func readingsOfKey(t *testing.T, store *passageStore, keyMs int64) []tideCalReading {
	t.Helper()
	rs, err := store.tideCalReadings(time.UnixMilli(keyMs))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// 1, 8. Moored with no watch: the minutes are stored under a docked key, a fit
// is published, and the low-water answers carry the calibration. An "anchored"
// state with no watch is a docked stay too.
func TestDockedStayRecordsFitsAndAnswers(t *testing.T) {
	for _, status := range []string{"moored", "anchored"} {
		t.Run(status, func(t *testing.T) {
			store := dockedEnv(t)
			// The answers judge the stay against the real clock, so this one is recent.
			recent := dockT0.Add(5*time.Hour + 40*time.Minute)
			feedAt(recent, 5, status, berthLat, berthLon, 4.0)

			stays := dockedStays(t, store)
			if len(stays) != 1 {
				t.Fatalf("%d docked stays, want 1", len(stays))
			}
			rs := readingsOfKey(t, store, stays[0])
			if len(rs) != 4 {
				t.Fatalf("%d minutes stored, want 4 (the fifth is still open)", len(rs))
			}
			// The key is the first stored minute's time, and the origin its position.
			if rs[0].At.UnixMilli() != stays[0] {
				t.Errorf("key %d is not the first minute's time %d", stays[0], rs[0].At.UnixMilli())
			}
			sub, ok := currentTideCalSubject()
			if !ok || sub.SetAt.UnixMilli() != stays[0] || math.Abs(sub.Lat-rs[0].Lat) > 1e-9 {
				t.Fatalf("subject %+v %v", sub, ok)
			}

			if _, working := currentLowWaterCalibrationCode(t, 0.5); working != tideCalWorking {
				t.Errorf("before a fit: %q, want %q", working, tideCalWorking)
			}
			tideCalWorkOnce()
			if !tideCalPublishedFor(sub) {
				t.Fatal("no fit published for the docked stay")
			}
			body := lowWaterBody(t, status, 0.5)
			if body.Calibration == nil {
				t.Fatalf("the low-water answer has no calibration block")
			}
			if body.Calibration.NotReady == "" || body.Calibration.NotReady == tideCalWorking {
				t.Errorf("not_ready = %q, want a reason from the fit", body.Calibration.NotReady)
			}

			// Mate's status carries it too.
			d := lowWaterStatusDeps(t)
			d.calibrateLowWater = liveLowWaterCalibrator
			d.vesselState = func() (vesselStateData, error) { return berthState(status, berthLat), nil }
			lw := runStatus(t, d).Boat.Anchor.LowWater
			if lw == nil || lw.Calibration == nil {
				t.Errorf("get_vessel_status has no calibration at a berth: %+v", lw)
			}
		})
	}
}

type lowWaterWire struct {
	Calibration *struct {
		Ready    bool   `json:"ready"`
		NotReady string `json:"not_ready"`
	} `json:"calibration"`
}

// lowWaterBody asks the page's endpoint, with no watch, for a boat in status.
func lowWaterBody(t *testing.T, status string, marginM float64) lowWaterWire {
	t.Helper()
	state := func() (vesselStateData, error) {
		return berthState(status, berthLat), nil
	}
	tide := func(_ vesselStateData, now time.Time) (tideTodayResponse, error) {
		r := *lwTide(nil)
		r.Datetime = now.Add(-5 * time.Minute).Format(time.RFC3339)
		r.LowTideTime = now.Add(time.Hour).Format(time.RFC3339)
		return r, nil
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/anchor-watch/low-water", nil)
	watch, active, _ := currentAnchorWatch()
	err := serveAnchorLowWater(echo.New().NewContext(req, rec), state, func() bool { return active }, tide,
		func() (float64, error) { return marginM, nil }, liveLowWaterCalibrator(berthState(status, berthLat), watch, active))
	if err != nil {
		t.Fatal(err)
	}
	var body lowWaterWire
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("%q: %v", rec.Body.String(), err)
	}
	return body
}

// currentLowWaterCalibrationCode runs the calibrator the page would use now and
// returns the code it is not ready for.
func currentLowWaterCalibrationCode(t *testing.T, marginM float64) (*calibrationResult, string) {
	t.Helper()
	cal := liveLowWaterCalibrator(berthState("moored", berthLat), anchorWatchData{}, false)
	res := cal(keppelTide(), marginM, dockT0.Add(30*time.Minute))
	if res == nil {
		t.Fatal("no calibration for the held docked stay")
	}
	if res.Err == nil {
		return res, ""
	}
	return res, res.Err.Code
}

// 4. Moored, 5 minutes motoring, moored at the same spot: one stay, and nothing
// is recorded while the boat is under way.
func TestDockedStayResumesAfterAShortMotor(t *testing.T) {
	store := dockedEnv(t)
	feedAt(dockT0, 4, "moored", berthLat, berthLon, 4.0)
	feedAt(dockT0.Add(4*time.Minute), 5, "motoring", berthLat, berthLon, 4.0)
	feedAt(dockT0.Add(9*time.Minute), 4, "moored", berthLat, berthLon, 4.0)

	stays := dockedStays(t, store)
	if len(stays) != 1 {
		t.Fatalf("%d stays, want 1", len(stays))
	}
	rs := readingsOfKey(t, store, stays[0])
	for _, r := range rs {
		if r.At.After(dockT0.Add(4*time.Minute)) && r.At.Before(dockT0.Add(9*time.Minute)) {
			t.Errorf("a minute was stored while motoring: %v", r.At)
		}
	}
	// 3 whole minutes before, and the 3 finished after, the minute open when the
	// boat moored again is thrown away with the motoring one.
	if len(rs) != 6 {
		t.Errorf("%d minutes stored, want 6", len(rs))
	}
}

// 5. A restart mid-stay: the stay is read back from the store, the calibration
// says it is being worked out, then the fit arrives.
func TestDockedStayResumesFromTheStoreAfterARestart(t *testing.T) {
	store := dockedEnv(t)
	feedAt(dockT0, 4, "moored", berthLat, berthLon, 4.0)
	before := dockedStays(t, store)
	tideCalWorkOnce()

	// The process restarts: memory is gone, the store is not.
	tideCalDocked.reset()
	resetTideCalState(t)
	globalTideCalRecorder.reset()
	if _, ok := currentTideCalSubject(); ok {
		t.Fatal("the stay survived the restart in memory")
	}
	feedAt(dockT0.Add(10*time.Minute), 3, "moored", berthLat, berthLon, 4.0)

	after := dockedStays(t, store)
	if len(after) != 1 || after[0] != before[0] {
		t.Fatalf("stays %v after a restart, want just %v", after, before)
	}
	if _, code := currentLowWaterCalibrationCode(t, 0.5); code != tideCalWorking {
		t.Errorf("after the restart, before a fit: %q, want %q", code, tideCalWorking)
	}
	tideCalWorkOnce()
	sub, _ := currentTideCalSubject()
	if !tideCalPublishedFor(sub) {
		t.Error("no fit after the restart")
	}
	if got := len(readingsOfKey(t, store, after[0])); got != 5 {
		t.Errorf("%d minutes in the stay, want 5", got)
	}
}

// 6. Back after more than an hour, or more than 100 m away: a new stay; the old
// one is untouched.
func TestDockedStayEndsAfterAnHourOrAHundredMetres(t *testing.T) {
	// 0.0011 degrees of latitude is about 122 m.
	cases := []struct {
		name string
		gap  time.Duration
		lat  float64
	}{
		{"an hour and a bit later", 65 * time.Minute, berthLat},
		{"122 m away", 10 * time.Minute, berthLat + 0.0011},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := dockedEnv(t)
			feedAt(dockT0, 4, "moored", berthLat, berthLon, 4.0)
			first := dockedStays(t, store)
			oldCount := len(readingsOfKey(t, store, first[0]))
			feedAt(dockT0.Add(4*time.Minute+c.gap), 4, "moored", c.lat, berthLon, 4.0)

			stays := dockedStays(t, store)
			if len(stays) != 2 || stays[0] != first[0] {
				t.Fatalf("stays %v, want the old one and a new one", stays)
			}
			if got := len(readingsOfKey(t, store, first[0])); got != oldCount {
				t.Errorf("the old stay went from %d to %d minutes", oldCount, got)
			}
			if got := len(readingsOfKey(t, store, stays[1])); got != 3 {
				t.Errorf("the new stay has %d minutes, want 3", got)
			}
		})
	}
	t.Run("99 m away is the same stay", func(t *testing.T) {
		store := dockedEnv(t)
		feedAt(dockT0, 4, "moored", berthLat, berthLon, 4.0)
		feedAt(dockT0.Add(4*time.Minute), 4, "moored", berthLat+0.00089, berthLon, 4.0) // 0.00089 deg is about 99 m
		if got := len(dockedStays(t, store)); got != 1 {
			t.Errorf("%d stays, want 1", got)
		}
	})
}

// 7. A watch set while moored wins; raised within the hour the docked stay
// resumes, and after longer a new one starts.
func TestAWatchSetWhileMooredKeepsItsOwnKeyAndTheStayResumesAfterRaise(t *testing.T) {
	for _, tc := range []struct {
		name       string
		backAfter  time.Duration
		wantStays  int
		wantSameAs bool
	}{
		{"within an hour", 30 * time.Minute, 1, true},
		{"after longer", 2 * time.Hour, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := dockedEnv(t)
			feedAt(dockT0, 4, "moored", berthLat, berthLon, 4.0)
			stays := dockedStays(t, store)

			dropAnchor(t, berthLat, berthLon)
			watch, _, _ := currentAnchorWatch()
			feedAt(dockT0.Add(4*time.Minute), 4, "moored", berthLat, berthLon, 4.0)
			if sub, ok := currentTideCalSubject(); !ok || !sub.SetAt.Equal(watch.SetAt) {
				t.Fatalf("subject %+v, want the watch's", sub)
			}
			if got := len(readingsOfKey(t, store, watch.SetAt.UnixMilli())); got != 3 {
				t.Errorf("%d minutes under the watch, want 3", got)
			}
			if got := len(readingsOfKey(t, store, stays[0])); got != 3 {
				t.Errorf("the docked stay took %d minutes, want its own 3", got)
			}

			if rec := raiseAnchor(t); rec.Code != http.StatusOK {
				t.Fatalf("raise: %d", rec.Code)
			}
			feedAt(dockT0.Add(4*time.Minute+tc.backAfter), 3, "moored", berthLat, berthLon, 4.0)
			after := dockedStays(t, store)
			if len(after) != tc.wantStays {
				t.Fatalf("%d docked stays, want %d", len(after), tc.wantStays)
			}
			sub, ok := currentTideCalSubject()
			if !ok || (sub.SetAt.UnixMilli() == stays[0]) != tc.wantSameAs {
				t.Errorf("subject %+v, same as the first stay: want %v", sub, tc.wantSameAs)
			}
		})
	}
}

// 9. A fit from an ended stay is never served for the new one.
func TestAFitFromAnEndedStayIsNotServedForTheNewOne(t *testing.T) {
	store := dockedEnv(t)
	feedAt(dockT0, 4, "moored", berthLat, berthLon, 4.0)
	tideCalWorkOnce()
	first, _ := currentTideCalSubject()
	if !tideCalPublishedFor(first) {
		t.Fatal("no fit for the first stay")
	}
	feedAt(dockT0.Add(3*time.Hour), 3, "moored", berthLat, berthLon, 4.0)
	second, ok := currentTideCalSubject()
	if !ok || second.SetAt.Equal(first.SetAt) {
		t.Fatalf("the new stay did not start: %+v", second)
	}
	if tideCalPublishedFor(second) {
		t.Error("the first stay's fit is served for the second")
	}
	if _, code := currentLowWaterCalibrationCode(t, 0.5); code != tideCalWorking {
		t.Errorf("the new stay says %q, want %q", code, tideCalWorking)
	}
	_ = store
}

// 12. A flagged or stale position stores nothing, docked or not.
func TestDockedStayIgnoresAFlaggedOrStalePosition(t *testing.T) {
	store := dockedEnv(t)
	stale := vesselStatusFreshAge.Seconds() + 5
	cases := []struct {
		name string
		pos  float64
		gnss bool
	}{
		{"gnss critical alert", 1, true},
		{"stale position", stale, false},
		{"unknown position", -1, false},
	}
	for i, c := range cases {
		globalTideCalRecorder.reset()
		state := vesselStateData{Status: "moored", GNSSCriticalAlert: c.gnss, PositionLastUpdateAge: c.pos, Depth: 4.0, DepthLastUpdateAge: 1, Latitude: berthLat, Longitude: berthLon}
		start := dockT0.Add(time.Duration(i*10) * time.Minute)
		for m := 0; m < 3; m++ {
			for s := 0; s < 60; s += 10 {
				recordTideCalibrationSample(state, start.Add(time.Duration(m)*time.Minute+time.Duration(s)*time.Second))
			}
		}
	}
	if got := len(dockedStays(t, store)); got != 0 {
		t.Errorf("%d stays created from bad positions", got)
	}
	var n int
	_ = store.db.QueryRow(`SELECT COUNT(*) FROM tide_calibration_readings`).Scan(&n)
	if n != 0 {
		t.Errorf("%d readings stored from bad positions", n)
	}
}

// A boat that is not anchored or moored records nothing and creates no stay.
func TestUnderWayRecordsNothingDocked(t *testing.T) {
	store := dockedEnv(t)
	feedAt(dockT0, 5, "motoring", berthLat, berthLon, 4.0)
	if got := len(dockedStays(t, store)); got != 0 {
		t.Errorf("%d stays while motoring", got)
	}
}

// 11. The map's sounded cells stay with the watch.
func TestSoundedCellsStayWatchOnlyWhileDocked(t *testing.T) {
	dockedEnv(t)
	feedAt(dockT0, 4, "moored", berthLat, berthLon, 4.0)
	tideCalWorkOnce()
	rec := httptest.NewRecorder()
	if err := getAnchorSoundedCells(echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/api/anchor-watch/sounded-cells", nil), rec)); err != nil {
		t.Fatal(err)
	}
	var got soundedCellsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != soundedNoWatch || len(got.Cells) != 0 {
		t.Errorf("%+v", got)
	}
}

// seedDockedKeppel stores the first hours of the Keppel stay as a docked stay.
func seedDockedKeppel(t *testing.T, store *passageStore, until time.Duration) tideCalSubject {
	t.Helper()
	curve := loadKeppelCurve(t)
	rs := readingsUntil(keppelMinutes(t, curve), keppelDrop.Add(until))
	key := rs[0].At
	if err := store.createTideCalDockedStay(key, rs[0]); err != nil {
		t.Fatal(err)
	}
	for _, r := range rs[1:] {
		if err := store.appendTideCalReading(key, r); err != nil {
			t.Fatal(err)
		}
	}
	return tideCalSubject{SetAt: key, Lat: rs[0].Lat, Lon: rs[0].Lon}
}

// 10. With no clearance set, a docked stay gives no_clearance_set, not a false
// wait for readings.
func TestNoClearanceSetWhileDocked(t *testing.T) {
	store := dockedEnv(t)
	sub := seedDockedKeppel(t, store, 3*time.Hour)
	chart, _ := keppelChart(t)()
	if _, err := tideCalFitNow(sub, store, chart); err != nil {
		t.Fatal(err)
	}
	res := publishedCalibrator(sub)(keppelTide(), 0, keppelDrop.Add(3*time.Hour))
	if res.Err == nil || res.Err.Code != tideCalNoClearanceSet {
		t.Errorf("margin 0: %+v", res.Err)
	}
}

// 2. One cell, a flat seabed, a tide that runs 80% of the station's range ten
// minutes later: both are recovered, and the estimate becomes ready once its
// interval is narrower than the margin.
func TestOneCellFlatSeabedRecoversTheTideAndBecomesReady(t *testing.T) {
	curve := loadKeppelCurve(t)
	rs := syntheticBerthMinutes(curve, 0.8, 10, 6*time.Hour, func(int) (float64, float64) { return berthLat, berthLon })
	fit, err := fitTideCalibration(rs, berthLat, berthLon, curve)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(fit.K-0.8) > 0.03 {
		t.Errorf("k = %.3f, want 0.8", fit.K)
	}
	if fit.OffsetMin != -10 {
		t.Errorf("offset = %d min, want -10 (the tide runs 10 min later)", fit.OffsetMin)
	}
	margin := 0.3
	ready := time.Duration(0)
	for m := 60; m <= 6*60 && ready == 0; m += 5 {
		now := rs[0].At.Add(time.Duration(m) * time.Minute)
		est, e := estimateTideCalibration(readingsUntil(rs, now), berthLat, berthLon, curve, keppelLow, keppelHigh, margin, now)
		if e == nil && est != nil {
			ready = now.Sub(rs[0].At)
			if est.LowHere.HalfWidthM >= margin {
				t.Errorf("ready with a half width of %.2f against a margin of %.2f", est.LowHere.HalfWidthM, margin)
			}
		}
	}
	t.Logf("ready after %s", ready)
	if ready == 0 {
		t.Error("never ready in 6 h")
	}
}

// 3. GPS drift over a few cells of a flat seabed: k stays unbiased. What the
// calibration does as the boat hops to a cell it has not sounded is pinned: the
// fit still stands, with the same k.
func TestGPSDriftAcrossCellsOnAFlatSeabedLeavesKUnbiased(t *testing.T) {
	curve := loadKeppelCurve(t)
	// About 4 m steps: the boat hops between four 2.5 m cells, the last visited
	// only in the final hour.
	offsets := []float64{0, 0.00003, 0.00006, 0.00009}
	pos := func(i int) (float64, float64) {
		switch {
		case i > 5*60:
			return berthLat + offsets[3], berthLon
		case i > 3*60:
			return berthLat + offsets[2], berthLon
		case i > 90:
			return berthLat + offsets[1], berthLon
		}
		return berthLat, berthLon
	}
	rs := syntheticBerthMinutes(curve, 0.8, 0, 6*time.Hour, pos)
	before, err := fitTideCalibration(readingsUntil(rs, rs[0].At.Add(5*time.Hour)), berthLat, berthLon, curve)
	if err != nil {
		t.Fatal(err)
	}
	after, err := fitTideCalibration(rs, berthLat, berthLon, curve)
	if err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]*tideCalFit{"before the last hop": before, "after the last hop": after} {
		if math.Abs(f.K-0.8) > 0.05 {
			t.Errorf("%s: k = %.3f, want 0.8", name, f.K)
		}
	}
	if len(after.Cells) <= len(before.Cells) {
		t.Errorf("the last hop added no cell: %d then %d", len(before.Cells), len(after.Cells))
	}
	t.Logf("k %.3f over %d cells, then %.3f over %d", before.K, len(before.Cells), after.K, len(after.Cells))

	// Readiness as the last cell is entered: the boat's own cell has no readings
	// of its own yet, and the answer still comes, ready, with an interval no
	// narrower than the one before the hop.
	margin := 0.3
	endBefore, endAfter := rs[0].At.Add(5*time.Hour), rs[0].At.Add(5*time.Hour+10*time.Minute)
	estBefore, eerr := estimateTideCalibration(readingsUntil(rs, endBefore), berthLat, berthLon, curve, keppelLow, keppelHigh, margin, endBefore)
	if eerr != nil {
		t.Fatalf("before the hop: %v", eerr)
	}
	estAfter, eerr := estimateTideCalibration(readingsUntil(rs, endAfter), berthLat, berthLon, curve, keppelLow, keppelHigh, margin, endAfter)
	if eerr != nil {
		t.Fatalf("ten minutes after the hop it is no longer ready: %v", eerr)
	}
	t.Logf("half width before the hop %.3f, ten minutes after %.3f", estBefore.LowHere.HalfWidthM, estAfter.LowHere.HalfWidthM)
	if estAfter.LowHere.HalfWidthM < estBefore.LowHere.HalfWidthM {
		t.Errorf("the interval narrowed on entering an unsounded cell: %.3f then %.3f", estBefore.LowHere.HalfWidthM, estAfter.LowHere.HalfWidthM)
	}
}

// syntheticBerthMinutes is a minute of readings for the length, on a flat seabed
// of 3 m under a tide that runs k of the station's range, lagMin minutes later.
func syntheticBerthMinutes(curve tideCurve, k float64, lagMin int, length time.Duration, pos func(i int) (float64, float64)) []tideCalReading {
	start := keppelDrop
	var out []tideCalReading
	for i := 0; i <= int(length/time.Minute); i++ {
		at := start.Add(time.Duration(i) * time.Minute)
		h, ok := curve.heightAt(at.Add(-time.Duration(lagMin) * time.Minute))
		if !ok {
			continue
		}
		lat, lon := pos(i)
		out = append(out, tideCalReading{At: at, Lat: lat, Lon: lon, DepthM: 3 + k*h + 0.01*float64(i%3)})
	}
	return out
}

// 4. The low-water answers calibrate only against a stay the boat is still in.
func TestTheCalibratorRefusesAHeldStayFromAnotherPlaceOrTime(t *testing.T) {
	dockedEnv(t)
	feedAt(dockT0, 4, "moored", berthLat, berthLon, 4.0)
	tideCalWorkOnce()
	last := dockT0.Add(3*time.Minute + 30*time.Second)
	ask := func(state vesselStateData, now time.Time) *calibrationResult {
		return liveLowWaterCalibrator(state, anchorWatchData{}, false)(keppelTide(), 0.5, now)
	}
	if ask(berthState("moored", berthLat), last.Add(10*time.Minute)) == nil {
		t.Fatal("no calibration for the stay the boat is in")
	}
	if ask(berthState("moored", berthLat+0.0011), last.Add(10*time.Minute)) != nil {
		t.Error("a stay 122 m away was served")
	}
	if ask(berthState("moored", berthLat), last.Add(61*time.Minute)) != nil {
		t.Error("a stay whose last minute is over an hour old was served")
	}
	noFix := berthState("moored", berthLat)
	noFix.GNSSCriticalAlert = true
	if ask(noFix, last.Add(10*time.Minute)) != nil {
		t.Error("a stay was served with no usable position")
	}
	stale := berthState("moored", berthLat)
	stale.PositionLastUpdateAge = vesselStatusFreshAge.Seconds() + 5
	if ask(stale, last.Add(10*time.Minute)) != nil {
		t.Error("a stay was served on a stale position")
	}
}

// 5. The 100 m test is from the last stored minute, so a boat swinging on its
// chain stays in its stay although it is more than 100 m from the first minute.
func TestADockedStaySwingingOnItsChainResumesFromTheLastMinute(t *testing.T) {
	store := dockedEnv(t)
	// 0.00050 deg of latitude is 56 m, 0.00099 deg is 110 m.
	feedAt(dockT0, 3, "anchored", berthLat, berthLon, 4.0)
	feedAt(dockT0.Add(3*time.Minute), 3, "anchored", berthLat+0.0005, berthLon, 4.0)
	feedAt(dockT0.Add(6*time.Minute), 3, "anchored", berthLat+0.00099, berthLon, 4.0)
	if got := len(dockedStays(t, store)); got != 1 {
		t.Fatalf("%d stays after a swing of 56 m steps, want 1", got)
	}
	if rs := readingsOfKey(t, store, dockedStays(t, store)[0]); len(rs) < 7 {
		t.Errorf("%d minutes, want the swing's all in one stay", len(rs))
	}

	// After a restart the last minute's position comes from the store.
	tideCalDocked.reset()
	resetTideCalState(t)
	globalTideCalRecorder.reset()
	feedAt(dockT0.Add(10*time.Minute), 3, "anchored", berthLat+0.00099, berthLon, 4.0)
	if got := len(dockedStays(t, store)); got != 1 {
		t.Errorf("%d stays after a restart 110 m from the origin but at the last minute's place, want 1", got)
	}
}

// 6. A failure of the docked path is logged once, and the latest stay is not read
// again on every tick.
func TestADockedFailureIsLoggedOnceAndTheLoadRetriedAtMostOncePerMinute(t *testing.T) {
	store := dockedEnv(t)
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	tideCalDockedFailing.Store(false)
	if err := store.db.Close(); err != nil {
		t.Fatal(err)
	}
	feedAt(dockT0, 2, "moored", berthLat, berthLon, 4.0) // 12 ticks in 2 minutes
	if got := strings.Count(logs.String(), "docked stay waits"); got != 1 {
		t.Errorf("the failure was logged %d times:\n%s", got, logs.String())
	}
	// The first tick failed; the second minute's first tick is due a retry.
	if _, err := tideCalDocked.tick(store, dockT0.Add(10*time.Second), berthLat, berthLon); !errors.Is(err, errTideCalDockedWaiting) {
		t.Errorf("a tick 10 s after the failure: %v, want the waiting error", err)
	}
	if _, err := tideCalDocked.tick(store, dockT0.Add(2*time.Minute), berthLat, berthLon); err == nil || errors.Is(err, errTideCalDockedWaiting) {
		t.Errorf("a tick two minutes later: %v, want a fresh attempt", err)
	}
}
