package main

import (
	"math"
	"time"
)

// ── rain radar: reading the pictures (pure) ────────────────────────────────
//
// A picture is a square field of dBZ values around the anchor position. It is
// smoothed once and both the drawn frame and every level here are read from
// that same field, so the words and the picture agree.

const (
	// rainPx is the side of a radar picture in pixels.
	rainPx = 512
	// rainMinDBZ is where rain starts: below it RainViewer shows drizzle and
	// ground clutter.
	rainMinDBZ = 15
	// rainHorizonAfterPicture is how far past the newest picture the movement
	// of the rain may promise anything.
	rainHorizonAfterPicture = 30 * time.Minute
	// rainReachNm is the furthest a shower is named or a dry radius claimed:
	// the widest zoom on the scope.
	rainReachNm = 60

	// rainCoarse is the block side used to match two pictures.
	rainCoarse = 4
	// rainSearch is the largest movement looked for, in coarse cells per
	// rainPairGap: about 60 knots in the tropics and 40 at 50 degrees.
	rainSearch       = 24
	rainPairGap      = 30.0 // minutes
	rainPairSlack    = 10.0 // minutes
	rainMinMatch     = 0.3
	rainStillKts     = 2.0
	rainHoldScore    = 0.5
	rainSampleRadius = 2
	// rainDryRun is how long it must stay dry before rain is said to stop, so
	// a gap between showers does not read as the end.
	rainDryRun = 10 * time.Minute
)

// rainPicture is one smoothed radar picture.
type rainPicture struct {
	At    time.Time
	Field []uint8
}

// rainMotion is the movement of the rain over the ground, in pixels per
// minute, x east and y south.
type rainMotion struct{ VX, VY float64 }

// smoothRain takes the speckle out of a decoded picture. The outermost pixels
// are left dry.
func smoothRain(raw []uint8) []uint8 {
	out := make([]uint8, rainPx*rainPx)
	for y := 1; y < rainPx-1; y++ {
		for x := 1; x < rainPx-1; x++ {
			i := y*rainPx + x
			s := 2*int(raw[i]) +
				int(raw[i-1]) + int(raw[i+1]) +
				int(raw[i-rainPx-1]) + int(raw[i-rainPx]) + int(raw[i-rainPx+1]) +
				int(raw[i+rainPx-1]) + int(raw[i+rainPx]) + int(raw[i+rainPx+1])
			out[i] = uint8(s / 10)
		}
	}
	return out
}

// rainLevelOf is 0 dry, 1 light, 2 moderate, 3 heavy, 4 very heavy.
func rainLevelOf(dbz uint8) int {
	switch {
	case dbz >= 45:
		return 4
	case dbz >= 35:
		return 3
	case dbz >= 25:
		return 2
	case dbz >= rainMinDBZ:
		return 1
	}
	return 0
}

// sampleRain is the strongest level within r pixels of a point. known is false
// where the picture cannot say: outside it, or where no radar reaches.
func sampleRain(field []uint8, uncovered []bool, x, y float64, r int) (level int, known bool) {
	cx, cy := int(math.Round(x)), int(math.Round(y))
	if cx < 0 || cy < 0 || cx >= rainPx || cy >= rainPx || (uncovered != nil && uncovered[cy*rainPx+cx]) {
		return 0, false
	}
	var most uint8
	for j := max(0, cy-r); j <= min(rainPx-1, cy+r); j++ {
		for i := max(0, cx-r); i <= min(rainPx-1, cx+r); i++ {
			most = max(most, field[j*rainPx+i])
		}
	}
	return rainLevelOf(most), true
}

// showerMask marks the wet pixels worth naming: those with at least 12 wet
// pixels in their 7x7 neighbourhood. A speck of two or three is too small to
// see on the scope.
func showerMask(field []uint8) []bool {
	// sum[(y+1)*w+x+1] is the wet pixels at or above and left of (x, y).
	const w = rainPx + 1
	sum := make([]int32, w*w)
	for y := 0; y < rainPx; y++ {
		var row int32
		for x := 0; x < rainPx; x++ {
			if field[y*rainPx+x] >= rainMinDBZ {
				row++
			}
			sum[(y+1)*w+x+1] = sum[y*w+x+1] + row
		}
	}
	out := make([]bool, rainPx*rainPx)
	for y := 0; y < rainPx; y++ {
		y0, y1 := max(0, y-3), min(rainPx, y+4)
		for x := 0; x < rainPx; x++ {
			if field[y*rainPx+x] < rainMinDBZ {
				continue
			}
			x0, x1 := max(0, x-3), min(rainPx, x+4)
			out[y*rainPx+x] = sum[y1*w+x1]-sum[y0*w+x1]-sum[y1*w+x0]+sum[y0*w+x0] >= 12
		}
	}
	return out
}

