package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

// ── rain radar: the API ────────────────────────────────────────────────────
//
// GET /api/rain is the answer the Rain Radar and Current Conditions tiles
// read. The pictures and map it names are served from memory under URLs whose
// content never changes, and stay for a while after newer ones replace them.

const (
	// rainMaxFixAge is the oldest position, in seconds, the radar is read at.
	rainMaxFixAge = 600
	// rainOldPicture is the age past which the newest picture says nothing
	// about now.
	rainOldPicture = 25 * time.Minute
	// rainClockSlack is how far ahead of the boat's clock a picture may be.
	rainClockSlack = 5 * time.Minute

	rainNoPosition = "Waiting for a position"
	// rainForecastMaxAge is the oldest forecast used: models rerun about every 6 hours.
	rainForecastMaxAge = 6 * time.Hour
)

// rainStaleForecast says why a cached forecast is too old to use, or "". A
// zero time is not stale.
func rainStaleForecast(cachedAt, now time.Time) string {
	age := now.Sub(cachedAt)
	if cachedAt.IsZero() || age <= rainForecastMaxAge {
		return ""
	}
	n, unit := int(age.Hours()), "hours"
	if n >= 48 {
		n, unit = n/24, "days"
	}
	return fmt.Sprintf("The forecast is %d %s old and couldn't be updated", n, unit)
}

type rainDeps struct {
	Now     func() time.Time
	Fetcher tileFetcher
	State   func() (vesselStateData, error)
	// Motion is the boat's speed in knots and course in degrees, nil when there
	// is no fresh reading.
	Motion    func(now time.Time) (sogKts, cogDeg *float64)
	Zone      func(lat, lon float64) (*time.Location, string)
	Forecast  func(lat, lon float64, zone string) (weatherForecastBundle, error)
	Coastline func() *offlineCoastlineReader
	PlaceTile func(z, x, y int) ([]byte, error)
}

type rainService struct {
	deps  rainDeps
	radar *rainRadar
	maps  *rainMapper
	// mapWait is how long a request with no map for its anchor waits for one.
	mapWait time.Duration

	sets  rainShelf[*rainSet]
	bases rainShelf[*rainBase]
}

func newRainService(deps rainDeps) *rainService {
	s := &rainService{deps: deps, radar: newRainRadar(deps.Fetcher, deps.Now), mapWait: rainMapWait}
	// Read through s.deps so a test can swap one after the service is made.
	s.maps = &rainMapper{
		now:       deps.Now,
		coastline: func() *offlineCoastlineReader { return s.deps.Coastline() },
		tile:      func(z, x, y int) ([]byte, error) { return s.deps.PlaceTile(z, x, y) },
	}
	return s
}

// LevelHere is null where no radar reaches the boat: 0 would say dry.
type rainMoment struct {
	LevelHere   *int       `json:"level_here"`
	BoatPx      [2]float64 `json:"boat_px"`
	RainShiftPx [2]float64 `json:"rain_shift_px"`
}

type rainAheadMoment struct {
	Time time.Time `json:"time"`
	rainMoment
}

type rainFrameInfo struct {
	ID        string    `json:"id"`
	Time      time.Time `json:"time"`
	LevelHere *int      `json:"level_here"`
}

type rainApproach struct {
	FromDeg float64 `json:"from_deg"`
	Kts     float64 `json:"kts"`
	Minutes int     `json:"minutes"`
}

type rainLegendEntry struct {
	Level int    `json:"level"`
	Label string `json:"label"`
	Light string `json:"light"`
	Dark  string `json:"dark"`
}

type rainRadarView struct {
	State             string            `json:"state"` // ok|loading|no_position|no_cover|old|unreachable|clock
	Problem           string            `json:"problem"`
	Set               *string           `json:"set"`
	Base              *string           `json:"base"`
	PicturePx         int               `json:"picture_px"`
	NmPerPx           float64           `json:"nm_per_px"`
	SetReachNm        float64           `json:"set_reach_nm"`
	UncoveredWithinNm *float64          `json:"uncovered_within_nm"`
	Frames            []rainFrameInfo   `json:"frames"`
	Now               *rainMoment       `json:"now"`
	Ahead             []rainAheadMoment `json:"ahead"`
	Approach          *rainApproach     `json:"approach"`
	CoastlineProblem  string            `json:"coastline_problem"`
	PlacesProblem     string            `json:"places_problem"`
	Legend            []rainLegendEntry `json:"legend"`
}

