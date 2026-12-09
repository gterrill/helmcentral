package main

import (
	"sort"
	"strings"
	"sync"
	"time"
)

/*
Values the host computes because nothing publishes them (ADR 0055).

Vessel fuel economy is the motivating case. SignalK's
propulsion.<id>.fuel.economy is per engine, so on a twin it reads roughly twice
the boat's actual distance per unit volume — range planned off one engine's
figure is out by however many engines are running.

Derived values are namespaced under a prefix of our own so they can never
shadow a path the vessel publishes, and they ride the existing gauge-values
stream, so every widget that can bind a path can bind one of these with no
widget code at all.

Host-side derivation is this repo's standing rule: a plugin returns raw
provider numbers and the host computes what is derived from them
(docs/developers/plugins.md).
*/

const derivedPathPrefix = "helmcentral."

// vesselFuelEconomyPath is distance per unit volume for the whole boat, in the
// same metres per cubic metre SignalK states per-engine economy in, so the
// existing fuelEconomy quantity converts it unchanged.
const vesselFuelEconomyPath = derivedPathPrefix + "propulsion.fuelEconomy"

/*
Fuel volume, time to empty and range at current burn (ADR 0084).

N2KView's main screen showed five tank quantities and a burn rate and left
range to the operator to work out in their head. These three paths do that
arithmetic host-side, the same way ADR 0055 derives fuel economy.

fuelVolumePath sums currentLevel × capacity over every tanks.fuel.<id> node
that publishes both; a tank with only a level (no known capacity) contributes
nothing, because multiplying a ratio by an unknown capacity is not a volume.
fuelTimeToEmptyPath and fuelRangeAtCurrentBurnPath both need volume and the
same total burn vesselFuelEconomy already sums, so they are absent under
exactly the same conditions that already make economy or volume absent:
stopped, not burning, or no tank contributing.
*/
const (
	fuelVolumePath             = derivedPathPrefix + "fuel.volume"
	fuelTimeToEmptyPath        = derivedPathPrefix + "fuel.timeToEmpty"
	fuelRangeAtCurrentBurnPath = derivedPathPrefix + "fuel.rangeAtCurrentBurn"
)

// derivedInputMaxAge is how old a derived fuel figure's oldest contributing
// input can be before the figure itself is reported as absent rather than
// merely aged (the frozen-burn-rate addendum to ADR 0084's plan). This is a
// stronger guarantee than the gauge-values staleness treatment (ADR 0083),
// which still shows the number with a badge: an alarm rule bound to one of
// these paths reads a derived value's Present field directly
// (derivedAwareAlarmReader), never seeing the UI's stale marker, so the value
// itself has to go absent or a rule could fire on arithmetic done against a
// source that stopped reporting a day ago. Must agree with the frontend's
// STALE_AFTER_SECONDS in lib/staleness.ts -- both exist to say "a SignalK
// source publishing every few seconds has been silent long enough that its
// last value is not a measurement of the present."
const derivedInputMaxAge = 120 * time.Second

// freshEnoughToPublish decides whether a derived figure's oldest
// contributing input is recent enough to publish a value at all. -1
// (unknown) counts as fresh: a source that has never carried a timestamp
// gives no evidence of staleness (ADR 0068), and treating "no evidence" as
// "too old" would blank a figure forever the first time it met an input with
// no timestamp of its own.
func freshEnoughToPublish(age float64) bool {
	return age < 0 || age <= derivedInputMaxAge.Seconds()
}

/*
Heavy-weather trends (ADR 0070, extended by ADR 0095).

These exist because both sources' advice is almost entirely about rates and
relationships, and an alarm rule compares one path against one number.
Deriving the figures here means the rule engine, its dwell and its
hysteresis all work unchanged.

pressureRate is the barometer's slope (Surviving the Storm's figure).
squashZoneIndex is the pattern that book says onboard instruments are worst
at spotting and that causes the most trouble: the wind climbing while the
barometer sits still. pressureChange12h, pressureChange24h, stormIndex and
severeThunderstormIndex are the Law of Storms ladder (R. J. Ellis,
worldstormcentral.co, rules-for-storms-and-gales page): the barometer's
tendency over a stated window, and two composite signatures built from it and
an absolute-pressure gate.
*/
const (
	pressureRatePath            = derivedPathPrefix + "environment.pressureRate"
	pressureChange3hPath        = derivedPathPrefix + "environment.pressureChange3h"
	squashZoneIndexPath         = derivedPathPrefix + "environment.squashZoneIndex"
	pressureChange12hPath       = derivedPathPrefix + "environment.pressureChange12h"
	pressureChange24hPath       = derivedPathPrefix + "environment.pressureChange24h"
	stormIndexPath              = derivedPathPrefix + "environment.stormIndex"
	severeThunderstormIndexPath = derivedPathPrefix + "environment.severeThunderstormIndex"
)