const rainCoarseSide = rainPx / rainCoarse

func coarseRain(field []uint8) []float32 {
	out := make([]float32, rainCoarseSide*rainCoarseSide)
	for y := 0; y < rainPx; y++ {
		for x := 0; x < rainPx; x++ {
			if v := field[y*rainPx+x]; v != 0 {
				out[(y/rainCoarse)*rainCoarseSide+x/rainCoarse] += float32(v) / (rainCoarse * rainCoarse)
			}
		}
	}
	return out
}

// rainPair is two pictures about half an hour apart and how well each shift,
// in coarse cells, carries the older onto the newer.
type rainPair struct {
	gap    float64 // minutes
	reach  int
	scores []float64
}

func (p rainPair) at(dx, dy int) float64 {
	if dx < -p.reach || dx > p.reach || dy < -p.reach || dy > p.reach {
		return 0
	}
	return p.scores[(dy+p.reach)*(2*p.reach+1)+dx+p.reach]
}

// between is the score at a shift that falls between cells.
func (p rainPair) between(dx, dy float64) float64 {
	x0, y0 := int(math.Floor(dx)), int(math.Floor(dy))
	fx, fy := dx-float64(x0), dy-float64(y0)
	return (p.at(x0, y0)*(1-fx)+p.at(x0+1, y0)*fx)*(1-fy) +
		(p.at(x0, y0+1)*(1-fx)+p.at(x0+1, y0+1)*fx)*fy
}

func matchPair(a, b []float32, gap float64) (rainPair, bool) {
	var aa, bb float64
	var wet []int
	for i := range a {
		aa += float64(a[i]) * float64(a[i])
		bb += float64(b[i]) * float64(b[i])
		if a[i] > 1 {
			wet = append(wet, i)
		}
	}
	norm := math.Sqrt(aa * bb)
	if norm == 0 || len(wet) == 0 {
		return rainPair{}, false
	}
	p := rainPair{gap: gap, reach: int(math.Ceil(rainSearch*gap/rainPairGap)) + 1}
	side := 2*p.reach + 1
	p.scores = make([]float64, side*side)
	for dy := -p.reach; dy <= p.reach; dy++ {
		for dx := -p.reach; dx <= p.reach; dx++ {
			var s float32
			for _, i := range wet {
				x, y := i%rainCoarseSide+dx, i/rainCoarseSide+dy
				if x >= 0 && y >= 0 && x < rainCoarseSide && y < rainCoarseSide {
					s += a[i] * b[y*rainCoarseSide+x]
				}
			}
			p.scores[(dy+p.reach)*side+dx+p.reach] = float64(s) / norm
		}
	}
	return p, true
}

// pictureBefore is the picture closest to half an hour before pics[b], within
// the slack, or -1.
func pictureBefore(pics []rainPicture, b int) int {
	best, bestOff := -1, rainPairSlack
	for i := 0; i < b; i++ {
		if off := math.Abs(pics[b].At.Sub(pics[i].At).Minutes() - rainPairGap); off <= bestOff {
			best, bestOff = i, off
		}
	}
	return best
}

// estimateRainMotion is the single movement that best carries the rain of half
// an hour earlier onto the later picture, over up to two such pairs. pics are
// oldest first and paired by their times, using the real gap. false when there
// are no pairs or nothing matches. Rain slower than rainStillKts is standing.
func estimateRainMotion(pics []rainPicture, nmPerPx float64) (rainMotion, bool) {
	var pairs []rainPair
	b := len(pics) - 1
	for len(pairs) < 2 && b > 0 {
		a := pictureBefore(pics, b)
		if a < 0 {
			break
		}
		if p, ok := matchPair(coarseRain(pics[a].Field), coarseRain(pics[b].Field), pics[b].At.Sub(pics[a].At).Minutes()); ok {
			pairs = append(pairs, p)
		}
		b = a
	}
	if len(pairs) == 0 {
		return rainMotion{}, false
	}
	// Candidates are shifts per rainPairGap, whatever each pair's own gap.
	const side = 2*rainSearch + 1
	var scores [side * side]float64
	best, bx, by := 0.0, 0, 0
	for dy := -rainSearch; dy <= rainSearch; dy++ {
		for dx := -rainSearch; dx <= rainSearch; dx++ {
			var s float64
			for _, p := range pairs {
				k := p.gap / rainPairGap
				s += p.between(float64(dx)*k, float64(dy)*k) / float64(len(pairs))
			}
			scores[(dy+rainSearch)*side+dx+rainSearch] = s
			if s > best {
				best, bx, by = s, dx, dy
			}
		}
	}
	// A best match on the edge of the search may only be the way to a better one.
	if best < rainMinMatch || bx == -rainSearch || bx == rainSearch || by == -rainSearch || by == rainSearch {
		return rainMotion{}, false
	}
	at := func(dx, dy int) float64 { return scores[(dy+rainSearch)*side+dx+rainSearch] }
	peak := func(l, m, r float64) float64 {
		if l+r-2*m == 0 {
			return 0
		}
		return (l - r) / (2 * (l + r - 2*m))
	}
	m := rainMotion{
		VX: (float64(bx) + peak(at(bx-1, by), best, at(bx+1, by))) * rainCoarse / rainPairGap,
		VY: (float64(by) + peak(at(bx, by-1), best, at(bx, by+1))) * rainCoarse / rainPairGap,
	}
	if math.Hypot(m.VX, m.VY)*nmPerPx*60 < rainStillKts {
		return rainMotion{}, true
	}
	return m, true
}

