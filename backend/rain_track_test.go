package main

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

var rainTestAt = time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)

// rainTestNmPerPx is the scale near 12.6°S.
const rainTestNmPerPx = 0.322

type rainBlob struct {
	x, y, r float64
	dbz     uint8
}

func rainFieldOf(blobs ...rainBlob) []uint8 {
	raw := make([]uint8, rainPx*rainPx)
	for _, b := range blobs {
		for y := int(b.y - b.r); y <= int(b.y+b.r); y++ {
			for x := int(b.x - b.r); x <= int(b.x+b.r); x++ {
				if x >= 0 && y >= 0 && x < rainPx && y < rainPx && math.Hypot(float64(x)-b.x, float64(y)-b.y) <= b.r {
					raw[y*rainPx+x] = b.dbz
				}
			}
		}
	}
	return smoothRain(raw)
}

// movingPictures makes pictures at the given minutes before rainTestAt of the
// blobs, which are where they are at rainTestAt and move at vx, vy px/min.
func movingPictures(vx, vy float64, minutesBefore []int, blobs ...rainBlob) []rainPicture {
	var out []rainPicture
	for _, m := range minutesBefore {
		moved := make([]rainBlob, len(blobs))
		for i, b := range blobs {
			b.x -= vx * float64(m)
			b.y -= vy * float64(m)
			moved[i] = b
		}
		out = append(out, rainPicture{At: rainTestAt.Add(-time.Duration(m) * time.Minute), Field: rainFieldOf(moved...)})
	}
	return out
}

func everyTenMinutes() []int {
	return []int{120, 110, 100, 90, 80, 70, 60, 50, 40, 30, 20, 10, 0}
}

func testBlobs() []rainBlob {
	return []rainBlob{{220, 240, 14, 30}, {300, 300, 10, 40}, {200, 320, 8, 20}}
}

func TestSmoothRain_DrizzleUnder15IsDry(t *testing.T) {
	field := rainFieldOf(rainBlob{256, 256, 20, 14})
	if got := rainLevelOf(field[256*rainPx+256]); got != 0 {
		t.Fatalf("level %d, want dry", got)
	}
	for dbz, want := range map[uint8]int{14: 0, 15: 1, 24: 1, 25: 2, 35: 3, 45: 4, 80: 4} {
		if got := rainLevelOf(dbz); got != want {
			t.Errorf("rainLevelOf(%d) = %d, want %d", dbz, got, want)
		}
	}
}

func TestEstimateRainMotion_KnownSpeed(t *testing.T) {
	// 0.8 px/min east, 0.4 px/min north.
	const vx, vy = 0.8, -0.4
	for name, minutes := range map[string][]int{
		"every ten minutes": everyTenMinutes(),
		"missing pictures":  {100, 80, 70, 40, 20, 10, 0},
		"uneven gaps":       {75, 62, 38, 26, 12, 0},
		"only one pair":     {36, 0},
	} {
		t.Run(name, func(t *testing.T) {
			m, ok := estimateRainMotion(movingPictures(vx, vy, minutes, testBlobs()...), rainTestNmPerPx)
			if !ok {
				t.Fatal("no motion found")
			}
			if math.Abs(m.VX-vx) > 0.08 || math.Abs(m.VY-vy) > 0.08 {
				t.Fatalf("motion %.3f, %.3f want %.3f, %.3f", m.VX, m.VY, vx, vy)
			}
		})
	}
}

// A squall line at 45 kt, at the scale near 33 degrees south.
func TestEstimateRainMotion_FastSquallLine(t *testing.T) {
	const nmPerPx, vx = 0.277, 45.0 / 60 / 0.277
	pics := movingPictures(vx, 0, everyTenMinutes(), rainBlob{330, 240, 14, 40}, rainBlob{340, 290, 12, 45}, rainBlob{290, 330, 9, 30})
	m, ok := estimateRainMotion(pics, nmPerPx)
	if !ok || math.Abs(m.VX-vx) > 0.08 || math.Abs(m.VY) > 0.08 {
		t.Fatalf("%v %+v, want %.2f east", ok, m, vx)
	}
	if !rainTrackHolds(pics, nil, 256, 256, nmPerPx) {
		t.Error("does not hold")
	}
}

