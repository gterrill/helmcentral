package main

import (
	"encoding/json"
	"testing"
	"time"
)

// Boat time is UTC+10: 03:12Z is 1.12 PM, 2 January.
var rainZone = time.FixedZone("AEST", 10*3600)
var rainNow = time.Date(2027, 1, 2, 3, 12, 0, 0, time.UTC)

func rainAt(hh, mm int) time.Time { return time.Date(2027, 1, 2, hh, mm, 0, 0, time.UTC) }

func rainAtPtr(hh, mm int) *time.Time { t := rainAt(hh, mm); return &t }

// rainHours is 30 hours from 03:00Z, all at 10 % except those given, keyed by
// hours after 03:00Z. A -1 is an hour with no figure.
func rainHours(chances map[int]float64) []weatherHourPoint {
	var out []weatherHourPoint
	for i := 0; i < 30; i++ {
		pct := 10.0
		if v, ok := chances[i]; ok {
			pct = v
		}
		out = append(out, weatherHourPoint{Time: rainAt(3, 0).Add(time.Duration(i) * time.Hour), PrecipitationChancePct: pct})
	}
	return out
}

func rainDays(chances ...float64) []weatherDayPoint {
	var out []weatherDayPoint
	for i, pct := range chances {
		out = append(out, weatherDayPoint{Start: time.Date(2027, 1, 2+i, 0, 0, 0, 0, rainZone), PrecipitationChancePct: pct})
	}
	return out
}

// rainMinutes is a nowcast from 03:12Z of n one-minute points, wet in [from, to).
func rainMinutes(n, from, to int, mm float64) weatherForecastBundle {
	b := weatherForecastBundle{NextHourSource: "nowcast", Hourly: rainHours(nil)}
	for i := range n {
		p := weatherNextHourPoint{Time: rainNow.Add(time.Duration(i) * time.Minute), PrecipitationChancePct: 5}
		if i >= from && i < to {
			p.PrecipitationChancePct, p.PrecipitationMMPerH = 80, mm
		}
		b.NextHour = append(b.NextHour, p)
	}
	return b
}

func dryRadar() *rainReading {
	return &rainReading{Holds: true, BoatKnown: true, Horizon: rainAt(3, 40), ClearNm: 60, RainFromDeg: 225, RainKts: 18.2}
}

func wetRadar() *rainReading {
	r := dryRadar()
	r.LevelNow = 1
	return r
}

