package main

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// islandRing is a square island of the given half-size in degrees, wound the
// way OpenStreetMap winds an island: counter-clockwise, land on the left.
func islandRing(id string, lat, lon, half float64) shorelineLine {
	pts := []shorelinePoint{
		{lat - half, lon - half}, {lat - half, lon + half}, {lat + half, lon + half},
		{lat + half, lon - half}, {lat - half, lon - half},
	}
	return shorelineLine{ID: id, Kind: "coastline", Closed: true, Points: pts}
}

func routePolylineCrossesShore(route waterRoute, lines []shorelineLine) bool {
	for i := 1; i < len(route.Points); i++ {
		a, b := route.Points[i-1], route.Points[i]
		for _, l := range lines {
			for j := 1; j < len(l.Points); j++ {
				c, d := l.Points[j-1], l.Points[j]
				if segmentsCross(a.Lon, a.Lat, b.Lon, b.Lat, c.Lon, c.Lat, d.Lon, d.Lat) {
					return true
				}
			}
		}
	}
	return false
}

// routeMinShoreClearanceMeters is the closest the route polyline comes to any
// shoreline segment, measured both ways: route vertices to shore segments and
// shore vertices to route segments (the two cannot cross, so that is the
// minimum).
func routeMinShoreClearanceMeters(route waterRoute, lines []shorelineLine) float64 {
	best := math.Inf(1)
	for _, l := range lines {
		for j := 1; j < len(l.Points); j++ {
			c, d := l.Points[j-1], l.Points[j]
			for i, a := range route.Points {
				best = math.Min(best, pointToSegmentMeters(a.Lat, a.Lon, c.Lat, c.Lon, d.Lat, d.Lon))
				if i > 0 {
					b := route.Points[i-1]
					best = math.Min(best, pointToSegmentMeters(c.Lat, c.Lon, a.Lat, a.Lon, b.Lat, b.Lon))
					best = math.Min(best, pointToSegmentMeters(d.Lat, d.Lon, a.Lat, a.Lon, b.Lat, b.Lon))
				}
			}
		}
	}
	return best
}

func TestRouteOverWater_ClearWaterIsTheStraightLine(t *testing.T) {
	from, to := shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}
	far := []shorelineLine{islandRing("way/far", -20.4, 149.15, 0.02)}
	r, err := routeOverWater(context.Background(), from, to, far, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Points) != 2 {
		t.Fatalf("clear water must give start and end only, got %d points", len(r.Points))
	}
	if math.Abs(r.DistanceNm-r.StraightLineNm) > 0.01 {
		t.Errorf("distance %.3f nm, straight line %.3f nm", r.DistanceNm, r.StraightLineNm)
	}
	if r.InitialBearingDeg < 89 || r.InitialBearingDeg > 91 {
		t.Errorf("bearing %.1f, want about 090", r.InitialBearingDeg)
	}
}

func TestRouteOverWater_IslandInTheWayIsGoneAround(t *testing.T) {
	from, to := shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}
	lines := []shorelineLine{islandRing("way/island", -20.0, 149.15, 0.03)}
	r, err := routeOverWater(context.Background(), from, to, lines, 5)
	if err != nil {
		t.Fatal(err)
	}
	if r.DistanceNm <= r.StraightLineNm*1.01 {
		t.Errorf("routed %.2f nm is not longer than the straight %.2f nm", r.DistanceNm, r.StraightLineNm)
	}
	if len(r.Points) < 3 {
		t.Errorf("expected at least one bend, got %d points", len(r.Points))
	}
	if routePolylineCrossesShore(r, lines) {
		t.Errorf("route crosses the island: %+v", r.Points)
	}
	// Going round half of a 0.06 degree square costs well under 40% extra.
	if r.DistanceNm > r.StraightLineNm*1.4 {
		t.Errorf("routed %.2f nm is far longer than needed (straight %.2f)", r.DistanceNm, r.StraightLineNm)
	}
}

func TestRouteOverWater_KeepsClearanceOffTheShore(t *testing.T) {
	from, to := shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}
	island := islandRing("way/island", -20.0, 149.15, 0.03)
	r, err := routeOverWater(context.Background(), from, to, []shorelineLine{island}, 5)
	if err != nil {
		t.Fatal(err)
	}
	// The bends are the island's corners pushed seaward, not on them.
	for _, p := range r.Points[1 : len(r.Points)-1] {
		if d := pointToLinesNm(p, []shorelineLine{island}); d < waterRouteClearanceNm*0.9 {
			t.Errorf("bend %+v is %.3f nm off the shore, want at least %.3f", p, d, waterRouteClearanceNm)
		}
	}
}