// rainTrackHolds asks whether this method would have called the last half hour
// right: the movement is worked out from the pictures before it, carried
// forward, and compared with what came, in blocks of about 2 nm within about
// 40 nm of (cx, cy).
func rainTrackHolds(pics []rainPicture, uncovered []bool, cx, cy, nmPerPx float64) bool {
	if len(pics) == 0 {
		return false
	}
	is := pics[len(pics)-1]
	n := 0
	for n < len(pics) && !pics[n].At.After(is.At.Add(-rainHorizonAfterPicture+5*time.Minute)) {
		n++
	}
	if n < 2 {
		return false
	}
	was := pics[n-1]
	gap := is.At.Sub(was.At).Minutes()
	if math.Abs(gap-rainPairGap) > rainPairSlack {
		return false
	}
	m, ok := estimateRainMotion(pics[:n], nmPerPx)
	if !ok {
		return false
	}
	block := max(2, int(math.Round(2/nmPerPx)))
	reach := int(40 / nmPerPx)
	hit, wrong := 0, 0
	for dy := -reach; dy <= reach; dy += block {
		for dx := -reach; dx <= reach; dx += block {
			x, y := cx+float64(dx), cy+float64(dy)
			came, ok1 := sampleRain(is.Field, uncovered, x, y, block/2)
			said, ok2 := sampleRain(was.Field, uncovered, x-m.VX*gap, y-m.VY*gap, block/2)
			switch {
			case !ok1 || !ok2:
			case came > 0 && said > 0:
				hit++
			case came > 0 || said > 0:
				wrong++
			}
		}
	}
	return hit > 0 && float64(hit)/float64(hit+wrong) >= rainHoldScore
}

// rainBoat is the boat on the picture: where it is now, and how it moves in
// pixels per minute. Known is false without a fresh speed and course; the boat
// is then drawn where it is and no time is worked out for it.
type rainBoat struct {
	X, Y   float64
	VX, VY float64
	Known  bool
}

// rainShower is the nearest rain worth naming.
type rainShower struct {
	Nm  int
	Deg float64
}

type rainReadInput struct {
	Picture   rainPicture
	Showers   []bool
	Uncovered []bool
	Motion    rainMotion
	Holds     bool
	NmPerPx   float64
	Now       time.Time
	Boat      rainBoat
}

// rainReading is what the radar says at the boat. Every time in it is at or
// before Horizon.
type rainReading struct {
	LevelNow  int
	Holds     bool
	BoatKnown bool
	// Horizon is the last moment the radar says anything about.
	Horizon time.Time
	// StartAt and StartLevel are set when it is dry now and rain arrives.
	StartAt    *time.Time
	StartLevel int
	// StopAt is set when it is raining now and stops; WetUntil when it is
	// raining now and no stop can be seen.
	StopAt   *time.Time
	WetUntil *time.Time
	// RainFromDeg and RainKts are the rain's movement over the ground; RelFromDeg
	// and RelKts the same as seen from the boat.
	RainFromDeg, RainKts float64
	RelFromDeg, RelKts   float64
	Shower               *rainShower
	// ClearNm is how far from the boat "no rain" can be claimed.
	ClearNm int
}

func bearingOfPixels(dx, dy float64) float64 {
	return normalizeDegrees(math.Atan2(dx, -dy) * 180 / math.Pi)
}