func TestComposeRain(t *testing.T) {
	shower := &rainShower{Nm: 19, Deg: 135}
	hourly := func(chances map[int]float64) weatherForecastBundle {
		return weatherForecastBundle{Hourly: rainHours(chances), Days: rainDays(10, 10, 10, 10, 10, 10, 10)}
	}
	cases := []struct {
		name     string
		radar    *rainReading
		bundle   weatherForecastBundle
		problem  string
		headline string
		detail   string
		state    string
		source   string
		level    int
		starts   *time.Time
		ends     *time.Time
	}{
		{
			name: "radar wet, track stop", radar: func() *rainReading { r := wetRadar(); r.StopAt = rainAtPtr(3, 38); return r }(),
			bundle: hourly(nil), headline: "Rain until 1.40 PM", detail: "Light, from the SW at 18 kt",
			state: "raining", source: "radar", level: 1, ends: rainAtPtr(3, 40),
		},
		{
			name: "radar wet overrides a dry nowcast, which gives no stop", radar: func() *rainReading { r := wetRadar(); r.StopAt = rainAtPtr(3, 30); return r }(),
			bundle: rainMinutes(60, 0, 0, 0), headline: "Rain until 1.30 PM", detail: "Light, from the SW at 18 kt",
			state: "raining", source: "radar", level: 1, ends: rainAtPtr(3, 30),
		},
		{
			name: "radar wet, stop from a wet nowcast", radar: func() *rainReading { r := wetRadar(); r.StopAt = rainAtPtr(3, 30); return r }(),
			bundle: rainMinutes(60, 0, 8, 1), headline: "Rain until 1.20 PM", detail: "Light, from the SW at 18 kt",
			state: "raining", source: "nowcast", level: 1, ends: rainAtPtr(3, 20),
		},
		{
			name: "radar wet, nowcast wet all the way", radar: func() *rainReading { r := wetRadar(); r.StopAt = rainAtPtr(3, 30); return r }(),
			bundle: rainMinutes(28, 0, 28, 1), headline: "Raining", detail: "Light, until at least 1.40 PM",
			state: "raining", source: "radar", level: 1,
		},
		{
			name: "radar wet, wet to the horizon", radar: func() *rainReading { r := wetRadar(); r.LevelNow = 3; r.WetUntil = rainAtPtr(3, 40); return r }(),
			bundle: hourly(nil), headline: "Raining", detail: "Heavy, until at least 1.40 PM",
			state: "raining", source: "radar", level: 3,
		},
		{
			name: "radar wet, no track", radar: &rainReading{LevelNow: 2, Horizon: rainAt(3, 40)},
			bundle: hourly(nil), headline: "Raining", detail: "Moderate",
			state: "raining", source: "radar", level: 2,
		},
		{
			name: "radar dry with a wet nowcast: the forecast stands", radar: dryRadar(),
			bundle: rainMinutes(60, 13, 40, 1), headline: "Rain from 1.25 PM", detail: "Light, from the SW at 18 kt",
			state: "coming", source: "nowcast", level: 1, starts: rainAtPtr(3, 25),
		},
		{
			name: "nowcast wet now, radar dry", radar: dryRadar(),
			bundle: rainMinutes(60, 0, 20, 3), headline: "Rain expected now", detail: "Moderate",
			state: "coming", source: "nowcast", level: 2, starts: rainAtPtr(3, 10),
		},
		{
			name: "dry nowcast covering ten more minutes claims only ten", radar: dryRadar(),
			bundle: rainMinutes(10, 0, 0, 0), headline: "No rain within 60 nm", detail: "Clear until 1.20 PM",
			state: "clear", source: "nowcast", ends: rainAtPtr(3, 20),
		},
		{
			name: "rain on the track after a short dry nowcast ends", radar: func() *rainReading { r := dryRadar(); r.StartAt, r.StartLevel = rainAtPtr(3, 27), 1; return r }(),
			bundle: rainMinutes(10, 0, 0, 0), headline: "Rain from 1.25 PM", detail: "Light, from the SW at 18 kt",
			state: "coming", source: "track", level: 1, starts: rainAtPtr(3, 25),
		},
		{
			name: "a dry nowcast outranks the track while it lasts", radar: func() *rainReading { r := dryRadar(); r.StartAt, r.StartLevel = rainAtPtr(3, 18), 1; return r }(),
			bundle: rainMinutes(10, 0, 0, 0), headline: "No rain within 60 nm", detail: "Clear until 1.20 PM",
			state: "clear", source: "nowcast", ends: rainAtPtr(3, 20),
		},
		{
			name: "a short dry nowcast leaves the rest of this hour's chance", radar: dryRadar(),
			bundle: func() weatherForecastBundle {
				b := rainMinutes(10, 0, 0, 0)
				b.Hourly = rainHours(map[int]float64{0: 80})
				return b
			}(),
			headline: "No rain within 60 nm", detail: "Clear until 1.20 PM, then 80% chance",
			state: "clear", source: "nowcast", ends: rainAtPtr(3, 20),
		},
		{
			name: "a steady track that soon leaves radar cover", radar: func() *rainReading { r := dryRadar(); r.Shower, r.Horizon = shower, rainAt(3, 14); return r }(),
			bundle: hourly(nil), headline: "Rain 19 nm SE", detail: "Radar covers only part of this area",
			state: "unknown", source: "radar",
		},
		{
			name: "track arrival", radar: func() *rainReading {
				r := dryRadar()
				r.StartAt, r.StartLevel, r.Shower = rainAtPtr(3, 27), 1, shower
				return r
			}(),
			bundle: hourly(nil), headline: "Rain from 1.25 PM", detail: "Light, from the SW at 18 kt",
			state: "coming", source: "track", level: 1, starts: rainAtPtr(3, 25),
		},
		{
			name: "track clear with a shower about", radar: func() *rainReading { r := dryRadar(); r.Shower = shower; return r }(),
			bundle: hourly(nil), headline: "Rain 19 nm SE", detail: "Clear until 1.40 PM",
			state: "clear", source: "track", ends: rainAtPtr(3, 40),
		},
		{
			name: "track clear, later chance", radar: func() *rainReading { r := dryRadar(); r.Shower = shower; return r }(),
			bundle: hourly(map[int]float64{2: 60}), headline: "Rain 19 nm SE", detail: "Clear until 1.40 PM, 60% chance from 3 PM",
			state: "clear", source: "track", ends: rainAtPtr(3, 40),
		},
		{
			name: "track clear, chance in the hour that holds the horizon", radar: func() *rainReading { r := dryRadar(); r.Horizon = rainAt(4, 5); return r }(),
			bundle: hourly(map[int]float64{1: 60}), headline: "No rain within 60 nm", detail: "Clear until 2.05 PM, then 60% chance",
			state: "clear", source: "track", ends: rainAtPtr(4, 5),
		},
		{
			name: "a chance this hour means no clear claim", radar: dryRadar(),
			bundle: hourly(map[int]float64{0: 60}), headline: "No rain within 60 nm", detail: "60% chance of rain now",
			state: "chance", source: "hourly",
		},
		{
			name: "no shower in reach is clear without a track", radar: &rainReading{Horizon: rainAt(3, 40), ClearNm: 60},
			bundle: hourly(nil), headline: "No rain within 60 nm", detail: "Clear until 1.40 PM",
			state: "clear", source: "radar", ends: rainAtPtr(3, 40),
		},
		{
			name: "no track, nothing else", radar: &rainReading{Horizon: rainAt(3, 40), ClearNm: 60, Shower: shower, BoatKnown: true},
			bundle: hourly(nil), headline: "Rain 19 nm SE", detail: "Not moving steadily",
			state: "unknown", source: "radar",
		},
		{
			name: "no track, later chance", radar: &rainReading{Horizon: rainAt(3, 40), ClearNm: 60, Shower: shower},
			bundle: hourly(map[int]float64{2: 60}), headline: "Rain 19 nm SE", detail: "Not moving steadily, 60% chance from 3 PM",
			state: "chance", source: "hourly",
		},
		{
			name: "no track, chance now", radar: &rainReading{Horizon: rainAt(3, 40), ClearNm: 60, Shower: shower},
			bundle: hourly(map[int]float64{0: 60}), headline: "Rain 19 nm SE", detail: "60% chance of rain now",
			state: "chance", source: "hourly",
		},
		{
			name: "no boat course, later chance", radar: func() *rainReading { r := dryRadar(); r.BoatKnown, r.Shower = false, shower; return r }(),
			bundle: hourly(map[int]float64{2: 60}), headline: "Rain 19 nm SE", detail: "No boat speed or course, 60% chance from 3 PM",
			state: "chance", source: "hourly",
		},
		{
			name: "no boat course", radar: func() *rainReading { r := dryRadar(); r.BoatKnown, r.Shower = false, shower; return r }(),
			bundle: hourly(nil), headline: "Rain 19 nm SE", detail: "No boat speed or course, so no arrival time",
			state: "unknown", source: "radar",
		},
		{
			name: "no radar, chance later", bundle: hourly(map[int]float64{2: 60}),
			headline: "Rain likely from 3 PM", detail: "60% chance", state: "chance", source: "hourly", starts: rainAtPtr(5, 0),
		},
		{
			name: "no radar, chance now", bundle: hourly(map[int]float64{0: 45}),
			headline: "Rain likely now", detail: "45% chance", state: "chance", source: "hourly",
		},
		{
			name: "an hourly-sourced next hour never gives minutes",
			bundle: func() weatherForecastBundle {
				b := rainMinutes(60, 13, 40, 1)
				b.NextHourSource = "hourly"
				return b
			}(),
			headline: "Rain unlikely", detail: "For the next 24 hours", state: "clear", source: "hourly",
		},
		{
			name: "no radar, dry for the week", bundle: hourly(nil),
			headline: "Rain unlikely", detail: "For the next 6 days", state: "clear", source: "hourly",
		},
		{
			name: "no radar, a day later on", bundle: weatherForecastBundle{Hourly: rainHours(nil), Days: rainDays(10, 10, 10, 60, 10, 10, 10)},
			headline: "Rain unlikely", detail: "For 24 hours, then 60% chance Tuesday", state: "clear", source: "hourly",
		},
		{
			name: "a day without data is not dry", bundle: weatherForecastBundle{Hourly: rainHours(nil), Days: rainDays(10, 10, -1, 10, 10, 10, 10)},
			headline: "Rain unlikely", detail: "For the next 24 hours", state: "clear", source: "hourly",
		},
		{
			name: "an hour without data is not dry", bundle: hourly(map[int]float64{5: -1}),
			headline: "Rain forecast unavailable", detail: "The forecast is missing some hours", state: "unknown", source: "none",
		},
		{
			name: "no rain data at all", bundle: weatherForecastBundle{},
			headline: "Rain forecast unavailable", detail: "The forecast has no rain data", state: "unknown", source: "none",
		},
		{
			name: "forecast failed", problem: "The forecast couldn't be fetched",
			headline: "Rain forecast unavailable", detail: "The forecast couldn't be fetched", state: "unknown", source: "none",
		},
		{
			name: "track clear, forecast failed", radar: dryRadar(), problem: "The forecast couldn't be fetched",
			headline: "No rain within 60 nm", detail: "Clear until 1.40 PM, no forecast after that",
			state: "clear", source: "track", ends: rainAtPtr(3, 40),
		},
		{
			name: "clear without a track, forecast failed", radar: &rainReading{Horizon: rainAt(3, 40), ClearNm: 60},
			problem:  "The forecast couldn't be fetched",
			headline: "No rain within 60 nm", detail: "Clear until 1.40 PM, no forecast after that",
			state: "clear", source: "radar", ends: rainAtPtr(3, 40),
		},
		{
			name: "track clear, an empty forecast", radar: dryRadar(),
			headline: "No rain within 60 nm", detail: "Clear until 1.40 PM, no forecast after that",
			state: "clear", source: "track", ends: rainAtPtr(3, 40),
		},
		{
			name: "nowcast clear, hours with no figures", radar: dryRadar(),
			bundle: func() weatherForecastBundle {
				b := rainMinutes(10, 0, 0, 0)
				for i := range b.Hourly {
					b.Hourly[i].PrecipitationChancePct = -1
				}
				return b
			}(),
			headline: "No rain within 60 nm", detail: "Clear until 1.20 PM, no forecast after that",
			state: "clear", source: "nowcast", ends: rainAtPtr(3, 20),
		},
		{
			name: "track clear, only a far off hour has a figure", radar: dryRadar(), bundle: weatherForecastBundle{Hourly: rainHoursFrom(rainHours(nil), 9)},
			headline: "No rain within 60 nm", detail: "Clear until 1.40 PM, no forecast after that",
			state: "clear", source: "track", ends: rainAtPtr(3, 40),
		},
		{
			name: "the nowcast ends dry too soon to call it a stop", bundle: rainMinutes(10, 0, 3, 1),
			radar:    func() *rainReading { r := wetRadar(); r.StopAt = rainAtPtr(3, 30); return r }(),
			headline: "Raining", detail: "Light, until at least 1.15 PM", state: "raining", source: "radar", level: 1,
		},
		{
			name: "radar wet, a two minute gap in the nowcast is not a stop", radar: wetRadar(),
			bundle: func() weatherForecastBundle {
				b := rainMinutes(28, 0, 28, 1)
				b.NextHour[10].PrecipitationMMPerH, b.NextHour[11].PrecipitationMMPerH = 0, 0
				return b
			}(),
			headline: "Raining", detail: "Light, until at least 1.40 PM",
			state: "raining", source: "radar", level: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := composeRain(rainAnswerInput{Now: rainNow, Zone: rainZone, Radar: tc.radar, Bundle: tc.bundle, ForecastProblem: tc.problem})
			if got.Headline != tc.headline || got.Detail != tc.detail {
				t.Errorf("%q / %q, want %q / %q", got.Headline, got.Detail, tc.headline, tc.detail)
			}
			if got.State != tc.state || got.Source != tc.source || got.Level != tc.level {
				t.Errorf("state %s source %s level %d, want %s %s %d", got.State, got.Source, got.Level, tc.state, tc.source, tc.level)
			}
			same := func(a, b *time.Time) bool { return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b)) }
			if !same(got.StartsAt, tc.starts) || !same(got.EndsAt, tc.ends) {
				t.Errorf("starts %v ends %v, want %v %v", got.StartsAt, got.EndsAt, tc.starts, tc.ends)
			}
		})
	}
}

