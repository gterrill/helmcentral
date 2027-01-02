package main

import (
	"fmt"
	"log"
	"math"
	"sort"
	"time"
)

// ── rain radar: the one answer (pure) ──────────────────────────────────────
//
// The radar, the provider's nowcast and its hourly and daily forecast make one
// answer, worded here so the Rain Radar and Current Conditions tiles cannot
// differ. The first of these that applies wins: rain on the radar at the boat,
// a real nowcast, the radar track, the radar without a track, the forecast.
// Radar problems are never part of the answer, and an hour or a day with no
// figure is unknown, never dry.

const (
	rainChancePct      = 40
	rainChanceWindow   = 24 * time.Hour
	rainNowcastWindow  = 60 * time.Minute
	rainNowcastShort   = 5 * time.Minute
	rainForecastDays   = 6
	rainClearWithoutNm = 20 // dry this far out needs no track to stay dry
)

type rainAnswer struct {
	State    string     `json:"state"` // raining|coming|clear|chance|unknown
	Level    int        `json:"level"`
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	Source   string     `json:"source"` // radar|nowcast|track|hourly|none
	Headline string     `json:"headline"`
	Detail   string     `json:"detail"`
}

type rainAnswerInput struct {
	Now  time.Time
	Zone *time.Location
	// Radar is nil when there is no usable radar.
	Radar  *rainReading
	Bundle weatherForecastBundle
	// ForecastProblem is why there is no forecast, in plain words.
	ForecastProblem string
}

var rainLevelWords = [5]string{"Dry", "Light", "Moderate", "Heavy", "Very heavy"}

func rainFloor5(t time.Time) time.Time { return t.UTC().Truncate(5 * time.Minute) }
func rainRound5(t time.Time) time.Time { return t.UTC().Round(5 * time.Minute) }

func timePtr(t time.Time) *time.Time { u := t.UTC(); return &u }

// rainNowcast is a provider's real nowcast from the point covering now, as far
// as its points reach without a gap.
type rainNowcast struct {
	points []weatherNextHourPoint
	step   time.Duration
	end    time.Time
}

func rainNowcastAt(b weatherForecastBundle, now time.Time) (rainNowcast, bool) {
	if b.NextHourSource != "nowcast" {
		return rainNowcast{}, false
	}
	minutes, ok := inferNextHourStepMinutes(b.NextHour)
	if !ok {
		if len(b.NextHour) > 0 {
			log.Printf("rain radar: the provider's nowcast has no steady step, so it is not used (%d points)", len(b.NextHour))
		}
		return rainNowcast{}, false
	}
	step := time.Duration(minutes) * time.Minute
	points := append([]weatherNextHourPoint(nil), b.NextHour...)
	sort.Slice(points, func(i, j int) bool { return points[i].Time.Before(points[j].Time) })
	limit := now.Add(rainNowcastWindow)
	nc := rainNowcast{step: step}
	for _, p := range points {
		switch {
		case len(nc.points) == 0:
			if p.Time.After(now) || !p.Time.Add(step).After(now) {
				continue
			}
		case p.Time.Sub(nc.points[len(nc.points)-1].Time) > step || !p.Time.Before(limit):
			continue
		}
		nc.points = append(nc.points, p)
		nc.end = p.Time.Add(step)
	}
	if nc.end.After(limit) {
		nc.end = limit
	}
	return nc, len(nc.points) > 0 && nc.end.Sub(now) >= rainNowcastShort
}

func (nc rainNowcast) wet(i int) bool { return nc.points[i].PrecipitationMMPerH > 0 }

// stop is the first of two dry steps running that stay dry for rainDryRun
// within the points held.
func (nc rainNowcast) stop() (time.Time, bool) {
	for i := 1; i+1 < len(nc.points); i++ {
		if nc.wet(i) || nc.wet(i+1) {
			continue
		}
		last := i + 1
		for last+1 < len(nc.points) && !nc.wet(last+1) {
			last++
		}
		end := nc.points[last].Time.Add(nc.step)
		if end.After(nc.end) {
			end = nc.end
		}
		if end.Sub(nc.points[i].Time) >= rainDryRun {
			return nc.points[i].Time, true
		}
	}
	return time.Time{}, false
}