func TestRouteOverWater_OneBlockingFragmentJoinedFromTwoWays(t *testing.T) {
	// OpenStreetMap hands the coast over as fragments that share end points.
	ring := islandRing("x", -20.0, 149.15, 0.03).Points
	a := shorelineLine{ID: "way/a", Kind: "coastline", Points: ring[:3]}
	b := shorelineLine{ID: "way/b", Kind: "coastline", Points: ring[2:]}
	lines := []shorelineLine{a, b}
	r, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}, lines, 5)
	if err != nil {
		t.Fatal(err)
	}
	if routePolylineCrossesShore(r, lines) || r.DistanceNm <= r.StraightLineNm*1.01 {
		t.Errorf("fragmented island not avoided: %.2f vs %.2f, %+v", r.DistanceNm, r.StraightLineNm, r.Points)
	}
}

func TestRouteOverWater_ReefsDoNotBlock(t *testing.T) {
	reef := islandRing("way/reef", -20.0, 149.15, 0.03)
	reef.Kind = "reef"
	r, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}, []shorelineLine{reef}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Points) != 2 {
		t.Errorf("a reef is not land: %+v", r.Points)
	}
}

func TestRouteOverWater_StartOnLandIsAnError(t *testing.T) {
	// 1.5 nm inside a 0.1 degree island is beyond the snap distance.
	lines := []shorelineLine{islandRing("way/big", -20.0, 149.0, 0.1)}
	_, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.5}, lines, 5)
	if err == nil || !strings.Contains(err.Error(), "start") || !strings.Contains(err.Error(), "land") {
		t.Fatalf("want a start-on-land error, got %v", err)
	}
}

func TestRouteOverWater_DestinationOnLandIsAnError(t *testing.T) {
	lines := []shorelineLine{islandRing("way/big", -20.0, 149.3, 0.1)}
	_, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}, lines, 5)
	if err == nil || !strings.Contains(err.Error(), "destination") || !strings.Contains(err.Error(), "land") {
		t.Fatalf("want a destination-on-land error, got %v", err)
	}
}

func TestRouteOverWater_ShoreSideDestinationIsMovedSeawardAndSaid(t *testing.T) {
	// A town or a marina sits on the charted shore, a few metres inland.
	island := islandRing("way/island", -20.0, 149.15, 0.03)
	to := shorelinePoint{-20.0, 149.15 - 0.03 + 0.0005} // 50 m inside the west shore
	r, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 148.9}, to, []shorelineLine{island}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if r.EndMovedNm <= 0 || r.EndMovedNm > waterRouteSnapMaxNm {
		t.Errorf("end moved %.3f nm, want a small positive figure", r.EndMovedNm)
	}
	if r.StartMovedNm != 0 {
		t.Errorf("start was in water but moved %.3f nm", r.StartMovedNm)
	}
	last := r.Points[len(r.Points)-1]
	if last.Lon >= island.Points[0].Lon {
		t.Errorf("route ends on land: %+v", last)
	}
}

func TestRouteOverWater_EnclosedWaterHasNoRoute(t *testing.T) {
	// A lagoon (a clockwise ring: water inside, land out) in the middle of an
	// island: the start sits in it and the open sea is on the far side.
	island := islandRing("way/island", -20.0, 149.05, 0.2)
	lagoon := shorelineLine{ID: "way/lagoon", Kind: "coastline", Closed: true, Points: []shorelinePoint{
		{-20.05, 149.0}, {-19.95, 149.0}, {-19.95, 149.1}, {-20.05, 149.1}, {-20.05, 149.0},
	}}
	_, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 149.05}, shorelinePoint{-20.0, 149.5}, []shorelineLine{island, lagoon}, 5)
	if err == nil || !strings.Contains(err.Error(), "no water route") {
		t.Fatalf("want a no-route error, got %v", err)
	}
}

func TestRouteOverWater_ChannelBetweenTwoIslandsIsUsed(t *testing.T) {
	// Two islands 0.01 degrees (0.6 nm) apart with the straight line down the
	// gap: the route goes through, not round.
	a := islandRing("way/a", -20.03, 149.15, 0.02)
	b := islandRing("way/b", -19.97, 149.15, 0.02) // gap between lat -20.01 and -19.99
	lines := []shorelineLine{a, b}
	r, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}, lines, 5)
	if err != nil {
		t.Fatal(err)
	}
	if routePolylineCrossesShore(r, lines) {
		t.Fatalf("crosses: %+v", r.Points)
	}
	if r.DistanceNm > r.StraightLineNm*1.01 {
		t.Errorf("the gap should be used: %.2f vs straight %.2f", r.DistanceNm, r.StraightLineNm)
	}
}