// rainHoursFrom is hours with no figures before the nth.
func rainHoursFrom(hours []weatherHourPoint, n int) []weatherHourPoint {
	for i := 0; i < n; i++ {
		hours[i].PrecipitationChancePct = -1
	}
	return hours
}

func TestRainNowcastStop(t *testing.T) {
	gap := rainMinutes(28, 0, 28, 1)
	gap.NextHour[10].PrecipitationMMPerH, gap.NextHour[11].PrecipitationMMPerH = 0, 0
	// 15-minute points from 03:00Z, wet then dry for the last two.
	quarters := weatherForecastBundle{NextHourSource: "nowcast"}
	for i, mm := range []float64{1, 1, 0, 0} {
		quarters.NextHour = append(quarters.NextHour, weatherNextHourPoint{Time: rainAt(3, 15*i), PrecipitationMMPerH: mm})
	}
	for _, tc := range []struct {
		name      string
		bundle    weatherForecastBundle
		stop      *time.Time
		wetAtLast time.Time
	}{
		{"two dry minutes", gap, nil, rainAt(3, 40)},
		{"ten dry minutes", rainMinutes(30, 0, 20, 1), rainAtPtr(3, 32), rainAt(3, 32)},
		{"nine dry minutes at the end", rainMinutes(29, 0, 20, 1), nil, rainAt(3, 32)},
		{"15-minute points", quarters, rainAtPtr(3, 30), rainAt(3, 30)},
	} {
		nc, ok := rainNowcastAt(tc.bundle, rainNow)
		if !ok {
			t.Fatalf("%s: no nowcast", tc.name)
		}
		at, stops := nc.stop()
		if stops != (tc.stop != nil) || (stops && !at.Equal(*tc.stop)) {
			t.Errorf("%s: stop %v %v, want %v", tc.name, at, stops, tc.stop)
		}
		if got := nc.wetUntil(); !got.Equal(tc.wetAtLast) {
			t.Errorf("%s: wet until %v, want %v", tc.name, got, tc.wetAtLast)
		}
	}
}

