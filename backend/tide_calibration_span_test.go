package main

import (
	"math"
	"testing"
	"time"
)

// berthMinutes is a stay in one cell under a tide that runs 80% of the
// station's range, lagMin minutes later, starting `after` into the Keppel day.
func berthMinutes(curve tideCurve, lagMin int, after, length time.Duration) []tideCalReading {
	var out []tideCalReading
	for i := 0; i <= int(length/time.Minute); i++ {
		at := keppelDrop.Add(after + time.Duration(i)*time.Minute)
		h, ok := curve.heightAt(at.Add(-time.Duration(lagMin) * time.Minute))
		if !ok {
			continue
		}
		// Scatter of a centimetre or two that repeats at no period of the tide.
		noise := 0.015*math.Sin(float64(i)*1.7) + 0.01*math.Sin(float64(i)*0.61)
		out = append(out, tideCalReading{At: at, Lat: berthLat, Lon: berthLon, DepthM: 3 + 0.8*h + noise})
	}
	return out
}

// A tide well over half an hour off the station's is found where it is, and not
// at the edge of the search.
func TestALagFarFromTheStationsIsRecovered(t *testing.T) {
	curve := loadKeppelCurve(t)
	for _, lag := range []int{35, 70, -45} {
		fit, err := fitTideCalibration(berthMinutes(curve, lag, 0, 10*time.Hour), berthLat, berthLon, curve)
		if err != nil {
			t.Fatalf("lag %d: %v", lag, err)
		}
		if got := -fit.OffsetMin; got < lag-3 || got > lag+3 {
			t.Errorf("a tide %d min later than the station's was found at %d", lag, got)
		}
		if math.Abs(fit.K-0.8) > 0.03 {
			t.Errorf("lag %d: k = %.3f, want 0.8", lag, fit.K)
		}
	}
}

// Every offset is fitted to the same readings, so the curve has to reach the
// whole span past both ends of the stay. It drops only what it cannot reach.
func TestReadingsAreKeptWhereTheCurveReachesTheWholeSpan(t *testing.T) {
	full := loadKeppelCurve(t)
	rs := berthMinutes(full, 0, 0, 12*time.Hour)
	fit, err := fitTideCalibration(rs, berthLat, berthLon, full)
	if err != nil {
		t.Fatal(err)
	}
	if !fit.FirstAt.Equal(rs[0].At) || !fit.LastAt.Equal(rs[len(rs)-1].At) {
		t.Errorf("used %s to %s of a stay from %s to %s", fit.FirstAt, fit.LastAt, rs[0].At, rs[len(rs)-1].At)
	}
	// A curve that ends at the 10.27 high serves readings to 90 minutes before it.
	fit, err = fitTideCalibration(rs, berthLat, berthLon, full[:4])
	if err != nil {
		t.Fatal(err)
	}
	if short := keppelHigh.Sub(fit.LastAt); short < tideCalOffsetSearchSpan || short > tideCalOffsetSearchSpan+time.Minute {
		t.Errorf("the last reading used is %s before the end of the curve", short)
	}
}

// Just over an hour after the station's low, a tide 70 minutes late has its own
// low still to come, and a refit a minute on finds the same tide as a cold one.
func TestALateLowIsStillAheadAndAWarmFitAgrees(t *testing.T) {
	now := keppelLow.Add(time.Hour)
	fit := fitWithTideLagging(t, 70, now)
	if low, _ := fit.nextLocal(now); !low.Equal(keppelLow) {
		t.Errorf("next low is the station's %s, want %s", low, keppelLow)
	}
	curve := loadKeppelCurve(t)
	rs := berthMinutes(curve, 70, 0, 4*time.Hour)
	_, _, warm := fitTideCalibrationWarm(rs[:len(rs)-1], berthLat, berthLon, curve, "c", nil)
	got, err, _ := fitTideCalibrationWarm(rs, berthLat, berthLon, curve, "c", warm)
	if err != nil {
		t.Fatal(err)
	}
	cold, err := fitTideCalibration(rs, berthLat, berthLon, curve)
	if err != nil {
		t.Fatal(err)
	}
	sameFit(t, got, cold)
}