// rainUncoveredWithin is how far it is from (x, y) to the nearest point the
// picture says nothing about: one with no radar cover, or beyond its edge.
func rainUncoveredWithin(x, y float64, uncovered []bool, nmPerPx float64) float64 {
	near := math.Max(0, min(x, y, rainPx-1-x, rainPx-1-y))
	near *= near
	for i, blind := range uncovered {
		if blind {
			dx, dy := float64(i%rainPx)-x, float64(i/rainPx)-y
			near = math.Min(near, dx*dx+dy*dy)
		}
	}
	return math.Sqrt(near) * nmPerPx
}

// readRain reads the newest picture at the boat, carrying it along its track
// when the track holds.
func readRain(in rainReadInput) rainReading {
	p := in.Picture.At
	r := rainReading{Holds: in.Holds, BoatKnown: in.Boat.Known, Horizon: p.Add(rainHorizonAfterPicture)}

	var m rainMotion
	if r.Holds {
		m = in.Motion
	}
	boat := in.Boat
	// at is the level at the boat at t: the boat moved on from now, the rain
	// moved on from the picture.
	at := func(t time.Time) (int, bool) {
		sinceNow, sinceP := t.Sub(in.Now).Minutes(), t.Sub(p).Minutes()
		return sampleRain(in.Picture.Field, in.Uncovered,
			boat.X+boat.VX*sinceNow-m.VX*sinceP, boat.Y+boat.VY*sinceNow-m.VY*sinceP, rainSampleRadius)
	}
	level, known := at(in.Now)
	if !known && r.Holds {
		// What would be over the boat now was not in the picture.
		r.Holds, m = false, rainMotion{}
		level, known = at(in.Now)
	}
	r.LevelNow = level

	if r.Holds {
		r.RainFromDeg = bearingOfPixels(-m.VX, -m.VY)
		r.RainKts = math.Hypot(m.VX, m.VY) * in.NmPerPx * 60
		if boat.Known {
			rx, ry := m.VX-boat.VX, m.VY-boat.VY
			r.RelFromDeg = bearingOfPixels(-rx, -ry)
			r.RelKts = math.Hypot(rx, ry) * in.NmPerPx * 60
			readRainAhead(&r, in.Now, at)
		}
	}

	shiftX, shiftY := m.VX*in.Now.Sub(p).Minutes(), m.VY*in.Now.Sub(p).Minutes()
	reach := rainReachNm / in.NmPerPx
	near := reach * reach
	var nx, ny float64
	found := false
	for y := 0; y < rainPx; y++ {
		for x := 0; x < rainPx; x++ {
			if !in.Showers[y*rainPx+x] {
				continue
			}
			dx, dy := float64(x)+shiftX-boat.X, float64(y)+shiftY-boat.Y
			if d := dx*dx + dy*dy; d <= near {
				near, nx, ny, found = d, dx, dy, true
			}
		}
	}
	if found {
		r.Shower = &rainShower{Nm: max(1, int(math.Round(math.Sqrt(near)*in.NmPerPx))), Deg: bearingOfPixels(nx, ny)}
	}
	r.ClearNm = int(math.Min(rainReachNm, rainUncoveredWithin(boat.X, boat.Y, in.Uncovered, in.NmPerPx)))
	if r.ClearNm >= 10 {
		r.ClearNm = r.ClearNm / 10 * 10
	}
	return r
}

// readRainAhead walks from now to the horizon a minute at a time, filling in
// when the rain at the boat starts or stops. It stops early, and pulls the
// horizon in, where the picture cannot say.
func readRainAhead(r *rainReading, now time.Time, at func(time.Time) (int, bool)) {
	horizon := r.Horizon
	var lastKnown, lastWet, dryFrom time.Time
	for t := now; !t.After(horizon); {
		level, known := at(t)
		if !known {
			break
		}
		lastKnown = t
		switch {
		case r.LevelNow == 0:
			if level > 0 {
				if r.StartAt == nil {
					start := t
					r.StartAt = &start
				}
				r.StartLevel = max(r.StartLevel, level)
			}
		case level > 0:
			lastWet, dryFrom = t, time.Time{}
		default:
			if dryFrom.IsZero() {
				dryFrom = t
			}
			if r.StopAt == nil && t.Sub(dryFrom) >= rainDryRun {
				stop := dryFrom
				r.StopAt = &stop
			}
		}
		if t.Equal(horizon) {
			break
		}
		if t = t.Add(time.Minute); t.After(horizon) {
			t = horizon
		}
	}
	r.Horizon = lastKnown
	if r.LevelNow > 0 && r.StopAt == nil && !lastWet.IsZero() {
		r.WetUntil = &lastWet
	}
}