func pointToLinesNm(p shorelinePoint, lines []shorelineLine) float64 {
	proj := newWRProjection(p.Lat, p.Lon)
	q := proj.fwd(p.Lat, p.Lon)
	best := math.Inf(1)
	for _, l := range lines {
		for j := 1; j < len(l.Points); j++ {
			d, _ := wrPointSegDist(q, wrSeg{proj.fwd(l.Points[j-1].Lat, l.Points[j-1].Lon), proj.fwd(l.Points[j].Lat, l.Points[j].Lon)})
			best = math.Min(best, d)
		}
	}
	return best
}

// ── real shoreline: the Whitsundays ───────────────────────────────────────
//
// testdata/water_route/whitsundays.json.gz is natural=coastline from the
// Overpass server for 20.55°S-19.95°S, 148.55°E-149.35°E, captured
// 2026-10-27. The boat was at Haslewood Island, east of Whitsunday Island.

var (
	haslewood  = shorelinePoint{-20.2748, 149.0737}
	cidHarbour = shorelinePoint{-20.25, 148.95}
	coralSea   = shorelinePoint{-20.265, 148.71}
)

func TestRouteOverWater_WhitsundaysRunsRoundTheIslandNotThroughIt(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/whitsundays.json.gz")
	for _, c := range []struct {
		name         string
		to           shorelinePoint
		minNm, maxNm float64
	}{
		// Straight lines were 7.3 nm and 20.5 nm; both cross Whitsunday Island.
		{"Cid Harbour", cidHarbour, 10, 30},
		{"Coral Sea Marina", coralSea, 22, 40},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			r, err := routeOverWater(context.Background(), haslewood, c.to, lines, 6)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %.1f nm routed, %.1f nm straight, bearing %03.0f, %d points, start moved %.2f end moved %.2f nm, %v",
				c.name, r.DistanceNm, r.StraightLineNm, r.InitialBearingDeg, len(r.Points), r.StartMovedNm, r.EndMovedNm, time.Since(start))
			if r.DistanceNm < c.minNm || r.DistanceNm > c.maxNm {
				t.Errorf("routed %.1f nm outside %.0f-%.0f", r.DistanceNm, c.minNm, c.maxNm)
			}
			if r.DistanceNm < r.StraightLineNm*1.1 {
				t.Errorf("routed %.1f nm is barely longer than the straight %.1f: it went through the island", r.DistanceNm, r.StraightLineNm)
			}
			if routePolylineCrossesShore(r, lines) {
				t.Errorf("route crosses the shoreline: %+v", r.Points)
			}
			if time.Since(start) > 2*time.Second {
				t.Errorf("took %v", time.Since(start))
			}
		})
	}
}

// The coast between Airlie Beach and Goldsmith Island holds more than 2700
// corners within 8 nm of the run. It must route, not refuse to.
var (
	coralSeaMarina     = shorelinePoint{-20.2666, 148.7099}
	goldsmithAnchorage = shorelinePoint{-20.668, 149.135}
)