func TestRainBarsOnlyForARealNowcastWithRain(t *testing.T) {
	wet := rainMinutes(90, 13, 40, 1.2)
	bars := buildRainBars(rainNow, wet)
	if bars == nil || bars.StepMinutes != 1 || len(bars.Points) != 60 {
		t.Fatalf("%+v", bars)
	}
	if p := bars.Points[13]; p.MMPerH != 1.2 || p.ChancePct != 80 || !p.Time.Equal(rainNow.Add(13*time.Minute)) {
		t.Errorf("%+v", p)
	}
	hourly := wet
	hourly.NextHourSource = "hourly"
	dry := rainMinutes(60, 0, 0, 0)
	for i := range dry.NextHour {
		dry.NextHour[i].PrecipitationChancePct = 0
	}
	for name, b := range map[string]weatherForecastBundle{"hourly": hourly, "dry": dry, "none": {}} {
		if got := buildRainBars(rainNow, b); got != nil {
			t.Errorf("%s: bars %+v", name, got)
		}
	}
}

// The bars sit under the words, so they stop where the words stop reading.
func TestRainBars_OnlyThePointsTheWordsCameFrom(t *testing.T) {
	gap := rainMinutes(60, 13, 40, 1.2)
	gap.NextHour = append(gap.NextHour[:20:20], gap.NextHour[30:]...)
	if bars := buildRainBars(rainNow, gap); bars == nil || len(bars.Points) != 20 {
		t.Errorf("bars drawn past a gap: %+v", bars)
	}
	beyond := rainMinutes(60, 30, 40, 1.2)
	beyond.NextHour = append(beyond.NextHour[:20:20], beyond.NextHour[30:]...)
	if bars := buildRainBars(rainNow, beyond); bars != nil {
		t.Errorf("only rain past the gap: %+v", bars)
	}
	later := rainMinutes(60, 13, 40, 1.2)
	later.NextHour = later.NextHour[5:]
	if bars := buildRainBars(rainNow, later); bars != nil {
		t.Errorf("a nowcast that does not cover now: %+v", bars)
	}
}