// A tide further off than the search reaches is fitted at its end, and the
// calibration says the timing is no measurement. A tide inside it is one.
func TestATideBeyondTheSearchIsMarkedAtItsLimit(t *testing.T) {
	curve := loadKeppelCurve(t)
	for lag, want := range map[int]string{110: tideTimingAtLimit, -110: tideTimingAtLimit, 35: ""} {
		rs := berthMinutes(curve, lag, 0, 10*time.Hour)
		now := rs[len(rs)-1].At
		fit, err := fitTideCalibration(rs, berthLat, berthLon, curve)
		if err != nil {
			t.Fatal(err)
		}
		low, high := fit.nextLocal(now)
		est, err := fit.estimate(low, high, 5, now)
		if err != nil {
			t.Fatalf("lag %d: %v", lag, err)
		}
		if got := applyStation(2.2, &calibrationResult{Est: est}, 5).Calibration.TimingAtLimit; got != want {
			t.Errorf("lag %d: TimingAtLimit %q at offset %d, want %q", lag, got, fit.OffsetMin, want)
		}
	}
}

// Where the station has a double high water, a short stay's readings can fit two
// offsets over an hour apart. The coarse pass can score the wrong one better,
// because the right one lies between two of its steps; both are then searched to
// the minute, and the better of them wins.
func TestTheCoarsePassDoesNotSettleInTheWrongMinimum(t *testing.T) {
	t0 := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	var ex []tideExtremePoint
	for d := -3; d < 4; d++ {
		b := t0.Add(time.Duration(d) * 745 * time.Minute)
		ex = append(ex,
			tideExtremePoint{Time: b, HeightM: 4.4, High: true},
			tideExtremePoint{Time: b.Add(70 * time.Minute), HeightM: 4.0},
			tideExtremePoint{Time: b.Add(140 * time.Minute), HeightM: 4.5, High: true},
			tideExtremePoint{Time: b.Add(400 * time.Minute), HeightM: 0.7})
	}
	curve := newTideCurve(ex)
	for _, c := range []struct {
		lag     int
		after   time.Duration
		minutes int
	}{{-62, 57 * time.Minute, 60}, {-62, 0, 90}, {-53, 57 * time.Minute, 60}, {-8, 114 * time.Minute, 60}} {
		var rs []tideCalReading
		for m := 0; m <= c.minutes; m++ {
			at := t0.Add(c.after + time.Duration(m)*time.Minute)
			h, _ := curve.heightAt(at.Add(-time.Duration(c.lag) * time.Minute))
			rs = append(rs, tideCalReading{At: at, Lat: berthLat, Lon: berthLon, DepthM: 3 + 0.85*h + 0.005*math.Sin(float64(m)*1.7)})
		}
		fit, err := fitTideCalibration(rs, berthLat, berthLon, curve)
		if err != nil {
			t.Fatal(err)
		}
		if got := -fit.OffsetMin; got < c.lag-3 || got > c.lag+3 {
			t.Errorf("a tide %d min later, %d min from %s: found at %d", c.lag, c.minutes, c.after, got)
		}
	}
}

// Early in a stay the readings may lie on a stretch of tide so nearly straight
// that many offsets fit it, each with its own share of the range. The
// calibration then waits. Whenever it does say it is ready, the depth at the
// coming low lies inside the interval it gives.
func TestAShortStayIsNeverReadyWithTheWrongLow(t *testing.T) {
	curve := loadKeppelCurve(t)
	const margin = 0.5
	for _, lag := range []int{0, 35, 70, -45} {
		for _, after := range []time.Duration{0, time.Hour, 2 * time.Hour, 3 * time.Hour, 5 * time.Hour, 7 * time.Hour} {
			rs := berthMinutes(curve, lag, after, 6*time.Hour)
			ready := time.Duration(0)
			for m := 20; m < len(rs); m += 10 {
				now := rs[m].At
				fit, ferr := fitTideCalibration(rs[:m+1], berthLat, berthLon, curve)
				if ferr != nil {
					t.Fatalf("lag %d, %s in, %d min: %v", lag, after, m, ferr)
				}
				low, high := fit.nextLocal(now)
				est, eerr := fit.estimate(low, high, margin, now)
				if eerr != nil {
					continue
				}
				if ready == 0 {
					ready = time.Duration(m) * time.Minute
				}
				h, _ := curve.heightAt(low)
				if off := math.Abs(est.LowHere.ValueM - (3 + 0.8*h)); off > est.LowHere.HalfWidthM+0.02 {
					t.Errorf("lag %d, starting %s in, after %d min: ready with a low %.2f m off, outside its ±%.2f (offset %d, k %.2f)", lag, after, m, off, est.LowHere.HalfWidthM, fit.OffsetMin, fit.K)
				}
			}
			if ready == 0 {
				t.Errorf("lag %d, starting %s in: never ready in 6 h", lag, after)
			}
			t.Logf("lag %d, starting %s in: ready after %s", lag, after, ready)
		}
	}
}
