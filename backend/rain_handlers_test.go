package main

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

type rainFixtureBoat struct {
	state    vesselStateData
	stateErr error
	sog, cog *float64
	bundle   weatherForecastBundle
	fcErr    error
	fcCalls  int
}

// newTestRainService is a boat lying still at Weipa, five minutes after the
// newest picture, in a UTC zone, with a dry forecast.
func newTestRainService(t *testing.T) (*rainService, *fakeRainViewer, *rainTestClock, *rainFixtureBoat) {
	t.Helper()
	clock := &rainTestClock{at: rainTestAt.Add(5 * time.Minute)}
	up := newFakeRainViewer(t, rainTestAt)
	zero := 0.0
	boat := &rainFixtureBoat{
		state: vesselStateData{Latitude: rainLat, Longitude: rainLon, PositionLastUpdateAge: 1},
		sog:   &zero,
		// An hour before rainHours begins, for a clock a few minutes behind.
		bundle: weatherForecastBundle{Hourly: append(rainHours(nil), weatherHourPoint{Time: rainAt(2, 0), PrecipitationChancePct: 10})},
	}
	s := newRainService(rainDeps{
		Now:     clock.now,
		Fetcher: up,
		State:   func() (vesselStateData, error) { return boat.state, boat.stateErr },
		Motion:  func(time.Time) (*float64, *float64) { return boat.sog, boat.cog },
		Zone:    func(float64, float64) (*time.Location, string) { return time.UTC, "UTC" },
		Forecast: func(lat, lon float64, zone string) (weatherForecastBundle, error) {
			boat.fcCalls++
			return boat.bundle, boat.fcErr
		},
		Coastline: func() *offlineCoastlineReader { return nil },
		PlaceTile: func(int, int, int) ([]byte, error) { return nil, nil },
	})
	// A loaded machine must not turn a slow build into a missing map.
	s.mapWait = time.Minute
	return s, up, clock, boat
}

