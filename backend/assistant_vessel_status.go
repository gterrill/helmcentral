package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strings"
	"time"
)

// get_vessel_status (ADR 0222) hands Mate one snapshot of the boat, built from
// the operator's roles and items, so a "how's the boat" answer copies figures
// instead of choosing SignalK paths.
//
// A reading that cannot be given is absent with a reason (statusValue.Missing).
// It is never estimated and never filled from an older value: a reading older
// than its freshness limit is reported as having no fresh reading, whatever the
// last value was.

const (
	// vesselStatusFreshAge is how old a live reading may be and still be
	// given. It is the age the Tanks tile and the tank alarms already call
	// stale (tankAlarmStaleAfterSeconds), applied to every reading but the
	// barometer.
	vesselStatusFreshAge = time.Duration(tankAlarmStaleAfterSeconds) * time.Second
	// vesselStatusPressureFreshAge is the barometer's limit. Pressure sensors
	// report slowly and the figure moves slowly, so a minute-old pressure is
	// still the pressure, where a minute-old depth is not.
	vesselStatusPressureFreshAge = barometerMaxAge
	// vesselStatusPositionFreshAge is the limit on the boat's position when
	// measuring to the anchor or the plan's next stop.
	vesselStatusPositionFreshAge = 5 * time.Minute
	// vesselStatusGustWindow names the gust window to the reader and to the
	// Wind tile's ladder (inMemoryMaxTrueWindGustKtsFor).
	vesselStatusGustWindow = "10m"
	// vesselStatusMaxAlarms caps the active alarms listed by title.
	vesselStatusMaxAlarms = 10
)

// Overnight draw observation (ADR 0222). Conservative on purpose: an
// observation is a question put to the operator, so a false one costs trust.
const (
	// observationMinPriorNights is how many usable earlier nights the typical
	// rate must come from. Two is the least medianNightRate will take, and
	// two nights can both be unusual.
	observationMinPriorNights = 3
	// observationDrawRatio is how many times its typical overnight draw last
	// night's must be.
	observationDrawRatio = 1.5
	// observationMinExtraPercentPerHour is how much more than typical, in
	// percentage points of state of charge an hour, last night must have
	// drained. It stops a ratio on a tiny draw (0.05 to 0.15 percent an hour)
	// from reading as news. 0.25 is 2 points over an eight hour night.
	observationMinExtraPercentPerHour = 0.25
)

