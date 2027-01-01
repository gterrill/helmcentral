package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ── rain radar: RainViewer's pictures ──────────────────────────────────────
//
// Pictures are fetched only when /api/rain is asked for, decoded back to dBZ
// from RainViewer's published colours, and held in memory as immutable sets.
// Nothing is saved. RainViewer sees the boat's position to two decimals and
// the name "helmcentral", nothing else.

const (
	rainIndexURL  = "https://api.rainviewer.com/public/weather-maps.json"
	rainUserAgent = "helmcentral/1.0"
	// rainZoom is RainViewer's deepest zoom.
	rainZoom = 7

	rainIndexEvery = 2 * time.Minute
	rainBackOff    = time.Minute
	// rainCoverEvery is how often where radar reaches is asked for again.
	rainCoverEvery   = time.Hour
	rainColdWait     = 15 * time.Second
	rainFetchTimeout = 10 * time.Second
	rainFetchAtOnce  = 4
	rainReanchorNm   = 5.0
	rainMaxPictures  = 24

	rainMaxPictureBytes = 2 << 20
	rainMaxIndexBytes   = 256 << 10
)

// rainBandColours are the four bands of a drawn frame, light to very heavy.
var rainBandColours = map[string][4]color.NRGBA{
	"light": {{0x86, 0xc9, 0xec, 0xff}, {0x1c, 0x78, 0xbd, 0xff}, {0xf0, 0xb4, 0x00, 0xff}, {0xe0, 0x42, 0x1a, 0xff}},
	"dark":  {{0x4a, 0xa6, 0xcf, 0xff}, {0xa5, 0xe3, 0xf7, 0xff}, {0xff, 0xd0, 0x2e, 0xff}, {0xff, 0x64, 0x30, 0xff}},
}

// errRainUnreadable is a picture that arrived and cannot be read: not a PNG,
// the wrong size, or a colour RainViewer has not published. It is never taken
// to be dry.
var errRainUnreadable = errors.New("unreadable radar picture")

// rainColorsCSV is RainViewer's published colour table, as downloaded from
// https://www.rainviewer.com/files/rainviewer_api_colors_table.csv.
//
//go:embed rainviewer_data/colors.csv
var rainColorsCSV string

// rainPalette maps each visible "Universal Blue" colour, rain and snow, to its
// dBZ. Everything under rainMinDBZ maps to 0.
var rainPalette = mustParseRainPalette(rainColorsCSV)

func mustParseRainPalette(csv string) map[color.NRGBA]uint8 {
	lines := strings.Split(strings.TrimSpace(csv), "\n")
	column := -1
	for i, name := range strings.Split(strings.TrimSpace(lines[0]), ",") {
		if name == "Universal Blue" {
			column = i
		}
	}
	if column < 0 {
		panic("rainviewer_data/colors.csv has no Universal Blue column")
	}
	out := map[color.NRGBA]uint8{}
	for _, line := range lines[1:] {
		cols := strings.Split(strings.TrimSpace(line), ",")
		dbz, err := strconv.Atoi(cols[0])
		if err != nil || len(cols) <= column || len(cols[column]) != 9 {
			panic("rainviewer_data/colors.csv: bad line " + line)
		}
		v, err := strconv.ParseUint(cols[column][1:], 16, 32)
		if err != nil {
			panic("rainviewer_data/colors.csv: bad colour " + cols[column])
		}
		c := color.NRGBA{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}
		if c.A == 0 {
			continue
		}
		if _, held := out[c]; held {
			continue
		}
		if dbz < rainMinDBZ {
			dbz = 0
		}
		out[c] = uint8(dbz)
	}
	return out
}

// decodeRainPNG reads a 512 px picture, checking the size before decoding.
func decodeRainPNG(data []byte) (image.Image, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errRainUnreadable, err)
	}
	if cfg.Width != rainPx || cfg.Height != rainPx {
		return nil, fmt.Errorf("%w: %dx%d, want %d square", errRainUnreadable, cfg.Width, cfg.Height, rainPx)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errRainUnreadable, err)
	}
	return img, nil
}

