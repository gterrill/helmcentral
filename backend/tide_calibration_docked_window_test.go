package main

import (
	"math"
	"testing"
	"time"
)

// At a berth the fit reads only the last week of a stay; a watch's stay is fitted
// whole.

var windowT0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// windowChart is the station's highs and lows every 6 hours, from one day before
// windowT0 to two days past days days after it, with a semi-diurnal range.
func windowChart(days int) (tideCalChart, tideCurve) {
	var ex []tideExtremePoint
	start := windowT0.Add(-24 * time.Hour)
	for i := 0; i < (days+3)*4; i++ {
		high := i%2 == 0
		h := 0.8
		if high {
			h = 3.1
		}
		ex = append(ex, tideExtremePoint{Time: start.Add(time.Duration(i) * 6 * time.Hour), HeightM: h + 0.1*math.Sin(float64(i)), High: high})
	}
	return tideCalChart{
		tideChartResult: tideChartResult{Station: tideStation{StationID: "syn", Name: "Synthetic", Lat: berthLat, Lon: berthLon}, Extremes: ex},
		Source:          "syn/1",
	}, newTideCurve(ex)
}

// seedBerthDays stores days days of minutes as one docked stay on a flat seabed.
// For the first firstDays days the boat lies on other ground, where the tide runs
// kFirstDay of the station's range; after that it runs k.
func seedBerthDays(t *testing.T, store *passageStore, curve tideCurve, days, firstDays int, kFirstDay, k float64) tideCalSubject {
	t.Helper()
	var sub tideCalSubject
	for m := 0; m < days*24*60; m++ {
		at := windowT0.Add(time.Duration(m)*time.Minute + 30*time.Second)
		kk := k
		if m < firstDays*24*60 {
			kk = kFirstDay
		}
		h, ok := curve.heightAt(at)
		if !ok {
			t.Fatal("the chart does not reach the readings")
		}
		lat := berthLat
		if m < firstDays*24*60 {
			lat += 0.0003 // the early days lay on other ground
		}
		r := tideCalReading{At: at, Lat: lat, Lon: berthLon, DepthM: 3 + kk*h + 0.01*float64(m%3)}
		if m == 0 {
			if err := store.createTideCalDockedStay(at, r); err != nil {
				t.Fatal(err)
			}
			sub = tideCalSubject{SetAt: at, Lat: berthLat, Lon: berthLon, Docked: true}
			continue
		}
		if err := store.appendTideCalReading(sub.SetAt, r); err != nil {
			t.Fatal(err)
		}
	}
	return sub
}

// A docked stay of 12 days fits the last 7: the first five days' different tide does
// not count. A watch's stay of the same readings fits everything.
func TestADockedStayIsFittedOverTheLastWeekOnly(t *testing.T) {
	resetTideCalState(t)
	store := newTestPassageStore(t)
	chart, curve := windowChart(13)
	sub := seedBerthDays(t, store, curve, 12, 5, 0.3, 0.8)

	e, err := tideCalFitNow(sub, store, chart)
	if err != nil || e.fit == nil {
		t.Fatalf("docked fit: %v %+v", err, e)
	}
	if math.Abs(e.fit.K-0.8) > 0.01 {
		t.Errorf("docked k = %.3f, want the later 0.8", e.fit.K)
	}
	if h := e.fit.Hours(); h > tideCalDockedFitWindow.Hours()+0.01 || h < tideCalDockedFitWindow.Hours()-1 {
		t.Errorf("docked fit spans %.1f h, want the %.0f h window", h, tideCalDockedFitWindow.Hours())
	}
	if e.hours != e.fit.Hours() {
		t.Errorf("hours of readings %.1f is not the window's span %.1f", e.hours, e.fit.Hours())
	}

	resetTideCalState(t)
	watch := sub
	watch.Docked = false
	w, err := tideCalFitNow(watch, store, chart)
	if err != nil || w.fit == nil {
		t.Fatalf("watch fit: %v", err)
	}
	if w.fit.Hours() < 12*24-2 {
		t.Errorf("the watch's stay was fitted over %.1f h, want all of it", w.fit.Hours())
	}
	if math.Abs(w.fit.K-0.8) < 0.02 {
		t.Errorf("the watch's k = %.3f ignored the first days", w.fit.K)
	}
}