// statusValue is one reading, or the reason there is not one. Value is SI as
// SignalK stores it (a state of charge and a tank level are percent); Display
// is the same figure in the operator's units.
type statusValue struct {
	Value       *float64 `json:"value,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Display     *float64 `json:"display,omitempty"`
	DisplayUnit string   `json:"display_unit,omitempty"`
	AgeSeconds  *float64 `json:"age_s,omitempty"`
	Missing     string   `json:"missing,omitempty"`
}

func missingValue(reason string) statusValue { return statusValue{Missing: reason} }

type vesselStatusHouseBank struct {
	SocPercent statusValue `json:"soc_percent"`
	Voltage    statusValue `json:"voltage"`
	// Current is signed: negative is the bank discharging.
	Current statusValue `json:"current"`
}

type vesselStatusPower struct {
	HouseBank vesselStatusHouseBank `json:"house_bank"`
	SolarW    statusValue           `json:"solar_w"`
	DCLoadW   statusValue           `json:"dc_load_w"`
}

type vesselStatusTank struct {
	Name  string      `json:"name"`
	Kind  string      `json:"kind"`
	Level statusValue `json:"level_percent"`
	// levelPath is the SignalK path the level was read from; not on the wire.
	levelPath    string
	WarnPercent  float64 `json:"warn_percent"`
	AlarmPercent float64 `json:"alarm_percent"`
	// BadWhen says which end is the bad one: "low" for fuel and water, "high"
	// for waste.
	BadWhen string `json:"bad_when"`
	// AlarmsNotRunning is set when the warn and alarm levels do not make a
	// valid pair, so the tank raises no alarm.
	AlarmsNotRunning string `json:"alarms_not_running,omitempty"`
	AlarmsOff        bool   `json:"alarms_off,omitempty"`
	AlarmState       string `json:"alarm_state,omitempty"`
}

type vesselStatusTanks struct {
	Tanks   []vesselStatusTank `json:"tanks"`
	Missing string             `json:"missing,omitempty"`
}

type vesselStatusSurroundings struct {
	Depth         statusValue `json:"depth"`
	TrueWindSpeed statusValue `json:"true_wind_speed"`
	// TrueWindGust is the strongest true wind recorded in the last ten
	// minutes, and TrueWindGustNote says so.
	TrueWindGust     statusValue `json:"true_wind_gust"`
	TrueWindGustNote string      `json:"true_wind_gust_note,omitempty"`
	Pressure         statusValue `json:"pressure"`
	// PressureChange3h is the barometer's change over three hours, signed:
	// negative is falling. It is the figure the Law of Storms alarms use.
	PressureChange3h statusValue `json:"pressure_change_3h"`
}

type vesselStatusEngine struct {
	Name    string      `json:"name"`
	State   string      `json:"state,omitempty"`
	RPM     statusValue `json:"rpm"`
	Missing string      `json:"missing,omitempty"`
}

type vesselStatusAnchor struct {
	Down                bool     `json:"down"`
	Lat                 float64  `json:"lat,omitempty"`
	Lon                 float64  `json:"lon,omitempty"`
	RadiusM             float64  `json:"radius_m,omitempty"`
	SetAt               string   `json:"set_at,omitempty"`
	DistanceFromAnchorM *float64 `json:"distance_from_anchor_m,omitempty"`
	DistanceMissing     string   `json:"distance_missing,omitempty"`
	Missing             string   `json:"missing,omitempty"`
	// LowWater is the Anchor Watch's own low-water clearance check for the
	// boat's current spot. LowWaterMissing says why there is none.
	LowWater        *vesselStatusLowWater `json:"low_water,omitempty"`
	LowWaterMissing string                `json:"low_water_missing,omitempty"`
}

// vesselStatusLowWater is the Anchor Watch's low-water clearance (ADR 0272): the
// sounder depth at the boat's spot, less the tide's fall to the next low, less
// the draft, against the margin the operator set in Settings, Anchor Watch.
// Every figure is a statusValue in metres with a display figure in the
// operator's units. An unknown has a Reason and a Why, and only the figures that
// were there.
type vesselStatusLowWater struct {
	Status      string       `json:"status"`
	Reason      string       `json:"reason,omitempty"`
	Why         string       `json:"why,omitempty"`
	DepthNow    *statusValue `json:"depth_now,omitempty"`
	TideFall    *statusValue `json:"tide_fall,omitempty"`
	DepthAtLow  *statusValue `json:"depth_at_low,omitempty"`
	Draft       *statusValue `json:"draft,omitempty"`
	Clearance   *statusValue `json:"clearance,omitempty"`
	Margin      *statusValue `json:"margin,omitempty"`
	LowTideTime string       `json:"low_tide_time,omitempty"`
	// Method says where depth_at_low comes from: "station" (the station's
	// prediction applied to the depth now) or "calibrated" (the sounder's own
	// readings at this anchorage or berth, ADR 0274). It is derived from the calibration
	// being ready. DepthAtLowHalfWidth is the half width of the 95% interval on
	// a calibrated figure: "2.4 m, plus or minus 0.2". CautiousSource is the
	// figure the verdict rests on.
	Method              string       `json:"method,omitempty"`
	DepthAtLowHalfWidth *statusValue `json:"depth_at_low_half_width,omitempty"`
	CautiousSource      string       `json:"cautious_source,omitempty"`
	// TideIsModel is set when the tide comes from a worldwide model that follows
	// the boat's position and not from a tide station.
	TideIsModel bool                     `json:"tide_is_model,omitempty"`
	Calibration *vesselStatusCalibration `json:"calibration,omitempty"`
	Note        string                   `json:"note"`
}

// vesselStatusCalibration is the local tide calibration's part of low_water. The
// figures are there only when ready is true; otherwise not_ready_why says what
// is missing and hours_of_readings how far along it is. Figures are metres with
// a display figure; half widths are the 95% interval.
type vesselStatusCalibration struct {
	Ready           bool    `json:"ready"`
	NotReady        string  `json:"not_ready,omitempty"`
	NotReadyWhy     string  `json:"not_ready_why,omitempty"`
	HoursOfReadings float64 `json:"hours_of_readings"`
	// TidePercentOfStation is k as a percentage: how much of the station's range
	// the water here runs. TideMinutesLater is how many minutes later the tide
	// here runs than the station's; negative means it runs earlier.
	TidePercentOfStation *float64 `json:"tide_percent_of_station,omitempty"`
	TidePercentHalfWidth *float64 `json:"tide_percent_half_width,omitempty"`
	TideMinutesLater     *int     `json:"tide_minutes_later,omitempty"`
	// TimingUnknownWhy replaces the minutes, the percentages, the
	// match note and the low and high tide times when the search ran
	// out before the timing was found (lowWaterCalibration.TimingAtLimit).
	TimingUnknownWhy    string          `json:"timing_unknown_why,omitempty"`
	StationDepthAtLow   *statusValue    `json:"station_depth_at_low,omitempty"`
	ShallowestSounded   *statusInterval `json:"shallowest_sounded,omitempty"`
	HighTideTime        string          `json:"high_tide_time,omitempty"`
	HighNotAvailableWhy string          `json:"high_not_available_why,omitempty"`
	HighAtBoat          *statusInterval `json:"high_at_boat,omitempty"`
	DeepestSounded      *statusInterval `json:"deepest_sounded,omitempty"`
	StationName         string          `json:"station_name,omitempty"`
	StationDistanceM    *float64        `json:"station_distance_m,omitempty"`
	StationMatchNote    string          `json:"station_match_note,omitempty"`
}

// statusInterval is a depth with the half width of its 95% interval, both with
// display figures in the operator's units.
type statusInterval struct {
	statusValue
	HalfWidth *statusValue `json:"half_width,omitempty"`
}

// calibrationNotReadyWhy says in words why the calibration is not ready, with
// nothing in it to quote as a depth.
var calibrationNotReadyWhy = map[string]string{
	tideCalTooFewReadings:  "there are not yet enough readings to say how the tide here differs from the station's",
	tideCalTooScattered:    "the sounder's readings are too scattered to calibrate yet",
	tideCalImplausibleFit:  "the readings do not fit the station's tide, so the calibration is not used",
	tideCalNoRecentReading: "the sounder has given no reading in the last few minutes",
	tideCalNoTideCurve:     "the station's tide predictions do not cover the readings or the next tide",
	tideCalNoClearanceSet:  "set a low-water clearance in Anchor Watch settings to judge the calibration",
	tideCalWorking:         "the calibration is being worked out",
	tideCalNoUpcomingHigh:  "the tide has no upcoming high",
	tideCalUnavailable:     "the calibration could not be worked out",
}

// calibrationNotReadyWhyModel words the reasons that name the station for a
// tide that comes from a position model.
var calibrationNotReadyWhyModel = map[string]string{
	tideCalTooFewReadings: "there are not yet enough readings to say how the tide here differs from the tide model's",
	tideCalImplausibleFit: "the readings do not fit the tide model, so the calibration is not used",
	tideCalNoTideCurve:    "the tide model's predictions do not cover the readings or the next tide",
}

// calibrationWhy is calibrationNotReadyWhy for the tide the check used.
func calibrationWhy(code string, isPoint bool) string {
	if isPoint {
		if w, ok := calibrationNotReadyWhyModel[code]; ok {
			return w
		}
	}
	return calibrationNotReadyWhy[code]
}

const lowWaterStatusNote = "depth_now is the sounder's reading at the boat's own position. depth_at_low is the estimated depth there at the next low tide, less the draft (clearance), compared with the margin the operator set in Settings, Anchor Watch. method says how depth_at_low was worked out: \"station\" is depth_now less the fall the tide station predicts (tide_fall), and has no interval; \"calibrated\" is the depth the sounder's own readings at this anchorage or berth point to, with depth_at_low_half_width the 95% interval, and no tide_fall. Always name the method and give a calibrated figure with its half width. The calibration block has the hours of readings used, the tide here as a percentage of the station's, tide_minutes_later (how many minutes later the tide here runs than the station's, negative if earlier; when timing_unknown_why is there instead, give that, and no minutes or time for the low or high here), the shallowest sounded spot, the next high and station_match_note, which you may quote; none of its figures is there until ready is true, and not_ready_why says what is missing. The verdict is too_shallow when the bottom of the interval of the most cautious figure (cautious_source) is under draft plus margin. It is the same check the Anchor Watch page shows. When tide_is_model is true the tide comes from a worldwide tide model that follows the boat, not from a tide station: say \"tide model\", never \"tide station\" or \"station\", and read \"the station\" in the lines above as the tide model."

var lowWaterWhy = map[string]string{
	lowWaterNoDepth:         "the sounder has no fresh depth reading",
	lowWaterNoDraft:         "the boat reports no maximum draft",
	lowWaterNoTideStation:   "no tide station is set up",
	lowWaterNoPlugin:        "the tide plugin isn't installed: update the plugin bundle, or choose a tide provider in Settings",
	lowWaterNoPosition:      "the tide follows a position and there is none to use",
	lowWaterTideUnreachable: "the tide could not be read",
	lowWaterNoTide:          "the tide has no usable height or upcoming low",
	lowWaterTideStale:       "the next low the tide names has already passed",
}

type vesselStatusBoat struct {
	Engines        []vesselStatusEngine `json:"engines"`
	EnginesMissing string               `json:"engines_missing,omitempty"`
	Anchor         vesselStatusAnchor   `json:"anchor"`
}

type vesselStatusAlarm struct {
	Title    string `json:"title"`
	Message  string `json:"message,omitempty"`
	State    string `json:"state"`
	Phase    string `json:"phase"`
	Silenced bool   `json:"silenced,omitempty"`
}

type vesselStatusAlarms struct {
	ActiveCount  int                 `json:"active_count"`
	Active       []vesselStatusAlarm `json:"active"`
	IgnoredCount int                 `json:"ignored_count"`
	Ignored      []string            `json:"ignored"`
}

type vesselStatusAnomalies struct {
	Frozen            int      `json:"frozen_count"`
	OutOfRange        int      `json:"out_of_range_count"`
	SilentSources     int      `json:"silent_source_count"`
	FrozenSensors     []string `json:"frozen_sensors,omitempty"`
	OutOfRangeSensors []string `json:"out_of_range_sensors,omitempty"`
	SilentSourceNames []string `json:"silent_sources,omitempty"`
	Missing           string   `json:"missing,omitempty"`
}

type vesselStatusStay struct {
	Name   string  `json:"name,omitempty"`
	Lat    float64 `json:"lat,omitempty"`
	Lon    float64 `json:"lon,omitempty"`
	Arrive string  `json:"arrive,omitempty"`
	Depart string  `json:"depart,omitempty"`
	// The distance is from the boat's own position, in a straight line. It is
	// a fact in the result so a stay on the wrong side of the coast is
	// visible without Mate having to notice.
	DistanceFromBoatM  *float64 `json:"distance_from_boat_m,omitempty"`
	DistanceFromBoatNM *float64 `json:"distance_from_boat_nm,omitempty"`
	BearingTrueDeg     *float64 `json:"bearing_from_boat_true_deg,omitempty"`
	DistanceMissing    string   `json:"distance_missing,omitempty"`
	Missing            string   `json:"missing,omitempty"`
}

// vesselObservation is something below an alarm that a person would call odd.
// It is never an alarm and is never pushed: it appears here for Mate to put to
// the operator as a question.
type vesselObservation struct {
	Kind                    string  `json:"kind"`
	Summary                 string  `json:"summary"`
	LastNightPercentPerHour float64 `json:"last_night_percent_per_hour"`
	TypicalPercentPerHour   float64 `json:"typical_percent_per_hour"`
	Ratio                   float64 `json:"ratio"`
	NightsCompared          int     `json:"nights_compared"`
	NightStart              string  `json:"night_start,omitempty"`
	// Window is the span every night was measured over. ChargingChecked says
	// whether nights with charging were screened out; when it is false, any
	// night in the comparison may have had charging. LastNightDate and
	// LastNightPlace say which night this was and where the boat was.
	Window          string `json:"window,omitempty"`
	ChargingChecked bool   `json:"charging_checked"`
	LastNightDate   string `json:"last_night_date,omitempty"`
	LastNightPlace  string `json:"last_night_place,omitempty"`
	// Nights are the nights before last night that the scan looked at, most
	// recent first: those compared, with their rate, and those left out, with
	// why. An empty list is not "none were left out" unless the summary says so.
	Nights []observationNight `json:"nights,omitempty"`
	// The night window and the bank, for a watch's chart. Not on the wire.
	nightStart, nightEnd time.Time
	bankPath             string
}

// placeNotKnown is the place given for a night the logbook cannot place.
const placeNotKnown = "not known"

// observationNight is one earlier night as Mate is shown it. DrainPercentPerHour
// is set for a night that was compared; LeftOut says why a night was not.
type observationNight struct {
	Date                string   `json:"date"`
	DrainPercentPerHour *float64 `json:"drain_percent_per_hour,omitempty"`
	LeftOut             string   `json:"left_out_because,omitempty"`
	// Place is where the Passages logbook puts the boat that night, or
	// "not known".
	Place      string `json:"place"`
	start, end time.Time
}

// forecastFix is the place a forecast is asked about: the vessel state's last
// trusted position, as resolveForecastPoint takes it, however old. The state
// holds the last trusted fix through a GNSS alert, so only a placeholder such
// as -1,-1 or 0,0 is refused.
func forecastFix(state vesselStateData) vesselStatusFix {
	if !hasUsableVesselPosition(state.Latitude, state.Longitude) {
		return vesselStatusFix{Missing: "invalid vessel coordinates from SignalK"}
	}
	return vesselStatusFix{Lat: state.Latitude, Lon: state.Longitude}
}

// vesselStatusFix is the boat's position, or why there is none.
type vesselStatusFix struct {
	Lat, Lon float64
	Missing  string
}

type vesselStatusResult struct {
	GeneratedAt  string                   `json:"generated_at"`
	Units        string                   `json:"units"`
	Power        vesselStatusPower        `json:"power"`
	Tanks        vesselStatusTanks        `json:"tanks"`
	Surroundings vesselStatusSurroundings `json:"surroundings"`
	Boat         vesselStatusBoat         `json:"boat"`
	Alarms       vesselStatusAlarms       `json:"alarms"`
	Anomalies    vesselStatusAnomalies    `json:"anomalies"`
	NextStop     vesselStatusStay         `json:"plan_next_stop"`
	// Position is the boat's last trusted fix as the forecast endpoint takes it,
	// for callers that need the place and must not read the vessel state again.
	// Not part of the tool result. The status itself judges freshness separately.
	Position vesselStatusFix `json:"-"`
	// Observations are the deterministic "worth a second look" findings.
	// ObservationsUnchecked says which could not be looked at and why, so an
	// empty observations list is never read as an all-clear for them.
	Observations          []vesselObservation `json:"observations"`
	ObservationsUnchecked []string            `json:"observations_unchecked,omitempty"`
}

// ── readings ─────────────────────────────────────────────────────────────

func roundTo(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

func describeAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d seconds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

// durationText is a span as a plan leg's comfort chip says it: minutes under an
// hour, else hours and any minutes.
func durationText(d time.Duration) string {
	m := int(math.Round(d.Minutes()))
	switch {
	case m < 1:
		return "under a minute"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

// staleReason is the reason a reading of this age is not given.
func staleReason(age time.Duration, known bool) string {
	if !known {
		return "no fresh reading (the source gives no timestamp, so its age is unknown)"
	}
	return fmt.Sprintf("no fresh reading (the last one arrived %s ago)", describeAge(age))
}

// freshNumber reads path and says why not when it is absent or too old.
func freshNumber(t telemetryReader, path string, maxAge time.Duration, what string) (telemetryNumber, string) {
	n, ok := t.Number(path)
	if !ok {
		return telemetryNumber{}, "no " + what + " reading"
	}
	if !n.AgeKnown || n.Age > maxAge {
		return telemetryNumber{}, staleReason(n.Age, n.AgeKnown)
	}
	return n, ""
}

// statusDecimals is how many decimals a displayed figure in this unit carries,
// the precision an instrument would show: whole watts, whole rpm and degrees,
// hundredths of a volt, tenths of everything else.
func statusDecimals(unit string) int {
	switch unit {
	case "W", "rpm", "°":
		return 0
	case "V":
		return 2
	}
	return 1
}

// statusReading shapes si (declared as siUnit) for display in system. A
// percentage has no SI unit and is given as is. The barometer is given in
// hectopascals on both systems, the unit the barometer alarms are written in.
func statusReading(path string, si float64, siUnit, system string, age time.Duration) (statusValue, error) {
	out := statusValue{Value: floatPtr(roundTo(si, 4)), Unit: siUnit}
	secs := roundTo(age.Seconds(), 1)
	out.AgeSeconds = &secs
	switch siUnit {
	case "%", "rpm":
		out.Display, out.DisplayUnit = floatPtr(roundTo(si, statusDecimals(siUnit))), siUnit
	case "Pa":
		out.Display, out.DisplayUnit = floatPtr(roundTo(si/100, 1)), "hPa"
	default:
		label, conv, err := chartDisplayFor(path, siUnit, system)
		if err != nil {
			return statusValue{}, fmt.Errorf("get_vessel_status: %s: %w", path, err)
		}
		out.Display, out.DisplayUnit = floatPtr(roundTo(conv(si), statusDecimals(label))), label
	}
	return out, nil
}

// statusFreshReading is freshNumber and statusReading together.
func statusFreshReading(t telemetryReader, path string, siUnit, system string, maxAge time.Duration, what string) (statusValue, error) {
	n, reason := freshNumber(t, path, maxAge, what)
	if reason != "" {
		return missingValue(reason), nil
	}
	return statusReading(path, n.Value, siUnit, system, n.Age)
}

// secondsAge turns a last_update_age_s field (-1 for unknown) into a duration.
func secondsAge(s float64) (time.Duration, bool) {
	if s < 0 {
		return 0, false
	}
	return time.Duration(s * float64(time.Second)), true
}

// ── the tool ─────────────────────────────────────────────────────────────

// vesselStatusMissingDeps names what is not wired, so a half-built dependency
// set fails plainly instead of reading as an empty boat.
func (d assistantToolDeps) vesselStatusMissingDeps() []string {
	var missing []string
	check := func(name string, wired bool) {
		if !wired {
			missing = append(missing, name)
		}
	}
	check("telemetry", d.telemetry != nil)
	check("vesselView", d.vesselView != nil)
	check("displayUnits", d.displayUnits != nil)
	check("vesselState", d.vesselState != nil)
	check("trueWindGustKts", d.trueWindGustKts != nil)
	check("sourceItems", d.sourceItems != nil)
	check("tankDefaults", d.tankDefaults != nil)
	check("derivedPaths", d.derivedPaths != nil)
	check("barometerWindow", d.barometerWindow != nil)
	check("engineStates", d.engineStates != nil)
	check("activeAlarms", d.activeAlarms != nil)
	check("ignoredAlarms", d.ignoredAlarms != nil)
	check("anomalyReading", d.anomalyReading != nil)
	check("anchorWatch", d.anchorWatch != nil)
	check("tileTide", d.tileTide != nil)
	check("anchorSettings", d.anchorSettings != nil)
	check("overnight", d.overnight != nil)
	check("now", d.now != nil)
	return missing
}

func (d assistantToolDeps) executeGetVesselStatus(ctx context.Context, _ json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if missing := d.vesselStatusMissingDeps(); len(missing) > 0 {
		return "", fmt.Errorf("get_vessel_status: not available (%s not wired)", strings.Join(missing, ", "))
	}
	res, err := d.buildVesselStatus(ctx)
	if err != nil {
		return "", err
	}
	return capToolResultJSON(&res, nil)
}

func (d assistantToolDeps) buildVesselStatus(ctx context.Context) (vesselStatusResult, error) {
	now := d.now().UTC()
	t, err := d.telemetry(now)
	if err != nil {
		return vesselStatusResult{}, fmt.Errorf("get_vessel_status: no live instrument data: %w", err)
	}
	vessel, err := d.vesselView()
	if err != nil {
		return vesselStatusResult{}, fmt.Errorf("get_vessel_status: the roles are unreadable: %w", err)
	}
	system, err := d.displayUnits()
	if err != nil {
		return vesselStatusResult{}, fmt.Errorf("get_vessel_status: the units setting is unreadable: %w", err)
	}
	state, err := d.vesselState()
	if err != nil {
		return vesselStatusResult{}, fmt.Errorf("get_vessel_status: the boat's state is unavailable: %w", err)
	}

	res := vesselStatusResult{GeneratedAt: d.boatTime().DayClock(now), Units: system}
	alarms := d.activeAlarms()

	if res.Power, err = vesselStatusPowerFor(t, vessel, system); err != nil {
		return vesselStatusResult{}, err
	}
	if res.Tanks, err = d.vesselStatusTanksFor(t, system, alarms); err != nil {
		return vesselStatusResult{}, err
	}
	if res.Surroundings, err = d.vesselStatusSurroundingsFor(t, state, system, now); err != nil {
		return vesselStatusResult{}, err
	}

	lat, lon, noPosition := boatPosition(state)
	res.Position = forecastFix(state)
	if res.Boat, err = d.vesselStatusBoatFor(ctx, t, vessel, state, system, lat, lon, noPosition, now); err != nil {
		return vesselStatusResult{}, err
	}
	res.Alarms = d.vesselStatusAlarmsFor(alarms)
	res.Anomalies = d.vesselStatusAnomaliesFor(now)
	res.NextStop = d.vesselStatusStayFor(lat, lon, noPosition, now)
	res.Observations, res.ObservationsUnchecked = d.vesselObservationsFor(now)
	return res, nil
}

// ── power ────────────────────────────────────────────────────────────────

func vesselStatusPowerFor(t telemetryReader, vessel vesselView, system string) (vesselStatusPower, error) {
	var p vesselStatusPower
	var err error

	bank := vessel.houseBankPath()
	switch {
	case bank != "":
		soc, reason := freshNumber(t, bank+".capacity.stateOfCharge", vesselStatusFreshAge, "house bank state of charge")
		if reason != "" {
			p.HouseBank.SocPercent = missingValue(reason)
		} else {
			// SignalK carries a ratio; the tile scales a value of 1 or less.
			percent := soc.Value
			if percent <= 1 {
				percent *= 100
			}
			if percent < 0 || percent > 100 {
				p.HouseBank.SocPercent = missingValue("impossible reading")
			} else if p.HouseBank.SocPercent, err = statusReading(bank, percent, "%", system, soc.Age); err != nil {
				return p, err
			}
		}
		if p.HouseBank.Voltage, err = statusFreshReading(t, bank+".voltage", "V", system, vesselStatusFreshAge, "house bank voltage"); err != nil {
			return p, err
		}
		if p.HouseBank.Current, err = statusFreshReading(t, bank+".current", "A", system, vesselStatusFreshAge, "house bank current"); err != nil {
			return p, err
		}
	case vessel.HouseBankUnresolved:
		reason := "the house bank role names an item that has no SignalK source"
		p.HouseBank = vesselStatusHouseBank{SocPercent: missingValue(reason), Voltage: missingValue(reason), Current: missingValue(reason)}
	default:
		reason := "no house bank role set"
		p.HouseBank = vesselStatusHouseBank{SocPercent: missingValue(reason), Voltage: missingValue(reason), Current: missingValue(reason)}
	}

	if p.SolarW, err = solarWatts(t, system); err != nil {
		return p, err
	}
	if p.DCLoadW, err = firstFreshReading(t, "W", system, "DC load", dcLoadPowerPaths...); err != nil {
		return p, err
	}
	return p, nil
}

// solarWatts is the Victron system total when the boat publishes one, else the
// sum of the controllers, the order the Battery & Power tile reads them in. A
// controller that has gone quiet makes the sum a guess, so the total is
// withheld rather than summed from the rest.
func solarWatts(t telemetryReader, system string) (statusValue, error) {
	const total = "electrical.venus.totalPanelPower"
	if _, ok := t.Number(total); ok {
		return nonNegativeReading(t, total, "W", system, "solar")
	}
	ids := t.Children("electrical.solar")
	if len(ids) == 0 {
		return missingValue("no solar controllers are reporting"), nil
	}
	sum, oldest := 0.0, time.Duration(0)
	for _, id := range ids {
		path := "electrical.solar." + id + ".panelPower"
		n, reason := freshNumber(t, path, vesselStatusFreshAge, "solar controller "+id)
		if reason != "" {
			return missingValue(fmt.Sprintf("%s (controller %s), so the total would be a guess", reason, id)), nil
		}
		if n.Value < 0 {
			return missingValue(fmt.Sprintf("reading is negative (controller %s), so the total would be a guess", id)), nil
		}
		sum += n.Value
		if n.Age > oldest {
			oldest = n.Age
		}
	}
	return statusReading(total, sum, "W", system, oldest)
}

// firstFreshReading reads the first of paths the boat publishes at all. If that
// one is stale it says so; it does not fall through to the next, which would
// hide a source gone quiet behind a different one.
func firstFreshReading(t telemetryReader, siUnit, system, what string, paths ...string) (statusValue, error) {
	for _, path := range paths {
		if _, ok := t.Number(path); ok {
			return nonNegativeReading(t, path, siUnit, system, what)
		}
	}
	return missingValue("no " + what + " reading"), nil
}

// nonNegativeReading is a fresh reading of a quantity that cannot be below
// zero. A negative one is a faulty sensor or a sign convention nobody has
// checked, so it is reported as such and not clamped or passed on.
func nonNegativeReading(t telemetryReader, path, siUnit, system, what string) (statusValue, error) {
	n, reason := freshNumber(t, path, vesselStatusFreshAge, what)
	if reason != "" {
		return missingValue(reason), nil
	}
	if n.Value < 0 {
		return missingValue("reading is negative"), nil
	}
	return statusReading(path, n.Value, siUnit, system, n.Age)
}

// ── tanks ────────────────────────────────────────────────────────────────

func (d assistantToolDeps) vesselStatusTanksFor(t telemetryReader, system string, alarms []alarmStatus) (vesselStatusTanks, error) {
	items, err := d.sourceItems()
	if err != nil {
		return vesselStatusTanks{}, fmt.Errorf("get_vessel_status: the equipment items are unreadable: %w", err)
	}
	defaults := d.tankDefaults()
	out := vesselStatusTanks{Tanks: []vesselStatusTank{}}
	for _, item := range items {
		if item.Group != sourceTank {
			continue
		}
		kind := tankKindOfInstance(item.Instance)
		levels, off := resolveTankLevels(kind, defaults, item)
		tank := vesselStatusTank{
			Name: item.Name, Kind: kind, WarnPercent: levels.Warn, AlarmPercent: levels.Alarm,
			BadWhen: "low", AlarmsOff: off,
		}
		if !tankLowIsBad(kind) {
			tank.BadWhen = "high"
		}
		if perr := validateTankLevels(kind, levels); perr != nil {
			tank.AlarmsNotRunning = perr.Error()
		}
		for _, a := range alarms {
			if a.RuleID == tankAlarmRuleIDPrefix+item.ID {
				tank.AlarmState = a.State
			}
		}
		n, reason := freshNumber(t, item.Source+".currentLevel", vesselStatusFreshAge, "tank level")
		if reason != "" {
			tank.Level = missingValue(reason)
		} else if percent, ok := tankLevelPercent(n.Value); !ok {
			tank.Level = missingValue("the tank sender reports a level that cannot be read")
		} else if tank.Level, err = statusReading(item.Source, percent, "%", system, n.Age); err != nil {
			return vesselStatusTanks{}, err
		}
		tank.levelPath = item.Source + ".currentLevel"
		out.Tanks = append(out.Tanks, tank)
	}
	if len(out.Tanks) == 0 {
		out.Missing = "no tanks are set up on the Equipment page"
	}
	return out, nil
}

// ── surroundings ─────────────────────────────────────────────────────────

func (d assistantToolDeps) vesselStatusSurroundingsFor(t telemetryReader, state vesselStateData, system string, now time.Time) (vesselStatusSurroundings, error) {
	var s vesselStatusSurroundings
	var err error

	if state.Depth < 0 {
		s.Depth = missingValue("no depth reading")
	} else if age, known := secondsAge(state.DepthLastUpdateAge); !known || age > vesselStatusFreshAge {
		s.Depth = missingValue(staleReason(age, known))
	} else if s.Depth, err = statusReading("environment.depth.belowTransducer", state.Depth, "m", system, age); err != nil {
		return s, err
	}

	// WindSpeedTrueKts already carries its own recency gate and reads -1 when
	// the true-wind source is absent or quiet, never the apparent figure.
	windAge, windKnown := secondsAge(state.WindLastUpdateAge)
	switch {
	case state.WindSpeedTrueKts < 0:
		reason := "no true wind reading (the boat has no true wind source, or it has gone quiet)"
		s.TrueWindSpeed, s.TrueWindGust = missingValue(reason), missingValue(reason)
	case !windKnown || windAge > vesselStatusFreshAge:
		reason := staleReason(windAge, windKnown)
		s.TrueWindSpeed, s.TrueWindGust = missingValue(reason), missingValue(reason)
	default:
		if s.TrueWindSpeed, err = statusReading("environment.wind.speedTrue", state.WindSpeedTrueKts/metersPerSecondToKnots, "m/s", system, windAge); err != nil {
			return s, err
		}
		if gust, ok := d.trueWindGustKts(); ok {
			if s.TrueWindGust, err = statusReading("environment.wind.speedTrue", gust/metersPerSecondToKnots, "m/s", system, windAge); err != nil {
				return s, err
			}
			s.TrueWindGust.AgeSeconds = nil
			s.TrueWindGustNote = "The strongest true wind recorded in the last 10 minutes. It starts empty when Helmcentral restarts."
		} else {
			s.TrueWindGust = missingValue("no true wind has been recorded in the last 10 minutes")
		}
	}

	if s.Pressure, err = statusFreshReading(t, outsidePressurePath, "Pa", system, vesselStatusPressureFreshAge, "barometric pressure"); err != nil {
		return s, err
	}

	// The change is judged from the barometer's own history: it needs a fresh
	// pressure behind it and about three hours of record (the 2.5 hours the
	// alarm side's tendencyOverWindow accepts), so a half hour of readings is
	// not called the three hour change. The value is the alarm's own figure.
	switch {
	case s.Pressure.Value == nil:
		s.PressureChange3h = missingValue("no 3 hour change: there is no fresh pressure reading")
	case !barometerCoversWindow(d.barometerWindow(now)):
		s.PressureChange3h = missingValue(fmt.Sprintf("pressure history still filling (%d min of 3 h)", barometerSpanMinutes(d.barometerWindow(now))))
	default:
		values, ages := d.derivedPaths(now)
		change := values[pressureChange3hPath]
		if change == nil {
			s.PressureChange3h = missingValue("no 3 hour change yet: the barometer history is still filling, and it starts empty when Helmcentral restarts")
		} else if age, known := secondsAge(ages[pressureChange3hPath]); !known || age > vesselStatusPressureFreshAge {
			s.PressureChange3h = missingValue(staleReason(age, known))
		} else if s.PressureChange3h, err = statusReading(pressureChange3hPath, *change, "Pa", system, age); err != nil {
			return s, err
		}
	}
	return s, nil
}

func barometerSpanMinutes(points []telemetryPoint) int {
	if len(points) < 2 {
		return 0
	}
	return int(points[len(points)-1].Timestamp.Sub(points[0].Timestamp).Minutes())
}

func barometerCoversWindow(points []telemetryPoint) bool {
	if len(points) < 2 {
		return false
	}
	return points[len(points)-1].Timestamp.Sub(points[0].Timestamp) >= pressureTrendWindow-tendencySpanSlack
}

// ── boat ─────────────────────────────────────────────────────────────────

// boatPosition is the boat's fix, or the reason there is none. The vessel
// state already holds a position back when the GNSS gate distrusts it.
func boatPosition(state vesselStateData) (lat, lon float64, missing string) {
	if state.GNSSCriticalAlert || !hasUsableVesselPosition(state.Latitude, state.Longitude) {
		return 0, 0, "no usable boat position"
	}
	age, known := secondsAge(state.PositionLastUpdateAge)
	if !known || age > vesselStatusPositionFreshAge {
		return 0, 0, "no fresh boat position"
	}
	return state.Latitude, state.Longitude, ""
}

func (d assistantToolDeps) vesselStatusBoatFor(ctx context.Context, t telemetryReader, vessel vesselView, state vesselStateData, system string, lat, lon float64, noPosition string, now time.Time) (vesselStatusBoat, error) {
	out := vesselStatusBoat{Engines: []vesselStatusEngine{}}

	if len(vessel.Engines) == 0 {
		out.EnginesMissing = "no engine items are set up"
	} else {
		states := d.engineStates(now)
		for _, e := range vessel.Engines {
			out.Engines = append(out.Engines, engineStatus(t, e, states[e.Instance]))
		}
	}

	watch, active, loadErr := d.anchorWatch()
	switch {
	case loadErr != "":
		out.Anchor.Missing = loadErr
	case active:
		out.Anchor = vesselStatusAnchor{
			Down: true, Lat: watch.Lat, Lon: watch.Lon, RadiusM: watch.RadiusMeters,
			SetAt: d.boatTime().DayClock(watch.SetAt),
		}
		if noPosition == "" {
			out.Anchor.DistanceFromAnchorM = floatPtr(roundTo(haversineMeters(lat, lon, watch.Lat, watch.Lon), 0))
		} else {
			out.Anchor.DistanceMissing = noPosition + ", so the distance from the anchor is unknown"
		}
	}
	// The low-water check is the anchor section's business: it is built (and the
	// tide read) only when the boat is anchored or moored, or a watch is set, the
	// same gate the page's endpoint uses. Otherwise it says why it is not there.
	if lowWaterApplies(state, out.Anchor.Down) {
		var err error
		if out.Anchor.LowWater, out.Anchor.LowWaterMissing, err = d.vesselStatusLowWaterFor(ctx, state, watch, active, system, now); err != nil {
			return vesselStatusBoat{}, err
		}
	} else {
		out.Anchor.LowWaterMissing = lowWaterNotAnchoredWhy
	}
	return out, nil
}

// lowWaterMethodOf is "calibrated" while a calibration is ready, otherwise
// "station". Mate is told the method by name; the wire the page reads has none.
func lowWaterMethodOf(res lowWaterClearance) string {
	if res.Calibration != nil && res.Calibration.Ready {
		return "calibrated"
	}
	if res.Status == lowWaterOK || res.Status == lowWaterTooShallow {
		return "station"
	}
	return ""
}

// calibratorFor is the calibrator for the watch the caller read, or none when
// calibration is not wired.
func (d assistantToolDeps) calibratorFor(state vesselStateData, watch anchorWatchData, watchSet bool) lowWaterCalibrator {
	if d.calibrateLowWater == nil {
		return nil
	}
	return d.calibrateLowWater(state, watch, watchSet)
}

// lowWaterCheckFor runs the Anchor Watch's low-water check on the state and
// watch the caller read. get_vessel_status and get_tides' local_tide both come
// through here, so their calibration is the same one. tileTide and
// anchorSettings must be wired.
func (d assistantToolDeps) lowWaterCheckFor(ctx context.Context, state vesselStateData, watch anchorWatchData, watchSet bool, now time.Time) (lowWaterClearance, error) {
	return buildLowWater(state,
		func() (tideTodayResponse, error) { return d.tileTide(ctx, state, now) },
		func() (float64, error) {
			s, err := d.anchorSettings()
			return s.MinClearanceAtLowM, err
		}, d.calibratorFor(state, watch, watchSet), now)
}

// vesselStatusLowWaterFor runs the Anchor Watch's low-water check for the boat's
// spot. It gives the reason there is no check
// when the margin cannot be read, and an error only when a figure cannot be
// shown in the operator's units. tileTide and anchorSettings are required
// dependencies (vesselStatusMissingDeps).
func (d assistantToolDeps) vesselStatusLowWaterFor(ctx context.Context, state vesselStateData, watch anchorWatchData, watchSet bool, system string, now time.Time) (*vesselStatusLowWater, string, error) {
	res, err := d.lowWaterCheckFor(ctx, state, watch, watchSet, now)
	if err != nil {
		return nil, "the low-water clearance could not be worked out: " + firstErrorLine(err), nil
	}
	out := &vesselStatusLowWater{Status: res.Status, Reason: res.Reason, Method: lowWaterMethodOf(res), CautiousSource: res.CautiousSource, TideIsModel: res.TideIsPoint, Note: lowWaterStatusNote}
	if res.Reason != "" {
		out.Why = lowWaterWhy[res.Reason]
		if res.Detail != "" && !strings.Contains(out.Why, res.Detail) {
			out.Why += " (" + res.Detail + ")"
		}
	}
	figure := func(si *float64) (*statusValue, error) {
		if si == nil {
			return nil, nil
		}
		v, err := statusReading("environment.depth.belowTransducer", *si, "m", system, 0)
		if err != nil {
			return nil, err
		}
		// A worked-out figure has no age of its own.
		v.AgeSeconds = nil
		return &v, nil
	}
	for _, f := range []struct {
		dst **statusValue
		si  *float64
	}{
		{&out.DepthNow, res.DepthNowM}, {&out.TideFall, res.TideFallM}, {&out.DepthAtLow, res.DepthAtLowM},
		{&out.Draft, res.DraftM}, {&out.Clearance, res.ClearanceM}, {&out.Margin, res.MarginM},
	} {
		if *f.dst, err = figure(f.si); err != nil {
			return nil, "", err
		}
	}
	// A calibrated low time is the station's moved by the calibrated minutes: with no
	// measured minutes there is no time to give.
	if res.LowTideTime != "" && (res.Calibration == nil || res.Calibration.TimingAtLimit == "") {
		at, perr := time.Parse(time.RFC3339, res.LowTideTime)
		if perr != nil {
			return nil, "", fmt.Errorf("get_vessel_status: the next low tide time %q: %w", res.LowTideTime, perr)
		}
		out.LowTideTime = d.boatTime().DayClock(at)
	}
	if out.DepthAtLowHalfWidth, err = figure(res.DepthAtLowHalfWidthM); err != nil {
		return nil, "", err
	}
	if res.Calibration != nil {
		if out.Calibration, err = d.vesselStatusCalibrationFor(res.Calibration, figure); err != nil {
			return nil, "", err
		}
	}
	return out, "", nil
}

// vesselStatusCalibrationFor shapes the calibration for Mate: every depth with a
// display figure in the operator's units, and the high tide's time as a boat-time
// label. Nothing is shaped that is not there.
func (d assistantToolDeps) vesselStatusCalibrationFor(c *lowWaterCalibration, figure func(*float64) (*statusValue, error)) (*vesselStatusCalibration, error) {
	out := &vesselStatusCalibration{
		Ready: c.Ready, NotReady: c.NotReady, HoursOfReadings: c.HoursOfReadings,
		StationName: c.StationName,
	}
	if c.StationDistanceM != nil {
		out.StationDistanceM = floatPtr(roundTo(*c.StationDistanceM, 0))
	}
	if c.NotReady != "" {
		out.NotReadyWhy = calibrationWhy(c.NotReady, c.StationIsPoint)
		if c.NotReadyDetail != "" {
			out.NotReadyWhy += " (" + c.NotReadyDetail + ")"
		}
	}
	if c.HighNotAvailable != "" {
		out.HighNotAvailableWhy = calibrationWhy(c.HighNotAvailable, c.StationIsPoint)
		if c.HighNotAvailableDetail != "" {
			out.HighNotAvailableWhy += " (" + c.HighNotAvailableDetail + ")"
		}
	}
	if c.TimingAtLimit != "" {
		out.TimingUnknownWhy = timingLeftOutWhy(c)
	} else {
		out.TideMinutesLater = c.TideMinutesLater
		out.StationMatchNote = c.StationMatchNote
		if c.K != nil {
			out.TidePercentOfStation = floatPtr(roundTo(*c.K*100, 0))
		}
		if c.KHalfWidth != nil {
			out.TidePercentHalfWidth = floatPtr(roundTo(*c.KHalfWidth*100, 0))
		}
	}
	var err error
	if out.StationDepthAtLow, err = figure(c.StationDepthAtLowM); err != nil {
		return nil, err
	}
	interval := func(f *lowWaterFigure) (*statusInterval, error) {
		if f == nil {
			return nil, nil
		}
		v, err := figure(&f.ValueM)
		if err != nil {
			return nil, err
		}
		hw, err := figure(&f.HalfWidthM)
		if err != nil {
			return nil, err
		}
		return &statusInterval{statusValue: *v, HalfWidth: hw}, nil
	}
	for _, f := range []struct {
		dst **statusInterval
		src *lowWaterFigure
	}{{&out.ShallowestSounded, c.ShallowestSounded}, {&out.HighAtBoat, c.HighAtBoat}, {&out.DeepestSounded, c.DeepestSounded}} {
		if *f.dst, err = interval(f.src); err != nil {
			return nil, err
		}
	}
	if c.HighTideTime != "" && c.TimingAtLimit == "" {
		at, perr := time.Parse(time.RFC3339, c.HighTideTime)
		if perr != nil {
			return nil, fmt.Errorf("get_vessel_status: the next high tide time %q: %w", c.HighTideTime, perr)
		}
		out.HighTideTime = d.boatTime().DayClock(at)
	}
	return out, nil
}

// engineStatus judges one engine. An engine whose readings have stopped is off
// only when the engine state says so (the key is off and the connection is
// alive, ADR 0163-a); silence on its own is unknown, not off.
func engineStatus(t telemetryReader, e vesselEngineSetting, info engineStateInfo) vesselStatusEngine {
	out := vesselStatusEngine{Name: e.Name}
	prefix := "propulsion." + e.Instance
	if info.State == engineStateOff {
		out.State = "off"
		return out
	}
	// Only .revolutions, which is what the Engine Cluster reads.
	hz, reason := freshNumber(t, prefix+".revolutions", vesselStatusFreshAge, "engine speed")
	if reason == "" {
		hz.Value *= 60
	}
	if reason != "" {
		out.Missing = reason
		if info.State == engineStateLost {
			out.Missing = "the engine's readings and its connection have both stopped"
		}
		return out
	}
	rpm := roundTo(hz.Value, 0)
	age := roundTo(hz.Age.Seconds(), 1)
	out.RPM = statusValue{Value: &rpm, Unit: "rpm", Display: &rpm, DisplayUnit: "rpm", AgeSeconds: &age}
	out.State = "off"
	if rpm > 0 {
		out.State = "running"
	}
	return out
}

// ── alarms and anomalies ─────────────────────────────────────────────────

func (d assistantToolDeps) vesselStatusAlarmsFor(alarms []alarmStatus) vesselStatusAlarms {
	out := vesselStatusAlarms{ActiveCount: len(alarms), Active: []vesselStatusAlarm{}, Ignored: d.ignoredAlarms()}
	if out.Ignored == nil {
		out.Ignored = []string{}
	}
	out.IgnoredCount = len(out.Ignored)
	for i, a := range alarms {
		if i == vesselStatusMaxAlarms {
			break
		}
		out.Active = append(out.Active, vesselStatusAlarm{Title: a.Label, Message: a.Message, State: a.State, Phase: string(a.Phase), Silenced: a.Silenced})
	}
	return out
}

func (d assistantToolDeps) vesselStatusAnomaliesFor(now time.Time) vesselStatusAnomalies {
	reading, ok := d.anomalyReading()
	if !ok {
		return vesselStatusAnomalies{Missing: "the sensor checks have not run yet"}
	}
	if age := now.Sub(reading.ComputedAt); age > anomalySlotMaxAge {
		return vesselStatusAnomalies{Missing: fmt.Sprintf("the sensor checks have stopped (the last ran %s ago)", describeAge(age))}
	}
	counts := []string{anomalySensorFrozenCountPath, anomalySensorOutOfRangeCountPath, anomalySensorSilentSourceCountPath}
	reported := false
	for _, p := range counts {
		if _, has := reading.Values[p]; has {
			reported = true
		}
	}
	if !reported {
		return vesselStatusAnomalies{Missing: "the sensor checks have not reported a count"}
	}
	texts := func(path string) []string {
		var out []string
		for _, e := range reading.Sensors[path] {
			if e.Text != "" {
				out = append(out, e.Text)
			}
		}
		return out
	}
	var silent []string
	for _, e := range reading.Sensors[anomalySensorSilentSourceCountPath] {
		silent = append(silent, e.Name)
	}
	return vesselStatusAnomalies{
		Frozen:            int(reading.Values[anomalySensorFrozenCountPath]),
		OutOfRange:        int(reading.Values[anomalySensorOutOfRangeCountPath]),
		SilentSources:     int(reading.Values[anomalySensorSilentSourceCountPath]),
		FrozenSensors:     texts(anomalySensorFrozenCountPath),
		OutOfRangeSensors: texts(anomalySensorOutOfRangeCountPath),
		SilentSourceNames: silent,
	}
}

// ── the plan's next stop ─────────────────────────────────────────────────

func (d assistantToolDeps) vesselStatusStayFor(lat, lon float64, noPosition string, now time.Time) vesselStatusStay {
	store, err := d.recordStore("get_vessel_status")
	if err != nil {
		return vesselStatusStay{Missing: "the records are not available"}
	}
	stay, ok, err := store.GetPlanNextStop(now)
	if err != nil {
		return vesselStatusStay{Missing: "the plan's next stop could not be read: " + err.Error()}
	}
	if !ok {
		return vesselStatusStay{Missing: "no plan is saved"}
	}
	if !stay.Active {
		return vesselStatusStay{Missing: "the last plan ended before today"}
	}
	out := vesselStatusStay{Name: stay.Name, Lat: stay.Lat, Lon: stay.Lon, Arrive: stay.Arrive, Depart: stay.Depart}
	if noPosition != "" {
		out.DistanceMissing = noPosition + ", so the distance to the next stop is unknown"
		return out
	}
	metres := haversineMeters(lat, lon, stay.Lat, stay.Lon)
	out.DistanceFromBoatM = floatPtr(roundTo(metres, 0))
	out.DistanceFromBoatNM = floatPtr(roundTo(metres/metersPerNauticalMile, 1))
	out.BearingTrueDeg = floatPtr(math.Round(bearingDeg(lat, lon, stay.Lat, stay.Lon)))
	return out
}

// ── observations ─────────────────────────────────────────────────────────

func (d assistantToolDeps) vesselObservationsFor(now time.Time) ([]vesselObservation, []string) {
	observations := []vesselObservation{}
	var unchecked []string

	night, reason := d.overnight(now)
	switch {
	case reason != "":
		unchecked = append(unchecked, "overnight house bank draw: "+reason)
	case len(night.RuleNights) == 0:
		// The scan never reached the nights (no fix, no sun, no InfluxDB, a
		// failed query). The tile's basis is not consulted: the rule stands on
		// its own 22:00-to-dawn nights.
		why := "there is no overnight history to compare against"
		if night.Reason != nil {
			why = *night.Reason
		}
		unchecked = append(unchecked, "overnight house bank draw: "+why)
	case night.lastNight() == nil:
		unchecked = append(unchecked, "overnight house bank draw: the last completed night has no usable record (a gap in the data, shore power, charging, or the charge rising)")
	case len(night.priorRates()) < observationMinPriorNights:
		unchecked = append(unchecked, fmt.Sprintf("overnight house bank draw: only %d earlier usable nights, need %d",
			len(night.priorRates()), observationMinPriorNights))
	default:
		if o := overnightDrawObservation(night); o != nil {
			if err := d.addNightPlaces(o); err != nil {
				log.Printf("assistant: the logbook could not be read, so the overnight draw finding has no places: %v", err)
				unchecked = append(unchecked, "overnight house bank draw: the logbook could not be read, so where the boat lay on each night is not known ("+firstErrorLine(err)+")")
			}
			observations = append(observations, *o)
		}
	}
	return observations, unchecked
}

// overnightDrawObservation compares the last completed night's house bank
// drain with the median of the usable nights before it. It returns nil unless
// there are at least observationMinPriorNights earlier nights and last night
// drained at least observationDrawRatio times as fast and
// observationMinExtraPercentPerHour faster than typical. The summary states the
// working (what was compared, when the fall came, what charging was left out)
// and offers no cause. Every night is measured from 22:00 boat time to dawn.
func overnightDrawObservation(r overnightResult) *vesselObservation {
	lastNight, prior := r.lastNight(), r.priorRates()
	if lastNight == nil || len(prior) < observationMinPriorNights {
		return nil
	}
	drains := make([]float64, len(prior))
	for i, s := range prior {
		drains[i] = -s
	}
	typical, ok := medianNightRate(drains)
	if !ok || typical <= 0 {
		return nil
	}
	last := -*lastNight.RatePercentPerHour
	if last < typical*observationDrawRatio || last-typical < observationMinExtraPercentPerHour {
		return nil
	}
	o := &vesselObservation{
		Kind:                    "overnight_house_draw",
		LastNightPercentPerHour: roundTo(last, 2),
		TypicalPercentPerHour:   roundTo(typical, 2),
		Ratio:                   roundTo(last/typical, 2),
		NightsCompared:          len(drains),
		ChargingChecked:         r.ChargingChecked,
		LastNightPlace:          placeNotKnown,
	}
	o.NightStart = boatDayClock(lastNight.Start, r.Loc)
	o.nightStart, o.nightEnd = lastNight.Start, lastNight.End
	o.bankPath = strings.TrimSuffix(r.SocPath, ".capacity.stateOfCharge")

	// computeOvernight sets the boat's zone whenever it rates a night.
	loc := r.Loc
	window := nightWindow{Start: lastNight.Start, End: lastNight.End}
	o.Window = boatClock(window.Start, loc) + " to dawn, boat time"
	chargingLeftOut, shoreLeftOut := 0, 0
	for _, n := range r.RuleNights {
		if n.Latest {
			o.LastNightDate = n.date(loc)
			continue
		}
		switch n.LeftOut {
		case leftOutCharging:
			chargingLeftOut++
		case leftOutShore:
			shoreLeftOut++
		}
		night := observationNight{Date: n.date(loc), LeftOut: n.LeftOut, Place: placeNotKnown, start: n.Start, end: n.End}
		if n.RatePercentPerHour != nil {
			drain := roundTo(-*n.RatePercentPerHour, 2)
			night.DrainPercentPerHour = &drain
		}
		o.Nights = append(o.Nights, night)
	}
	o.Summary = overnightDrawFigures{
		Last: o.LastNightPercentPerHour, Typical: o.TypicalPercentPerHour, Ratio: o.Ratio, Compared: o.NightsCompared,
		Window: window, Loc: loc, Heaviest: r.LastNightHeaviest,
		LeftOutCharging: chargingLeftOut, LeftOutShore: shoreLeftOut, ChargingChecked: r.ChargingChecked,
	}.summary()
	return o
}

// overnightDrawFigures is what the overnight_draw finding says. It shows the
// working: what was compared, when within the window the fall came, and the
// charging it left out. It offers no cause.
type overnightDrawFigures struct {
	Last, Typical, Ratio float64
	Compared             int
	Window               nightWindow
	Loc                  *time.Location
	// Heaviest is the two-hour stretch holding most of the fall, nil when the
	// drain was even.
	Heaviest *nightWindow
	// LeftOutCharging counts the nights left out for charging and LeftOutShore
	// those left out for shore power; the two are worded apart.
	LeftOutCharging, LeftOutShore int
	ChargingChecked               bool
}

func (f overnightDrawFigures) summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Between %s and dawn the house bank drained at %.2f %% of charge an hour, %.1f times the usual %.2f %%, compared over %d nights.",
		boatClock(f.Window.Start, f.Loc), f.Last, f.Ratio, f.Typical, f.Compared)
	if h := f.Heaviest; h != nil {
		end := "dawn"
		if !h.End.Equal(f.Window.End) {
			end = boatClock(h.End, f.Loc)
		}
		fmt.Fprintf(&b, " Most of it fell between %s and %s.", boatClock(h.Start, f.Loc), end)
	}
	charging := f.LeftOutCharging
	if !f.ChargingChecked {
		b.WriteString(" Charging was not checked, so a night with charging may be in the comparison.")
		charging = 0
	}
	b.WriteString(leftOutSentence(charging, f.LeftOutShore))
	return b.String()
}

// leftOutSentence says how many nights were left out for charging and how many
// for shore power, each counted on its own. It is empty when there are none.
func leftOutSentence(charging, shore int) string {
	nights := func(n int) string {
		if n == 1 {
			return "1 night"
		}
		return fmt.Sprintf("%d nights", n)
	}
	switch {
	case charging > 0 && shore > 0:
		return fmt.Sprintf(" %s with charging and %d on shore power in those hours were left out.", nights(charging), shore)
	case charging > 0:
		return fmt.Sprintf(" %s with charging in those hours %s left out.", nights(charging), wasWere(charging))
	case shore > 0:
		return fmt.Sprintf(" %s on shore power in those hours %s left out.", nights(shore), wasWere(shore))
	}
	return ""
}

func wasWere(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

// addNightPlaces fills in where the Passages logbook puts the boat on last
// night and on each night listed. The logbook is the only source: with it
// absent or silent about a night, the place is "not known". A logbook that is
// there but cannot be read leaves the places "not known" too and returns the
// error, for the caller to report.
func (d assistantToolDeps) addNightPlaces(o *vesselObservation) error {
	if d.passageLog == nil {
		return nil
	}
	store := d.passageLog()
	if store == nil {
		return nil
	}
	passages, err := store.ListPassages()
	if err != nil {
		return err
	}
	hidden, err := store.hiddenPassageSpans()
	if err != nil {
		return err
	}
	open, err := openPassage(store)
	if err != nil {
		return err
	}
	o.LastNightPlace = boatPlaceForNight(passages, hidden, open, o.nightStart, o.nightEnd)
	for i := range o.Nights {
		o.Nights[i].Place = boatPlaceForNight(passages, hidden, open, o.Nights[i].start, o.Nights[i].end)
	}
	return nil
}

// boatPlaceForNight is where the logbook puts the boat for the night from
// start to end: the arrival place of the last passage that ended before the
// night, provided no passage was under way during it and no hidden passage
// moved the boat since. A passage still under way (open, nil when none) began
// before the night ended if it overlaps it, as one that has ended would.
// Anything less certain is "not known".
func boatPlaceForNight(passages []passageRecord, hidden [][2]time.Time, open *logbookOpen, start, end time.Time) string {
	if open != nil && open.start.Before(end) {
		return "under way on a passage"
	}
	var arrived *passageRecord
	for i := range passages {
		p := &passages[i]
		if p.Start.Before(end) && p.End.After(start) {
			return "under way on a passage"
		}
		if !p.End.After(start) && (arrived == nil || p.End.After(arrived.End)) {
			arrived = p
		}
	}
	if arrived == nil || arrived.ToName == "" {
		return placeNotKnown
	}
	if hiddenBetween(hidden, arrived.End, end) {
		return placeNotKnown
	}
	return arrived.ToName
}

// hiddenBetween says a hidden passage overlaps the span from one time to the
// other.
func hiddenBetween(hidden [][2]time.Time, from, to time.Time) bool {
	for _, h := range hidden {
		if h[1].After(from) && h[0].Before(to) {
			return true
		}
	}
	return false
}

// ── registry record ──────────────────────────────────────────────────────

var mateToolGetVesselStatus = mateTool{
	name:      "get_vessel_status",
	effect:    effectReads,
	audiences: audienceReviewsAndMCP,
	function: openRouterFunctionDef{
		Description: "Read one snapshot of the boat as it is now, built from the operator's own roles and equipment: " +
			"power (house bank charge, voltage and current, solar watts, DC load), every tank with its level and " +
			"alarm levels, the surroundings (depth, true wind and gust, barometric pressure and its three hour " +
			"change), the engines and the anchor, with the Anchor Watch's own low-water clearance check for the boat's spot " +
			"(anchor.low_water: the sounder depth now, the depth at the next low and how it was worked out (method: the tide station's prediction, or the tide model's when tide_is_model is true, " +
			"or calibrated against the sounder's own readings here, which comes with a 95% half width to quote as \"2.4 m, plus or minus 0.2\", " +
			"the hours of readings, the shallowest sounded spot, the next high and a note when the tide here does not follow the station), " +
			"the draft, the clearance and the margin the operator set in Settings, Anchor Watch, which can be linked as [Anchor Watch settings](/settings/anchor-watch); " +
			"Helmcentral has no chart, and the sounder depth is the depth at the boat's own position), the active and ignored alarms, the sensor checks (frozen, " +
			"impossible and silent sensors), the current plan's next stop (plan_next_stop) with its distance from the boat, and " +
			"observations: odd things below an alarm, such as the house bank draining faster overnight than usual. " +
			"Use it for \"status\", \"how's the boat\", \"quick update\" and the like, and copy its figures: values are " +
			"SI with a display figure in the operator's units. A reading that cannot be given has a missing reason " +
			"and no value, and an empty observations list does not cover anything listed in observations_unchecked.",
		Parameters: json.RawMessage(`{"type": "object", "properties": {}}`),
	},
	execute: plainTool(assistantToolDeps.executeGetVesselStatus),
	subject: fixedSubject("the boat's status"),
	describe: func(args json.RawMessage) string {
		return "Reading the boat's status…"
	},
}

// ── production wiring ────────────────────────────────────────────────────

// liveOwnShipTelemetry is the own-ship reader over the delta-stream snapshot.
func liveOwnShipTelemetry(now time.Time) (telemetryReader, error) {
	t := globalSignalKSnapshot.selfTelemetryAt(now)
	if !t.HasSelf() {
		return nil, errSignalKNoSelf
	}
	return t, nil
}

// recentTrueWindGustKts is the Wind tile's true-wind gust for the last ten
// minutes, from the in-memory buffer (ADR 0130).
func recentTrueWindGustKts() (float64, bool) {
	kts, ok := computeMaxGustTrueKtsFor([]string{vesselStatusGustWindow})[vesselStatusGustWindow]
	return kts, ok && kts >= 0
}

// currentAnchorWatch copies the anchor watch out from under its lock.
func currentAnchorWatch() (anchorWatchData, bool, string) {
	anchorWatchMu.RLock()
	defer anchorWatchMu.RUnlock()
	if anchorWatchState == nil {
		return anchorWatchData{}, false, anchorWatchLoadErr
	}
	return *anchorWatchState, true, ""
}

// overnightForStatus is the dawn projection's own result, from the same cache
// the Battery & Power tile fills, so the two never disagree about the nights.
// The reason is set when the nights cannot be looked at at all.
func overnightForStatus(now time.Time) (overnightResult, string) {
	paths, err := overnightMeasurementPaths()
	if err != nil {
		return overnightResult{}, "the roles are unreadable: " + err.Error()
	}
	if paths.Soc == "" {
		return overnightResult{}, "no house bank role set"
	}
	state, err := fetchSignalKVesselState()
	lat, lon, ok := positionForSun(state)
	if err != nil || !ok {
		return overnightResult{}, "no usable boat position, which the night windows need"
	}
	result := globalOvernightCache.get(now, lat, lon, paths.cacheKey(), func() overnightResult {
		return computeOvernight(now, boatTimeForState(state, err), lat, lon, paths, dawnLinearFallbackEnabled(), influxTelemetryConfigured(), queryInfluxPathRange)
	})
	return result, ""
}