func rainPixel(img image.Image, x, y int) color.NRGBA {
	if n, ok := img.(*image.NRGBA); ok {
		return n.NRGBAAt(x, y)
	}
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

// decodeRainPicture turns a radar picture back into dBZ per pixel.
func decodeRainPicture(data []byte) ([]uint8, error) {
	img, err := decodeRainPNG(data)
	if err != nil {
		return nil, err
	}
	out := make([]uint8, rainPx*rainPx)
	for y := 0; y < rainPx; y++ {
		for x := 0; x < rainPx; x++ {
			c := rainPixel(img, x, y)
			if c.A == 0 {
				continue
			}
			dbz, known := rainPalette[c]
			if !known {
				return nil, fmt.Errorf("%w: colour #%02x%02x%02x%02x is not in the colour table", errRainUnreadable, c.R, c.G, c.B, c.A)
			}
			out[y*rainPx+x] = dbz
		}
	}
	return out, nil
}

// decodeRainCover reads a coverage picture: opaque where no radar reaches.
func decodeRainCover(data []byte) ([]bool, error) {
	img, err := decodeRainPNG(data)
	if err != nil {
		return nil, err
	}
	out := make([]bool, rainPx*rainPx)
	for y := 0; y < rainPx; y++ {
		for x := 0; x < rainPx; x++ {
			out[y*rainPx+x] = rainPixel(img, x, y).A >= 128
		}
	}
	return out, nil
}

// rainFrameImage is a smoothed field at twice its size, each pixel its level.
// It has no palette until encodeRainFrame gives it a mode's colours.
func rainFrameImage(field []uint8) *image.Paletted {
	const side = rainPx * 2
	img := image.NewPaletted(image.Rect(0, 0, side, side), nil)
	for y := 0; y < side; y++ {
		y0 := y / 2
		y1 := min(rainPx-1, y0+y%2)
		for x := 0; x < side; x++ {
			x0 := x / 2
			x1 := min(rainPx-1, x0+x%2)
			sum := int(field[y0*rainPx+x0]) + int(field[y0*rainPx+x1]) + int(field[y1*rainPx+x0]) + int(field[y1*rainPx+x1])
			img.Pix[y*img.Stride+x] = uint8(rainLevelOf(uint8(sum / 4)))
		}
	}
	return img
}

// encodeRainFrame writes the picture in four bands, transparent where dry.
func encodeRainFrame(img *image.Paletted, bands [4]color.NRGBA) ([]byte, error) {
	img.Palette = color.Palette{color.NRGBA{}, bands[0], bands[1], bands[2], bands[3]}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// rainAnchor is the position the pictures are centred on, to two decimals.
type rainAnchor struct{ Lat, Lon float64 }

func newRainAnchor(lat, lon float64) rainAnchor {
	return rainAnchor{math.Round(lat*100) / 100, math.Round(lon*100) / 100}
}

const rainWorldPx = float64(rainPx * (1 << rainZoom))

func rainWorld(lat, lon float64) (x, y float64) {
	x = (lon + 180) / 360 * rainWorldPx
	y = (1 - math.Asinh(math.Tan(lat*math.Pi/180))/math.Pi) / 2 * rainWorldPx
	return x, y
}

// pixel is where a position falls on the anchor's picture.
func (a rainAnchor) pixel(lat, lon float64) (x, y float64) {
	ax, ay := rainWorld(a.Lat, a.Lon)
	wx, wy := rainWorld(lat, lon)
	dx := math.Remainder(wx-ax, rainWorldPx)
	return dx + rainPx/2, wy - ay + rainPx/2
}

// nmPerPx is the scale of the anchor's picture at the anchor.
func (a rainAnchor) nmPerPx() float64 {
	return 40075.017 * math.Cos(a.Lat*math.Pi/180) / rainWorldPx / 1.852
}

func (a rainAnchor) distanceNm(lat, lon float64) float64 {
	return haversineMeters(a.Lat, a.Lon, lat, lon) / metersPerNauticalMile
}

func (a rainAnchor) covers(lat, lon float64) bool {
	x, y := a.pixel(lat, lon)
	return x >= 0 && y >= 0 && x <= rainPx-1 && y <= rainPx-1
}

func rainHash(parts ...string) string {
	h := fnv.New64a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return strconv.FormatUint(h.Sum64(), 16)
}

// rainFrame is one decoded and drawn picture. It never changes.
type rainFrame struct {
	ID          string
	At          time.Time
	Field       []uint8
	Showers     []bool
	Light, Dark []byte
	path        string
}

func newRainFrame(data []byte, path string, at time.Time) (*rainFrame, error) {
	raw, err := decodeRainPicture(data)
	if err != nil {
		return nil, err
	}
	f := &rainFrame{ID: rainHash(path), At: at, Field: smoothRain(raw), path: path}
	f.Showers = showerMask(f.Field)
	img := rainFrameImage(f.Field)
	if f.Light, err = encodeRainFrame(img, rainBandColours["light"]); err != nil {
		return nil, err
	}
	if f.Dark, err = encodeRainFrame(img, rainBandColours["dark"]); err != nil {
		return nil, err
	}
	return f, nil
}

// rainSet is the pictures of one anchor as they were at one moment, oldest
// first. It never changes once published.
type rainSet struct {
	// ID names the square the pictures are of, not this moment of it, so their
	// URLs hold while pictures come and go.
	ID        string
	Anchor    rainAnchor
	Frames    []*rainFrame
	Uncovered []bool
	CoverPNG  []byte
	Motion    rainMotion
	Holds     bool
}

// Newest is the time of the newest picture.
func (s *rainSet) Newest() time.Time { return s.Frames[len(s.Frames)-1].At }

// frame is the held picture with this id, or nil.
func (s *rainSet) frame(id string) *rainFrame {
	for _, f := range s.Frames {
		if f.ID == id {
			return f
		}
	}
	return nil
}

func newRainSet(anchor rainAnchor, frames []*rainFrame, uncovered []bool, coverPNG []byte) *rainSet {
	s := &rainSet{Anchor: anchor, Frames: frames, Uncovered: uncovered, CoverPNG: coverPNG}
	s.ID = rainHash(fmt.Sprintf("%.2f,%.2f", anchor.Lat, anchor.Lon), string(coverPNG))
	pics := make([]rainPicture, len(frames))
	for i, f := range frames {
		pics[i] = rainPicture{At: f.At, Field: f.Field}
	}
	m, ok := estimateRainMotion(pics, anchor.nmPerPx())
	s.Motion = m
	s.Holds = ok && rainTrackHolds(pics, uncovered, rainPx/2, rainPx/2, anchor.nmPerPx())
	return s
}

// rainStore is what has been fetched for one anchor, so a retry fetches only
// what is missing.
type rainStore struct {
	anchor    rainAnchor
	uncovered []bool
	coverPNG  []byte
	coverAt   time.Time
	frames    map[string]*rainFrame // by path
}

type rainIndexEntry struct {
	Time int64  `json:"time"`
	Path string `json:"path"`
}

type rainIndex struct {
	Host  string `json:"host"`
	Radar struct {
		Past []rainIndexEntry `json:"past"`
	} `json:"radar"`
}

var rainPathPattern = regexp.MustCompile(`^/v2/radar/[A-Za-z0-9_-]+(/[A-Za-z0-9_-]+)*$`)

// checkRainViewerHost refuses to fetch from anywhere but RainViewer over
// https: the host comes out of a downloaded file.
func checkRainViewerHost(host string) error {
	u, err := url.Parse(host)
	if err != nil {
		return fmt.Errorf("radar host %q: %w", host, err)
	}
	name := u.Hostname()
	if u.Scheme != "https" || u.User != nil || u.Host != name || u.Path != "" || u.RawQuery != "" ||
		(name != "rainviewer.com" && !strings.HasSuffix(name, ".rainviewer.com")) {
		return fmt.Errorf("radar host %q is not https on rainviewer.com", host)
	}
	return nil
}

// rainStatus is what the radar holds for a position.
type rainStatus struct {
	// Set is nil when nothing is held.
	Set *rainSet
	// Err is what went wrong with the last fetch, nil when it all arrived. A set
	// may still be held.
	Err     error
	Loading bool
}

// rainRadar fetches and holds the pictures. One fetch runs at a time.
type rainRadar struct {
	fetcher tileFetcher
	now     func() time.Time
	// wait is how long a request with nothing held waits for a fetch.
	wait time.Duration

	mu        sync.Mutex
	set       *rainSet
	store     *rainStore
	index     rainIndex
	indexAt   time.Time
	failUntil time.Time
	err       error
	flight    chan struct{} // closed when the running fetch ends; nil when idle
}

func newRainRadar(fetcher tileFetcher, now func() time.Time) *rainRadar {
	return &rainRadar{fetcher: fetcher, now: now, wait: rainColdWait}
}

// newRainHTTPClient follows no redirect away from RainViewer.
func newRainHTTPClient() *http.Client {
	return &http.Client{
		Timeout: rainFetchTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("too many redirects")
			}
			return checkRainViewerHost(req.URL.Scheme + "://" + req.URL.Host)
		},
	}
}

