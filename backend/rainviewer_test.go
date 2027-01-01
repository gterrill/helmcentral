package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func rainPNG(t testing.TB, size int, paint func(img *image.NRGBA)) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	if paint != nil {
		paint(img)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// universalBlue30 is the colour RainViewer gives 30 dBZ.
var universalBlue30 = color.NRGBA{0x00, 0x55, 0x88, 0xff}

// rainPicturePNG is a picture with a 30 dBZ square centred on (x, y).
func rainPicturePNG(t testing.TB, x, y, r int) []byte {
	return rainPNG(t, rainPx, func(img *image.NRGBA) {
		for j := y - r; j <= y+r; j++ {
			for i := x - r; i <= x+r; i++ {
				img.SetNRGBA(i, j, universalBlue30)
			}
		}
	})
}

func TestDecodeRainPicture_PaletteBandsAndDrizzle(t *testing.T) {
	cases := []struct {
		c    color.NRGBA
		want uint8
	}{
		{color.NRGBA{0x88, 0xdd, 0xee, 0xff}, 15},
		{color.NRGBA{0x00, 0xa3, 0xe0, 0xff}, 20},
		{universalBlue30, 30},
		{color.NRGBA{0xff, 0xee, 0x00, 0xff}, 35},
		{color.NRGBA{0xff, 0x44, 0x00, 0xff}, 45},
		{color.NRGBA{0xff, 0xff, 0xff, 0xff}, 65},
		{color.NRGBA{0x00, 0xff, 0x00, 0xff}, 75},
		{color.NRGBA{0x9f, 0xdf, 0xff, 0xff}, 15}, // snow at 15
		{color.NRGBA{0xce, 0xc0, 0x87, 0x96}, 0},  // drizzle at 10
		{color.NRGBA{0x63, 0x61, 0x59, 0x14}, 0},  // -10
		{color.NRGBA{0x12, 0x34, 0x56, 0x00}, 0},  // transparent is dry whatever its colour
	}
	got, err := decodeRainPicture(rainPNG(t, rainPx, func(img *image.NRGBA) {
		for i, tc := range cases {
			img.SetNRGBA(i, 0, tc.c)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range cases {
		if got[i] != tc.want {
			t.Errorf("%v decodes to %d, want %d", tc.c, got[i], tc.want)
		}
	}
}

func TestDecodeRainPicture_EveryPublishedColourIsKnownAndUnambiguous(t *testing.T) {
	raw, err := os.ReadFile("rainviewer_data/colors.csv")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		cols := strings.Split(line, ",")
		dbz, err := strconv.Atoi(cols[0])
		if err != nil {
			t.Fatal(err)
		}
		hex := cols[3]
		v, err := strconv.ParseUint(hex[1:], 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		c := color.NRGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}
		if c.A == 0 {
			continue
		}
		n++
		wet := dbz >= rainMinDBZ
		if was, ok := seen[hex]; ok && was != wet {
			t.Errorf("%s is both wet and dry", hex)
		}
		seen[hex] = wet
		got, known := rainPalette[c]
		if !known || (got >= rainMinDBZ) != wet {
			t.Errorf("%s (%d dBZ) decodes to %d, known %v", hex, dbz, got, known)
		}
	}
	if n < 150 {
		t.Fatalf("only %d colours read", n)
	}
}

func TestDecodeRainPicture_RefusesWhatItDoesNotKnow(t *testing.T) {
	for name, data := range map[string][]byte{
		"unknown opaque colour": rainPNG(t, rainPx, func(img *image.NRGBA) { img.SetNRGBA(9, 9, color.NRGBA{1, 2, 3, 255}) }),
		"unknown faint colour":  rainPNG(t, rainPx, func(img *image.NRGBA) { img.SetNRGBA(9, 9, color.NRGBA{1, 2, 3, 40}) }),
		"wrong size":            rainPNG(t, 256, nil),
		"not a picture":         []byte("<html>rate limited</html>"),
	} {
		if _, err := decodeRainPicture(data); !errors.Is(err, errRainUnreadable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func rainFixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/rainviewer/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// weipa.png and the cover pictures are RainViewer's own, over Weipa and over
// the open Pacific where no radar reaches.
func TestDecodeRain_RealPictures(t *testing.T) {
	dbz, err := decodeRainPicture(rainFixture(t, "weipa.png"))
	if err != nil {
		t.Fatal(err)
	}
	counts := map[int]int{}
	for _, v := range dbz {
		counts[rainLevelOf(v)]++
	}
	for level := 0; level <= 4; level++ {
		if counts[level] == 0 {
			t.Errorf("no pixels at level %d: %v", level, counts)
		}
	}
	covered, err := decodeRainCover(rainFixture(t, "weipa-cover.png"))
	if err != nil {
		t.Fatal(err)
	}
	open, err := decodeRainCover(rainFixture(t, "no-cover.png"))
	if err != nil {
		t.Fatal(err)
	}
	if covered[256*rainPx+256] || !open[256*rainPx+256] {
		t.Fatalf("cover: weipa uncovered %v, pacific uncovered %v", covered[256*rainPx+256], open[256*rainPx+256])
	}
}

func TestRenderRainFrame_FourBandsTransparentWhereDry(t *testing.T) {
	raw := make([]uint8, rainPx*rainPx)
	for y := 100; y < 120; y++ {
		for x := 100; x < 120; x++ {
			raw[y*rainPx+x] = 47
		}
	}
	data, err := encodeRainFrame(rainFrameImage(smoothRain(raw)), rainBandColours["dark"])
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 1024 {
		t.Fatalf("side %d", img.Bounds().Dx())
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Error("dry is not transparent")
	}
	if got := color.NRGBAModel.Convert(img.At(220, 220)); got != (color.NRGBA{0xff, 0x64, 0x30, 0xff}) {
		t.Errorf("heart of the shower %v", got)
	}
}

func TestRainViewerHost(t *testing.T) {
	for host, ok := range map[string]bool{
		"https://tilecache.rainviewer.com":          true,
		"https://rainviewer.com":                    true,
		"http://tilecache.rainviewer.com":           false,
		"https://rainviewer.com.evil.example":       false,
		"https://evilrainviewer.com":                false,
		"https://tilecache.rainviewer.com@evil.com": false,
		"https://tilecache.rainviewer.com:8443":     false,
		"https://tilecache.rainviewer.com/x":        false,
	} {
		if err := checkRainViewerHost(host); (err == nil) != ok {
			t.Errorf("%s: %v", host, err)
		}
	}
}

// fakeRainViewer serves an index of n pictures ten minutes apart, each with a
// patch of rain drifting east.
type fakeRainViewer struct {
	t  testing.TB
	mu sync.Mutex

	newest time.Time
	count  int
	host   string

	calls      []string
	agents     []string
	indexDown  bool
	failPaths  map[string]bool
	partial    map[string]bool
	coverPNG   []byte
	block      chan struct{}
	pictureFor func(n int) []byte
}

func newFakeRainViewer(t testing.TB, newest time.Time) *fakeRainViewer {
	return &fakeRainViewer{t: t, newest: newest, count: 13, host: "https://tilecache.rainviewer.com",
		failPaths: map[string]bool{}, partial: map[string]bool{}, coverPNG: rainPNG(t, rainPx, nil)}
}

// slot numbers a picture by its time, so a path never changes content.
func rainSlot(at time.Time) int { return int(at.Unix() / 600) }

func (f *fakeRainViewer) Do(req *http.Request) (*http.Response, error) {
	if f.block != nil {
		<-f.block
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	url := req.URL.String()
	f.calls = append(f.calls, url)
	f.agents = append(f.agents, req.Header.Get("User-Agent"))
	respond := func(status int, body []byte, header http.Header) (*http.Response, error) {
		if header == nil {
			header = http.Header{}
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(bytes.NewReader(body))}, nil
	}
	if url == rainIndexURL {
		if f.indexDown {
			return nil, errors.New("dial tcp: no route to host")
		}
		type entry struct {
			Time int64  `json:"time"`
			Path string `json:"path"`
		}
		var past []entry
		for i := f.count - 1; i >= 0; i-- {
			at := f.newest.Add(-time.Duration(i) * 10 * time.Minute)
			past = append(past, entry{at.Unix(), "/v2/radar/p" + strconv.Itoa(rainSlot(at))})
		}
		body, _ := json.Marshal(map[string]any{"host": f.host, "radar": map[string]any{"past": past}})
		return respond(200, body, nil)
	}
	if strings.Contains(url, "/v2/coverage/") {
		return respond(200, f.coverPNG, nil)
	}
	path := url[strings.Index(url, "/v2/radar/p"):]
	slot, err := strconv.Atoi(strings.Split(path[len("/v2/radar/p"):], "/")[0])
	if err != nil {
		f.t.Errorf("unexpected URL %s", url)
	}
	key := "p" + strconv.Itoa(slot)
	if f.failPaths[key] {
		return respond(500, nil, nil)
	}
	header := http.Header{}
	header.Set("x-rv-render-status", "complete")
	if f.partial[key] {
		header.Set("x-rv-render-status", "partial")
	}
	if f.pictureFor != nil {
		return respond(200, f.pictureFor(slot), header)
	}
	return respond(200, rainPicturePNG(f.t, 200+(slot-rainSlot(f.newest))*3, 300, 10), header)
}

func (f *fakeRainViewer) counts() (index, pictures int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.calls {
		if u == rainIndexURL {
			index++
		} else {
			pictures++
		}
	}
	return index, pictures
}

func (f *fakeRainViewer) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

type rainTestClock struct {
	mu sync.Mutex
	at time.Time
}

func (c *rainTestClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *rainTestClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

func newTestRainRadar(t testing.TB) (*rainRadar, *fakeRainViewer, *rainTestClock) {
	clock := &rainTestClock{at: rainTestAt.Add(5 * time.Minute)}
	up := newFakeRainViewer(t, rainTestAt)
	return newRainRadar(up, clock.now), up, clock
}

// Weipa.
const rainLat, rainLon = -12.601, 141.699

func getRain(r *rainRadar, lat, lon float64) rainStatus {
	st := r.get(context.Background(), lat, lon)
	return st
}

// poll asks, lets any refresh behind the answer finish, and asks again.
func poll(r *rainRadar, lat, lon float64) rainStatus {
	r.get(context.Background(), lat, lon)
	r.settle()
	return r.get(context.Background(), lat, lon)
}

func TestRainRadar_TwentyColdRequestsShareOneFetch(t *testing.T) {
	r, up, clock := newTestRainRadar(t)
	var wg sync.WaitGroup
	sets := make([]*rainSet, 20)
	for i := range sets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sets[i] = getRain(r, rainLat, rainLon).Set
		}()
	}
	wg.Wait()
	if index, pictures := up.counts(); index != 1 || pictures != 14 {
		t.Fatalf("index %d pictures %d", index, pictures)
	}
	for _, s := range sets {
		if s == nil || s != sets[0] || len(s.Frames) != 13 {
			t.Fatalf("sets differ or are short: %v", s)
		}
	}
	up.reset()
	clock.add(time.Minute)
	poll(r, rainLat, rainLon)
	if index, pictures := up.counts(); index != 0 || pictures != 0 {
		t.Fatalf("a second poll read index %d pictures %d", index, pictures)
	}
	// Two minutes on, with one new picture: only it is fetched.
	up.newest = up.newest.Add(10 * time.Minute)
	clock.add(2 * time.Minute)
	st := poll(r, rainLat, rainLon)
	if index, pictures := up.counts(); index != 1 || pictures != 1 {
		t.Fatalf("index %d pictures %d", index, pictures)
	}
	if st.Set == sets[0] || st.Set.Anchor != sets[0].Anchor || !st.Set.Newest().Equal(up.newest) {
		t.Fatalf("newest %v", st.Set.Newest())
	}
}

func TestRainRadar_SendsARoundedPositionAndOnlyItsName(t *testing.T) {
	r, up, _ := newTestRainRadar(t)
	getRain(r, rainLat, rainLon)
	var picture, cover bool
	for i, u := range up.calls {
		if up.agents[i] != "helmcentral/1.0" {
			t.Errorf("user agent %q", up.agents[i])
		}
		picture = picture || strings.HasSuffix(u, "/512/7/-12.60/141.70/2/0_0.png")
		cover = cover || u == "https://tilecache.rainviewer.com/v2/coverage/0/512/7/-12.60/141.70/0/0_0.png"
	}
	if !picture || !cover {
		t.Fatalf("calls %v", up.calls)
	}
}

func TestRainRadar_RefusesAHostThatIsNotRainViewer(t *testing.T) {
	r, up, _ := newTestRainRadar(t)
	up.host = "https://example.org"
	st := getRain(r, rainLat, rainLon)
	if st.Set != nil || st.Err == nil {
		t.Fatalf("%+v", st)
	}
	if index, pictures := up.counts(); index != 1 || pictures != 0 {
		t.Fatalf("index %d pictures %d", index, pictures)
	}
}

func TestRainRadar_EmptyIndexIsAnError(t *testing.T) {
	r, up, _ := newTestRainRadar(t)
	up.count = 0
	if st := getRain(r, rainLat, rainLon); st.Set != nil || st.Err == nil {
		t.Fatalf("%+v", st)
	}
}

func TestRainRadar_FailuresBackOffForAMinute(t *testing.T) {
	r, up, clock := newTestRainRadar(t)
	up.indexDown = true
	if st := getRain(r, rainLat, rainLon); st.Set != nil || st.Err == nil || st.Loading {
		t.Fatalf("%+v", st)
	}
	clock.add(59 * time.Second)
	poll(r, rainLat, rainLon)
	if index, _ := up.counts(); index != 1 {
		t.Fatalf("index read %d times inside the back off", index)
	}
	up.indexDown = false
	clock.add(2 * time.Second)
	if st := poll(r, rainLat, rainLon); st.Set == nil || st.Err != nil {
		t.Fatalf("%+v", st)
	}
}

func TestRainRadar_OneFailedPictureIsLeftOutAndRetried(t *testing.T) {
	r, up, clock := newTestRainRadar(t)
	bad := "p" + strconv.Itoa(rainSlot(rainTestAt.Add(-30*time.Minute)))
	worse := "p" + strconv.Itoa(rainSlot(rainTestAt.Add(-40*time.Minute)))
	up.failPaths[bad] = true
	up.partial[worse] = true // a half drawn picture is not kept
	st := getRain(r, rainLat, rainLon)
	if st.Set == nil || len(st.Set.Frames) != 11 || st.Err == nil {
		t.Fatalf("%+v", st)
	}
	delete(up.failPaths, bad)
	delete(up.partial, worse)
	up.reset()
	clock.add(2 * time.Minute)
	st = poll(r, rainLat, rainLon)
	if len(st.Set.Frames) != 13 || st.Err != nil {
		t.Fatalf("frames %d, %v", len(st.Set.Frames), st.Err)
	}
	if _, pictures := up.counts(); pictures != 2 {
		t.Fatalf("pictures %d", pictures)
	}
}

// A cold start is a screen waiting, so the cover goes out with the pictures.
// A panic while one picture is read is that picture's failure, not the server's.
func TestRainRadar_APanicInOnePictureIsAnError(t *testing.T) {
	for _, what := range []string{"/v2/radar/", "/v2/coverage/"} {
		r, _, _ := newTestRainRadar(t)
		r.fetcher = panickingRainFetcher{r.fetcher, what}
		st := getRain(r, rainLat, rainLon)
		if st.Set != nil || !errors.Is(st.Err, errRainUnreadable) {
			t.Errorf("%s: %+v", what, st)
		}
	}
}

type panickingRainFetcher struct {
	tileFetcher
	on string
}

func (f panickingRainFetcher) Do(req *http.Request) (*http.Response, error) {
	if strings.Contains(req.URL.Path, f.on) {
		panic("bad picture")
	}
	return f.tileFetcher.Do(req)
}

// Cover is lost when a radar closes, and a moored boat never re-anchors.
func TestRainRadar_TheCoverIsReadAgainEveryHour(t *testing.T) {
	r, up, clock := newTestRainRadar(t)
	first := getRain(r, rainLat, rainLon).Set
	good := up.coverPNG

	// A failed read keeps the cover held, and says so.
	up.coverPNG = []byte("not a picture")
	clock.add(rainCoverEvery)
	st := poll(r, rainLat, rainLon)
	if st.Set == nil || !bytes.Equal(st.Set.CoverPNG, good) || st.Err == nil {
		t.Fatalf("%+v", st)
	}

	up.coverPNG = rainFixture(t, "no-cover.png")
	clock.add(rainIndexEvery)
	st = poll(r, rainLat, rainLon)
	if st.Err != nil || st.Set.ID == first.ID || !st.Set.Uncovered[rainPx/2*rainPx+rainPx/2] {
		t.Fatalf("the old cover stays: %v, same set %v", st.Err, st.Set.ID == first.ID)
	}
	up.reset()
	clock.add(rainIndexEvery)
	poll(r, rainLat, rainLon)
	if _, pictures := up.counts(); pictures != 0 {
		t.Errorf("asked for again at once: %d calls", pictures)
	}
}

func TestRainRadar_AFailedCoverKeepsThePicturesForTheRetry(t *testing.T) {
	r, up, clock := newTestRainRadar(t)
	good := up.coverPNG
	up.coverPNG = []byte("not a picture")
	st := getRain(r, rainLat, rainLon)
	if st.Set != nil || st.Err == nil || !strings.HasPrefix(st.Err.Error(), "coverage: ") {
		t.Fatalf("%+v", st)
	}
	if _, pictures := up.counts(); pictures != 14 {
		t.Fatalf("cover and 13 pictures: %d calls", pictures)
	}
	up.coverPNG = good
	up.reset()
	clock.add(61 * time.Second)
	st = poll(r, rainLat, rainLon)
	if st.Set == nil || len(st.Set.Frames) != 13 || st.Err != nil {
		t.Fatalf("%+v", st)
	}
	if _, pictures := up.counts(); pictures != 1 {
		t.Fatalf("only the cover was missing: %d calls", pictures)
	}
}

func TestRainRadar_ReanchorsAfterFiveMilesAndKeepsTheOldSetIfThatFails(t *testing.T) {
	r, up, clock := newTestRainRadar(t)
	first := getRain(r, rainLat, rainLon).Set

	// Three miles south: the same anchor.
	up.reset()
	if st := poll(r, rainLat-0.05, rainLon); st.Set != first {
		t.Fatal("re-anchored inside five miles")
	}

	// Nine miles south, and one of the new pictures fails.
	bad := "p" + strconv.Itoa(rainSlot(rainTestAt))
	up.failPaths[bad] = true
	clock.add(10 * time.Second)
	st := poll(r, rainLat-0.15, rainLon)
	if st.Set != first || st.Err == nil {
		t.Fatalf("old set not kept: %+v", st)
	}

	delete(up.failPaths, bad)
	up.reset()
	clock.add(61 * time.Second)
	st = poll(r, rainLat-0.15, rainLon)
	if st.Set == first || st.Set.Anchor.Lat != -12.75 || len(st.Set.Frames) != 13 {
		t.Fatalf("%+v", st.Set.Anchor)
	}
	if _, pictures := up.counts(); pictures != 1 {
		t.Fatalf("refetched %d pictures it already had", pictures)
	}
}

func TestRainRadar_DropsTheSetOnAJumpBeyondItsArea(t *testing.T) {
	r, up, _ := newTestRainRadar(t)
	first := getRain(r, rainLat, rainLon).Set
	up.indexDown = true
	st := getRain(r, -20, 149)
	if st.Set == first {
		t.Fatal("served pictures of somewhere else")
	}
}

func TestRainRadar_ColdRequestGivesUpWaitingAndSaysLoading(t *testing.T) {
	r, up, _ := newTestRainRadar(t)
	up.block = make(chan struct{})
	r.wait = 20 * time.Millisecond
	st := getRain(r, rainLat, rainLon)
	if st.Set != nil || !st.Loading {
		t.Fatalf("%+v", st)
	}
	close(up.block)
	r.settle()
	if st := getRain(r, rainLat, rainLon); st.Set == nil || st.Loading {
		t.Fatalf("%+v", st)
	}
}

func BenchmarkRainNewPicture(b *testing.B) {
	data := rainFixture(b, "weipa.png")
	dbz, err := decodeRainPicture(data)
	if err != nil {
		b.Fatal(err)
	}
	var pics []rainPicture
	for i := 12; i >= 0; i-- {
		pics = append(pics, rainPicture{At: rainTestAt.Add(-time.Duration(i) * 10 * time.Minute), Field: smoothRain(dbz)})
	}
	b.ResetTimer()
	for range b.N {
		frame, err := newRainFrame(data, "bench", rainTestAt)
		if err != nil {
			b.Fatal(err)
		}
		pics[12].Field = frame.Field
		estimateRainMotion(pics, rainTestNmPerPx)
		rainTrackHolds(pics, nil, 256, 256, rainTestNmPerPx)
	}
}