func TestRouteOverWater_IntricateCoastStillRoutes(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/whitsundays-goldsmith.json.gz")
	start := time.Now()
	r, err := routeOverWater(context.Background(), coralSeaMarina, goldsmithAnchorage, lines, 8)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%.2f nm routed, %.2f nm straight, %d points, %v", r.DistanceNm, r.StraightLineNm, len(r.Points), time.Since(start))
	if r.DistanceNm < 36 || r.DistanceNm > 39 {
		t.Errorf("routed %.2f nm, want 36-39", r.DistanceNm)
	}
	if r.DistanceNm < r.StraightLineNm*1.05 {
		t.Errorf("routed %.2f nm is barely longer than the straight %.2f: it went through land", r.DistanceNm, r.StraightLineNm)
	}
	if routePolylineCrossesShore(r, lines) {
		t.Errorf("route crosses the shoreline: %+v", r.Points)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

// A settled node queues its candidate edges a batch at a time. That is a way
// of holding fewer of them, not of choosing among them, so the distance must
// not depend on the batch size. Route random pairs of water points through the
// Whitsundays with one candidate to a batch and with every candidate in one,
// which is the queue as it was before batching, and demand the same distance.
func TestRouteOverWater_BatchSizeNeverChangesAnAnswer(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/whitsundays-goldsmith.json.gz")
	oldBatch, oldQueued := waterRouteBatch, waterRouteMaxQueued
	t.Cleanup(func() { waterRouteBatch, waterRouteMaxQueued = oldBatch, oldQueued })
	waterRouteMaxQueued = 1 << 30 // the all-in-one run must not meet the bound

	// Water points are told from land the way the router does: by the side of
	// the nearest shoreline segment, in a projection about the middle of the area.
	proj := newWRProjection(-20.5, 149.0)
	var segs []wrSeg
	for _, chain := range chainCoastline(lines) {
		for i := 1; i < len(chain); i++ {
			segs = append(segs, wrSeg{proj.fwd(chain[i-1].Lat, chain[i-1].Lon), proj.fwd(chain[i].Lat, chain[i].Lon)})
		}
	}
	rng := rand.New(rand.NewSource(222))
	water := func() shorelinePoint {
		for {
			p := shorelinePoint{Lat: -20.95 + rng.Float64()*0.9, Lon: 148.55 + rng.Float64()*0.9}
			if d, _, _, onLand, _ := nearestShore(proj.fwd(p.Lat, p.Lon), segs); !onLand && d > 0.1 {
				return p
			}
		}
	}

	want := 40
	if testing.Short() {
		want = 12
	}
	var routed, refused int
	for tried := 0; tried < want; {
		a, b := water(), water()
		if straight := haversineMeters(a.Lat, a.Lon, b.Lat, b.Lon) / metersPerNauticalMile; straight < 1 || straight > 25 {
			continue
		}
		tried++
		waterRouteBatch = 1
		one, errOne := routeOverWater(context.Background(), a, b, lines, 6)
		waterRouteBatch = 1 << 20
		all, errAll := routeOverWater(context.Background(), a, b, lines, 6)
		switch {
		case errOne != nil || errAll != nil:
			if errOne == nil || errAll == nil || errOne.Error() != errAll.Error() {
				t.Errorf("%v to %v: one at a time gave %v, all at once %v", a, b, errOne, errAll)
			}
			refused++
		case math.Abs(one.DistanceNm-all.DistanceNm) > 1e-6:
			t.Errorf("%v to %v: one at a time %.6f nm, all at once %.6f nm", a, b, one.DistanceNm, all.DistanceNm)
		default:
			routed++
		}
	}
	t.Logf("%d pairs: %d routed the same either way, %d refused alike (closed off, or on land)", want, routed, refused)
}

// The queue is bounded by what it holds. A search that would hold more is
// refused, and says so rather than returning the best path it had.
func TestRouteOverWater_AQueueBeyondTheBoundIsRefused(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/whitsundays-goldsmith.json.gz")
	old := waterRouteMaxQueued
	t.Cleanup(func() { waterRouteMaxQueued = old })
	waterRouteMaxQueued = 200
	_, err := routeOverWater(context.Background(), coralSeaMarina, goldsmithAnchorage, lines, 8)
	if err == nil || !strings.Contains(err.Error(), "too intricate to route in one go") || !strings.Contains(err.Error(), "shorter legs") {
		t.Fatalf("want the coast named too intricate, got %v", err)
	}
	if errors.Is(err, errNoWaterRoute) {
		t.Errorf("a refused search is not a closed-off one: %v", err)
	}
	if !errors.Is(err, errWaterRouteTooIntricate) {
		t.Errorf("the refusal should wrap errWaterRouteTooIntricate: %v", err)
	}
}

// segmentsCross reports whether the open segments ab and cd properly cross.
func segmentsCross(ax, ay, bx, by, cx, cy, dx, dy float64) bool {
	return wrSegDist(wrSeg{wrPt{ax, ay}, wrPt{bx, by}}, wrSeg{wrPt{cx, cy}, wrPt{dx, dy}}) == 0
}

func TestRouteOverWater_ExactMarginCoversTheEllipseSideways(t *testing.T) {
	// Any shorter path lies inside the ellipse with the two ends as foci and
	// this path's length as its length. It reaches sqrt(L²-s²)/2 to the side
	// of the line, which is more than the (L-s)/2 it overshoots the ends.
	lines := []shorelineLine{islandRing("way/island", -20.0, 149.15, 0.03)}
	r, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}, lines, 5)
	if err != nil {
		t.Fatal(err)
	}
	l, s := r.DistanceNm, r.StraightLineNm
	want := math.Sqrt(l*l-s*s) / 2
	if math.Abs(r.ExactWithinNm-want) > 1e-9 {
		t.Errorf("ExactWithinNm %.4f, want sqrt(L²-s²)/2 = %.4f", r.ExactWithinNm, want)
	}
	if r.ExactWithinNm <= (l-s)/2 {
		t.Errorf("the sideways reach %.4f must exceed the overshoot %.4f", r.ExactWithinNm, (l-s)/2)
	}
}

func TestRouteOverWater_ACancelledContextStopsTheSearch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	lines := loadShorelineFile(t, "testdata/water_route/whitsundays.json.gz")
	_, err := routeOverWater(ctx, haslewood, coralSea, lines, 6)
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

// ── real shoreline: Mackay Marina ─────────────────────────────────────────
//
// testdata/water_route/mackay.json.gz is natural=coastline from the boat's
// Overpass server, trimmed to the ways touching 21.15°S-20.78°S,
// 149.15°E-149.32°E, captured 2026-10-31. The marina entrance is 93 m wide,
// narrower than twice the clearance a bend is normally kept off the shore.