type rainResponse struct {
	AsOf   time.Time     `json:"as_of"`
	Answer rainAnswer    `json:"answer"`
	Bars   *rainBars     `json:"bars"`
	Radar  rainRadarView `json:"radar"`
}

func rainLegend() []rainLegendEntry {
	hex := func(mode string, i int) string {
		c := rainBandColours[mode][i]
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	var out []rainLegendEntry
	for level := 4; level >= 1; level-- {
		out = append(out, rainLegendEntry{level, rainLevelWords[level], hex("light", level-1), hex("dark", level-1)})
	}
	return out
}

func rainPoint2(x, y float64) [2]float64 { return [2]float64{roundTo1(x), roundTo1(y)} }

// fix is the boat's position when it is good enough to read the radar at.
func (s *rainService) fix() (lat, lon float64, ok bool) {
	state, err := s.deps.State()
	lat, lon, ok = usableOwnShipFix(state, err)
	// An age of -1 is "not reported".
	return lat, lon, ok && state.PositionLastUpdateAge <= rainMaxFixAge
}

// answer is the whole of GET /api/rain.
func (s *rainService) answer(ctx context.Context) rainResponse {
	now := s.deps.Now().UTC()
	out := rainResponse{AsOf: now.Truncate(time.Second), Radar: rainRadarView{
		PicturePx: rainPx, Frames: []rainFrameInfo{}, Ahead: []rainAheadMoment{}, Legend: rainLegend(),
	}}
	lat, lon, ok := s.fix()
	if !ok {
		// Nobody is asked about a place the boat may not be.
		out.Radar.State, out.Radar.Problem = "no_position", rainNoPosition
		out.Answer = composeRain(rainAnswerInput{Now: now, Zone: time.UTC, ForecastProblem: rainNoPosition})
		return out
	}

	zone, zoneName := s.deps.Zone(lat, lon)
	var bundle weatherForecastBundle
	var forecastErr error
	fetched := make(chan struct{})
	go func() {
		defer close(fetched)
		bundle, forecastErr = s.deps.Forecast(lat, lon, zoneName)
	}()
	status := s.radar.get(ctx, lat, lon)
	<-fetched

	in := rainAnswerInput{Now: now, Zone: zone, Bundle: bundle}
	if forecastErr != nil {
		log.Printf("rain radar: forecast: %v", forecastErr)
		in.Bundle = weatherForecastBundle{}
		in.ForecastProblem = "The forecast couldn't be fetched: " + fetchFailureReason(forecastErr)
	} else if stale := rainStaleForecast(bundle.CachedAt, now); stale != "" {
		log.Printf("rain radar: forecast fetched %s is not used: %s", bundle.CachedAt.UTC().Format(time.RFC3339), stale)
		in.Bundle = weatherForecastBundle{}
		in.ForecastProblem = stale
	}
	reading := s.readRadar(ctx, &out.Radar, status, lat, lon, now)
	in.Radar = reading
	out.Answer = composeRain(in)
	out.Bars = buildRainBars(now, in.Bundle)
	out.Radar.Approach = rainApproachFor(reading, out.Answer, now)
	return out
}

// readRadar fills the view from what is held and returns the reading at the
// boat, or nil when the radar cannot be used for the answer.
func (s *rainService) readRadar(ctx context.Context, view *rainRadarView, status rainStatus, lat, lon float64, now time.Time) *rainReading {
	trouble := func() string {
		if errors.Is(status.Err, errRainUnreadable) {
			return "read"
		}
		return "reached"
	}
	set := status.Set
	if set == nil {
		if status.Loading || status.Err == nil {
			view.State = "loading"
		} else {
			view.State, view.Problem = "unreachable", "Radar pictures can't be "+trouble()
		}
		return nil
	}
	age := now.Sub(set.Newest())
	if -age > rainClockSlack {
		view.State, view.Problem = "clock", "The boat's clock is behind the radar pictures"
		return nil
	}

	nm := set.Anchor.nmPerPx()
	x, y := set.Anchor.pixel(lat, lon)
	_, covered := sampleRain(set.Frames[len(set.Frames)-1].Field, set.Uncovered, x, y, 0)
	switch {
	case !covered:
		view.State, view.Problem = "no_cover", "No weather radar reaches here"
	case age > rainOldPicture && status.Err != nil:
		view.State, view.Problem = "unreachable", "Radar pictures can't be "+trouble()
	case age > rainOldPicture:
		view.State, view.Problem = "old", fmt.Sprintf("Picture is %d min old", int(age.Minutes()))
	default:
		view.State = "ok"
		if status.Err != nil {
			view.Problem = "Some radar pictures can't be " + trouble()
		}
	}

	base, mapProblem := s.maps.get(ctx, set.Anchor, s.mapWait)
	s.sets.put(set, s.deps.Now())
	id := set.ID
	view.Set = &id
	view.NmPerPx = nm
	view.SetReachNm = math.Floor(rainPx / 2 * nm)
	uncovered := roundTo1(rainUncoveredWithin(x, y, set.Uncovered, nm))
	view.UncoveredWithinNm = &uncovered
	view.CoastlineProblem = mapProblem
	if base != nil {
		s.bases.put(base, s.deps.Now())
		baseID := base.ID
		view.Base = &baseID
		view.CoastlineProblem, view.PlacesProblem = base.CoastProblem, base.PlacesProblem
	}

	var newest *int
	for _, f := range set.Frames {
		newest = nil
		if level, known := sampleRain(f.Field, set.Uncovered, x, y, rainSampleRadius); known {
			newest = &level
		}
		view.Frames = append(view.Frames, rainFrameInfo{f.ID, f.At, newest})
	}
	view.Now = &rainMoment{LevelHere: newest, BoatPx: rainPoint2(x, y)}
	if view.State != "ok" {
		return nil
	}

	boat := rainBoat{X: x, Y: y}
	sog, cog := s.deps.Motion(now)
	switch {
	case sog != nil && *sog < 1:
		boat.Known = true // lying still, whichever way the bow points
	case sog != nil && cog != nil:
		rad := *cog * math.Pi / 180
		boat.VX, boat.VY = math.Sin(rad)**sog/60/nm, -math.Cos(rad)**sog/60/nm
		boat.Known = true
	}
	frame := set.Frames[len(set.Frames)-1]
	reading := readRain(rainReadInput{
		Picture: rainPicture{At: frame.At, Field: frame.Field}, Showers: frame.Showers, Uncovered: set.Uncovered,
		Motion: set.Motion, Holds: set.Holds, NmPerPx: nm, Now: now, Boat: boat,
	})
	view.Now.LevelHere = &reading.LevelNow
	if !reading.Holds {
		return &reading
	}
	since := now.Sub(frame.At).Minutes()
	view.Now.RainShiftPx = rainPoint2(set.Motion.VX*since, set.Motion.VY*since)
	if !boat.Known {
		return &reading
	}
	for _, t := range rainAheadTimes(frame.At, now) {
		bx := x + boat.VX*t.Sub(now).Minutes()
		by := y + boat.VY*t.Sub(now).Minutes()
		sx, sy := set.Motion.VX*t.Sub(frame.At).Minutes(), set.Motion.VY*t.Sub(frame.At).Minutes()
		level, known := sampleRain(frame.Field, set.Uncovered, bx-sx, by-sy, rainSampleRadius)
		if !known {
			break
		}
		view.Ahead = append(view.Ahead, rainAheadMoment{t, rainMoment{&level, rainPoint2(bx, by), rainPoint2(sx, sy)}})
	}
	return &reading
}

// rainAheadTimes is the look-ahead steps, ten minutes apart from the newest
// picture to the horizon, leaving out any that are already past.
func rainAheadTimes(picture, now time.Time) []time.Time {
	var out []time.Time
	for t := picture.Add(10 * time.Minute); !t.After(picture.Add(rainHorizonAfterPicture)); t = t.Add(10 * time.Minute) {
		if t.After(now) {
			out = append(out, t)
		}
	}
	return out
}

// rainApproachFor is the line on the scope, out to the rain on its way: only
// when the track is what the time it starts or stops comes from.
func rainApproachFor(r *rainReading, a rainAnswer, now time.Time) *rainApproach {
	if r == nil || !r.Holds || !r.BoatKnown || r.RelKts < 1 {
		return nil
	}
	var at *time.Time
	switch {
	case a.State == "coming" && a.Source == "track":
		at = a.StartsAt
	case a.State == "raining" && a.Source == "radar" && r.StopAt != nil:
		at = a.EndsAt
	}
	if at == nil {
		return nil
	}
	return &rainApproach{
		FromDeg: math.Round(r.RelFromDeg), Kts: math.Round(r.RelKts),
		Minutes: max(0, int(math.Round(at.Sub(now).Minutes()))),
	}
}

// serveRainBytes answers with bytes that never change under their URL, or 404.
func serveRainBytes(c echo.Context, contentType string, data []byte, gone string) error {
	if data == nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": gone})
	}
	c.Response().Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	return c.Blob(http.StatusOK, contentType, data)
}