func TestEstimateRainMotion_TooFewPairsMeansNone(t *testing.T) {
	for name, minutes := range map[string][]int{
		"one picture":         {0},
		"ten minutes of them": {10, 0},
		"an hour apart":       {60, 0},
	} {
		if _, ok := estimateRainMotion(movingPictures(0.8, 0, minutes, testBlobs()...), rainTestNmPerPx); ok {
			t.Errorf("%s: motion found", name)
		}
	}
}

func TestEstimateRainMotion_StationaryRainIsZeroNotUnknown(t *testing.T) {
	m, ok := estimateRainMotion(movingPictures(0, 0, everyTenMinutes(), testBlobs()...), rainTestNmPerPx)
	if !ok || m.VX != 0 || m.VY != 0 {
		t.Fatalf("got %v %+v", ok, m)
	}
}

func TestRainTrackHolds(t *testing.T) {
	const vx, vy = 0.8, -0.4
	steady := movingPictures(vx, vy, everyTenMinutes(), testBlobs()...)
	m, _ := estimateRainMotion(steady, rainTestNmPerPx)
	if !rainTrackHolds(steady, nil, 256, 256, rainTestNmPerPx) {
		t.Fatalf("steady rain does not hold (motion %+v)", m)
	}

	rng := rand.New(rand.NewSource(7))
	var scattered []rainPicture
	for _, minutes := range everyTenMinutes() {
		var blobs []rainBlob
		for i := 0; i < 12; i++ {
			blobs = append(blobs, rainBlob{150 + rng.Float64()*210, 150 + rng.Float64()*210, 4 + rng.Float64()*5, 30})
		}
		scattered = append(scattered, rainPicture{At: rainTestAt.Add(-time.Duration(minutes) * time.Minute), Field: rainFieldOf(blobs...)})
	}
	if rainTrackHolds(scattered, nil, 256, 256, rainTestNmPerPx) {
		t.Fatal("random showers held a track")
	}
}

// readTestRain reads a steady eastward rain 0.8 px/min (15 kt) at a boat in the
// middle of the picture, five minutes after the newest picture.
func readTestRain(t *testing.T, boatVX, boatVY float64, boatKnown bool, blobs ...rainBlob) rainReading {
	t.Helper()
	pics := movingPictures(0.8, 0, everyTenMinutes(), blobs...)
	return readRain(rainReadInput{
		Picture: pics[len(pics)-1], Showers: showerMask(pics[len(pics)-1].Field),
		Motion: rainMotion{VX: 0.8}, Holds: true, NmPerPx: rainTestNmPerPx,
		Now:  rainTestAt.Add(5 * time.Minute),
		Boat: rainBoat{X: 256, Y: 256, VX: boatVX, VY: boatVY, Known: boatKnown},
	})
}

func TestReadRain_BoatStillGetsAnArrivalWhenRainReachesIt(t *testing.T) {
	// Centred 30 px west of the boat, radius 10, coming east.
	r := readTestRain(t, 0, 0, true, rainBlob{226, 256, 10, 30})
	if r.LevelNow != 0 || r.StartAt == nil || r.StartLevel != 2 {
		t.Fatalf("%+v", r)
	}
	// Edge 20 px away at P, less the 2 px sample window: about 22 min after P.
	got := r.StartAt.Sub(rainTestAt)
	if got < 18*time.Minute || got > 25*time.Minute {
		t.Fatalf("starts %v after the picture", got)
	}
	if math.Abs(r.RainFromDeg-270) > 1 || math.Abs(r.RainKts-15.5) > 1 {
		t.Errorf("rain from %.0f at %.1f kt", r.RainFromDeg, r.RainKts)
	}
	if r.Shower == nil || r.Shower.Deg < 260 || r.Shower.Deg > 280 {
		t.Errorf("shower %+v", r.Shower)
	}
}

func TestReadRain_BoatMovingWithTheRainHasNoArrival(t *testing.T) {
	r := readTestRain(t, 0.8, 0, true, rainBlob{226, 256, 10, 30})
	if r.StartAt != nil || !r.Holds || !r.BoatKnown {
		t.Fatalf("%+v", r)
	}
}

func TestReadRain_HeadOnArrivesSooner(t *testing.T) {
	still := readTestRain(t, 0, 0, true, rainBlob{226, 256, 10, 30})
	head := readTestRain(t, -0.8, 0, true, rainBlob{226, 256, 10, 30})
	if head.StartAt == nil || !head.StartAt.Before(*still.StartAt) {
		t.Fatalf("head on %v, still %v", head.StartAt, still.StartAt)
	}
}