func TestRouteOverWater_NarrowMarinaEntranceStillRoutes(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/mackay.json.gz")
	westBay := shorelinePoint{-20.815, 149.261}
	basin := shorelinePoint{-21.113, 149.227}
	for _, margin := range []float64{3, 8} {
		r, err := routeOverWater(context.Background(), westBay, basin, lines, margin)
		if err != nil {
			t.Fatalf("margin %.0f: %v", margin, err)
		}
		t.Logf("margin %.0f: %.2f nm routed, %.2f straight, %d points, end moved %.3f nm", margin, r.DistanceNm, r.StraightLineNm, len(r.Points), r.EndMovedNm)
		if r.DistanceNm < 17 || r.DistanceNm > 22 {
			t.Errorf("routed %.1f nm outside 17-22", r.DistanceNm)
		}
		if r.EndMovedNm > 0.05 {
			t.Errorf("end moved %.3f nm: it did not reach the basin", r.EndMovedNm)
		}
		if routePolylineCrossesShore(r, lines) {
			t.Errorf("route crosses the shoreline: %+v", r.Points)
		}
		floor := waterRouteClearanceNm / 8 * metersPerNauticalMile
		clr := routeMinShoreClearanceMeters(r, lines)
		t.Logf("margin %.0f: minimum shore clearance %.1f m (floor %.1f m)", margin, clr, floor)
		if clr < floor*0.99 {
			t.Errorf("route comes within %.1f m of the shore, floor %.1f m", clr, floor)
		}
	}
}

// ── real shoreline: Bundaberg and Great Keppel ────────────────────────────
//
// testdata/water_route/burnett.json.gz is natural=coastline from the boat's
// Overpass server, trimmed to the ways touching 24.92°S-24.68°S,
// 152.28°E-152.52°E, data as of 2026-11-03. OpenStreetMap closes the Burnett
// River near its mouth, so the marina upriver sits behind the coastline.
// testdata/water_route/great-keppel.json.gz is the same for the ways touching
// 23.24°S-23.10°S, 150.88°E-151.02°E, data as of 2026-10-30; the island's
// marked point is in its middle. These are the places Mate's passage tools
// refused with "on land" from the boat.

func TestRouteOverWater_RiverMarinaBehindTheClosedMouthIsMovedAndSaid(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/burnett.json.gz")
	sea := shorelinePoint{-24.70, 152.48}
	for _, tc := range []struct {
		name string
		from shorelinePoint
	}{
		{"Bundaberg Port Marina", shorelinePoint{-24.7606659, 152.3873018}},
		{"Bundaberg Port", shorelinePoint{-24.7711044, 152.3850191}},
		{"Burnett Heads", shorelinePoint{-24.7752885, 152.4082645}},
	} {
		r, err := routeOverWater(context.Background(), tc.from, sea, lines, 5)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		t.Logf("%s: start moved %.3f nm, %.2f nm routed, %.2f straight, %d points", tc.name, r.StartMovedNm, r.DistanceNm, r.StraightLineNm, len(r.Points))
		if r.StartMovedNm <= 0.5 || r.StartMovedNm >= 2 {
			t.Errorf("%s: start moved %.3f nm, want between 0.5 and 2", tc.name, r.StartMovedNm)
		}
		if r.EndMovedNm != 0 {
			t.Errorf("%s: end was in water but moved %.3f nm", tc.name, r.EndMovedNm)
		}
		if r.DistanceNm < r.StraightLineNm-r.StartMovedNm-0.1 || r.DistanceNm > r.StraightLineNm+1 {
			t.Errorf("%s: routed %.2f nm against %.2f straight", tc.name, r.DistanceNm, r.StraightLineNm)
		}
		if routePolylineCrossesShore(r, lines) {
			t.Errorf("%s: route crosses the shoreline", tc.name)
		}
	}
}