func rainRouteTable(service func() *rainService) []apiRoute {
	picture := func(pick func(echo.Context, *rainSet) []byte) echo.HandlerFunc {
		return func(c echo.Context) error {
			s := service()
			data := s.sets.find(s.deps.Now(), func(set *rainSet) []byte {
				if set.ID != c.Param("set") {
					return nil
				}
				return pick(c, set)
			})
			return serveRainBytes(c, "image/png", data, "That radar picture is no longer held")
		}
	}
	underlay := func(contentType string, pick func(*rainBase) []byte) echo.HandlerFunc {
		return func(c echo.Context) error {
			s := service()
			data := s.bases.find(s.deps.Now(), func(base *rainBase) []byte {
				if base.ID != c.Param("base") {
					return nil
				}
				return pick(base)
			})
			return serveRainBytes(c, contentType, data, "That map is no longer held")
		}
	}
	return []apiRoute{
		{http.MethodGet, "/api/rain", tierRead, func(c echo.Context) error {
			return c.JSON(http.StatusOK, service().answer(c.Request().Context()))
		}},
		{http.MethodGet, "/api/rain-radar/:set/frame/:id/:mode", tierRead, picture(func(c echo.Context, set *rainSet) []byte {
			f := set.frame(c.Param("id"))
			switch {
			case f != nil && c.Param("mode") == "light":
				return f.Light
			case f != nil && c.Param("mode") == "dark":
				return f.Dark
			}
			return nil
		})},
		{http.MethodGet, "/api/rain-radar/:set/cover", tierRead, picture(func(_ echo.Context, set *rainSet) []byte { return set.CoverPNG })},
		{http.MethodGet, "/api/rain-map/:base/land", tierRead, underlay("image/png", func(b *rainBase) []byte { return b.LandPNG })},
		{http.MethodGet, "/api/rain-map/:base/lines", tierRead, underlay("application/json", func(b *rainBase) []byte { return b.JSON })},
	}
}