// SignalK paths these are derived from. Read through the snapshot rather than
// added to the vessel-state struct, since nothing else needs them there.
const (
	outsidePressurePath   = "environment.outside.pressure"
	windSpeedTruePath     = "environment.wind.speedTrue"
	windDirectionTruePath = "environment.wind.directionTrue"
)

// engineAwareAlarmReader wraps published so a switched-off engine's paths
// read the way the Engine Cluster tile shows them (EngineOff), and a rule
// bound to one agrees with the tile. Engine states are worked out at most
// once, on the first propulsion path asked for.
//
// A part that runs with its item (ADR 0314, PR 7b: an alternator beside its
// engine) reads the same way while that item is off, so the operator's own
// threshold and stale rules on its readings do not fire. Only the rules agree:
// gauge values know propulsion.<id> alone, so a tile still marks the part's
// reading stale while its item is off (PR 8 moves gauges to item + reading). Worked out once, on
// the first path outside propulsion; not when the item runs or its running
// can't be read.
func engineAwareAlarmReader(snapshot *signalKSnapshot, published alarmReader, now time.Time) alarmReader {
	engineStateOf := memoEngineStates(snapshot, now)
	var partsOff map[string]bool
	partsOffDone := false
	return func(path string) alarmSample {
		if id := propulsionEngineID(path); id != "" {
			if engineStateOf()[id].State == engineStateOff {
				return alarmSample{EngineOff: true}
			}
			return published(path)
		}
		if source, ok := sourceOfPath(path); ok {
			if !partsOffDone {
				partsOff, partsOffDone = partsOffFor(snapshot, now), true
			}
			if partsOff[source] {
				return alarmSample{EngineOff: true}
			}
		}
		return published(path)
	}
}

/*
Forecast wind and surf warning level (plan: fold the forecast warning into
the alarm system; ADR 0087).

The forecast-warnings WASM plugin (ADR 0019) already tells the host which
official met-service bulletins are active for the vessel's own zone; nothing
publishes that onto a path an alarm rule can bind, which is the same gap ADR
0055 and ADR 0070 exist to close for fuel economy and the barometer. These
two paths are that: a ranked wind level (0 none, 1 strong wind / small
craft / watch, 2 gale, 3 storm / hurricane) and a surf flag, fed by a
background fetcher (forecast_warnings_fetcher.go) that polls independently of
the SignalK stream, on its own ten-minute cadence, since a marine warning
bulletin changes far slower than the boat's live data.

Never 0/false by default, the same way squashZoneIndex above is absent
rather than 0 with no barometer history: these two are absent (nil) until a
fetch has actually landed, and absent again once the last one is older than
forecastWarningsMaxAge, even though the age itself is still reported past
that point so a staleness rule has something to watch climb. 0 (no warning
currently in force) is a real fetched result and reads as present, exactly
like squashZoneIndex's own 0.
*/
const (
	forecastWindWarningLevelPath = derivedPathPrefix + "environment.forecastWindWarningLevel"
	forecastSurfWarningPath      = derivedPathPrefix + "environment.forecastSurfWarning"
)

// derivedPathIDs is extended in its own var block below with the anomaly
// detectors' fixed paths (anomaly_detector.go's anomalyFixedPathIDs) --
// their per-configured-engine residual paths are dynamic (depend on
// vessel.engines) and so cannot live in this static list at all; see
// unitForAlarmPath's own fallback below for how a rule on one of those
// still resolves a unit.
var derivedPathIDs = append([]string{
	vesselFuelEconomyPath,
	pressureRatePath,
	pressureChange3hPath,
	squashZoneIndexPath,
	pressureChange12hPath,
	pressureChange24hPath,
	stormIndexPath,
	severeThunderstormIndexPath,
	fuelVolumePath,
	fuelTimeToEmptyPath,
	fuelRangeAtCurrentBurnPath,
	forecastWindWarningLevelPath,
	forecastSurfWarningPath,
}, anomalyFixedPathIDs...)

// Units each derived path reports in, so the path picker can preselect a
// quantity the same way it does from SignalK's own meta.
//
// squashZoneIndex is unitless: it is 1 or 0, and a rule binds it with
// "above 0.5". An empty unit is the honest answer rather than inventing one.
var derivedPathUnits = map[string]string{
	vesselFuelEconomyPath:        "m/m3",
	pressureRatePath:             "Pa/s",
	pressureChange3hPath:         "Pa",
	squashZoneIndexPath:          "",
	pressureChange12hPath:        "Pa",
	pressureChange24hPath:        "Pa",
	stormIndexPath:               "",
	severeThunderstormIndexPath:  "",
	fuelVolumePath:               "m3",
	fuelTimeToEmptyPath:          "s",
	fuelRangeAtCurrentBurnPath:   "m",
	forecastWindWarningLevelPath: "",
	forecastSurfWarningPath:      "",
}