func TestRouteOverWater_GreatKeppelMarkedPointIsMovedAndSaid(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/great-keppel.json.gz")
	from := shorelinePoint{-23.1733975, 150.9635654}
	sea := shorelinePoint{-23.22, 151.00}
	r, err := routeOverWater(context.Background(), from, sea, lines, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Great Keppel: start moved %.3f nm, %.2f nm routed, %d points", r.StartMovedNm, r.DistanceNm, len(r.Points))
	if r.StartMovedNm <= 0.5 || r.StartMovedNm > waterRouteSnapMaxNm {
		t.Errorf("start moved %.3f nm, want over 0.5 and within the snap limit", r.StartMovedNm)
	}
	if routePolylineCrossesShore(r, lines) {
		t.Errorf("route crosses the shoreline")
	}
}

func TestRouteOverWater_BundabergTownStaysAnOnLandError(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/burnett.json.gz")
	_, err := routeOverWater(context.Background(), shorelinePoint{-24.8689782, 152.3454873}, shorelinePoint{-24.70, 152.48}, lines, 5)
	if err == nil || !strings.Contains(err.Error(), "start") || !strings.Contains(err.Error(), "on land, 6.82 nm inside") || !strings.Contains(err.Error(), "more than the 1.5 nm") {
		t.Fatalf("want a start-on-land error naming about 6.8 nm, got %v", err)
	}
	t.Log(err)
}

func TestRouteOverWater_FarInsideLandIsTheTypedOnLandError(t *testing.T) {
	// Beyond the snap distance the end still counts as on land, and says which end.
	lines := []shorelineLine{islandRing("way/big", -20.0, 149.0, 0.1)}
	_, err := routeOverWater(context.Background(), shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.5}, lines, 5)
	var onLand *waterRouteOnLandError
	if !errors.As(err, &onLand) || !onLand.AtStart {
		t.Fatalf("want an on-land error at the start, got %T %v", err, err)
	}
	if !strings.Contains(err.Error(), "is on land, ") || !strings.Contains(err.Error(), "more than the 1.5 nm an end point is moved to the water") {
		t.Fatalf("the router's wording must stay: %q", err)
	}

	lines = []shorelineLine{islandRing("way/big", -20.0, 149.3, 0.1)}
	_, err = routeOverWater(context.Background(), shorelinePoint{-20.0, 149.0}, shorelinePoint{-20.0, 149.3}, lines, 5)
	if !errors.As(err, &onLand) || onLand.AtStart {
		t.Fatalf("want an on-land error at the destination, got %T %v", err, err)
	}
}

// ── narrow rivers and channels ────────────────────────────────────────────

// channelKnots are where the test channel bends: longitude and how many
// metres north of latitude -20 the middle of the channel lies there. Both banks
// have a vertex at every knot, so the thinning cannot remove one.
var channelKnots = [][2]float64{{149.1, 0}, {149.15, 300}, {149.2, 0}, {149.25, -300}, {149.3, 0}}

// channelCentreLat is the middle of the test channel at a longitude.
func channelCentreLat(lon float64) float64 {
	for i := 1; i < len(channelKnots); i++ {
		a, b := channelKnots[i-1], channelKnots[i]
		if lon <= b[0] {
			f := (lon - a[0]) / (b[0] - a[0])
			return -20 + (a[1]*(1-f)+b[1]*f)/metersPerNauticalMile/60
		}
	}
	return -20
}

// channelBlocks is two long blocks of land with a channel of the given width
// in metres between them, bending along channelKnots. They are wound
// counter-clockwise, land on the left, as OpenStreetMap winds them.
func channelBlocks(widthM float64) []shorelineLine {
	halfDeg := widthM / 2 / metersPerNauticalMile / 60
	w, e := channelKnots[0][0], channelKnots[len(channelKnots)-1][0]
	var north, south []shorelinePoint
	for _, k := range channelKnots {
		north = append(north, shorelinePoint{channelCentreLat(k[0]) + halfDeg, k[0]})
	}
	top := north[0].Lat + 0.5
	north = append(north, shorelinePoint{top + 0.5, e}, shorelinePoint{top + 0.5, w}, north[0])
	south = append(south, shorelinePoint{-20 - halfDeg - 0.5, w}, shorelinePoint{-20 - halfDeg - 0.5, e})
	for i := len(channelKnots) - 1; i >= 0; i-- {
		k := channelKnots[i]
		south = append(south, shorelinePoint{channelCentreLat(k[0]) - halfDeg, k[0]})
	}
	south = append(south, south[0])
	return []shorelineLine{
		{ID: "way/north", Kind: "coastline", Closed: true, Points: north},
		{ID: "way/south", Kind: "coastline", Closed: true, Points: south},
	}
}

func routeChannel(widthM float64) (waterRoute, []shorelineLine, error) {
	lines := channelBlocks(widthM)
	// The ends sit inside the channel, a little way in from each mouth, as a
	// berth up a river does.
	from := shorelinePoint{channelCentreLat(149.101), 149.101}
	to := shorelinePoint{channelCentreLat(149.299), 149.299}
	r, err := routeOverWater(context.Background(), from, to, lines, 5)
	return r, lines, err
}

