package main

import (
	"math"
	"time"
)

// The Floorplan tile's built-in readings (ADR 0322 §7). The feeds behind the
// tiles that show these figures are aged as a whole, so a live sibling hides a
// dead sensor. Here each value carries the age of the very leaf it came from,
// measured against the server's clock, never navigation.datetime, which stops
// when the GPS does.
//
// They ride the gauge-values values and ages maps under reserved keys. They are
// not SignalK or derived paths: nothing else can bind or alarm on them.

const floorplanBuiltinPrefix = "builtin:"

// floorplanBuiltinsInUse lists the built-ins some floorplan on some page shows.
func floorplanBuiltinsInUse() map[string]bool {
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()
	used := map[string]bool{}
	for _, page := range dashboardPagesState {
		for _, w := range page.Widgets {
			if w.Floorplan == nil {
				continue
			}
			for _, r := range w.Floorplan.Readings {
				if r.Kind == floorplanReadingBuiltin {
					used[r.Builtin] = true
				}
			}
		}
	}
	return used
}

func addFloorplanBuiltins(values map[string]any, ages map[string]float64, t telemetryReader, now time.Time) {
	used := floorplanBuiltinsInUse()
	if len(used) == 0 {
		return
	}
	// set records a reading; missing is null with the unknown age.
	set := func(key string, value float64, age time.Duration, known bool) {
		values[floorplanBuiltinPrefix+key] = value
		ages[floorplanBuiltinPrefix+key] = telemetryAgeSeconds(age, known)
	}
	missing := func(keys ...string) {
		for _, key := range keys {
			values[floorplanBuiltinPrefix+key] = nil
			ages[floorplanBuiltinPrefix+key] = -1
		}
	}
	// number records a path's reading, refusing a negative one.
	number := func(key, path string) {
		if n, ok := t.Number(path); ok && n.Value >= 0 {
			set(key, n.Value, n.Age, n.AgeKnown)
			return
		}
		missing(key)
	}

	if used["house-bank"] {
		addFloorplanHouseBank(t, set, missing)
	}
	if used["dc-load"] {
		// The first source the boat publishes, as the electrical state picks
		// it; a stale or faulty one is never swapped for the next.
		source := dcLoadPowerPaths[0]
		for _, path := range dcLoadPowerPaths {
			if _, ok := t.Number(path); ok {
				source = path
				break
			}
		}
		number("dc-load.power", source)
	}
	if used["solar"] {
		addFloorplanSolar(t, now, set, missing)
	}
	if used["true-wind"] {
		number("true-wind.speed", "environment.wind.speedTrue")
		if n, ok := t.Number("environment.wind.directionTrue"); ok {
			radians := normalizeDegrees(windDirectionDegrees(n.Value)) * math.Pi / 180
			set("true-wind.direction", radians, n.Age, n.AgeKnown)
		} else {
			missing("true-wind.direction")
		}
	}
	if used["pressure"] {
		sample := t.Sample(outsidePressurePath)
		if value, ok := numericTelemetryValue(sample.Value); sample.Present && ok {
			set("pressure", value, sample.Age, sample.AgeKnown)
		} else {
			missing("pressure")
		}
	}
	if used["depth"] {
		// What the Depth tile shows.
		number("depth", "environment.depth.belowTransducer")
	}
	if used["anchor"] {
		addFloorplanAnchor(t, set, missing)
	}
}

type floorplanSet func(key string, value float64, age time.Duration, known bool)

func addFloorplanHouseBank(t telemetryReader, set floorplanSet, missing func(...string)) {
	vessel, err := loadVesselView(getEnv("SETTINGS_FILE", "../settings.yaml"))
	noteVesselRead("floorplan house bank", err, "floorplan tile: could not read the vessel roles: %v")
	path := vessel.houseBankSocPath()
	if err == nil && path != "" {
		sample := t.Sample(path)
		if soc, ok := numericTelemetryValue(sample.Value); sample.Present && ok && soc >= 0 {
			// A ratio, read the way the Battery tile reads it: a figure over 1
			// is a percentage.
			if soc > 1 {
				soc = math.Min(soc/100, 1)
			}
			set("house-bank.soc", soc, sample.Age, sample.AgeKnown)
			return
		}
	}
	missing("house-bank.soc")
}