func rainRequest(t *testing.T, s *rainService, path string) *httptest.ResponseRecorder {
	t.Helper()
	e := echo.New()
	for _, r := range s.routes() {
		e.Add(r.Method, r.Path, r.Handler)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func getRainResponse(t *testing.T, s *rainService) (rainResponse, map[string]any) {
	t.Helper()
	rec := rainRequest(t, s, "/api/rain")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var out rainResponse
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	return out, raw
}

func rainKeysOf(v any) []string {
	var out []string
	for k := range v.(map[string]any) {
		out = append(out, k)
	}
	return out
}

func assertKeys(t *testing.T, what string, v any, want ...string) {
	t.Helper()
	got := map[string]bool{}
	for _, k := range rainKeysOf(v) {
		got[k] = true
	}
	expect := map[string]bool{}
	for _, k := range want {
		expect[k] = true
	}
	if !reflect.DeepEqual(got, expect) {
		t.Errorf("%s has %v, want %v", what, rainKeysOf(v), want)
	}
}

// raining puts a standing shower over the boat.
func rainingOnTheBoat(t *testing.T, up *fakeRainViewer) {
	picture := rainPicturePNG(t, 256, 256, 12)
	up.pictureFor = func(int) []byte { return picture }
}

func TestRainHandler_WireShape(t *testing.T) {
	s, up, _, _ := newTestRainService(t)
	rainingOnTheBoat(t, up)
	got, raw := getRainResponse(t, s)
	assertKeys(t, "response", raw, "as_of", "answer", "bars", "radar")
	assertKeys(t, "answer", raw["answer"], "state", "level", "starts_at", "ends_at", "source", "headline", "detail")
	radar := raw["radar"].(map[string]any)
	assertKeys(t, "radar", radar, "state", "problem", "set", "base", "picture_px", "nm_per_px", "set_reach_nm", "uncovered_within_nm",
		"frames", "now", "ahead", "approach", "coastline_problem", "places_problem", "legend")
	assertKeys(t, "frame", radar["frames"].([]any)[0], "id", "time", "level_here")
	assertKeys(t, "now", radar["now"], "level_here", "boat_px", "rain_shift_px")
	assertKeys(t, "ahead", radar["ahead"].([]any)[0], "time", "level_here", "boat_px", "rain_shift_px")
	assertKeys(t, "legend", radar["legend"].([]any)[0], "level", "label", "light", "dark")
	if raw["bars"] != nil || raw["as_of"] != "2027-01-02T03:05:00Z" {
		t.Errorf("bars %v, as_of %v", raw["bars"], raw["as_of"])
	}
	if got.Answer.State != "raining" || got.Answer.Headline != "Raining" || got.Answer.Detail != "Moderate, until at least 3.30 AM" {
		t.Errorf("%+v", got.Answer)
	}
	r := got.Radar
	if r.State != "ok" || r.Problem != "" || r.Set == nil || r.PicturePx != 512 || len(r.Frames) != 13 || len(r.Ahead) != 3 {
		t.Fatalf("%+v", r)
	}
	if r.NmPerPx < 0.321 || r.NmPerPx > 0.323 || r.SetReachNm != 82 || r.UncoveredWithinNm == nil || *r.UncoveredWithinNm < 81 || *r.UncoveredWithinNm > 83 {
		t.Errorf("scale %v reach %v uncovered %v", r.NmPerPx, r.SetReachNm, r.UncoveredWithinNm)
	}
	if *r.Now.LevelHere != 2 || *r.Frames[0].LevelHere != 2 || !r.Frames[12].Time.Equal(rainTestAt) || !r.Ahead[0].Time.Equal(rainTestAt.Add(10*time.Minute)) {
		t.Errorf("now %+v frames %+v ahead %+v", r.Now, r.Frames[12], r.Ahead[0])
	}
	if r.CoastlineProblem != "Offline coastline is not available on this install" || r.PlacesProblem != "" {
		t.Errorf("%q %q", r.CoastlineProblem, r.PlacesProblem)
	}
	if r.Legend[0].Level != 4 || r.Legend[0].Label != "Very heavy" || r.Legend[0].Light != "#e0421a" || r.Legend[0].Dark != "#ff6430" {
		t.Errorf("legend %+v", r.Legend)
	}
	body := rainRequest(t, s, "/api/rain").Body.String()
	t.Logf("response: %s", body)
}

func TestRainHandler_ImagesAreImmutable(t *testing.T) {
	s, up, _, _ := newTestRainService(t)
	rainingOnTheBoat(t, up)
	got, _ := getRainResponse(t, s)
	base := "/api/rain-radar/" + *got.Radar.Set
	frame := base + "/frame/" + got.Radar.Frames[12].ID
	under := "/api/rain-map/" + *got.Radar.Base
	for path, kind := range map[string]string{
		frame + "/light": "image/png", frame + "/dark": "image/png",
		base + "/cover": "image/png", under + "/land": "image/png", under + "/lines": "application/json",
	} {
		rec := rainRequest(t, s, path)
		if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), kind) || !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("%s: %d %q %q", path, rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"))
		}
	}
	for _, path := range []string{"/api/rain-radar/nope/cover", base + "/frame/nope/light", frame + "/sepia", "/api/rain-map/nope/land", "/api/rain-map/nope/lines"} {
		if rec := rainRequest(t, s, path); rec.Code != 404 || rec.Header().Get("Cache-Control") != "" {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}

// The set id is part of every picture's URL: if it moved with each new picture
// the browser would fetch the whole loop again every ten minutes.
func TestRainHandler_PictureURLsOutliveNewPictures(t *testing.T) {
	s, up, clock, boat := newTestRainService(t)
	rainingOnTheBoat(t, up)
	got, _ := getRainResponse(t, s)
	url := func(set, frame string) string { return "/api/rain-radar/" + set + "/frame/" + frame + "/light" }
	dropped := url(*got.Radar.Set, got.Radar.Frames[0].ID)

	up.newest = up.newest.Add(10 * time.Minute)
	clock.add(3 * time.Minute)
	getRainResponse(t, s)
	s.radar.settle()
	next, _ := getRainResponse(t, s)
	if !next.Radar.Frames[12].Time.Equal(up.newest) {
		t.Fatalf("no new picture: %+v", next.Radar.Frames[12])
	}
	if *next.Radar.Set != *got.Radar.Set {
		t.Fatalf("set changed with a new picture: %s then %s", *got.Radar.Set, *next.Radar.Set)
	}
	for i, f := range next.Radar.Frames[:12] {
		if f.ID != got.Radar.Frames[i+1].ID {
			t.Fatalf("frame %d changed its id", i)
		}
	}
	added := url(*next.Radar.Set, next.Radar.Frames[12].ID)
	for _, at := range []time.Duration{0, 5*time.Minute - time.Second} {
		clock.add(at)
		for _, path := range []string{dropped, added} {
			if rec := rainRequest(t, s, path); rec.Code != 200 {
				t.Errorf("%v later, %s: %d", at, path, rec.Code)
			}
		}
	}
	clock.add(2 * time.Second)
	if rec := rainRequest(t, s, dropped); rec.Code != 404 {
		t.Errorf("dropped picture long after: %d", rec.Code)
	}
	if rec := rainRequest(t, s, added); rec.Code != 200 {
		t.Errorf("current picture: %d", rec.Code)
	}

	// Nine miles south the pictures are of another square.
	boat.state.Latitude = rainLat - 0.15
	getRainResponse(t, s)
	s.radar.settle()
	moved, _ := getRainResponse(t, s)
	if *moved.Radar.Set == *got.Radar.Set {
		t.Error("same set after a re-anchor")
	}
}

func TestRainHandler_ASlowMapDoesNotHoldUpTheRain(t *testing.T) {
	s, _, _, _ := newTestRainService(t)
	release, _ := blockedTiles(s)
	t.Cleanup(func() { close(release); s.maps.settle() })
	s.mapWait = 20 * time.Millisecond
	done := make(chan *httptest.ResponseRecorder, 1)
	e := echo.New()
	for _, r := range s.routes() {
		e.Add(r.Method, r.Path, r.Handler)
	}
	go func() {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/rain", nil))
		done <- rec
	}()
	select {
	case rec := <-done:
		if !strings.Contains(rec.Body.String(), `"base":null`) {
			t.Errorf("%s", rec.Body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the answer waited for the town names")
	}
}

// blockedTiles counts the town-name tiles asked for and holds each one until
// the returned channel is closed.
func blockedTiles(s *rainService) (release chan struct{}, asked func() int) {
	release = make(chan struct{})
	var mu sync.Mutex
	n := 0
	s.deps.PlaceTile = func(int, int, int) ([]byte, error) {
		mu.Lock()
		n++
		mu.Unlock()
		<-release
		return nil, nil
	}
	return release, func() int { mu.Lock(); defer mu.Unlock(); return n }
}

func TestRainHandler_OneMapBuildAtATimeAndTheNextPollPicksItUp(t *testing.T) {
	s, _, _, boat := newTestRainService(t)
	release, asked := blockedTiles(s)
	s.mapWait = 20 * time.Millisecond
	for range 2 {
		got, _ := getRainResponse(t, s)
		if got.Radar.Set == nil || got.Radar.Base != nil || got.Radar.CoastlineProblem != "" || got.Radar.PlacesProblem != "" {
			t.Fatalf("%+v", got.Radar)
		}
	}
	close(release)
	s.maps.settle()
	// The picture is four tiles across its corners: one build asks for each once.
	if n := asked(); n != 4 {
		t.Errorf("%d tiles asked for", n)
	}
	got, _ := getRainResponse(t, s)
	if got.Radar.Base == nil {
		t.Fatalf("%+v", got.Radar)
	}
	if rec := rainRequest(t, s, "/api/rain-map/"+*got.Radar.Base+"/lines"); rec.Code != 200 {
		t.Errorf("lines: %d", rec.Code)
	}

	// Nine miles south the held map is of the wrong square, so it is not sent.
	release, _ = blockedTiles(s)
	boat.state.Latitude = rainLat - 0.15
	getRainResponse(t, s)
	s.radar.settle()
	moved, _ := getRainResponse(t, s)
	if *moved.Radar.Set == *got.Radar.Set || moved.Radar.Base != nil {
		t.Errorf("set %s base %v", *moved.Radar.Set, moved.Radar.Base)
	}
	close(release)
	s.maps.settle()
}

func TestRainHandler_TownNamesRetryBehindTheHeldMapWithoutRedrawingTheCoast(t *testing.T) {
	s, _, clock, _ := newTestRainService(t)
	reader := rainCoastReader(rainCoastStore(t, true), true)
	s.deps.Coastline = func() *offlineCoastlineReader { return reader }
	s.deps.PlaceTile = func(int, int, int) ([]byte, error) { return nil, errors.New("offline") }
	first, _ := getRainResponse(t, s)
	if first.Radar.Base == nil || first.Radar.PlacesProblem != "Town names couldn't be loaded" {
		t.Fatalf("%+v", first.Radar)
	}
	drawn := s.maps.held.LandPNG

	release, _ := blockedTiles(s)
	clock.add(rainMapRetry)
	held, _ := getRainResponse(t, s)
	if held.Radar.Base == nil || *held.Radar.Base != *first.Radar.Base || held.Radar.PlacesProblem == "" {
		t.Fatalf("the held map was not served: %+v", held.Radar)
	}
	close(release)
	s.maps.settle()
	next, _ := getRainResponse(t, s)
	if next.Radar.PlacesProblem != "" || next.Radar.Base == nil {
		t.Fatalf("%+v", next.Radar)
	}
	if &s.maps.held.LandPNG[0] != &drawn[0] {
		t.Error("the coastline was drawn again")
	}
}

func TestRainHandler_AFailedCoastlineReadIsTriedAgain(t *testing.T) {
	s, _, clock, _ := newTestRainService(t)
	store := rainCoastStore(t, true)
	reader := rainCoastReader(store, true)
	s.deps.Coastline = func() *offlineCoastlineReader { return reader }
	exec := func(query string) {
		t.Helper()
		if _, err := store.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE good AS SELECT lat, lon, geometry FROM coastline_squares`)
	exec(`UPDATE coastline_squares SET geometry = x'00'`)
	got, _ := getRainResponse(t, s)
	if got.Radar.CoastlineProblem != "The coastline can't be read" {
		t.Fatalf("%+v", got.Radar)
	}
	exec(`UPDATE coastline_squares SET geometry = (SELECT geometry FROM good WHERE good.lat = coastline_squares.lat AND good.lon = coastline_squares.lon)`)
	clock.add(rainMapRetry)
	getRainResponse(t, s)
	s.maps.settle()
	if got, _ = getRainResponse(t, s); got.Radar.CoastlineProblem != "" {
		t.Errorf("not tried again: %q", got.Radar.CoastlineProblem)
	}
}

func TestRainHandler_APanickingTownNameTileIsAFailedTile(t *testing.T) {
	s, _, _, _ := newTestRainService(t)
	// A panic in one tile is that tile failing, not the server.
	s.deps.PlaceTile = func(int, int, int) ([]byte, error) { panic("boom") }
	got, _ := getRainResponse(t, s)
	if got.Radar.Base == nil || got.Radar.PlacesProblem != "Town names couldn't be loaded" {
		t.Fatalf("%+v", got.Radar)
	}
}

func TestCompression_RainPicturesAreNotCompressed(t *testing.T) {
	for _, pattern := range []string{"/api/rain-radar/:set/frame/:id/:mode", "/api/rain-radar/:set/cover", "/api/rain-map/:base/land"} {
		if !noCompressRoutePatterns[pattern] {
			t.Errorf("%s is gzipped", pattern)
		}
	}
	if noCompressRoutePatterns["/api/rain-map/:base/lines"] {
		t.Error("the lines are text and should be compressed")
	}
}

func TestRainHandler_NoUsablePositionAsksNobody(t *testing.T) {
	for name, state := range map[string]vesselStateData{
		"sentinel":     {Latitude: -1, Longitude: -1},
		"null island":  {},
		"gnss alert":   {Latitude: rainLat, Longitude: rainLon, GNSSCriticalAlert: true},
		"an old fix":   {Latitude: rainLat, Longitude: rainLon, PositionLastUpdateAge: 601},
		"no telemetry": {},
	} {
		s, up, _, boat := newTestRainService(t)
		boat.state = state
		if name == "no telemetry" {
			boat.stateErr = errors.New("SignalK unreachable")
		}
		got, raw := getRainResponse(t, s)
		s.radar.settle()
		if len(up.calls) != 0 || boat.fcCalls != 0 {
			t.Errorf("%s: %d radar calls, %d forecast calls", name, len(up.calls), boat.fcCalls)
		}
		radar := raw["radar"].(map[string]any)
		if got.Radar.State != "no_position" || got.Radar.Problem != "Waiting for a position" || radar["set"] != nil ||
			radar["uncovered_within_nm"] != nil || radar["now"] != nil || radar["approach"] != nil || radar["frames"] == nil || radar["ahead"] == nil {
			t.Errorf("%s: %+v", name, radar)
		}
		if got.Answer.State != "unknown" || got.Answer.Detail != "Waiting for a position" {
			t.Errorf("%s: %+v", name, got.Answer)
		}
	}
}

func TestRainHandler_PictureAge(t *testing.T) {
	for _, tc := range []struct {
		age     time.Duration
		state   string
		problem string
		sent    bool
		source  string
	}{
		{24 * time.Minute, "ok", "", true, "radar"},
		{26 * time.Minute, "old", "Picture is 26 min old", true, "hourly"},
		{-4 * time.Minute, "ok", "", true, "radar"},
		{-6 * time.Minute, "clock", "The boat's clock is behind the radar pictures", false, "hourly"},
	} {
		s, up, clock, _ := newTestRainService(t)
		rainingOnTheBoat(t, up)
		clock.at = rainTestAt.Add(tc.age)
		got, _ := getRainResponse(t, s)
		r := got.Radar
		if r.State != tc.state || r.Problem != tc.problem || (r.Set != nil) != tc.sent || got.Answer.Source != tc.source {
			t.Errorf("%v: %s %q set %v, answer %+v", tc.age, r.State, r.Problem, r.Set != nil, got.Answer)
		}
		if tc.state == "old" && (len(r.Frames) != 13 || len(r.Ahead) != 0 || r.Approach != nil) {
			t.Errorf("old: %d frames %d ahead", len(r.Frames), len(r.Ahead))
		}
	}
}

func TestRainHandler_NoCoverAtTheBoat(t *testing.T) {
	s, up, _, _ := newTestRainService(t)
	up.coverPNG = rainFixture(t, "no-cover.png")
	got, raw := getRainResponse(t, s)
	r := got.Radar
	if r.State != "no_cover" || r.Problem != "No weather radar reaches here" || r.Set == nil || r.UncoveredWithinNm == nil || *r.UncoveredWithinNm > 0.2 {
		t.Fatalf("%+v", r)
	}
	// Not known is null, never 0, which reads as dry.
	radar := raw["radar"].(map[string]any)
	if here := radar["now"].(map[string]any)["level_here"]; here != nil {
		t.Errorf("now: level_here %v", here)
	}
	if here := radar["frames"].([]any)[0].(map[string]any)["level_here"]; here != nil {
		t.Errorf("frame: level_here %v", here)
	}
	if got.Answer.Source != "hourly" || got.Answer.Headline != "Rain unlikely" {
		t.Errorf("%+v", got.Answer)
	}
}

func TestRainHandler_UpstreamAndForecastFailuresAreSaid(t *testing.T) {
	s, up, _, boat := newTestRainService(t)
	up.indexDown = true
	boat.fcErr = errors.New("dial tcp: connection refused")
	got, _ := getRainResponse(t, s)
	if got.Radar.State != "unreachable" || got.Radar.Problem != "Radar pictures can't be reached" || got.Radar.Set != nil {
		t.Errorf("%+v", got.Radar)
	}
	if got.Answer.State != "unknown" || got.Answer.Headline != "Rain forecast unavailable" || got.Answer.Detail != "The forecast couldn't be fetched: the weather service could not be reached" {
		t.Errorf("%+v", got.Answer)
	}

	s, up, _, _ = newTestRainService(t)
	up.pictureFor = func(int) []byte {
		return rainPNG(t, rainPx, func(img *image.NRGBA) { img.SetNRGBA(1, 1, color.NRGBA{1, 2, 3, 255}) })
	}
	got, _ = getRainResponse(t, s)
	if got.Radar.State != "unreachable" || got.Radar.Problem != "Radar pictures can't be read" {
		t.Errorf("%+v", got.Radar)
	}
}

// With the internet down the provider hands back its cached forecast for days.
func TestRainHandler_AnOldForecastIsNotUsed(t *testing.T) {
	for _, tc := range []struct {
		age    time.Duration
		detail string
	}{
		{6*time.Hour - time.Minute, ""},
		{7 * time.Hour, "The forecast is 7 hours old and couldn't be updated"},
		{47*time.Hour + 59*time.Minute, "The forecast is 47 hours old and couldn't be updated"},
		{73 * time.Hour, "The forecast is 3 days old and couldn't be updated"},
	} {
		s, up, clock, boat := newTestRainService(t)
		up.indexDown = true
		clock.at = rainNow
		boat.bundle = rainMinutes(60, 5, 30, 1)
		boat.bundle.CachedAt = rainNow.Add(-tc.age)
		got, _ := getRainResponse(t, s)
		if tc.detail == "" {
			if got.Answer.Source != "nowcast" || got.Bars == nil {
				t.Errorf("%v old: %+v", tc.age, got.Answer)
			}
			continue
		}
		if got.Answer.State != "unknown" || got.Answer.Headline != "Rain forecast unavailable" || got.Answer.Detail != tc.detail || got.Bars != nil {
			t.Errorf("%v old: %+v bars %v", tc.age, got.Answer, got.Bars != nil)
		}
	}
}

func TestRainHandler_ApproachAndBoatMotion(t *testing.T) {
	// A shower west of the boat, moving east at about 15 kt.
	drifting := func(t *testing.T, up *fakeRainViewer) {
		up.pictureFor = func(slot int) []byte {
			return rainPicturePNG(t, 226+(slot-rainSlot(rainTestAt))*8, 256, 10)
		}
	}
	s, up, _, boat := newTestRainService(t)
	drifting(t, up)
	got, _ := getRainResponse(t, s)
	a := got.Radar.Approach
	if got.Answer.State != "coming" || got.Answer.Source != "track" || a == nil {
		t.Fatalf("%+v %+v", got.Answer, a)
	}
	if a.FromDeg < 265 || a.FromDeg > 275 || a.Kts < 13 || a.Kts > 18 || a.Minutes < 10 || a.Minutes > 30 {
		t.Errorf("approach %+v", a)
	}
	if got.Radar.Now.RainShiftPx[0] < 3 || got.Radar.Ahead[2].RainShiftPx[0] <= got.Radar.Ahead[0].RainShiftPx[0] {
		t.Errorf("shift %+v %+v", got.Radar.Now, got.Radar.Ahead)
	}

	// Under way east at 10 kt the boat moves in the look ahead.
	s, up, _, boat = newTestRainService(t)
	drifting(t, up)
	sog, cog := 10.0, 90.0
	boat.sog, boat.cog = &sog, &cog
	got, _ = getRainResponse(t, s)
	if len(got.Radar.Ahead) != 3 || got.Radar.Ahead[2].BoatPx[0] <= got.Radar.Now.BoatPx[0]+5 {
		t.Errorf("%+v", got.Radar.Ahead)
	}

	// No course: the shower is named, and nothing is timed.
	s, up, _, boat = newTestRainService(t)
	drifting(t, up)
	boat.sog, boat.cog = &sog, nil
	got, _ = getRainResponse(t, s)
	if got.Radar.Approach != nil || len(got.Radar.Ahead) != 0 || got.Answer.Detail != "No boat speed or course, so no arrival time" || !strings.HasPrefix(got.Answer.Headline, "Rain ") {
		t.Errorf("%+v %+v", got.Answer, got.Radar.Ahead)
	}
}

// The scope's line points at rain on its way, so a clear answer has none.
func TestRainHandler_NoApproachWhenTheTrackMissesTheBoat(t *testing.T) {
	s, up, _, _ := newTestRainService(t)
	up.pictureFor = func(slot int) []byte {
		return rainPicturePNG(t, 226+(slot-rainSlot(rainTestAt))*8, 196, 10)
	}
	got, _ := getRainResponse(t, s)
	if got.Answer.State != "clear" || got.Answer.Source != "track" {
		t.Fatalf("%+v", got.Answer)
	}
	if got.Radar.Approach != nil {
		t.Errorf("approach %+v", got.Radar.Approach)
	}
}

func TestRainHandler_BarsComeFromARealNowcast(t *testing.T) {
	s, _, clock, boat := newTestRainService(t)
	clock.at = rainNow
	boat.bundle = rainMinutes(60, 5, 30, 1)
	got, _ := getRainResponse(t, s)
	if got.Bars == nil || got.Bars.StepMinutes != 1 || len(got.Bars.Points) == 0 {
		t.Fatalf("%+v", got.Bars)
	}
	_, raw := getRainResponse(t, s)
	assertKeys(t, "bar", raw["bars"].(map[string]any)["points"].([]any)[0], "time", "chance_pct", "mm_per_h", "level")
}

func TestRainRoutesAreReadOnlyAndTheWidgetIsKnown(t *testing.T) {
	want := map[string]bool{
		"/api/rain": true, "/api/rain-radar/:set/frame/:id/:mode": true, "/api/rain-radar/:set/cover": true,
		"/api/rain-map/:base/land": true, "/api/rain-map/:base/lines": true,
	}
	routes := buildAPIRoutes(newTestSessionStore(t), newWorldImageryHTTPClient(), newTestMotionAccumulator())
	for _, r := range routes {
		if want[r.Path] {
			delete(want, r.Path)
			if r.Method != http.MethodGet || r.Tier != tierRead {
				t.Errorf("%s %s tier %v", r.Method, r.Path, r.Tier)
			}
		}
	}
	if len(want) != 0 {
		t.Errorf("not registered: %v", want)
	}
	if !validDashboardWidgetIDs["rain-radar"] {
		t.Error("rain-radar is not a widget")
	}
}