// target is the anchor the pictures should be centred on for a boat here: the
// one held while the boat is within rainReanchorNm of it. Caller holds mu.
func (r *rainRadar) target(lat, lon float64) rainAnchor {
	if r.set != nil && r.set.Anchor.distanceNm(lat, lon) <= rainReanchorNm {
		return r.set.Anchor
	}
	if r.store != nil && r.store.anchor.distanceNm(lat, lon) <= rainReanchorNm {
		return r.store.anchor
	}
	return newRainAnchor(lat, lon)
}

// get is the pictures for a boat at this position. With a set held it answers
// at once and refreshes behind; with none it waits a while for the fetch.
func (r *rainRadar) get(ctx context.Context, lat, lon float64) rainStatus {
	r.mu.Lock()
	// Pictures of somewhere the boat no longer is say nothing about it.
	if r.set != nil && !r.set.Anchor.covers(lat, lon) {
		r.set = nil
	}
	now := r.now()
	target := r.target(lat, lon)
	due := r.indexAt.IsZero() || now.Sub(r.indexAt) >= rainIndexEvery || r.set == nil || r.set.Anchor != target
	if due && r.flight == nil && !now.Before(r.failUntil) {
		done := make(chan struct{})
		r.flight = done
		go r.refresh(target, done)
	}
	flight := r.flight
	held := r.set != nil
	r.mu.Unlock()

	if !held && flight != nil {
		select {
		case <-flight:
		case <-ctx.Done():
		case <-time.After(r.wait):
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	st := rainStatus{Set: r.set, Err: r.err, Loading: r.set == nil && r.flight != nil}
	if st.Set != nil && !st.Set.Anchor.covers(lat, lon) {
		st.Set = nil
	}
	return st
}

// settle waits for a running fetch. Tests use it.
func (r *rainRadar) settle() {
	r.mu.Lock()
	flight := r.flight
	r.mu.Unlock()
	if flight != nil {
		<-flight
	}
}

func (r *rainRadar) refresh(target rainAnchor, done chan struct{}) {
	defer func() {
		r.mu.Lock()
		if p := recover(); p != nil {
			r.err = fmt.Errorf("%w: %v", errRainUnreadable, p)
			r.failUntil = r.now().Add(rainBackOff)
			log.Printf("rain radar: refresh panicked: %v", p)
		}
		r.flight = nil
		r.mu.Unlock()
		close(done)
	}()
	set, err := r.fetch(target)

	r.mu.Lock()
	defer r.mu.Unlock()
	if set != nil {
		r.set = set
	}
	r.err = err
	if err != nil {
		r.failUntil = r.now().Add(rainBackOff)
		log.Printf("rain radar: %v", err)
	}
}

// readIndex is the list of pictures, read at most every rainIndexEvery.
func (r *rainRadar) readIndex() (rainIndex, error) {
	r.mu.Lock()
	index, at := r.index, r.indexAt
	r.mu.Unlock()
	if !at.IsZero() && r.now().Sub(at) < rainIndexEvery {
		return index, nil
	}
	body, _, err := r.download(rainIndexURL, rainMaxIndexBytes)
	if err != nil {
		return rainIndex{}, fmt.Errorf("index: %w", err)
	}
	index = rainIndex{}
	if err := json.Unmarshal(body, &index); err != nil {
		return rainIndex{}, fmt.Errorf("index: %w: %v", errRainUnreadable, err)
	}
	if err := checkRainViewerHost(index.Host); err != nil {
		return rainIndex{}, err
	}
	if len(index.Radar.Past) == 0 {
		return rainIndex{}, errors.New("index: RainViewer has no radar pictures")
	}
	if n := len(index.Radar.Past); n > rainMaxPictures {
		index.Radar.Past = index.Radar.Past[n-rainMaxPictures:]
	}
	for _, e := range index.Radar.Past {
		if !rainPathPattern.MatchString(e.Path) {
			return rainIndex{}, fmt.Errorf("index: %w: picture path %q", errRainUnreadable, e.Path)
		}
	}
	r.mu.Lock()
	r.index, r.indexAt = index, r.now()
	r.mu.Unlock()
	return index, nil
}

func (r *rainRadar) download(address string, limit int64) ([]byte, http.Header, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rainFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", rainUserAgent)
	resp, err := r.fetcher.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(body)) > limit {
		return nil, nil, fmt.Errorf("%w: more than %d bytes", errRainUnreadable, limit)
	}
	return body, resp.Header, nil
}

// rainPanicAsError keeps a panic while reading what was downloaded from
// stopping the server. Defer it directly.
func rainPanicAsError(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("%w: %v", errRainUnreadable, p)
	}
}