func TestRouteOverWater_ChannelsWideEnoughAreRouted(t *testing.T) {
	for _, w := range []float64{77, 110, 150, 185, 250} {
		r, lines, err := routeChannel(w)
		if err != nil {
			t.Errorf("%.0f m channel: %v", w, err)
			continue
		}
		if routePolylineCrossesShore(r, lines) {
			t.Errorf("%.0f m channel: route crosses the shore: %+v", w, r.Points)
		}
		if r.DistanceNm > r.StraightLineNm*1.02 {
			t.Errorf("%.0f m channel: routed %.3f nm, straight %.3f: it went round", w, r.DistanceNm, r.StraightLineNm)
		}
	}
}

func TestRouteOverWater_NarrowChannelPathStaysNearTheMiddle(t *testing.T) {
	const width = 77.0
	r, _, err := routeChannel(width)
	if err != nil {
		t.Fatal(err)
	}
	// Walk the route through the channel and find its worst offset from the
	// middle of the channel, in metres.
	worst := 0.0
	for i := 1; i < len(r.Points); i++ {
		a, b := r.Points[i-1], r.Points[i]
		for k := 0; k <= 20; k++ {
			f := float64(k) / 20
			lon := a.Lon + (b.Lon-a.Lon)*f
			if lon < 149.1 || lon > 149.3 {
				continue
			}
			lat := a.Lat + (b.Lat-a.Lat)*f
			worst = math.Max(worst, math.Abs(lat-channelCentreLat(lon))*60*metersPerNauticalMile)
		}
	}
	t.Logf("worst offset from the middle of a %.0f m channel: %.1f m, %d points", width, worst, len(r.Points))
	if worst > width/2*0.9 {
		t.Errorf("route comes %.1f m off the middle of a %.0f m channel", worst, width)
	}
}

func TestRouteOverWater_DitchesBelowTheFloorAreClosed(t *testing.T) {
	floor := waterRouteClearanceNm / 8 * metersPerNauticalMile // about 11.6 m a side
	for _, c := range []struct {
		width float64
		open  bool
	}{{5, false}, {20, false}, {30, true}} {
		_, _, err := routeChannel(c.width)
		if c.open && err != nil {
			t.Errorf("%.0f m channel (floor %.1f m a side): %v", c.width, floor, err)
		}
		if !c.open && !errors.Is(err, errNoWaterRoute) {
			t.Errorf("%.0f m channel (floor %.1f m a side): got %v, want no route", c.width, floor, err)
		}
	}
}

func TestRouteOverWater_NoRouteMessageSaysHowFarOffTheShore(t *testing.T) {
	_, _, err := routeChannel(5)
	if err == nil {
		t.Fatal("want an error")
	}
	if !strings.Contains(err.Error(), "the water between them is closed off by charted shoreline, or the only way through is narrower than about 23 m") {
		t.Errorf("message: %v", err)
	}
}

// ── real shoreline: the Coomera River ─────────────────────────────────────
//
// testdata/water_route/coomera.json.gz is OpenStreetMap natural=coastline as
// held by the boat's offline coastline, 2026-11, for the ways touching
// 28.95°S-27.80°S, 153.30°E-153.65°E. A berth up the Coomera River could not
// reach the Seaway or Ballina: the narrowest pinch is about 77 m wide, near
// -27.8539, 153.3733, between Coomera Island and the south bank.

func TestRouteOverWater_CoomeraBerthRoutesOutOfTheRiver(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/coomera.json.gz")
	berth := shorelinePoint{-27.8682, 153.3366}
	for _, c := range []struct {
		name         string
		to           shorelinePoint
		margin       float64
		minNm, maxNm float64
	}{
		{"Seaway", shorelinePoint{-27.94, 153.48}, 8, 11, 13},
		{"Ballina", shorelinePoint{-28.8657, 153.5659}, 8, 66, 72},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			r, err := routeOverWater(context.Background(), berth, c.to, lines, c.margin)
			took := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			floor := waterRouteClearanceNm / 8 * metersPerNauticalMile
			clr := routeMinShoreClearanceMeters(r, lines)
			t.Logf("%s: %.2f nm routed, %.2f straight, %d points, start moved %.3f end moved %.3f nm, min clearance %.1f m, %v",
				c.name, r.DistanceNm, r.StraightLineNm, len(r.Points), r.StartMovedNm, r.EndMovedNm, clr, took)
			if r.DistanceNm < c.minNm || r.DistanceNm > c.maxNm {
				t.Errorf("routed %.2f nm outside %.0f-%.0f", r.DistanceNm, c.minNm, c.maxNm)
			}
			if routePolylineCrossesShore(r, lines) {
				t.Errorf("route crosses the shoreline: %+v", r.Points)
			}
			// The router keeps the floor off the shoreline as thinned for the
			// search (Douglas-Peucker at waterRouteSimplifyNm), so against the
			// charted line itself a route can come that much closer.
			thin := waterRouteSimplifyNm * metersPerNauticalMile
			if minClr := floor - thin; clr < minClr {
				t.Errorf("route comes within %.1f m of the shore, floor %.1f m (allowing %.1f m)", clr, floor, minClr)
			}
			// Open water keeps its half-clearance. Below -28.0 the coast is
			// open, so every point there should hold about 0.9 of c/2.
			var coast []shorelinePoint
			var river []shorelinePoint
			for _, p := range r.Points {
				if p.Lat < -28.0 {
					coast = append(coast, p)
				} else {
					river = append(river, p)
				}
			}
			t.Logf("%s: minimum clearance %.1f m in the river and Broadwater (%d points), %.1f m on the open coast (%d points)", c.name,
				routeMinShoreClearanceMeters(waterRoute{Points: river}, lines), len(river), routeMinShoreClearanceMeters(waterRoute{Points: coast}, lines), len(coast))
			if len(coast) > 1 {
				want := 0.9*waterRouteClearanceNm/2*metersPerNauticalMile - thin
				if got := routeMinShoreClearanceMeters(waterRoute{Points: coast}, lines); got < want {
					t.Errorf("open coast comes within %.1f m of the shore, want at least %.1f m", got, want)
				}
			}
		})
	}
}