// A restart reads the window and no more, and the stay in memory stays about that long.
func TestADockedStayLoadsAndHoldsOnlyTheWindow(t *testing.T) {
	resetTideCalState(t)
	store := newTestPassageStore(t)
	_, curve := windowChart(9)
	sub := seedBerthDays(t, store, curve, 8, 1, 0.3, 0.8)

	st, err := tideCalStayLoaded(sub, store)
	if err != nil {
		t.Fatal(err)
	}
	limit := int(tideCalDockedFitWindow/time.Minute) + 1
	if n := len(st.readings); n > limit || n < limit-2 {
		t.Errorf("a restart loaded %d minutes, want the window's %d", n, limit)
	}
	last := st.readings[len(st.readings)-1].At
	if st.readings[0].At.Before(last.Add(-tideCalDockedFitWindow)) {
		t.Errorf("the load reached back to %v, past the window ending %v", st.readings[0].At, last)
	}
	// The rows are all still stored.
	all, err := store.tideCalReadings(sub.SetAt)
	if err != nil || len(all) != 8*24*60 {
		t.Fatalf("%d rows kept, %v", len(all), err)
	}

	// Another two days of minutes: the stay in memory does not grow with them.
	next := last
	for m := 0; m < 2*24*60; m++ {
		next = next.Add(time.Minute)
		tideCalStayAppend(store, sub.SetAt, tideCalReading{At: next, Lat: berthLat, Lon: berthLon, DepthM: 3})
	}
	tideCalStayMu.Lock()
	n := len(tideCalStayCur.readings)
	tideCalStayMu.Unlock()
	if n > limit+int(tideCalDockedTrimSlack/time.Minute) {
		t.Errorf("the stay holds %d minutes after two more days, want about %d", n, limit)
	}
}

// A window that slides by some minutes starts from the old weights cut to the rows
// still there, and lands on the cold fit.
func TestAWarmFitAfterTheWindowSlidesMatchesAColdFit(t *testing.T) {
	rs, curve := weekStay()
	const n = 6 * 24 * 60
	first := rs[:n]
	_, ferr, warm := fitTideCalibrationWarm(first, keppelAnchorLat, keppelAnchorLon, curve, "chart", nil)
	if ferr != nil {
		t.Fatal(ferr)
	}
	for _, slide := range []int{1, 7, 90} {
		window := rs[slide : n+slide]
		got, gerr, _ := fitTideCalibrationWarm(window, keppelAnchorLat, keppelAnchorLon, curve, "chart", warm)
		cold, cerr := fitTideCalibration(window, keppelAnchorLat, keppelAnchorLon, curve)
		if gerr != nil || cerr != nil {
			t.Fatal(gerr, cerr)
		}
		sameFit(t, got, cold)
	}

	// The weights are adapted, not dropped, and are aligned with the rows they follow.
	rows := make([]tideCalRow, 0, 100)
	for _, r := range rs[5 : n+5] {
		rows = append(rows, tideCalRow{at: r.At})
	}
	adapted := warm.alignedTo(rows)
	if adapted == nil {
		t.Fatal("the slid window dropped the warm start")
	}
	for off, w := range adapted.weights {
		if len(w) != n-5 || len(adapted.heights[off]) != n-5 {
			t.Fatalf("offset %d: %d weights and %d heights for %d shared rows", off, len(w), len(adapted.heights[off]), n-5)
		}
		if w[0] != warm.weights[off][5] {
			t.Fatalf("offset %d: the first weight is not the old sixth", off)
		}
	}
	// A window that does not meet the old rows at all is not adapted.
	far := []tideCalRow{{at: rs[0].At.Add(1500 * time.Hour)}}
	if warm.alignedTo(far) != nil {
		t.Error("a window past the old rows was adapted")
	}
	// Nor is one whose minutes differ from the old ones.
	skew := make([]tideCalRow, 0, n)
	for _, r := range rs[3 : n+3] {
		skew = append(skew, tideCalRow{at: r.At.Add(10 * time.Second)})
	}
	if warm.alignedTo(skew) != nil {
		t.Error("rows at other times were adapted")
	}
}

// Extremes from before the window are ignored by the fit and do no harm, and the
// window still finds the ones it needs.
func TestExtremesBeforeTheWindowAreHarmless(t *testing.T) {
	resetTideCalState(t)
	store := newTestPassageStore(t)
	chart, curve := windowChart(9)
	sub := seedBerthDays(t, store, curve, 8, 1, 0.3, 0.8)
	whole, err := tideCalFitNow(sub, store, chart)
	if err != nil || whole.fit == nil {
		t.Fatal(err)
	}
	// The same stay when the stored chart starts only a day before the window.
	resetTideCalState(t)
	trimmed := chart
	cut := windowT0.Add(24*time.Hour - 12*time.Hour)
	trimmed.Extremes = nil
	for _, e := range chart.Extremes {
		if !e.Time.Before(cut) {
			trimmed.Extremes = append(trimmed.Extremes, e)
		}
	}
	trimmed.Source = "syn/2"
	got, err := tideCalFitNow(sub, store, trimmed)
	if err != nil || got.fit == nil {
		t.Fatalf("fit on a chart that starts inside the stay: %v", err)
	}
	if math.Abs(got.fit.K-whole.fit.K) > 1e-3 {
		t.Errorf("k = %.4f with the early extremes gone, %.4f with them", got.fit.K, whole.fit.K)
	}
}