func TestReadRain_NoBoatCourseMeansNoTimes(t *testing.T) {
	r := readTestRain(t, 0, 0, false, rainBlob{226, 256, 10, 30})
	if r.StartAt != nil || r.StopAt != nil || r.WetUntil != nil || r.BoatKnown || r.Shower == nil {
		t.Fatalf("%+v", r)
	}
}

func TestReadRain_StopsWithinThirtyMinutesOfThePicture(t *testing.T) {
	// A narrow patch over the boat now that moves off east.
	r := readTestRain(t, 0, 0, true, rainBlob{254, 256, 8, 30})
	if r.LevelNow != 2 || r.StopAt == nil {
		t.Fatalf("%+v", r)
	}
	if after := r.StopAt.Sub(rainTestAt); after <= 5*time.Minute || after > 30*time.Minute {
		t.Fatalf("stops %v after the picture", after)
	}
}

func TestReadRain_NothingPromisedPastThirtyMinutesAfterThePicture(t *testing.T) {
	// Rain that would arrive about 45 minutes after the picture.
	r := readTestRain(t, 0, 0, true, rainBlob{208, 256, 10, 30})
	if r.StartAt != nil {
		t.Fatalf("starts %v", r.StartAt)
	}
	if want := rainTestAt.Add(30 * time.Minute); !r.Horizon.Equal(want) {
		t.Fatalf("horizon %v want %v", r.Horizon, want)
	}
	// A long band over the boat: wet all the way, so only "at least".
	long := readTestRain(t, 0, 0, true, rainBlob{220, 256, 60, 30})
	if long.StopAt != nil || long.WetUntil == nil || long.WetUntil.After(long.Horizon) {
		t.Fatalf("%+v", long)
	}
}

func TestReadRain_NoCoverEndsTheClaimAndBoundsTheRadius(t *testing.T) {
	pics := movingPictures(0.8, 0, everyTenMinutes(), rainBlob{400, 400, 8, 30})
	uncovered := make([]bool, rainPx*rainPx)
	for y := 0; y < rainPx; y++ {
		for x := 0; x < 246; x++ { // 10 px west of the boat
			uncovered[y*rainPx+x] = true
		}
	}
	r := readRain(rainReadInput{
		Picture: pics[len(pics)-1], Showers: showerMask(pics[len(pics)-1].Field), Uncovered: uncovered,
		Motion: rainMotion{VX: 0.8}, Holds: true, NmPerPx: rainTestNmPerPx,
		Now: rainTestAt, Boat: rainBoat{X: 256, Y: 256, Known: true},
	})
	// Upstream goes blind after about 13 minutes.
	if after := r.Horizon.Sub(rainTestAt); after < 10*time.Minute || after > 15*time.Minute {
		t.Fatalf("horizon %v after the picture", after)
	}
	if r.ClearNm >= 10 {
		t.Fatalf("clear radius %d nm with no cover 3 nm away", r.ClearNm)
	}
}

func TestReadRain_ClearRadiusRoundsDownToTenAndStopsAtSixty(t *testing.T) {
	r := readTestRain(t, 0, 0, true)
	if r.ClearNm != 60 || r.Shower != nil {
		t.Fatalf("%+v", r)
	}
}

func TestRainUncoveredWithin(t *testing.T) {
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.1 }
	// Nothing uncovered: the picture edge, 255 px to the nearer side.
	if got := rainUncoveredWithin(256, 256, nil, 0.3); !near(got, 255*0.3) {
		t.Errorf("edge: %v", got)
	}
	if got := rainUncoveredWithin(256, 10, nil, 0.3); !near(got, 3) {
		t.Errorf("edge to the north: %v", got)
	}
	uncovered := make([]bool, rainPx*rainPx)
	uncovered[256*rainPx+276] = true
	if got := rainUncoveredWithin(256, 256, uncovered, 0.3); !near(got, 6) {
		t.Errorf("no cover 20 px east: %v", got)
	}
	uncovered[256*rainPx+256] = true
	if got := rainUncoveredWithin(256, 256, uncovered, 0.3); got != 0 {
		t.Errorf("no cover at the boat: %v", got)
	}
}

func TestShowerMask_ASpeckIsNotAShower(t *testing.T) {
	speck := make([]uint8, rainPx*rainPx)
	speck[100*rainPx+100], speck[100*rainPx+101] = 40, 40
	for _, wet := range showerMask(speck) {
		if wet {
			t.Fatal("two wet pixels made a shower")
		}
	}
}