// A node in a narrow creek keeps a lowered threshold only for the first
// clearance of an edge. Past the creek mouth the edge is in open water and keeps
// half the clearance, so a leg leaving the creek does not skim a headland.
func TestRouteOverWater_LeavingACreekKeepsOpenWaterClearance(t *testing.T) {
	const creekM = 30.0
	half := creekM / 2 / metersPerNauticalMile / 60
	rect := func(id string, lo, hi float64) shorelineLine {
		return shorelineLine{ID: id, Kind: "coastline", Closed: true, Points: []shorelinePoint{
			{lo, 148.9995}, {lo, 149.0005}, {hi, 149.0005}, {hi, 148.9995}, {lo, 148.9995},
		}}
	}
	// A square headland island whose south face is 20 m north of the straight
	// line from the creek to the destination.
	const isl = 0.0015
	islandLat := -20 + 20/metersPerNauticalMile/60 + isl
	lines := []shorelineLine{
		rect("way/north", -20+half, -20+half+0.5),
		rect("way/south", -20-half-0.5, -20-half),
		islandRing("way/headland", islandLat, 149.15, isl),
	}
	r, err := routeOverWater(context.Background(), shorelinePoint{-20, 149.0}, shorelinePoint{-20, 149.3}, lines, 5)
	if err != nil {
		t.Fatal(err)
	}
	headland := lines[2:]
	clr := routeMinShoreClearanceMeters(r, headland)
	want := 0.9*waterRouteClearanceNm/2*metersPerNauticalMile - waterRouteSimplifyNm*metersPerNauticalMile
	t.Logf("routed %.3f nm, %d points, closest to the headland %.1f m (want at least %.1f m)", r.DistanceNm, len(r.Points), clr, want)
	if routePolylineCrossesShore(r, lines) {
		t.Errorf("route crosses the shore: %+v", r.Points)
	}
	if clr < want {
		t.Errorf("route passes the headland at %.1f m, want at least %.1f m", clr, want)
	}
}

// ── real shoreline: the Great Sandy Strait ────────────────────────────────
//
// testdata/water_route/great-sandy-strait.json.gz is OpenStreetMap
// natural=coastline as held by the boat's offline coastline, 2026-11, for
// square 26°S 152°E: mangrove creeks and channels in the Strait, the densest
// narrow water on the boat's coast. Tin Can Bay to Urangan must route at every
// margin without the search growing past what the bound allows.
func TestRouteOverWater_GreatSandyStraitStaysFastAmongCreeks(t *testing.T) {
	lines := loadShorelineFile(t, "testdata/water_route/great-sandy-strait.json.gz")
	tinCanBay := shorelinePoint{-25.91, 153.00}
	urangan := shorelinePoint{-25.29, 152.91}
	for _, margin := range []float64{3, 20, 50} {
		start := time.Now()
		r, err := routeOverWater(context.Background(), tinCanBay, urangan, lines, margin)
		took := time.Since(start)
		if err != nil {
			t.Fatalf("margin %.0f: %v", margin, err)
		}
		t.Logf("margin %.0f: %.2f nm routed, %.2f straight, %d points, %v", margin, r.DistanceNm, r.StraightLineNm, len(r.Points), took)
		if r.DistanceNm < 36 || r.DistanceNm > 41 {
			t.Errorf("margin %.0f: routed %.2f nm, want 36-41", margin, r.DistanceNm)
		}
		if routePolylineCrossesShore(r, lines) {
			t.Errorf("margin %.0f: route crosses the shoreline", margin)
		}
		if took > 3*time.Second {
			t.Errorf("margin %.0f: took %v", margin, took)
		}
	}
}