func (r *rainRadar) fetchPicture(host, path string, anchor rainAnchor, at time.Time) (frame *rainFrame, err error) {
	defer rainPanicAsError(&err)
	address := fmt.Sprintf("%s%s/%d/%d/%.2f/%.2f/2/0_0.png", host, path, rainPx, rainZoom, anchor.Lat, anchor.Lon)
	body, header, err := r.download(address, rainMaxPictureBytes)
	if err != nil {
		return nil, err
	}
	if status := header.Get("x-rv-render-status"); status != "" && status != "complete" {
		return nil, fmt.Errorf("picture is not fully drawn (%s)", status)
	}
	return newRainFrame(body, path, at)
}

// fetchCover is where no radar reaches, decoded and as it came. Both are nil
// on an error, so the store still asks for it next time.
func (r *rainRadar) fetchCover(host string, anchor rainAnchor) (uncovered []bool, png []byte, err error) {
	defer rainPanicAsError(&err)
	address := fmt.Sprintf("%s/v2/coverage/0/%d/%d/%.2f/%.2f/0/0_0.png", host, rainPx, rainZoom, anchor.Lat, anchor.Lon)
	body, _, err := r.download(address, rainMaxPictureBytes)
	if err != nil {
		return nil, nil, err
	}
	if uncovered, err = decodeRainCover(body); err != nil {
		return nil, nil, err
	}
	return uncovered, body, nil
}