// init merges the anomaly detectors' fixed paths into derivedPathUnits --
// done here rather than inline in the map literal above so
// anomaly_detector.go stays the single source of truth for its own units.
func init() {
	for path, unit := range anomalyFixedPathUnits {
		derivedPathUnits[path] = unit
	}
}

func isDerivedPath(path string) bool {
	return strings.HasPrefix(path, derivedPathPrefix)
}

// anomalyEngineResidualPathPrefix is every anomaly engine-residual path's
// common prefix, "helmcentral.anomaly.engines.", used only to recognise one
// of those dynamic (per-configured-engine) paths -- they cannot live in the
// static derivedPathUnits map the way every other derived path does, since
// their number depends on vessel.engines.
const anomalyEngineResidualPathPrefix = derivedPathPrefix + "anomaly.engines."

// unitForAlarmPath resolves the SI unit an alarm should report for a path,
// derived-aware the same way derivedAwareAlarmReader is: a helmcentral.* path
// reports the unit its own derivation carries (derivedPathUnits), everything
// else defers to the telemetry view's one unit lookup: meta.units on the
// real data node, then the unit this boat last declared for the path
// (signalk_units.go). An unknown path, or one that
// has never declared a unit, reports "" -- absence, not a guessed unit --
// and the caller is expected to treat that as "omit", not "unitless".
func unitForAlarmPath(snapshot *signalKSnapshot, path string) string {
	if isDerivedPath(path) {
		if unit, ok := derivedPathUnits[path]; ok {
			return unit
		}
		if strings.HasPrefix(path, anomalyEngineResidualPathPrefix) && strings.HasSuffix(path, "Residual") {
			for _, q := range anomalyEngineResidualQuantities {
				if strings.HasSuffix(path, "."+q.Suffix+"Residual") {
					return q.Unit
				}
			}
		}
		return ""
	}
	return snapshot.liveSelfTelemetry(time.Time{}).unitsAt(path)
}

/*
vesselFuelEconomy is speed over ground divided by the total burn of every
engine that is reporting one.

Reports absence rather than a number whenever the figure is not defined:
stopped, not burning, or nothing published. Zero would read as "this boat
covers no distance per litre", which is a measurement rather than the absence
of one, and an infinity would render as a plausible-looking enormous range.
*/
func vesselFuelEconomy(read alarmReader, ratePaths []string) (float64, bool) {
	now := time.Now().UTC()
	value, _, ok := vesselFuelEconomyWithAge(globalSignalKSnapshot.liveSelfTelemetry(now), read, ratePaths, memoEngineStates(globalSignalKSnapshot, now), now)
	return value, ok
}

// vesselFuelEconomyWithAge is vesselFuelEconomy plus the oldest age among the
// inputs that actually contributed: the SOG sample and every burning
// engine's rate path (ADR 0083), each read through the same pathAge
// function buildGaugeValuesPayload uses, so this figure and a widget bound
// straight to one of its inputs can never disagree about that input's age. A
// figure computed from a frozen engine must carry that engine's age, however
// current SOG happens to be -- the case a 20-hour-old fuel rate produced a
// 0.02 nm/L Economy reading exists for.
//
// t is taken explicitly, the same view read builds its samples from, rather
// than assumed to be globalSignalKSnapshot's: a test exercising this against
// a local snapshot must have pathAge resolve node timestamps from that same
// snapshot.
//
// Only computed alongside a real figure: an age for an undefined economy
// would say nothing an operator could act on.
func vesselFuelEconomyWithAge(t *telemetryView, read alarmReader, ratePaths []string, states engineStateFunc, now time.Time) (value float64, age float64, ok bool) {
	const speedOverGroundPath = "navigation.speedOverGround"
	speed := read(speedOverGroundPath)
	if !speed.Present || speed.Value <= 0 {
		return 0, -1, false
	}

	total, burnAge, burning := totalFuelBurnWithAge(t, read, ratePaths, states, now)
	if !burning {
		return 0, -1, false
	}

	speedAge := pathAge(t, speed, speedOverGroundPath, now)
	return speed.Value / total, derivedInputAge(speedAge, burnAge), true
}