func TestRainBars_EachCarriesItsLevel(t *testing.T) {
	b := rainMinutes(10, 1, 4, 1)
	b.NextHour[2].PrecipitationMMPerH = 2.5
	b.NextHour[3].PrecipitationMMPerH = 7.6
	data, err := json.Marshal(buildRainBars(rainNow, b))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Points []struct {
			Level *int `json:"level"`
		} `json:"points"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{0, 1, 2, 3, 0} {
		if len(got.Points) <= i || got.Points[i].Level == nil || *got.Points[i].Level != want {
			t.Fatalf("point %d: want level %d in %s", i, want, data)
		}
	}
}

// With no shower to time, "not moving steadily" would describe rain that is not
// there: what stops a promise is how little water the radar covers.
func TestComposeRain_LittleCoverAndNoShower(t *testing.T) {
	r := dryRadar()
	r.Holds, r.ClearNm = false, 10
	got := composeRain(rainAnswerInput{Now: rainNow, Zone: rainZone, Radar: r, Bundle: weatherForecastBundle{Hourly: rainHours(nil)}})
	if got.Headline != "No rain within 10 nm" || got.Detail != "Radar covers only part of this area" {
		t.Errorf("%+v", got)
	}
}

func TestRainBars_AChanceWithNoRainDrawsNothing(t *testing.T) {
	if got := buildRainBars(rainNow, rainMinutes(60, 0, 0, 0)); got != nil {
		t.Errorf("bars with no rain in them: %+v", got)
	}
}

// A look-ahead step already in the past would play after "Now" and read as a forecast.
func TestRainAheadTimes(t *testing.T) {
	p := rainAt(3, 0)
	for _, tc := range []struct {
		now  time.Time
		want []time.Time
	}{
		{rainAt(3, 2), []time.Time{rainAt(3, 10), rainAt(3, 20), rainAt(3, 30)}},
		{rainAt(3, 10), []time.Time{rainAt(3, 20), rainAt(3, 30)}},
		{rainAt(3, 24), []time.Time{rainAt(3, 30)}},
	} {
		got := rainAheadTimes(p, tc.now)
		if len(got) != len(tc.want) {
			t.Fatalf("at %v: %v", tc.now, got)
		}
		for i := range got {
			if !got[i].Equal(tc.want[i]) {
				t.Errorf("at %v: %v", tc.now, got)
			}
		}
	}
}
