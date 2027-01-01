package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"math"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

var rainTestAnchor = rainAnchor{Lat: -12.6, Lon: 141.7}

// rainCoastStore holds every square of the test anchor's picture but those in
// skip, with a straight coast up the anchor's meridian: walked northwards, so
// the land is to the west. Each square's run reaches past its edges, as the
// downloaded lines do.
func rainCoastStore(t *testing.T, northwards bool, skip ...coverageSquare) *coastlineStore {
	t.Helper()
	store := newTestCoastlineStore(t)
	south, west, north, east := rainTestAnchor.box()
	squares, err := squaresInBox(south, west, north, east)
	if err != nil {
		t.Fatal(err)
	}
	left := map[coverageSquare]bool{}
	for _, sq := range skip {
		left[sq] = true
	}
	for _, sq := range squares {
		if left[sq] {
			continue
		}
		var lines []shorelineLine
		if sq.Lon == 141 {
			var pts []shorelinePoint
			for lat := float64(sq.Lat) - 0.01; lat <= float64(sq.Lat)+1.01; lat += 0.002 {
				pts = append(pts, shorelinePoint{Lat: lat, Lon: 141.7})
			}
			if !northwards {
				for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
					pts[i], pts[j] = pts[j], pts[i]
				}
			}
			lines = append(lines,
				shorelineLine{ID: "way/1", Kind: "coastline", Points: pts},
				shorelineLine{ID: "way/9", Kind: "reef", Points: []shorelinePoint{{float64(sq.Lat) + 0.5, 141.9}, {float64(sq.Lat) + 0.6, 141.95}}})
		}
		if err := store.SaveSquareAsOf(sq, lines, coastlineTestAt, coastlineTestDataAsOf); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func rainCoastReader(store *coastlineStore, on bool) *offlineCoastlineReader {
	return &offlineCoastlineReader{Enabled: func() (bool, error) { return on, nil }, Store: store}
}

func noPlaces(int, int, int) ([]byte, error) { return nil, nil }

func landAlpha(t *testing.T, data []byte) func(x, y int) uint32 {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 1536 {
		t.Fatalf("side %d", img.Bounds().Dx())
	}
	// x, y are picture pixels.
	return func(x, y int) uint32 {
		_, _, _, a := img.At(x*3+1, y*3+1).RGBA()
		return a >> 8
	}
}

func baseJSON(t *testing.T, b *rainBase) (out struct {
	Shoreline [][]float64 `json:"shoreline"`
	Places    []rainPlace `json:"places"`
	Unmapped  [][]float64 `json:"unmapped"`
}) {
	t.Helper()
	if err := json.Unmarshal(b.JSON, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRainBase_LandIsOnTheLeftOfTheCoast(t *testing.T) {
	for northwards, want := range map[bool][2]uint32{true: {255, 0}, false: {0, 255}} {
		b := buildRainBase(rainTestAnchor, rainCoastReader(rainCoastStore(t, northwards), true), noPlaces, nil)
		if b.CoastProblem != "" {
			t.Fatal(b.CoastProblem)
		}
		alpha := landAlpha(t, b.LandPNG)
		for _, y := range []int{5, 128, 256, 400, 505} {
			if w, e := alpha(60, y), alpha(450, y); w != want[0] || e != want[1] {
				t.Errorf("northwards %v, y %d: west %d east %d, want %v", northwards, y, w, e, want)
			}
		}
		if got := baseJSON(t, b).Unmapped; got == nil || len(got) != 0 {
			t.Errorf("unmapped with every square held: %v", got)
		}
		lines := baseJSON(t, b).Shoreline
		if len(lines) == 0 {
			t.Fatal("no shoreline")
		}
		for _, l := range lines {
			for i := 0; i < len(l); i += 2 {
				if l[i] < 255 || l[i] > 257 {
					t.Fatalf("a reef or a stray point at x %v", l[i])
				}
			}
		}
	}
}

func TestRainBase_AMissingSquareIsNamedAndNotDrawnAsSea(t *testing.T) {
	// The north-west corner of the picture is in this square.
	missing := coverageSquare{Lat: -12, Lon: 140}
	b := buildRainBase(rainTestAnchor, rainCoastReader(rainCoastStore(t, true, missing), true), noPlaces, nil)
	if want := "Some coastline isn't downloaded: " + missing.Label(); b.CoastProblem != want {
		t.Fatalf("%q, want %q", b.CoastProblem, want)
	}
	alpha := landAlpha(t, b.LandPNG)
	// The square is named as a rectangle of the picture, and the mask is empty
	// inside it.
	got := baseJSON(t, b).Unmapped
	if len(got) != 1 || len(got[0]) != 4 {
		t.Fatalf("unmapped %v", got)
	}
	x, y, w, h := got[0][0], got[0][1], got[0][2], got[0][3]
	wantX, wantY := rainTestAnchor.pixel(-11, 141)
	if x != 0 || y != 0 || math.Abs(w-wantX) > 0.5 || h <= 0 || w > 512 {
		t.Errorf("rectangle %v, its corner should be near x %v (y %v)", got[0], wantX, wantY)
	}
	for py := int(y) + 1; py < int(y+h)-1; py += 7 {
		for px := int(x) + 1; px < int(x+w)-1; px += 7 {
			if a := alpha(px, py); a != 0 {
				t.Fatalf("mask %d at %d,%d inside the unmapped rectangle", a, px, py)
			}
		}
	}
	if w, e := alpha(60, 400), alpha(450, 400); w != 255 || e != 0 {
		t.Errorf("held squares: west %d east %d", w, e)
	}
}

func TestRainBase_CoastlineOffDrawsNothingAndSaysSo(t *testing.T) {
	store := rainCoastStore(t, true)
	for name, tc := range map[string]struct {
		reader *offlineCoastlineReader
		want   string
	}{
		"off":           {rainCoastReader(store, false), "Offline coastline is off"},
		"not installed": {nil, "Offline coastline is not available on this install"},
	} {
		b := buildRainBase(rainTestAnchor, tc.reader, noPlaces, nil)
		if b.CoastProblem != tc.want {
			t.Errorf("%s: %q", name, b.CoastProblem)
		}
		if got := landAlpha(t, b.LandPNG)(60, 256); got != 0 {
			t.Errorf("%s: alpha %d", name, got)
		}
		if len(baseJSON(t, b).Shoreline) != 0 {
			t.Errorf("%s: shoreline sent", name)
		}
		if got := baseJSON(t, b).Unmapped; !reflect.DeepEqual(got, [][]float64{{0, 0, 512, 512}}) {
			t.Errorf("%s: unmapped %v, want the whole picture", name, got)
		}
	}
}

func TestRainLandMask_InlandSquaresAreLandAndUnknownOnesEmpty(t *testing.T) {
	cells := rainLandMask(nil, []image.Rectangle{image.Rect(0, 0, 100, 100)}, []image.Rectangle{image.Rect(200, 200, 300, 300)})
	data, err := encodeRainLand(cells)
	if err != nil {
		t.Fatal(err)
	}
	alpha := landAlpha(t, data)
	if land, unknown := alpha(10, 10), alpha(80, 80); land != 255 || unknown != 0 {
		t.Fatalf("inland %d, unknown %d", land, unknown)
	}
}

func TestRainCoastKey_ChangesWhenASquareArrives(t *testing.T) {
	missing := coverageSquare{Lat: -12, Lon: 140}
	store := rainCoastStore(t, true, missing)
	before := rainCoastKey(rainTestAnchor, rainCoastReader(store, true))
	if again := rainCoastKey(rainTestAnchor, rainCoastReader(store, true)); again != before {
		t.Fatal("key is not stable")
	}
	if off := rainCoastKey(rainTestAnchor, rainCoastReader(store, false)); off == before {
		t.Error("switching off did not change the key")
	}
	if err := store.SaveSquareAsOf(missing, nil, coastlineTestAt, coastlineTestDataAsOf); err != nil {
		t.Fatal(err)
	}
	if after := rainCoastKey(rainTestAnchor, rainCoastReader(store, true)); after == before {
		t.Error("a downloaded square did not change the key")
	}
}

type testPlace struct {
	x, y   int
	rank   uint64
	strs   map[string]string
	noRank bool
}

// mvtTile builds a vector tile with a places layer the way Carto's are, with
// population_rank as a signed value.
func mvtTile(places []testPlace) []byte {
	var keys []string
	var values [][]byte
	keyIndex := map[string]int{}
	index := func(k string) uint64 {
		i, ok := keyIndex[k]
		if !ok {
			i = len(keys)
			keys, keyIndex[k] = append(keys, k), i
		}
		return uint64(i)
	}
	var layer []byte
	layer = protowire.AppendTag(layer, 1, protowire.BytesType)
	layer = protowire.AppendString(layer, "places")
	for _, p := range places {
		var tags []byte
		tag := func(k string, v []byte) {
			tags = protowire.AppendVarint(tags, index(k))
			tags = protowire.AppendVarint(tags, uint64(len(values)))
			values = append(values, v)
		}
		for k, v := range p.strs {
			tag(k, protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), v))
		}
		if !p.noRank {
			tag("population_rank", protowire.AppendVarint(protowire.AppendTag(nil, 6, protowire.VarintType), protowire.EncodeZigZag(int64(p.rank))))
		}
		var geom []byte
		for _, v := range []uint64{9, protowire.EncodeZigZag(int64(p.x)), protowire.EncodeZigZag(int64(p.y))} {
			geom = protowire.AppendVarint(geom, v)
		}
		var f []byte
		f = protowire.AppendBytes(protowire.AppendTag(f, 2, protowire.BytesType), tags)
		f = protowire.AppendVarint(protowire.AppendTag(f, 3, protowire.VarintType), 1)
		f = protowire.AppendBytes(protowire.AppendTag(f, 4, protowire.BytesType), geom)
		layer = protowire.AppendBytes(protowire.AppendTag(layer, 2, protowire.BytesType), f)
	}
	for _, k := range keys {
		layer = protowire.AppendString(protowire.AppendTag(layer, 3, protowire.BytesType), k)
	}
	for _, v := range values {
		layer = protowire.AppendBytes(protowire.AppendTag(layer, 4, protowire.BytesType), v)
	}
	layer = protowire.AppendVarint(protowire.AppendTag(layer, 5, protowire.VarintType), 4096)
	return protowire.AppendBytes(protowire.AppendTag(nil, 3, protowire.BytesType), layer)
}

func TestRainBase_TownsBiggestFirst(t *testing.T) {
	// The tile holding the anchor, and where the anchor is in it.
	wx, wy := rainWorld(rainTestAnchor.Lat, rainTestAnchor.Lon)
	tx, ty := int(wx/512), int(wy/512)
	at := func(px, py float64) (int, int) { // picture pixels to tile units
		return int((wx - 256 + px - float64(tx*512)) * 8), int((wy - 256 + py - float64(ty*512)) * 8)
	}
	place := func(px, py float64, rank uint64, detail string, names ...string) testPlace {
		x, y := at(px, py)
		s := map[string]string{"kind": "locality", "kind_detail": detail, "name": names[0]}
		if len(names) > 1 {
			s["name:en"] = names[1]
		}
		return testPlace{x: x, y: y, rank: rank, strs: s}
	}
	data := mvtTile([]testPlace{
		place(200, 200, 6, "town", "Weipa"),
		place(300, 300, 12, "city", "местный", "Bigger"),
		place(300, 301, 12, "city", "местный", "Bigger"), // the tile's buffer repeats it
		place(250, 250, 12, "village", "Too small"),
		place(900, 200, 12, "city", "Off the picture"),
	})
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	zw.Write(data)
	zw.Close()
	tiles := func(z, x, y int) ([]byte, error) {
		if z != 7 {
			t.Errorf("zoom %d", z)
		}
		if x == tx && y == ty {
			return packed.Bytes(), nil
		}
		return mvtTile(nil), nil
	}
	b := buildRainBase(rainTestAnchor, nil, tiles, nil)
	got := baseJSON(t, b).Places
	if b.PlacesProblem != "" || len(got) != 2 || got[0].Name != "Bigger" || got[0].Rank != 12 || got[1].Name != "Weipa" {
		t.Fatalf("%q %+v", b.PlacesProblem, got)
	}
	if got[1].X < 199 || got[1].X > 201 || got[1].Y < 199 || got[1].Y > 201 {
		t.Errorf("Weipa at %v, %v", got[1].X, got[1].Y)
	}
}

func TestRainBase_PlacesFailureIsSaidAndBlocksNothing(t *testing.T) {
	for name, tiles := range map[string]func(int, int, int) ([]byte, error){
		"unreachable": func(int, int, int) ([]byte, error) { return nil, errors.New("offline") },
		"garbage":     func(int, int, int) ([]byte, error) { return []byte{0xff, 0xff, 0xff}, nil },
	} {
		b := buildRainBase(rainTestAnchor, nil, tiles, nil)
		if !strings.Contains(b.PlacesProblem, "Town names") || len(b.LandPNG) == 0 {
			t.Errorf("%s: %q", name, b.PlacesProblem)
		}
	}
}