// totalFuelBurnWithAge sums every rate path that is currently reporting a
// burn above zero, and reports the oldest age among only the engines that
// actually contributed. Shared between vesselFuelEconomyWithAge and the fuel
// time-to-empty and range paths (ADR 0084), all three of which need "the
// boat's total current burn" as an input. An engine that is off contributes
// nothing to the total; it does not make the total unknowable.
//
// N2K stops sending a rate when an engine shuts down rather than sending
// zero, so SignalK keeps the last positive value indefinitely. A rate older
// than derivedInputMaxAge is left out of the total when engineStates reads
// that engine as off, the same reading the Engine Cluster tile shows (ADR
// 0163), so the tile and these figures never disagree. Otherwise the rate
// stays in, so a single engine run does not blank every burn-derived figure,
// but an engine reading as running (only its rate frozen), lost (its
// connection quiet) or unknown still does, and the age says why.
// With every engine off nothing is burning: the figures are absent with no
// age, undefined rather than stale, the same as a boat lying at anchor. With
// no engine fresh, an off reading counts only when it is witnessed (a live
// non-engine device on its connection): an engine-only connection failing
// looks the same as its engines switching off, and with nothing running to
// show the feed is alive the figures must blank with their age.
func totalFuelBurnWithAge(t *telemetryView, read alarmReader, ratePaths []string, states engineStateFunc, now time.Time) (total float64, age float64, ok bool) {
	type contribution struct {
		path  string
		value float64
		age   float64
	}
	var all []contribution
	anyFresh, anyStale := false, false
	for _, path := range ratePaths {
		rate := read(path)
		if !rate.Present || rate.Value <= 0 {
			continue
		}
		c := contribution{path: path, value: rate.Value, age: pathAge(t, rate, path, now)}
		all = append(all, c)
		if freshEnoughToPublish(c.age) {
			anyFresh = true
		} else {
			anyStale = true
		}
	}
	var offEngines map[string]engineStateInfo
	if anyStale {
		offEngines = states()
	}
	var ages []float64
	for _, c := range all {
		if !freshEnoughToPublish(c.age) {
			state := offEngines[propulsionEngineID(c.path)]
			if state.State == engineStateOff && (anyFresh || state.Witnessed) {
				continue
			}
		}
		total += c.value
		ages = append(ages, c.age)
	}
	if len(ages) == 0 || total <= 0 {
		return 0, -1, false
	}
	return total, derivedInputAge(ages...), true
}

// derivedInputAge reduces several ages (each -1 for unknown) down to the
// oldest of whichever are actually known -- freshestAge's counterpart, but
// picking the stalest input rather than the freshest. A derived value is
// only as fresh as its stalest contributing input. All-unknown inputs report
// -1: an unknown age is neither fresh nor stale.
func derivedInputAge(ages ...float64) float64 {
	result := -1.0
	for _, age := range ages {
		if age < 0 {
			continue
		}
		if age > result {
			result = age
		}
	}
	return result
}

// fuelTankVolumePathPair is the currentLevel and capacity path for one fuel
// tank, the two inputs fuelVolumeWithAge needs to turn that tank's ratio into
// a volume.
type fuelTankVolumePathPair struct {
	currentLevelPath string
	capacityPath     string
}