// addFloorplanSolar is the Solar tile's Now figure: the Victron total, else the
// sum of the controllers. silent counts the controllers that have stopped
// reporting. Their frozen watts stay out of the sum, unless every one that
// gives a figure is silent: then the sum is as old as its oldest part.
func addFloorplanSolar(t telemetryReader, now time.Time, set floorplanSet, missing func(...string)) {
	ids := t.Children("electrical.solar")
	var live, frozen solarSum
	silent := 0
	for _, id := range ids {
		watts, age, known, hasPower := floorplanController(t, now, "electrical.solar."+id)
		// No timestamp is no evidence of silence.
		quiet := known && age.Seconds() > telemetryFreshAfterSeconds
		if quiet {
			silent++
		}
		if !hasPower {
			continue
		}
		if quiet {
			frozen.add(watts, age, known)
		} else {
			live.add(watts, age, known)
		}
	}

	sum := live
	if sum.count == 0 {
		sum = frozen
	}
	if total, ok := t.Number("electrical.venus.totalPanelPower"); ok && total.Value >= 0 {
		set("solar.power", total.Value, total.Age, total.AgeKnown)
	} else if sum.count > 0 {
		set("solar.power", sum.watts, sum.oldest, !sum.ageMissing)
	} else {
		missing("solar.power")
	}

	if len(ids) == 0 {
		missing("solar.silent")
		return
	}
	set("solar.silent", float64(silent), 0, true)
}

type solarSum struct {
	watts      float64
	oldest     time.Duration
	ageMissing bool
	count      int
}

func (s *solarSum) add(watts float64, age time.Duration, known bool) {
	s.watts += watts
	s.oldest = max(s.oldest, age)
	s.ageMissing = s.ageMissing || !known
	s.count++
}

// floorplanController reads one controller's power and that reading's age. One
// that gives no power is aged by its yield, else by its newest leaf.
func floorplanController(t telemetryReader, now time.Time, prefix string) (watts float64, age time.Duration, known, hasPower bool) {
	for _, path := range solarPowerPaths(prefix) {
		if n, ok := t.Number(path); ok {
			if n.Value >= 0 {
				return n.Value, n.Age, n.AgeKnown, true
			}
			break
		}
	}
	if n, ok := t.Number(prefix + ".yieldToday"); ok {
		return 0, n.Age, n.AgeKnown, false
	}
	stamp, ok := t.Timestamp(prefix)
	age, known = telemetryAge(stamp, ok, time.Time{}, now)
	return 0, age, known, false
}

// addFloorplanAnchor gives the watch and the distance out from it. All three
// carry the age of navigation.position.
func addFloorplanAnchor(t telemetryReader, set floorplanSet, missing func(...string)) {
	watch, anchored, loadErr := currentAnchorWatch()
	if !anchored && loadErr != "" {
		// A watch that couldn't be read is not "not anchored".
		missing("anchor.set", "anchor.radius", "anchor.distance")
		return
	}
	position, hasPosition := t.Position()
	known := position.AgeKnown
	if !anchored {
		set("anchor.set", 0, position.Age, known)
		missing("anchor.radius", "anchor.distance")
		return
	}
	set("anchor.set", 1, position.Age, known)
	set("anchor.radius", watch.RadiusMeters, position.Age, known)
	if !hasPosition || gnssPositionCritical() || !hasUsableVesselPosition(position.Latitude, position.Longitude) {
		missing("anchor.distance")
		return
	}
	set("anchor.distance", haversineMeters(watch.Lat, watch.Lon, position.Latitude, position.Longitude), position.Age, known)
}
