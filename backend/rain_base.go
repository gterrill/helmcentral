package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// ── rain radar: what lies under the rain ───────────────────────────────────
//
// The shoreline and land come from the offline coastline, the town names from
// the basemap's vector tiles. Neither is needed to say anything about rain, so
// a problem with either is named and the rest is served.

const (
	rainLandScale = 3
	rainLandSide  = rainPx * rainLandScale
	rainMaxPlaces = 200
)

type rainPlace struct {
	Name string  `json:"name"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Rank int     `json:"rank"`
}

// rainBase is what is drawn under one anchor's pictures. It never changes once
// built.
type rainBase struct {
	// ID is a hash of what is served.
	ID            string
	JSON          []byte
	LandPNG       []byte
	CoastProblem  string
	PlacesProblem string

	// What it was built from, so the mapper knows when to build again.
	anchor   rainAnchor
	coastKey string
	builtAt  time.Time
	coast    *rainDrawnCoast
}

// rainDrawnCoast is the coastline's part of a map, kept so that asking for the
// town names again does not draw it again.
type rainDrawnCoast struct {
	shore, unmapped [][]float64
	landPNG         []byte
	problem         string
	// failed is a read or a drawing that may work next time.
	failed bool
}

// box is the anchor's picture in degrees: south, west, north, east.
func (a rainAnchor) box() (south, west, north, east float64) {
	ax, ay := rainWorld(a.Lat, a.Lon)
	lat := func(y float64) float64 {
		return math.Atan(math.Sinh(math.Pi*(1-2*y/rainWorldPx))) * 180 / math.Pi
	}
	half := float64(rainPx) / 2
	west = (ax-half)/rainWorldPx*360 - 180
	east = (ax+half)/rainWorldPx*360 - 180
	return lat(ay + half), west, lat(ay - half), east
}

// rainCoastKey changes whenever the coastline under an anchor would be drawn
// differently. It reads the squares' records, not their lines.
func rainCoastKey(anchor rainAnchor, reader *offlineCoastlineReader) string {
	south, west, north, east := anchor.box()
	held, err := reader.newLoader().squaresInBoxHeld(south, west, north, east)
	if err != nil {
		return "error " + err.Error()
	}
	return fmt.Sprintf("%s %v %v", held.Stamp, held.Inland, held.Missing)
}

// rainCoastUnread is a fault in the reading, not a setting or a place.
const rainCoastUnread = "The coastline can't be read"

func rainCoastProblemWords(err error) string {
	var ce *coastlineLookupError
	switch {
	case errors.As(err, &ce) && ce.Problem == coastlineOff:
		return "Offline coastline is off"
	case errors.As(err, &ce) && ce.Problem == coastlineNotOnInstall:
		return "Offline coastline is not available on this install"
	case errors.Is(err, errCoastlineUnsupportedArea):
		return "No coastline across the 180° meridian or near a pole"
	}
	log.Printf("rain radar: coastline: %v", err)
	return rainCoastUnread
}

// rainGround is the shoreline in picture pixels, the land mask, and the
// rectangles of the picture ([x, y, w, h]) where the coastline is not held.
type rainGround struct {
	shore    [][]float64
	mask     []uint8
	unmapped [][]float64
	problem  string
	failed   bool
}

// rainNoGround is a picture with nothing read: all of it unmapped.
func rainNoGround(err error) rainGround {
	words := rainCoastProblemWords(err)
	return rainGround{
		mask:     make([]uint8, rainLandSide*rainLandSide),
		unmapped: [][]float64{{0, 0, rainPx, rainPx}},
		problem:  words,
		failed:   words == rainCoastUnread,
	}
}

func rainCoast(anchor rainAnchor, reader *offlineCoastlineReader) rainGround {
	south, west, north, east := anchor.box()
	loader := reader.newLoader()
	held, err := loader.squaresInBoxHeld(south, west, north, east)
	if err != nil {
		return rainNoGround(err)
	}
	set, err := loader.linesFor(held.Held)
	if err != nil {
		return rainNoGround(err)
	}
	var shore [][]float64
	var coast [][]rainPoint
	for _, l := range set.Lines {
		// Reefs are not land, and are left off the scope.
		if l.Kind != "coastline" {
			continue
		}
		pts := make([]rainPoint, len(l.Points))
		for i, p := range l.Points {
			pts[i].x, pts[i].y = anchor.pixel(p.Lat, p.Lon)
		}
		coast = append(coast, pts)
		shore = append(shore, rainShoreRuns(pts)...)
	}
	area := func(squares []coverageSquare) []image.Rectangle {
		var out []image.Rectangle
		for _, sq := range squares {
			s, w, n, e := sq.Bounds()
			x0, y0 := anchor.pixel(n, w)
			x1, y1 := anchor.pixel(s, e)
			cell := func(v float64) int { return int(math.Round(v * rainLandScale)) }
			out = append(out, image.Rect(cell(x0), cell(y0), cell(x1), cell(y1)).Intersect(image.Rect(0, 0, rainLandSide, rainLandSide)))
		}
		return out
	}
	missing := area(held.Missing)
	ground := rainGround{shore: shore, mask: rainLandMask(coast, area(held.Inland), missing)}
	for _, r := range missing {
		if !r.Empty() {
			px := func(cells int) float64 { return roundTo1(float64(cells) / rainLandScale) }
			ground.unmapped = append(ground.unmapped, []float64{px(r.Min.X), px(r.Min.Y), px(r.Dx()), px(r.Dy())})
		}
	}
	if n := len(held.Missing); n > 0 {
		names := make([]string, 0, 3)
		for _, sq := range held.Missing[:min(n, 3)] {
			names = append(names, sq.Label())
		}
		ground.problem = "Some coastline isn't downloaded: " + strings.Join(names, ", ")
		if n > 3 {
			ground.problem += fmt.Sprintf(" and %d more", n-3)
		}
	}
	return ground
}

type rainPoint struct{ x, y float64 }

// rainShoreRuns is the parts of a line that cross the picture, thinned to half
// a pixel, as flat x, y lists.
func rainShoreRuns(pts []rainPoint) [][]float64 {
	var out [][]float64
	var run []float64
	var last rainPoint
	add := func(p rainPoint) { run, last = append(run, roundTo1(p.x), roundTo1(p.y)), p }
	flush := func(end rainPoint) {
		if len(run) > 0 {
			if end != last {
				add(end)
			}
			if len(run) >= 4 {
				out = append(out, run)
			}
			run = nil
		}
	}
	for i := 1; i < len(pts); i++ {
		a, b := pts[i-1], pts[i]
		if math.Max(a.x, b.x) < 0 || math.Min(a.x, b.x) > rainPx || math.Max(a.y, b.y) < 0 || math.Min(a.y, b.y) > rainPx {
			flush(a)
			continue
		}
		if len(run) == 0 {
			add(a)
		}
		if math.Hypot(b.x-last.x, b.y-last.y) >= 0.5 {
			add(b)
		}
	}
	if len(pts) > 0 {
		flush(pts[len(pts)-1])
	}
	return out
}

// Land mask cells, and what they become in the PNG.
const (
	rainSea     = 0
	rainLand    = 1
	rainUnknown = 2 // a square not held: left empty, and named in "unmapped"
	rainInland  = 3
)

// rainLandMask tells land from sea over the held squares. OpenStreetMap draws
// every coastline with the land on its left, and the downloaded lines keep that
// order. Each area between the lines goes to whichever side most of its shore
// says it is on. coast is in picture pixels; inland and unknown in mask cells.
func rainLandMask(coast [][]rainPoint, inland, unknown []image.Rectangle) []uint8 {
	const side = rainLandSide
	cells := make([]uint8, side*side)
	fill := func(rects []image.Rectangle, v uint8) {
		for _, r := range rects {
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					cells[y*side+x] = v
				}
			}
		}
	}
	fill(inland, rainInland)
	fill(unknown, rainUnknown)

	type seed struct {
		i    int
		vote int32
	}
	var seeds []seed
	inside := func(x, y int) bool { return x >= 0 && y >= 0 && x < side && y < side }
	mark := func(x, y int) {
		if inside(x, y) && cells[y*side+x] != rainUnknown {
			cells[y*side+x] = rainLand
		}
	}
	for _, line := range coast {
		// The line in mask cells, a point at least every half cell, near the mask.
		var run []rainPoint
		walk := func() {
			// Seeds either side of the line, judged over a few cells of it: the
			// downloaded points are far closer together than one cell.
			const span, step, off = 12, 8, 3.0
			if len(run) < 2 {
				run = run[:0]
				return
			}
			for i := 0; ; i += step {
				j := min(i+span, len(run)-1)
				a, b, mid := run[max(0, j-span)], run[j], run[(max(0, j-span)+j)/2]
				dx, dy := b.x-a.x, b.y-a.y
				if length := math.Hypot(dx, dy); length > 0.5 {
					// y runs down, so the left of (dx, dy) is (dy, -dx).
					for _, s := range []struct {
						sign float64
						vote int32
					}{{1, 1}, {-1, -1}} {
						x, y := int(math.Floor(mid.x+s.sign*dy*off/length)), int(math.Floor(mid.y-s.sign*dx*off/length))
						if inside(x, y) {
							seeds = append(seeds, seed{y*side + x, s.vote})
						}
					}
				}
				if j == len(run)-1 {
					break
				}
			}
			run = run[:0]
		}
		for k := 1; k < len(line); k++ {
			a := rainPoint{line[k-1].x * rainLandScale, line[k-1].y * rainLandScale}
			b := rainPoint{line[k].x * rainLandScale, line[k].y * rainLandScale}
			const margin = 16
			if math.Max(a.x, b.x) < -margin || math.Min(a.x, b.x) > side+margin ||
				math.Max(a.y, b.y) < -margin || math.Min(a.y, b.y) > side+margin {
				walk()
				continue
			}
			n := int(math.Ceil(math.Hypot(b.x-a.x, b.y-a.y)*2)) + 1
			for s := 0; s <= n; s++ {
				p := rainPoint{a.x + (b.x-a.x)*float64(s)/float64(n), a.y + (b.y-a.y)*float64(s)/float64(n)}
				x, y := int(math.Floor(p.x)), int(math.Floor(p.y))
				mark(x, y)
				mark(x+1, y)
				if len(run) == 0 || math.Hypot(p.x-run[len(run)-1].x, p.y-run[len(run)-1].y) >= 0.5 {
					run = append(run, p)
				}
			}
		}
		walk()
	}

	// Flood each open area once.
	area := make([]int32, side*side)
	votes := []int32{0}
	besideInland := []bool{false}
	var stack []int
	for start := range cells {
		if cells[start] != rainSea || area[start] != 0 {
			continue
		}
		id := int32(len(votes))
		votes = append(votes, 0)
		besideInland = append(besideInland, false)
		area[start] = id
		stack = append(stack[:0], start)
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			x := i % side
			for _, j := range [4]int{i - 1, i + 1, i - side, i + side} {
				if j < 0 || j >= side*side || (j == i-1 && x == 0) || (j == i+1 && x == side-1) {
					continue
				}
				switch {
				case cells[j] == rainInland:
					besideInland[id] = true
				case cells[j] == rainSea && area[j] == 0:
					area[j] = id
					stack = append(stack, j)
				}
			}
		}
	}
	for _, s := range seeds {
		if id := area[s.i]; id != 0 {
			votes[id] += s.vote
		}
	}
	for i, id := range area {
		// An area no coast bounds is land only when it runs into inland squares.
		if id != 0 && (votes[id] > 0 || (votes[id] == 0 && besideInland[id])) {
			cells[i] = rainLand
		}
	}
	return cells
}

// encodeRainLand writes the mask as alpha: opaque land, clear everywhere else,
// unknown squares included.
func encodeRainLand(cells []uint8) ([]byte, error) {
	img := image.NewPaletted(image.Rect(0, 0, rainLandSide, rainLandSide),
		color.Palette{color.NRGBA{}, color.NRGBA{A: 255}, color.NRGBA{}, color.NRGBA{A: 255}})
	copy(img.Pix, cells)
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ── town names ────────────────────────────────────────────────────────────

// mvtFields calls f with each field of a protobuf message.
func mvtFields(b []byte, f func(num protowire.Number, typ protowire.Type, v uint64, data []byte) error) error {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]
		var v uint64
		var data []byte
		switch typ {
		case protowire.VarintType:
			v, n = protowire.ConsumeVarint(b)
		case protowire.BytesType:
			data, n = protowire.ConsumeBytes(b)
		default:
			n = protowire.ConsumeFieldValue(num, typ, b)
		}
		if n < 0 {
			return protowire.ParseError(n)
		}
		b = b[n:]
		if err := f(num, typ, v, data); err != nil {
			return err
		}
	}
	return nil
}

func mvtVarints(b []byte) ([]uint64, error) {
	var out []uint64
	for len(b) > 0 {
		v, n := protowire.ConsumeVarint(b)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		out, b = append(out, v), b[n:]
	}
	return out, nil
}

type mvtValue struct {
	text   string
	number float64
}

func mvtValueOf(b []byte) (mvtValue, error) {
	var out mvtValue
	err := mvtFields(b, func(num protowire.Number, typ protowire.Type, v uint64, data []byte) error {
		switch num {
		case 1:
			out.text = string(data)
		case 4, 5:
			out.number = float64(v)
		case 6:
			out.number = float64(protowire.DecodeZigZag(v))
		}
		return nil
	})
	return out, err
}

// mvtPlace is a town or city in a tile, X and Y as fractions of the tile.
type mvtPlace struct {
	Name string
	Rank int
	X, Y float64
}

// parseMVTPlaces reads the towns and cities of a vector tile's "places" layer.
// The tile may be gzipped.
func parseMVTPlaces(data []byte) ([]mvtPlace, error) {
	if len(data) > 2 && data[0] == 0x1f && data[1] == 0x8b {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if data, err = io.ReadAll(io.LimitReader(zr, 8<<20)); err != nil {
			return nil, err
		}
	}
	var out []mvtPlace
	err := mvtFields(data, func(num protowire.Number, _ protowire.Type, _ uint64, layer []byte) error {
		if num != 3 {
			return nil
		}
		name := ""
		extent := 4096.0
		var keys []string
		var values []mvtValue
		var features [][]byte
		if err := mvtFields(layer, func(num protowire.Number, _ protowire.Type, v uint64, data []byte) error {
			switch num {
			case 1:
				name = string(data)
			case 2:
				features = append(features, data)
			case 3:
				keys = append(keys, string(data))
			case 4:
				value, err := mvtValueOf(data)
				values = append(values, value)
				return err
			case 5:
				extent = float64(v)
			}
			return nil
		}); err != nil || name != "places" || extent <= 0 {
			return err
		}
		for _, feature := range features {
			var tags, geom []uint64
			if err := mvtFields(feature, func(num protowire.Number, _ protowire.Type, _ uint64, data []byte) (err error) {
				switch num {
				case 2:
					tags, err = mvtVarints(data)
				case 4:
					geom, err = mvtVarints(data)
				}
				return err
			}); err != nil {
				return err
			}
			props := map[string]mvtValue{}
			for i := 0; i+1 < len(tags); i += 2 {
				if tags[i] >= uint64(len(keys)) || tags[i+1] >= uint64(len(values)) {
					return errors.New("vector tile: tag out of range")
				}
				props[keys[tags[i]]] = values[tags[i+1]]
			}
			detail := props["kind_detail"].text
			if props["kind"].text != "locality" || (detail != "city" && detail != "town") || len(geom) < 3 {
				continue
			}
			label := props["name:en"].text
			if label == "" {
				label = props["name"].text
			}
			if label = sanitizePlaceName(label); label == "" {
				continue
			}
			out = append(out, mvtPlace{
				Name: label, Rank: int(props["population_rank"].number),
				X: float64(protowire.DecodeZigZag(geom[1])) / extent,
				Y: float64(protowire.DecodeZigZag(geom[2])) / extent,
			})
		}
		return nil
	})
	return out, err
}

// rainPlaces is the towns on the anchor's picture, biggest first.
func rainPlaces(anchor rainAnchor, tile func(z, x, y int) ([]byte, error)) ([]rainPlace, string) {
	ax, ay := rainWorld(anchor.Lat, anchor.Lon)
	x0, y0 := ax-rainPx/2, ay-rainPx/2
	const tiles = 1 << rainZoom
	var wanted []image.Point
	for ty := int(math.Floor(y0 / rainPx)); ty <= int(math.Floor((y0+rainPx-1)/rainPx)); ty++ {
		if ty < 0 || ty >= tiles {
			continue
		}
		for tx := int(math.Floor(x0 / rainPx)); tx <= int(math.Floor((x0+rainPx-1)/rainPx)); tx++ {
			wanted = append(wanted, image.Pt(tx, ty))
		}
	}
	found := make([][]mvtPlace, len(wanted))
	errs := make([]error, len(wanted))
	var wg sync.WaitGroup
	gate := make(chan struct{}, rainFetchAtOnce)
	for i, t := range wanted {
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-gate }()
			// A panic here would otherwise take the whole server with it.
			defer func() {
				if p := recover(); p != nil {
					errs[i] = fmt.Errorf("panicked: %v", p)
				}
			}()
			data, err := tile(rainZoom, ((t.X%tiles)+tiles)%tiles, t.Y)
			if err == nil {
				found[i], err = parseMVTPlaces(data)
			}
			errs[i] = err
		}()
	}
	wg.Wait()

	var out []rainPlace
	failed := 0
	for i, t := range wanted {
		if errs[i] != nil {
			failed++
			log.Printf("rain radar: town names tile %d/%d/%d: %v", rainZoom, t.X, t.Y, errs[i])
			continue
		}
		for _, p := range found[i] {
			x, y := (float64(t.X)+p.X)*rainPx-x0, (float64(t.Y)+p.Y)*rainPx-y0
			if x < 0 || y < 0 || x > rainPx || y > rainPx {
				continue
			}
			out = append(out, rainPlace{Name: p.Name, X: roundTo1(x), Y: roundTo1(y), Rank: p.Rank})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rank != out[j].Rank {
			return out[i].Rank > out[j].Rank
		}
		return out[i].Name < out[j].Name
	})
	// A tile's buffer repeats its neighbours' towns.
	unique := []rainPlace{}
	for _, p := range out {
		repeat := false
		for _, u := range unique {
			repeat = repeat || (u.Name == p.Name && math.Hypot(u.X-p.X, u.Y-p.Y) < 5)
		}
		if !repeat && len(unique) < rainMaxPlaces {
			unique = append(unique, p)
		}
	}
	switch {
	case failed == 0:
		return unique, ""
	case failed == len(wanted):
		return unique, "Town names couldn't be loaded"
	}
	return unique, "Town names couldn't all be loaded"
}

func drawRainCoast(anchor rainAnchor, reader *offlineCoastlineReader) (out *rainDrawnCoast) {
	draw := func(ground rainGround) *rainDrawnCoast {
		c := &rainDrawnCoast{shore: ground.shore, unmapped: ground.unmapped, problem: ground.problem, failed: ground.failed}
		if c.shore == nil {
			c.shore = [][]float64{}
		}
		if c.unmapped == nil {
			c.unmapped = [][]float64{}
		}
		var err error
		if c.landPNG, err = encodeRainLand(ground.mask); err != nil {
			log.Printf("rain radar: land mask: %v", err)
			c.problem, c.failed = "The coastline can't be drawn", true
		}
		return c
	}
	// This runs on its own goroutine, where a panic would end the server.
	defer func() {
		if p := recover(); p != nil {
			out = draw(rainNoGround(fmt.Errorf("panicked: %v", p)))
		}
	}()
	return draw(rainCoast(anchor, reader))
}

// buildRainBase draws what lies under one anchor's pictures. coast is the
// coastline already drawn for this anchor, or nil to draw it.
func buildRainBase(anchor rainAnchor, reader *offlineCoastlineReader, tile func(z, x, y int) ([]byte, error), coast *rainDrawnCoast) *rainBase {
	var drawn chan *rainDrawnCoast
	if coast == nil {
		drawn = make(chan *rainDrawnCoast, 1)
		go func() { drawn <- drawRainCoast(anchor, reader) }()
	}
	places, placesProblem := rainPlaces(anchor, tile)
	if coast == nil {
		coast = <-drawn
	}
	b := &rainBase{LandPNG: coast.landPNG, CoastProblem: coast.problem, PlacesProblem: placesProblem, coast: coast}
	var err error
	if b.JSON, err = json.Marshal(map[string]any{"shoreline": coast.shore, "places": places, "unmapped": coast.unmapped}); err != nil {
		log.Printf("rain radar: base: %v", err)
		b.JSON, b.CoastProblem = []byte(`{"shoreline":[],"places":[],"unmapped":[[0,0,512,512]]}`), "The coastline can't be drawn"
	}
	b.ID = rainHash(string(b.JSON), string(b.LandPNG))
	return b
}