// collectFuelPaths finds every engine's burn path and every tanks.fuel.<id>
// node that publishes both currentLevel and capacity, in one pass over an
// already-collected path list -- a tank carrying only a level (tanks.fuel.0
// and .1 on the reference vessel report a ratio with no known size) is
// excluded rather than silently treated as a zero-sized tank.
//
// The rate-path and tank-path finders used to each call
// collectSignalKPaths(tree) themselves, so computeDerivedPaths walked the
// same already-copied tree twice for the same pass (backend-perf-audit.md
// Tier 1 #2). collectFuelPaths is now the only walk; fuelRatePaths and
// computeDerivedPaths both call it over one Paths() list.
func collectFuelPaths(entries []signalKPath) (ratePaths []string, tankPaths []fuelTankVolumePathPair) {
	levels := map[string]bool{}
	capacities := map[string]bool{}
	const tankPrefix = "tanks.fuel."

	for _, entry := range entries {
		switch {
		case isFuelRatePath(entry.Path):
			ratePaths = append(ratePaths, entry.Path)
		case strings.HasPrefix(entry.Path, tankPrefix) && strings.HasSuffix(entry.Path, ".currentLevel"):
			levels[strings.TrimSuffix(strings.TrimPrefix(entry.Path, tankPrefix), ".currentLevel")] = true
		case strings.HasPrefix(entry.Path, tankPrefix) && strings.HasSuffix(entry.Path, ".capacity"):
			capacities[strings.TrimSuffix(strings.TrimPrefix(entry.Path, tankPrefix), ".capacity")] = true
		}
	}
	sort.Strings(ratePaths)

	var ids []string
	for id := range levels {
		if capacities[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	tankPaths = make([]fuelTankVolumePathPair, 0, len(ids))
	for _, id := range ids {
		tankPaths = append(tankPaths, fuelTankVolumePathPair{
			currentLevelPath: tankPrefix + id + ".currentLevel",
			capacityPath:     tankPrefix + id + ".capacity",
		})
	}
	return ratePaths, tankPaths
}

// isFuelRatePath is the one rule for an engine's burn path, shared by the
// derived fuel figures (collectFuelPaths) and the passage log
// (fuelRatePaths in passages_live.go).
func isFuelRatePath(path string) bool {
	return strings.HasPrefix(path, "propulsion.") && strings.HasSuffix(path, ".fuel.rate")
}

// leafPathsUnder lists, sorted, the leaves at or under prefix whose path keep
// accepts, walking only that branch: a leaf is a node carrying a value, and
// meta is not descended into, as in collectSignalKPaths.
func leafPathsUnder(t telemetryReader, prefix string, keep func(string) bool) []string {
	var out []string
	var walk func(path string, depth int)
	walk = func(path string, depth int) {
		if depth > signalKPathMaxDepth {
			return
		}
		if t.Sample(path).Present {
			if keep(path) {
				out = append(out, path)
			}
			return
		}
		for _, key := range t.Children(path) {
			if key == "meta" {
				continue
			}
			walk(path+"."+key, depth+1)
		}
	}
	walk(prefix, strings.Count(prefix, ".")+1)
	sort.Strings(out)
	return out
}

/*
fuelVolumeWithAge sums currentLevel × capacity over every tank pair that is
currently reporting both, so it survives a tank the snapshot has never seen a
level for as cleanly as it does one this boat never fitted. A tank at 0% with
a known capacity is a real "no fuel in this tank" reading and still
contributes -- 0 volume -- because that is what a tank with a known size
reports, not an absence.

Absent, not zero, whenever no tank contributes at all, per the same reasoning
ADR 0055 already applies to fuel economy.
*/
func fuelVolumeWithAge(t *telemetryView, read alarmReader, tankPaths []fuelTankVolumePathPair, now time.Time) (volume float64, age float64, ok bool) {
	var ages []float64
	for _, pair := range tankPaths {
		level := read(pair.currentLevelPath)
		capacity := read(pair.capacityPath)
		if !level.Present || !capacity.Present {
			continue
		}
		volume += level.Value * capacity.Value
		ok = true
		ages = append(ages, pathAge(t, level, pair.currentLevelPath, now), pathAge(t, capacity, pair.capacityPath, now))
	}
	if !ok {
		return 0, -1, false
	}
	return volume, derivedInputAge(ages...), true
}

// fuelTimeToEmptyWithAge is the volume aboard over the boat's total current
// burn. Absent whenever either input is: no tank contributing a volume, or
// nothing burning.
func fuelTimeToEmptyWithAge(volume, volumeAge float64, volumeOK bool, burn, burnAge float64, burnOK bool) (float64, float64, bool) {
	if !volumeOK || !burnOK || burn <= 0 {
		return 0, -1, false
	}
	return volume / burn, derivedInputAge(volumeAge, burnAge), true
}

// fuelRangeAtCurrentBurnWithAge is the volume aboard times the vessel's fuel
// economy (distance per unit volume), so it is absent under exactly the
// conditions that already make economy absent: stopped, not burning, or no
// volume to plan a range from.
func fuelRangeAtCurrentBurnWithAge(volume, volumeAge float64, volumeOK bool, economy, economyAge float64, economyOK bool) (float64, float64, bool) {
	if !volumeOK || !economyOK {
		return 0, -1, false
	}
	return volume * economy, derivedInputAge(volumeAge, economyAge), true
}

// derivedPathValues computes every derived path, absent ones included, so the
// stream can carry a null rather than dropping the key.
func derivedPathValues() map[string]*float64 {
	values, _ := computeDerivedPaths(time.Now().UTC())
	return values
}

// derivedPathAges reports how stale each derived path's inputs are (ADR
// 0083), so a figure computed from a frozen source -- the fuel-rate SignalK
// last updated twenty hours ago that produced a 0.02 nm/L Economy reading --
// carries that source's age rather than reading as current. -1 when the path
// has no defined value right now, or when nothing about its inputs is
// knowable.
func derivedPathAges(now time.Time) map[string]float64 {
	_, ages := computeDerivedPaths(now)
	return ages
}

// computeDerivedPaths is derivedPathValues and derivedPathAges in one pass,
// so a single build of the gauge-values payload does not walk the ring
// buffers and the snapshot twice for the same numbers. It always resolves
// against globalSignalKSnapshot; computeDerivedPathsFromView is the same
// pass over a telemetry view the caller already holds, for a caller that
// also needs that view for something else.
func computeDerivedPaths(now time.Time) (map[string]*float64, map[string]float64) {
	return computeDerivedPathsFromView(globalSignalKSnapshot, globalSignalKSnapshot.selfTelemetryAt(now), now)
}

// computeDerivedPathsFromView does computeDerivedPaths' work against a
// telemetry view the caller already has, rather than copying the self tree
// a second time.
//
// Before this, computeDerivedPaths cost two whole-tree copies of its own on
// every call -- one to fetch tree, a second inside snapshotAlarmReader to
// build read -- and, called once per helmcentral.* alarm rule per tick
// (derivedAwareAlarmReader used to recompute this from scratch on every
// derived-path read) or once per request inside the old
// signalKPathsHandler's per-derived-path loop, that multiplied straight
// through (backend-perf-audit.md Tier 1 #2). derivedAwareAlarmReader now
// memoizes one call per reader instance, signalKPathsHandler calls this
// once per request, and this function itself takes one view and builds its
// reader from that same view instead of fetching a second copy.
//
// The rate-path and tank-path finders also used to each walk the tree via
// their own collectSignalKPaths call; collectFuelPaths is now the only walk.
func computeDerivedPathsFromView(snapshot *signalKSnapshot, t *telemetryView, now time.Time) (map[string]*float64, map[string]float64) {
	return computeDerivedPathsWithStates(t, memoEngineStates(snapshot, now), now)
}

// computeDerivedPathsWithStates is computeDerivedPathsFromView with the engine
// states supplied, so a caller that also publishes them (the gauge-values
// payload) scans the source history once per build, not once per consumer.
func computeDerivedPathsWithStates(t *telemetryView, states engineStateFunc, now time.Time) (map[string]*float64, map[string]float64) {
	values := map[string]*float64{
		vesselFuelEconomyPath:        nil,
		pressureRatePath:             nil,
		pressureChange3hPath:         nil,
		squashZoneIndexPath:          nil,
		pressureChange12hPath:        nil,
		pressureChange24hPath:        nil,
		stormIndexPath:               nil,
		severeThunderstormIndexPath:  nil,
		fuelVolumePath:               nil,
		fuelTimeToEmptyPath:          nil,
		fuelRangeAtCurrentBurnPath:   nil,
		forecastWindWarningLevelPath: nil,
		forecastSurfWarningPath:      nil,
	}
	ages := map[string]float64{
		vesselFuelEconomyPath:        -1,
		pressureRatePath:             -1,
		pressureChange3hPath:         -1,
		squashZoneIndexPath:          -1,
		pressureChange12hPath:        -1,
		pressureChange24hPath:        -1,
		stormIndexPath:               -1,
		severeThunderstormIndexPath:  -1,
		fuelVolumePath:               -1,
		fuelTimeToEmptyPath:          -1,
		fuelRangeAtCurrentBurnPath:   -1,
		forecastWindWarningLevelPath: -1,
		forecastSurfWarningPath:      -1,
	}

	// The weather trends come from ring buffers rather than the snapshot, so
	// they are computed whether or not the vessel tree has arrived yet.
	addWeatherTrendValues(values, ages, now)

	// Forecast warnings come from the background fetcher's own slot
	// (forecast_warnings_fetcher.go), not the SignalK tree either -- same
	// reasoning as the weather trends above, so it runs before the tree==nil
	// guard below.
	addForecastWarningValues(values, ages, now)

	// Anomaly detection (sensor health, full-bank charging, engine
	// differentials) comes from its own 1Hz goroutine's slot
	// (anomaly_detector.go), not the tree -- same reasoning again.
	addAnomalyValues(values, ages, now)

	if !t.HasSelf() {
		return values, ages
	}

	read := alarmReaderFromView(t)
	ratePaths, tankPaths := collectFuelPaths(t.Paths())

	// Every fuel figure below reports its true age in ages[] regardless of
	// freshness -- "the age still reports the oldest input so the reason is
	// visible" -- and is only promoted into values[] (published as a real
	// number) when that age clears derivedInputMaxAge. Below the guard the
	// figure stays absent rather than a rule silently evaluating arithmetic
	// done against a source that stopped reporting hours or days ago.
	economy, economyAge, economyOK := vesselFuelEconomyWithAge(t, read, ratePaths, states, now)
	if economyOK {
		ages[vesselFuelEconomyPath] = economyAge
		if freshEnoughToPublish(economyAge) {
			values[vesselFuelEconomyPath] = &economy
		}
	}

	volume, volumeAge, volumeOK := fuelVolumeWithAge(t, read, tankPaths, now)
	if volumeOK {
		ages[fuelVolumePath] = volumeAge
		if freshEnoughToPublish(volumeAge) {
			values[fuelVolumePath] = &volume
		}
	}

	burn, burnAge, burnOK := totalFuelBurnWithAge(t, read, ratePaths, states, now)

	if timeToEmpty, ttAge, ttOK := fuelTimeToEmptyWithAge(volume, volumeAge, volumeOK, burn, burnAge, burnOK); ttOK {
		ages[fuelTimeToEmptyPath] = ttAge
		if freshEnoughToPublish(ttAge) {
			values[fuelTimeToEmptyPath] = &timeToEmpty
		}
	}

	if rangeM, rangeAge, rangeOK := fuelRangeAtCurrentBurnWithAge(volume, volumeAge, volumeOK, economy, economyAge, economyOK); rangeOK {
		ages[fuelRangeAtCurrentBurnPath] = rangeAge
		if freshEnoughToPublish(rangeAge) {
			values[fuelRangeAtCurrentBurnPath] = &rangeM
		}
	}

	return values, ages
}

// pointsAfter slices an already-chronological points scan down to the
// entries strictly after cutoff -- telemetryRingBuffer.since's own "after,
// not after-or-equal" contract -- via a binary search rather than another
// linear scan of the ring buffer itself. Used to turn one 24h
// barometerHistory scan into the 12h and 3h windows the Law of Storms ladder
// also needs (ADR 0095), instead of scanning the buffer three times for
// three different cutoffs.
func pointsAfter(points []telemetryPoint, cutoff time.Time) []telemetryPoint {
	i := sort.Search(len(points), func(i int) bool {
		return points[i].Timestamp.After(cutoff)
	})
	return points[i:]
}

// addWeatherTrendValues fills in the barometric and squash-zone paths, and
// their ages, from the recorded history.
//
// One barometerHistory.since scan covers the full 24h Law of Storms window;
// pointsAfter then slices that same scan down to the 12h and 3h windows
// rather than walking the ring buffer three separate times for three
// separate cutoffs.
//
// The squash-zone index is only reported once there is enough barometer
// history to say the barometer is genuinely steady. Without that, "the
// pressure is not moving" and "we have not been watching the pressure" are
// indistinguishable, and the second must not read as the first.
//
// Each value's age is the newest sample in its own ring-buffer window
// (newestSampleAge): a figure covers the whole window, but it is only as
// fresh as the newest point still arriving into it. squashZoneIndex depends
// on three buffers, so its age is the oldest of the three; the storm and
// severe-thunderstorm indices likewise take the oldest of the windows that
// feed them.
func addWeatherTrendValues(values map[string]*float64, ages map[string]float64, now time.Time) {
	cutoff3h := now.Add(-pressureTrendWindow)
	cutoff12h := now.Add(-pressureTendency12hWindow)

	history := barometerHistory.since(now.Add(-pressureTendency24hWindow))
	pressure := pointsAfter(history, cutoff3h)
	twelveHour := pointsAfter(history, cutoff12h)

	pressureAge := newestSampleAge(pressure, now)
	twelveHourAge := newestSampleAge(twelveHour, now)
	twentyFourHourAge := newestSampleAge(history, now)

	rate, rateOK := linearSlopePerSecond(pressure)
	if rateOK {
		values[pressureRatePath] = &rate
		ages[pressureRatePath] = pressureAge
	}

	// Gated on pressureChange -- pressureRate's own trendMinimumSpan -- rather
	// than tendencyOverWindow's much stricter window-minus-slack gate below:
	// three hours has nothing shorter to fall back on while the buffer fills,
	// and a short-span change under-reports a monotonic fall, which is the safe
	// direction to be wrong in.
	change3h, _, change3hOK := pressureChange(pressure)
	if change3hOK {
		values[pressureChange3hPath] = &change3h
		ages[pressureChange3hPath] = pressureAge
	}

	change12h, change12hOK := tendencyOverWindow(twelveHour, pressureTendency12hWindow)
	if change12hOK {
		values[pressureChange12hPath] = &change12h
		ages[pressureChange12hPath] = twelveHourAge
	}

	if change24h, ok := tendencyOverWindow(history, pressureTendency24hWindow); ok {
		values[pressureChange24hPath] = &change24h
		ages[pressureChange24hPath] = twentyFourHourAge
	}

	if change3hOK {
		currentPressure := pressure[len(pressure)-1].Value

		stormIndex := stormSignature(change3h, currentPressure)
		values[stormIndexPath] = &stormIndex
		ages[stormIndexPath] = pressureAge

		if change12hOK {
			severeIndex := severeThunderstormSignature(change3h, change12h, currentPressure)
			values[severeThunderstormIndexPath] = &severeIndex
			ages[severeThunderstormIndexPath] = derivedInputAge(pressureAge, twelveHourAge)
		}
	}

	if !rateOK {
		return
	}
	windSpeed := trueWindSpeedHistory.since(cutoff3h)
	if _, ok := linearSlopePerSecond(windSpeed); !ok {
		return
	}
	windDirection := trueWindDirectionHistory.since(cutoff3h)

	squashIndex := squashZoneSignature(pressure, windSpeed, windDirection)
	values[squashZoneIndexPath] = &squashIndex
	ages[squashZoneIndexPath] = derivedInputAge(pressureAge, newestSampleAge(windSpeed, now), newestSampleAge(windDirection, now))
}

// addForecastWarningValues fills in the forecast-warnings derived paths from
// globalForecastWarningsSlot (forecast_warnings_fetcher.go), the background
// fetcher's own cross-goroutine state. It needs no SignalK tree at all -- the
// provider is polled independently of the delta stream -- so, like
// addWeatherTrendValues above, it runs unconditionally rather than waiting
// on the vessel tree to exist.
//
// Age is reported the moment a fetch has ever landed, and stays reported
// past forecastWarningsMaxAge even once the value itself goes absent: the
// same freshEnoughToPublish shape the fuel paths use. That is what gives the
// "Forecast warnings unavailable" rule (alarm_seed_forecast_warnings.go)
// something concrete to watch climb, rather than the path just vanishing
// with no trace of why it went quiet.
func addForecastWarningValues(values map[string]*float64, ages map[string]float64, now time.Time) {
	reading, ok := globalForecastWarningsSlot.get()
	if !ok {
		return
	}

	age := now.Sub(reading.FetchedAt).Seconds()
	ages[forecastWindWarningLevelPath] = age
	ages[forecastSurfWarningPath] = age

	if age > forecastWarningsMaxAge.Seconds() {
		return
	}

	windLevel := float64(reading.WindLevel)
	values[forecastWindWarningLevelPath] = &windLevel

	surf := 0.0
	if reading.Surf {
		surf = 1.0
	}
	values[forecastSurfWarningPath] = &surf
}

// addAnomalyValues folds the anomaly detector's latest tick
// (anomaly_detector.go's globalAnomalySlot) into values/ages: the sensor
// health counts, the full-bank charging level, and every
// currently-configured engine's residual paths. The residual paths are
// dynamic -- there is no static list of them the way every other derived
// path has one, since their number depends on vessel.engines -- so this is
// the only add*Values function that can add keys values/ages did not
// already carry.
//
// Absent entirely once the slot is more than anomalySlotMaxAge old, per the
// plan's "Values are absent if the slot is more than 5s old": a single
// shared age for the whole tick, unlike the fuel/forecast paths above,
// since every value in one reading was computed at the same moment.
func addAnomalyValues(values map[string]*float64, ages map[string]float64, now time.Time) {
	reading, ok := globalAnomalySlot.get()
	if !ok {
		return
	}

	age := now.Sub(reading.ComputedAt).Seconds()
	if age > anomalySlotMaxAge.Seconds() {
		return
	}

	for path, v := range reading.Values {
		value := v
		values[path] = &value
		ages[path] = age
	}
}

/*
derivedAwareAlarmReader reads derived paths as well as published ones.

ADR 0055 said a derived value could be bound anywhere a path could and named
alarm rules among them, but the alarm loop read through snapshotAlarmReader,
which walks the SignalK tree alone. A rule naming helmcentral.* therefore saw
absence, and since absence never satisfies a threshold the rule silently never
fired. A rule that cannot fire is worse than one that does not exist, because
the operator believes something is watching.

Derived values keep their absence: a path that is computed but undefined right
now reports not-present, exactly as a missing SignalK path does, so a "below"
rule cannot fire on a number that does not exist.

LastSeen used to be the SignalK stream's own last-message time for every
derived path, regardless of what the path was actually derived from. That
was close enough for the barometer paths, which genuinely do depend on data
riding that same stream, but it stopped being true the moment a path could be
computed from something else entirely: forecastWindWarningLevel is fed by a
background fetcher on its own ten-minute cadence
(forecast_warnings_fetcher.go), completely independent of whether SignalK
itself is talking. Stamping it with the stream's arrival time would let a
"Forecast warnings unavailable" rule read as fresh for as long as the boat's
other instruments kept reporting -- exactly the failure that rule exists to
catch. LastSeen is now each path's own reported age (ages[path] from
computeDerivedPaths, the same figure ADR 0083's gauge-values stream already
carries): the stream's last-message time is only a fallback for a path whose
age is genuinely unknown (-1), the same "no evidence of staleness" case
freshEnoughToPublish already treats as fresh.

computeDerivedPaths used to run again on every single derived-path call this
reader's closure received: an alarm tick with several helmcentral.* rules
enabled reran the whole pass -- two self-tree copies, the fuel-path tree
walks, the barometer ring scan -- once per rule (backend-perf-audit.md
Tier 1 #2). now is fixed once, at the moment this reader is built, rather
than re-read on every call; sync.Once then means the whole pass runs at most
once per reader instance, however many derived-path rules that instance's
caller reads through it, and never at all when it reads none (tracks.go's
own use of this reader, for three ordinary SignalK paths, costs nothing
extra from this).
*/
func derivedAwareAlarmReader(snapshot *signalKSnapshot) alarmReader {
	now := time.Now().UTC()
	published := engineAwareAlarmReader(snapshot, snapshotAlarmReader(snapshot), now)

	var (
		once   sync.Once
		values map[string]*float64
		ages   map[string]float64
	)

	return func(path string) alarmSample {
		if !isDerivedPath(path) {
			return published(path)
		}

		once.Do(func() {
			values, ages = computeDerivedPaths(now)
		})

		value, ok := values[path]
		if !ok || value == nil {
			return alarmSample{}
		}

		_, lastSeen := snapshot.status()
		if age := ages[path]; age >= 0 {
			lastSeen = now.Add(-time.Duration(age * float64(time.Second)))
		}

		return alarmSample{Value: *value, Present: true, LastSeen: lastSeen}
	}
}