func (s *rainService) routes() []apiRoute {
	return rainRouteTable(func() *rainService { return s })
}

// rainRoutes is the production route table. The service is made on first use,
// once the settings and stores it reads exist.
func rainRoutes() []apiRoute {
	return rainRouteTable(sync.OnceValue(newLiveRainService))
}

func newLiveRainService() *rainService {
	settingsPath := getEnv("SETTINGS_FILE", "../settings.yaml")
	coastline := offlineCoastlineReaderFor(settingsPath)
	tiles := newWorldImageryHTTPClient()
	return newRainService(rainDeps{
		Now:     time.Now,
		Fetcher: newRainHTTPClient(),
		State:   fetchSignalKVesselState,
		Motion: func(now time.Time) (*float64, *float64) {
			read := alarmReaderFromView(globalSignalKSnapshot.liveSelfTelemetry(now))
			return freshPtr(read, trackSOGPath, now, metersPerSecondToKnots), freshPtr(read, trackCOGPath, now, 180/math.Pi)
		},
		Zone: func(lat, lon float64) (*time.Location, string) {
			z := boatTimeAt(lat, lon, true)
			return z.Loc, z.Name
		},
		Forecast: func(lat, lon float64, zone string) (weatherForecastBundle, error) {
			provider, _, err := resolveWeatherProvider(settingsPath)
			if err != nil {
				return weatherForecastBundle{}, err
			}
			return provider.FetchForecast(lat, lon, 10, zone)
		},
		Coastline: coastline,
		PlaceTile: func(z, x, y int) ([]byte, error) {
			if globalTileCache == nil {
				return nil, errors.New("the tile cache is not running")
			}
			data, _, err := resolveCartoVectorTile(globalTileCache, tiles, z, x, y)
			return data, err
		},
	})
}