// wetUntil is the end of the last wet point.
func (nc rainNowcast) wetUntil() time.Time {
	for i := len(nc.points) - 1; i >= 0; i-- {
		if nc.wet(i) {
			if i == len(nc.points)-1 {
				return nc.end
			}
			return nc.points[i+1].Time
		}
	}
	return time.Time{}
}

// rainLevelOfRate is 0 dry, 1 light under 2.5 mm/h, 2 moderate under 7.6,
// 3 heavy from there.
func rainLevelOfRate(mmPerH float64) int {
	switch {
	case mmPerH >= 7.6:
		return 3
	case mmPerH >= 2.5:
		return 2
	case mmPerH > 0:
		return 1
	}
	return 0
}

// level is the heaviest band of the spell starting at point i.
func (nc rainNowcast) level(i int) int {
	peak := 0.0
	for ; i < len(nc.points) && nc.wet(i); i++ {
		peak = math.Max(peak, nc.points[i].PrecipitationMMPerH)
	}
	return max(1, rainLevelOfRate(peak))
}

// rainHoursAhead is the hourly entries from the hour holding now to 24 hours on.
func rainHoursAhead(b weatherForecastBundle, now time.Time) []weatherHourPoint {
	var out []weatherHourPoint
	for _, h := range b.Hourly {
		if h.Time.Add(time.Hour).After(now) && h.Time.Before(now.Add(rainChanceWindow)) {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// rainHoursComplete reports whether every hour of the window has a figure.
func rainHoursComplete(hours []weatherHourPoint, now time.Time) bool {
	covered := now
	for _, h := range hours {
		if h.PrecipitationChancePct < 0 || h.Time.After(covered) {
			return false
		}
		covered = h.Time.Add(time.Hour)
	}
	return !covered.Before(now.Add(rainChanceWindow))
}

// rainFirstChance is the first of the hours with a chance of rain that keep
// passes, or nil.
func rainFirstChance(hours []weatherHourPoint, keep func(weatherHourPoint) bool) *weatherHourPoint {
	for i := range hours {
		if hours[i].PrecipitationChancePct >= rainChancePct && keep(hours[i]) {
			return &hours[i]
		}
	}
	return nil
}

// rainHourLabel is a forecast hour as the operator reads it: "3 PM".
func rainHourLabel(t, now time.Time, loc *time.Location) string {
	label := boatAxisClock(t, loc)
	if boatDay(t, loc) != boatDay(now, loc) {
		label += " tomorrow"
	}
	return label
}

// rainChanceWords is "60% chance of rain now" or "60% chance from 3 PM".
func rainChanceWords(h weatherHourPoint, now time.Time, loc *time.Location) string {
	if !h.Time.After(now) {
		return fmt.Sprintf("%.0f%% chance of rain now", h.PrecipitationChancePct)
	}
	return fmt.Sprintf("%.0f%% chance from %s", h.PrecipitationChancePct, rainHourLabel(h.Time, now, loc))
}

// rainDryHeadline names the nearest shower, or how far it is dry.
func rainDryHeadline(r *rainReading) string {
	switch {
	case r == nil:
		return "Rain unlikely"
	case r.Shower != nil:
		return fmt.Sprintf("Rain %d nm %s", r.Shower.Nm, octantNames[octantOf(r.Shower.Deg)])
	case r.ClearNm >= 1:
		return fmt.Sprintf("No rain within %d nm", r.ClearNm)
	}
	return "No rain here"
}

// rainWords is the level, with where the rain comes from when the track holds.
func rainWords(level int, r *rainReading) string {
	words := rainLevelWords[level]
	if r != nil && r.Holds && r.RainKts >= rainStillKts {
		words += fmt.Sprintf(", from the %s at %.0f kt", octantNames[octantOf(r.RainFromDeg)], r.RainKts)
	}
	return words
}

// rainClear is "Clear until 2.40 PM", with the next chance of rain if any, or
// that the forecast has no figure for the hour which follows.
func rainClear(a *rainAnswer, until time.Time, later *weatherHourPoint, hours []weatherHourPoint, now time.Time, loc *time.Location) {
	a.State = "clear"
	a.EndsAt = timePtr(until)
	a.Detail = "Clear until " + boatClock(until, loc)
	checked := false
	for _, h := range hours {
		checked = checked || h.PrecipitationChancePct >= 0 && !h.Time.After(until) && h.Time.Add(time.Hour).After(until)
	}
	switch {
	case later == nil && !checked:
		a.Detail += ", no forecast after that"
	case later == nil:
	case !later.Time.After(until):
		a.Detail += fmt.Sprintf(", then %.0f%% chance", later.PrecipitationChancePct)
	default:
		a.Detail += ", " + rainChanceWords(*later, now, loc)
	}
}

// composeRain is the answer for one moment at the boat.
func composeRain(in rainAnswerInput) rainAnswer {
	now, loc, r := in.Now, in.Zone, in.Radar
	hours := rainHoursAhead(in.Bundle, now)
	nc, hasNowcast := rainNowcastAt(in.Bundle, now)
	startsIn := func(h weatherHourPoint) bool { return h.Time.After(now) }

	if r != nil && r.LevelNow > 0 {
		a := rainAnswer{State: "raining", Level: r.LevelNow, Source: "radar", Headline: "Raining"}
		a.Detail = rainWords(r.LevelNow, r)
		var stop, until time.Time
		switch {
		case hasNowcast && nc.wet(0):
			if s, ok := nc.stop(); ok {
				stop, a.Source = ceilToStep(s.UTC(), 5*time.Minute), "nowcast"
			} else {
				until = rainFloor5(nc.wetUntil())
			}
		case r.StopAt != nil:
			stop = ceilToStep(r.StopAt.UTC(), 5*time.Minute)
		case r.WetUntil != nil:
			until = rainFloor5(*r.WetUntil)
		}
		switch {
		case stop.After(now):
			a.Headline = "Rain until " + boatClock(stop, loc)
			a.EndsAt = timePtr(stop)
		case until.After(now):
			a.Detail = rainLevelWords[r.LevelNow] + ", until at least " + boatClock(until, loc)
		}
		return a
	}

	coming := func(a rainAnswer, start time.Time, level int) rainAnswer {
		a.State, a.Level, a.Detail = "coming", level, rainWords(level, r)
		a.StartsAt = timePtr(start)
		if start.After(now) {
			a.Headline = "Rain from " + boatClock(start, loc)
		} else {
			a.Headline = "Rain expected now"
		}
		return a
	}

	tracked := r != nil && r.Holds && r.BoatKnown
	if hasNowcast {
		a := rainAnswer{Source: "nowcast"}
		for i := range nc.points {
			if !nc.wet(i) {
				continue
			}
			if i == 0 {
				a = coming(a, rainFloor5(now), nc.level(0))
				a.Detail = rainLevelWords[a.Level]
				return a
			}
			return coming(a, rainRound5(nc.points[i].Time), nc.level(i))
		}
		// A nowcast that runs out early says nothing of what the track has next.
		if tracked && r.StartAt != nil && !r.StartAt.Before(nc.end) {
			return coming(rainAnswer{Source: "track"}, rainFloor5(*r.StartAt), r.StartLevel)
		}
		a.Headline = rainDryHeadline(r)
		unread := func(h weatherHourPoint) bool { return h.Time.Add(time.Hour).After(nc.end) }
		rainClear(&a, rainFloor5(nc.end), rainFirstChance(hours, unread), hours, now, loc)
		return a
	}

	if r != nil {
		if tracked && r.StartAt != nil {
			return coming(rainAnswer{Source: "track"}, rainFloor5(*r.StartAt), r.StartLevel)
		}
		a := rainAnswer{Headline: rainDryHeadline(r)}
		horizon := rainFloor5(r.Horizon)
		if (tracked || (r.Shower == nil && r.ClearNm >= rainClearWithoutNm)) && horizon.After(now) {
			if h := rainFirstChance(hours, func(h weatherHourPoint) bool { return !h.Time.After(now) }); h != nil {
				a.State, a.Source, a.Detail = "chance", "hourly", rainChanceWords(*h, now, loc)
				return a
			}
			a.Source = "radar"
			if tracked {
				a.Source = "track"
			}
			rainClear(&a, horizon, rainFirstChance(hours, startsIn), hours, now, loc)
			return a
		}
		untimed := "Not moving steadily"
		switch {
		// A track that holds is cut this short only by the edge of the cover.
		case r.Shower == nil || tracked:
			untimed = "Radar covers only part of this area"
		case r.Holds:
			untimed = "No boat speed or course"
		}
		if h := rainFirstChance(hours, func(weatherHourPoint) bool { return true }); h != nil {
			a.State, a.Source, a.Detail = "chance", "hourly", rainChanceWords(*h, now, loc)
			// The shower named could come before that hour.
			if r.Shower != nil && h.Time.After(now) {
				a.Detail = untimed + ", " + a.Detail
			}
			return a
		}
		a.State, a.Source, a.Detail = "unknown", "radar", untimed
		if r.Shower != nil && r.Holds && !r.BoatKnown {
			a.Detail += ", so no arrival time"
		}
		return a
	}

	return composeRainFromForecast(in, hours)
}

// composeRainFromForecast is the answer with no usable radar and no nowcast:
// the hourly chance, then the daily one.
func composeRainFromForecast(in rainAnswerInput, hours []weatherHourPoint) rainAnswer {
	now, loc := in.Now, in.Zone
	unknown := func(why string) rainAnswer {
		return rainAnswer{State: "unknown", Source: "none", Headline: "Rain forecast unavailable", Detail: why}
	}
	if in.ForecastProblem != "" {
		return unknown(in.ForecastProblem)
	}
	if h := rainFirstChance(hours, func(weatherHourPoint) bool { return true }); h != nil {
		a := rainAnswer{State: "chance", Source: "hourly", Headline: "Rain likely now",
			Detail: fmt.Sprintf("%.0f%% chance", h.PrecipitationChancePct)}
		if h.Time.After(now) {
			a.Headline = "Rain likely from " + rainHourLabel(h.Time, now, loc)
			a.StartsAt = timePtr(h.Time)
		}
		return a
	}
	known := false
	for _, h := range hours {
		known = known || h.PrecipitationChancePct >= 0
	}
	switch {
	case !known:
		return unknown("The forecast has no rain data")
	case !rainHoursComplete(hours, now):
		return unknown("The forecast is missing some hours")
	}

	a := rainAnswer{State: "clear", Source: "hourly", Headline: "Rain unlikely", Detail: "For the next 24 hours"}
	byDay := map[string]float64{}
	for _, d := range in.Bundle.Days {
		byDay[boatDay(d.Start, loc)] = d.PrecipitationChancePct
	}
	all := true
	today := now.In(loc)
	for i := 1; i <= rainForecastDays; i++ {
		day := today.AddDate(0, 0, i)
		pct, held := byDay[boatDay(day, loc)]
		switch {
		case !held || pct < 0:
			all = false
		case pct >= rainChancePct:
			a.Detail = fmt.Sprintf("For 24 hours, then %.0f%% chance %s", pct, day.Weekday())
			return a
		}
	}
	if all {
		a.Detail = fmt.Sprintf("For the next %d days", rainForecastDays)
	}
	return a
}

type rainBarPoint struct {
	Time      time.Time `json:"time"`
	ChancePct float64   `json:"chance_pct"`
	MMPerH    float64   `json:"mm_per_h"`
	Level     int       `json:"level"`
}

type rainBars struct {
	StepMinutes int            `json:"step_minutes"`
	Points      []rainBarPoint `json:"points"`
}

// buildRainBars is the coming hour's bars: the points the words were read from,
// when there is rain in them. chance_pct keeps the provider's -1 for "not
// supplied".
func buildRainBars(now time.Time, b weatherForecastBundle) *rainBars {
	nc, ok := rainNowcastAt(b, now)
	if !ok {
		return nil
	}
	out := &rainBars{StepMinutes: int(nc.step / time.Minute)}
	rain := false
	for _, p := range nc.points {
		level := rainLevelOfRate(p.PrecipitationMMPerH)
		rain = rain || level > 0
		out.Points = append(out.Points, rainBarPoint{p.Time.UTC(), p.PrecipitationChancePct, p.PrecipitationMMPerH, level})
	}
	if !rain {
		return nil
	}
	return out
}