// fetch brings the store for target up to date and builds its set. It returns
// a nil set when the held one should stay, and an error whenever anything did
// not arrive, even when a set comes with it.
func (r *rainRadar) fetch(target rainAnchor) (*rainSet, error) {
	index, err := r.readIndex()
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	store, current := r.store, r.set
	if store == nil || store.anchor != target {
		store = &rainStore{anchor: target, frames: map[string]*rainFrame{}}
		// Back at the anchor still shown, after a move elsewhere that did not
		// finish: its pictures are already here.
		if current != nil && current.Anchor == target {
			store.uncovered, store.coverPNG = current.Uncovered, current.CoverPNG
			for _, f := range current.Frames {
				store.frames[f.path] = f
			}
		}
		r.store = store
	}
	r.mu.Unlock()
	// Only this goroutine touches the store's contents: one fetch runs at a time.

	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed, coverFailed error
	got := map[string]*rainFrame{}
	gate := make(chan struct{}, rainFetchAtOnce)
	if store.coverPNG == nil || r.now().Sub(store.coverAt) >= rainCoverEvery {
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-gate }()
			uncovered, png, err := r.fetchCover(index.Host, target)
			if err != nil {
				coverFailed = fmt.Errorf("coverage: %w", err)
				return
			}
			store.uncovered, store.coverPNG, store.coverAt = uncovered, png, r.now()
		}()
	}
	wanted := map[string]bool{}
	for _, e := range index.Radar.Past {
		wanted[e.Path] = true
		if store.frames[e.Path] != nil {
			continue
		}
		wg.Add(1)
		gate <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-gate }()
			frame, err := r.fetchPicture(index.Host, e.Path, target, time.Unix(e.Time, 0).UTC())
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed = fmt.Errorf("picture %s: %w", e.Path, err)
				return
			}
			got[e.Path] = frame
		}()
	}
	wg.Wait()

	for path := range store.frames {
		if !wanted[path] {
			delete(store.frames, path)
		}
	}
	for path, frame := range got {
		store.frames[path] = frame
	}
	// Without the cover dry cannot be told from unseen: no set. The pictures
	// stay for the retry.
	if store.coverPNG == nil {
		return nil, coverFailed
	}
	if failed == nil {
		failed = coverFailed
	}
	var frames []*rainFrame
	for _, e := range index.Radar.Past {
		if f := store.frames[e.Path]; f != nil {
			frames = append(frames, f)
		}
	}
	if len(frames) == 0 {
		return nil, failed
	}
	// A new anchor takes over only when it is whole: half a new picture is worse
	// than the old one.
	if failed != nil && current != nil && current.Anchor != target {
		return nil, failed
	}
	if current != nil && current.Anchor == target && slices.Equal(current.Frames, frames) && bytes.Equal(current.CoverPNG, store.coverPNG) {
		return nil, failed
	}
	return newRainSet(target, frames, store.uncovered, store.coverPNG), failed
}
