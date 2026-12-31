package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// This file holds the tool registry (mateTools, ADR 0172), dispatch, and the
// helpers several tools share. The first tools' records and handlers
// (ADR 0093) live in assistant_tools_places.go, _forecast.go and _library.go.
// Every dependency is injected via
// assistantToolDeps so tests never need a live SignalK connection, a
// registered WASM plugin, or a real place-names provider round trip - the same
// injectable-func idiom forecastWarningsFetcher (forecast_warnings_fetcher.go)
// already uses.

// assistantMaxForecastDays bounds get_wind_forecast.days. Ten days matches
// weatherForecast's own cap (weather_providers.go).
const assistantMaxForecastDays = 10

// assistantMaxTideDays bounds get_tides.days. Eight days is what the BOM
// tide provider actually predicts ahead (see tideToday's docs and the
// get_tides note below) - asking for more would silently return a shorter
// window than requested.
const assistantMaxTideDays = 8

// assistantMaxToolResultChars caps one tool result's JSON encoding. This is
// a chat-context budget, not a correctness limit - a huge tool result eats
// into the model's window and cost for no benefit, since a skipper's
// question never needs more than a handful of days of hourly detail. See
// capToolResultJSON.
const assistantMaxToolResultChars = 12000

// assistantFindPlacesMaxQueryRunes bounds find_places.query before it
// reaches the configured place-names provider (osm-overpass or Google
// Places, per settings) and, from there, a live network request to
// whatever host that provider is configured against - the only outbound
// path for attacker-chosen bytes besides openrouter.ai itself (M-4
// finding). A real feature name, including the "Name, Qualifier" two-part
// form the prompt's rung-2 fallback uses (e.g. "Bona Bay, Gloucester
// Island"), never needs anywhere near this many characters; a query this
// long is far more likely to be an attempt to smuggle something else -
// vessel position, document contents - into the mirror operator's logs
// than a genuine search.
const assistantFindPlacesMaxQueryRunes = 80

// assistantFindPlacesQueryPattern is the character allowlist find_places.
// query must match. It covers what a real place name plausibly contains:
// letters in any script (a great many charted names are not ASCII),
// digits, spaces, and the handful of punctuation marks that actually turn
// up in real names or the "Name, Qualifier" query form - apostrophe,
// hyphen, period, comma, ampersand, and parentheses. Anything else
// (control characters, JSON/XML metacharacters, backslashes, quotes) is
// rejected outright rather than stripped, so the model is told plainly
// instead of having its query silently mangled (AGENTS.md's fallback
// policy).
var assistantFindPlacesQueryPattern = regexp.MustCompile(`^[\p{L}\p{N} .,'&()-]+$`)

// legPaceFunc is the learned pace fitted as at now (learnedPaceModel).
type legPaceFunc func(ctx context.Context, now time.Time) (*legPaceModel, error)

// assistantToolDeps are every real-world dependency the tools need,
// injected so tests supply fakes/stubs instead of a live SignalK, WASM
// plugin registry, place-names provider or InfluxDB connection.
type assistantToolDeps struct {
	now         func() time.Time
	vesselState func() (vesselStateData, error)
	// pathHasData reports whether a SignalK data path (no notifications.
	// prefix) currently has a value in the live self tree. get_active_alarms
	// uses it so a bus alarm only names a path the history tools can read.
	// nil means no path is known to have data.
	pathHasData func(path string) bool
	weather     func() (weatherProvider, string, error)
	waves       func() (waveProvider, string, error)
	tides       func() (tideProvider, string, error)
	// placeNames resolves the currently configured place-names provider
	// (ui.place_name_provider) for find_places, the same
	// placeNameProviderResolver shape place_name.go uses - read fresh on
	// every call so a Settings change takes effect on the very next lookup.
	placeNames placeNameProviderResolver
	// offlineCoastline is the on-board shoreline anchorage_details reads
	// (ADR 0203). nil when the install has none; the tool then says so.
	offlineCoastline func() *offlineCoastlineReader
	// influxRange is estimate_passage's only I/O dependency: any SignalK
	// path's history over an explicit range, aggregated to fixed-size
	// buckets. Production wires queryInfluxPathRange (influx.go); tests
	// supply a canned series with no InfluxDB connection at all.
	influxRange func(path string, start, stop time.Time, every string) ([]telemetryPoint, error)
	// fuelRateInstances names the engines (item name and propulsion instance)
	// the operator mapped, so estimate_passage never guesses engine names and
	// can say which item a silent path belongs to. nil when none is
	// configured - executeEstimatePassage then says engines are not set up.
	fuelRateInstances func() ([]vesselEngineSetting, error)
	// engineSignature is the signature state (signatureCarried, signatureMissing
	// or signatureUnknown) of propulsion.<instance>, so an engine with no
	// logged fuel rate or RPM is blamed on its mapping only when the source is
	// known never to carry RPM, not when the engine simply did not run.
	engineSignature func(instance string) string
	// fuelAboardM3 is the vessel's current fuel volume (helmcentral.fuel.volume,
	// ADR 0084 - the same derived path the Tanks tile reads), for
	// estimate_passage's fuel margin. ok is false whenever the figure is
	// not currently defined (no tank reporting both a level and a
	// capacity, or the input too stale to publish - see
	// freshEnoughToPublish), which estimate_passage reports as "unknown"
	// rather than a fabricated zero.
	fuelAboardM3 func() (float64, bool)
	// legPace is the boat's learned cruise pace, the model passage plan legs are
	// timed on, or why there is none. estimate_passage times a run on it. Nil
	// reads as the passage record not being available. It is given the clock the run
	// is timed at, so the pace is fitted at the same moment.
	legPace legPaceFunc
	// help names the embedded help pages read_help serves
	// (assistant_help.go). Production returns globalHelp, loaded once
	// at startup; tests inject a fixed slice with no embedding involved.
	help func() []helpPage
	// documents is the boat's document library (ADR 0106), read fresh on
	// every call for search_documents and read_document - production
	// returns globalDocumentStore; tests inject a t.TempDir()-backed
	// *documentStore with no upload/indexer pipeline involved. nil (the
	// zero value in a test that never sets it) is a real possibility, not
	// just a test artefact: this store is optional the same way help
	// is, so both tools report a plain error rather than panicking when
	// it's unset.
	documents func() *documentStore
	// inbox is the Inbox (ADR 0279) read_inbox lists and reads. nil, or a nil
	// store, makes the tool fail plainly.
	inbox func() *inboxStore
	// documentSearchReadiness is search_documents' seam into
	// hybridDocumentSearch's semantic side (E1d, documents_hybrid.go) -
	// checkAssistantReadiness's own signature, mirroring documentIndexer's
	// readiness field. nil (a test that never sets it, same as every other
	// field here) means semantic search is simply unavailable to this call:
	// hybridDocumentSearch treats that exactly like a Problem, not an error,
	// so every existing search_documents test that predates E1d keeps
	// working unchanged, keyword-only.
	documentSearchReadiness func() (assistantReadiness, string, error)
	// nearbyVessels resolves the live AIS list around the vessel's own
	// position, capped at limit and sorted by range - production wires
	// fetchSignalKNearbyVesselsLimit (signalk.go, ADR 0128), reading fresh
	// on every call the same way vesselState does, so a target that just
	// came into range reaches get_nearby_vessels on the very next question.
	nearbyVessels func(selfLat, selfLon float64, now time.Time, limit int) ([]nearbyVessel, error)
	// contacts is get_nearby_vessels' own seam into the sighting log
	// (globalNearbyContactStore, nearby_contacts.go) for in_range_since and
	// past_sightings - nil (a test that never sets it, same as documents
	// and help above) is a real possibility, not just a test artefact: the
	// store might not be initialised yet, and get_nearby_vessels treats
	// that as "no sighting history available" rather than an error.
	contacts func() *nearbyContactStore
	// webSearch backs search_web (ADR 0159). nil unless the operator has
	// switched web search on, in which case the tool is not offered either;
	// a call that arrives anyway is refused rather than guessed at.
	webSearch func(ctx context.Context, query string) ([]assistantWebResult, error)
	// searchUsage collects what a tool's own model calls cost, a web search or an
	// invoice read, for the run's cost. nil where no run reports it.
	searchUsage *assistantUsageSink
	// signalKPositionHistory is get_nearby_vessels' seam into the SignalK
	// History API (fetchSignalKPositionHistory, signalk.go, ADR 0128) for a
	// vessel's own logged dwell at its current position - a separate,
	// usually more precise figure than the sighting log's in_range_since,
	// that lights up once the boat's InfluxDB writer records other vessels
	// (today it records self only).
	signalKPositionHistory func(mmsi string, from, to time.Time, resolutionSeconds int) ([]signalKHistoryPoint, error)
	// signalKDiagnostics is check_signalk_paths' whole view of the live
	// SignalK snapshot (Mate diagnostics, ADR 0131-a): connection status, last
	// message time, and every leaf currently in the self tree with its
	// value/source/declared timestamp. Production wires
	// signalKDiagnosticsFromGlobalSnapshot (assistant_diagnostics.go); tests
	// inject a fixed snapshot with no live SignalK connection at all.
	signalKDiagnostics func(now time.Time) signalKDiagnosticsSnapshot
	// activeAlarms is get_active_alarms' only dependency: the same list the
	// alarm card and banner show (ADR 0175). Production wires activeAlarms;
	// nil is an error, never an empty list.
	activeAlarms func() []alarmStatus
	// alarmLog is the alarm log get_alarm_context reads for raised and cleared
	// history (ADR 0226). Production returns globalAlarmLogStore; nil, or a nil
	// store, is reported as absent, never as an empty history.
	alarmLog func() *alarmLogStore
	// unusualReadings is get_unusual_readings' and the watch report's reader of
	// the learned normal (ADR 0276): a past window scored against the saved
	// model, for every engine and the house bank or the one subject named.
	// Production wires scoreUnusualAll, given the operator's answers; nil is not
	// wired, and the tool says so.
	unusualReadings func(ctx context.Context, since, until time.Time, subject unusualSubject, answers []normalAnswer) unusualResult
	// unusualAnswers is the operator's answers about unusual stretches, so the tool can say which stretches were already answered. nil is not
	// wired; an error is an unreadable store. Neither reads as no answers.
	unusualAnswers func() ([]normalAnswer, error)
	// influxLastRecorded is get_last_recorded's only I/O dependency: the most
	// recent recorded point for every measurement/source pair matching a
	// path-prefix and/or source filter, within a lookback window. Production
	// wires queryInfluxLastRecorded (influx.go); tests supply a canned slice
	// with no InfluxDB connection at all.
	influxLastRecorded func(pathPrefix, source string, lookbackDays int) ([]influxLastRecordedRow, error)
	// influxPathHistoryStat is get_path_history's I/O dependency for one
	// aggregate statistic (min/mean/max) of a path's history over an
	// explicit range, aggregated to fixed-size buckets, optionally scoped to
	// one source. Production wires queryInfluxPathStatRange (influx.go). It
	// takes ctx - executeGetPathHistory's own tool ctx - rather than building
	// its own context.Background() timeout internally, and is called
	// concurrently (min/mean/max, alongside influxPathHistoryFirstLast
	// below) so cancelling that ctx stops every one of them and the worst
	// case is one shared timeout rather than the sum of four sequential ones
	// (a code-review finding, 2026-09-25).
	influxPathHistoryStat func(ctx context.Context, path, source string, start, stop time.Time, every, aggFn string) ([]telemetryPoint, error)
	// influxPathHistoryFirstLast is get_path_history's other I/O dependency:
	// the path's actual first/last recorded sample time over the same range,
	// as opposed to influxPathHistoryStat's bucket-START-labelled series -
	// see queryInfluxPathFirstLast's own doc comment (influx.go) for why the
	// two are not the same timestamp. Production wires queryInfluxPathFirstLast.
	influxPathHistoryFirstLast func(ctx context.Context, path, source string, start, stop time.Time) (first, last time.Time, found bool, err error)
	// today is the boat's calendar day (UTC midnight), worked out by the
	// server from the boat's zone (boat_today.go, ADR 0230) - never the
	// server's own date and never supplied by a client. The maintenance tools
	// compute every rule status against it (ADR 0145). The zero value means
	// the day is not known, and list_maintenance then fails rather than guess.
	today time.Time
	// todayErr is why today is zero, when the day lookup said why: no fix
	// yet, or a zone that can't be worked out. requireToday refuses with it.
	todayErr error
	// watches is start_watch's registry (ADR 0160). Production wires
	// globalAssistantWatches; nil (a test that never sets it) makes the tool
	// fail plainly rather than start nothing.
	watches *assistantWatchRegistry
	// conversations is the chat history store search_conversations and
	// read_conversation read (ADR 0161). Production returns
	// globalAssistantStore; nil, or a nil store, makes both tools fail
	// plainly.
	conversations func() *assistantStore
	// passageLimits reads the operator's go/no-go thresholds
	// (assistant.passage_limits) fresh on every call, for
	// assess_passage_window. nil is an error, never empty limits.
	passageLimits func() (passageLimits, error)
	// anchorSettings reads the Anchor settings (bow roller height, chain,
	// scope method, LOA, the clearance the operator wants at low water) fresh
	// on every call, for anchorage_details' depth checks. nil is an error,
	// never default settings.
	anchorSettings func() (anchorageBoatSettings, error)
	// vesselView reads the operator's roles (house bank, alternators,
	// engines) fresh on every call, for show_telemetry_chart. nil is an
	// error, never an empty vessel.
	vesselView func() (vesselView, error)
	// displayUnits is the Settings units choice, "metric" or "imperial",
	// which show_telemetry_chart converts SI values into. nil is an error.
	displayUnits func() (string, error)
	// siUnit is the SI unit the boat declares for a path (meta.units), or ""
	// when it declares none.
	siUnit func(path string) string
	// influxPathSources lists the distinct $source values that logged a path
	// in a range, so show_telemetry_chart can refuse to average two devices.
	// Production wires queryInfluxPathSources; nil is an error.
	influxPathSources func(ctx context.Context, path string, start, stop time.Time) ([]string, error)
	// passageLog is the Passages logbook (ADR 0176) list_passages and
	// get_cruise_summary read (ADR 0219). Production returns
	// globalPassageStore; nil, or a nil store, makes both tools fail plainly.
	passageLog func() *passageStore
	// cards is the turn's side channel for card payloads too large for the
	// model's tool result. nil means the tools put no card out of band.
	cards *assistantCardSink

	// The next dependencies are get_vessel_status' (ADR 0222). Every one is
	// required: the tool reports which are not wired rather than treating the
	// boat as empty.
	//
	// telemetry is the live own-ship reader, ADR 0178; errSignalKNoSelf when
	// SignalK has delivered nothing.
	telemetry func(now time.Time) (telemetryReader, error)
	// sourceItems are the equipment items that own a SignalK source, the tanks
	// among them.
	sourceItems func() ([]sourceItem, error)
	// tankDefaults are the tank alarm levels each kind uses unless its item
	// overrides them (ADR 0214).
	tankDefaults func() tankAlarmDefaults
	// derivedPaths are the helmcentral.* values and their ages, the pressure
	// change among them (ADR 0095).
	derivedPaths func(now time.Time) (map[string]*float64, map[string]float64)
	// barometerWindow is the recorded barometer readings of the last three
	// hours, so the three hour change is only given once they cover about
	// that long.
	barometerWindow func(now time.Time) []telemetryPoint
	// trueWindGustKts is the strongest true wind recorded in the last ten
	// minutes, the Wind tile's gust figure.
	trueWindGustKts func() (float64, bool)
	// engineStates says which engines are keyed off (ADR 0163-a).
	engineStates func(now time.Time) map[string]engineStateInfo
	// ignoredAlarms are the titles of the network alarms the operator stopped
	// showing (ADR 0207).
	ignoredAlarms func() []string
	// anomalyReading is the sensor checks' latest tick (ADR 0132).
	anomalyReading func() (anomalyReading, bool)
	// anchorWatch is the anchor watch, and the message when its file could not
	// be loaded.
	anchorWatch func() (watch anchorWatchData, active bool, loadErr string)
	// overnight is the house bank's recent nights (electrical_overnight.go).
	// It returns a reason when the nights cannot be looked at at all.
	overnight func(now time.Time) (overnightResult, string)
	// tileTide is the tide the Depth and Tide tile shows: the configured
	// station's /api/tide-today body (ADR 0229).
	tileTide func(ctx context.Context, state vesselStateData, now time.Time) (tideTodayResponse, error)
	// calibrateLowWater lays the local tide calibration (ADR 0274) on the
	// low-water check. nil is no calibration, so the check is the station's.
	calibrateLowWater func(state vesselStateData, watch anchorWatchData, active bool) lowWaterCalibrator
	// tileDepthTrend is the tile's depth trend, the /api/depth-trend body.
	tileDepthTrend func(ctx context.Context, window string) depthTrendResponse
	// hotWater is the heater's status and settings, for hot_water_status. nil
	// is an error, never a heater that is off.
	hotWater func() (hotWaterStatus, hotWaterSettings, error)
}

// assistantCardSink carries a card from the tool that built it to the run,
// beside the capped text the model reads. A tool puts the card under the exact
// result text it returned; the run takes it back out under that same text once
// the round is done. Results that are equal text hold equal cards, so a
// duplicated call hands out one card per call and none is lost or shared.
type assistantCardSink struct {
	mu       sync.Mutex
	byResult map[string][]mateCard
}

func newAssistantCardSink() *assistantCardSink {
	return &assistantCardSink{byResult: map[string][]mateCard{}}
}

func (s *assistantCardSink) put(result string, c mateCard) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byResult[result] = append(s.byResult[result], c)
}

func (s *assistantCardSink) take(result string) []mateCard {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.byResult[result]
	if len(q) == 0 {
		return nil
	}
	if len(q) == 1 {
		delete(s.byResult, result)
	} else {
		s.byResult[result] = q[1:]
	}
	return q[:1]
}

// takeCards makes assistantToolDeps an assistantCardSource.
func (d assistantToolDeps) takeCards(result string) []mateCard {
	if d.cards == nil {
		return nil
	}
	return d.cards.take(result)
}

// assistantProductionToolDeps wires the real dependencies: the live vessel
// state and the settings-configured weather/wave/tide/place-names providers.
func assistantProductionToolDeps(settingsPath string) assistantToolDeps {
	return assistantToolDeps{
		now:         time.Now,
		vesselState: fetchSignalKVesselState,
		pathHasData: func(path string) bool {
			return globalSignalKSnapshot.liveSelfTelemetry(time.Now().UTC()).Sample(path).Present
		},
		weather: func() (weatherProvider, string, error) {
			return resolveWeatherProvider(settingsPath)
		},
		waves: func() (waveProvider, string, error) {
			return resolveWaveProvider(settingsPath)
		},
		tides: func() (tideProvider, string, error) {
			return resolveTideProvider(settingsPath)
		},
		placeNames: func() (placeNameProvider, string, error) {
			return resolvePlaceNameProvider(settingsPath)
		},
		offlineCoastline:  offlineCoastlineReaderFor(settingsPath),
		influxRange:       queryInfluxPathRange,
		fuelRateInstances: configuredEngineInstances(settingsPath),
		engineSignature:   liveEngineSignature,
		fuelAboardM3:      fuelAboardM3FromDerivedPaths,
		legPace:           learnedPaceModel,
		help:              func() []helpPage { return globalHelp },
		documents:         func() *documentStore { return globalDocumentStore },
		inbox:             func() *inboxStore { return globalInboxStore },
		documentSearchReadiness: func() (assistantReadiness, string, error) {
			return checkAssistantReadiness(settingsPath)
		},
		nearbyVessels: func(selfLat, selfLon float64, now time.Time, limit int) ([]nearbyVessel, error) {
			excluded := []string{fetchSignalKSelfName()}
			return fetchSignalKNearbyVesselsLimit(selfLat, selfLon, now, excluded, limit)
		},
		contacts: func() *nearbyContactStore { return globalNearbyContactStore },
		signalKPositionHistory: func(mmsi string, from, to time.Time, resolutionSeconds int) ([]signalKHistoryPoint, error) {
			return fetchSignalKPositionHistory(settingsPath, mmsi, from, to, resolutionSeconds)
		},
		signalKDiagnostics:         signalKDiagnosticsFromGlobalSnapshot,
		activeAlarms:               func() []alarmStatus { return withoutSecurityAlarms(activeAlarms()) },
		alarmLog:                   func() *alarmLogStore { return globalAlarmLogStore },
		influxLastRecorded:         queryInfluxLastRecorded,
		influxPathHistoryStat:      queryInfluxPathStatRange,
		influxPathHistoryFirstLast: queryInfluxPathFirstLast,
		watches:                    globalAssistantWatches,
		conversations:              func() *assistantStore { return globalAssistantStore },
		passageLimits:              passageLimitsFromSettingsFile(settingsPath),
		anchorSettings:             anchorSettingsFromSettingsFile(settingsPath),
		vesselView:                 func() (vesselView, error) { return loadVesselView(settingsPath) },
		displayUnits:               displayUnitsFromSettingsFile(settingsPath),
		tileTide: func(ctx context.Context, state vesselStateData, now time.Time) (tideTodayResponse, error) {
			// The tide service takes no context, so a cancelled turn is
			// caught before the read and not during it.
			if err := ctx.Err(); err != nil {
				return tideTodayResponse{}, err
			}
			resp, _, err := buildTideToday(settingsPath, now, func() tideBoatFix { return tideBoatFixOf(state, nil) })
			return resp, err
		},
		calibrateLowWater: liveLowWaterCalibrator,
		hotWater:          hotWaterForMate,
		tileDepthTrend: func(ctx context.Context, window string) depthTrendResponse {
			return buildDepthTrend(window)
		},
		siUnit:            func(path string) string { return unitForAlarmPath(globalSignalKSnapshot, path) },
		influxPathSources: queryInfluxPathSources,
		passageLog:        func() *passageStore { return globalPassageStore },
		cards:             newAssistantCardSink(),
		telemetry:         liveOwnShipTelemetry,
		sourceItems:       listSourceItems,
		tankDefaults:      currentTankAlarmDefaults,
		derivedPaths:      computeDerivedPaths,
		trueWindGustKts:   recentTrueWindGustKts,
		barometerWindow:   func(now time.Time) []telemetryPoint { return barometerHistory.since(now.Add(-pressureTrendWindow)) },
		engineStates:      func(now time.Time) map[string]engineStateInfo { return engineStatesFor(globalSignalKSnapshot, now) },
		ignoredAlarms:     ignoredAlarmTitles,
		anomalyReading:    globalAnomalySlot.get,
		anchorWatch:       currentAnchorWatch,
		overnight:         overnightForStatus,
		unusualReadings: func(ctx context.Context, since, until time.Time, subject unusualSubject, answers []normalAnswer) unusualResult {
			return scoreUnusualAll(ctx, productionNormalScoreDeps(settingsPath), since, until, subject, answers)
		},
		unusualAnswers: listNormalAnswers,
	}
}

// fuelAboardM3FromDerivedPaths reads helmcentral.fuel.volume (ADR 0084) from
// derivedPathValues, the same map-of-latest-values signalk_paths.go already
// reads from to answer the gauge-values stream. ok is false when the value
// is nil - not currently defined, never a fabricated zero (AGENTS.md's
// fallback policy).
func fuelAboardM3FromDerivedPaths() (float64, bool) {
	value := derivedPathValues()[fuelVolumePath]
	if value == nil {
		return 0, false
	}
	return *value, true
}

// configuredEngineInstances returns a reader of the propulsion instances the
// operator chose in Vessel settings, in the order saved, from settingsPath.
// It returns nil, nil when none is configured, which estimate_passage reports
// as engines not being set up. An unreadable vessel block is an error, kept
// distinct from not-configured.
func configuredEngineInstances(settingsPath string) func() ([]vesselEngineSetting, error) {
	return func() ([]vesselEngineSetting, error) {
		vessel, err := loadVesselView(settingsPath)
		if err != nil {
			return nil, err
		}
		var instances []vesselEngineSetting
		for _, engine := range vessel.Engines {
			if engine.Instance != "" {
				instances = append(instances, engine)
			}
		}
		return instances, nil
	}
}

// liveEngineSignature judges propulsion.<instance> from the live tree and the
// logged history.
func liveEngineSignature(instance string) string {
	source := sourcePath(sourceEngine, instance)
	live := liveCarriesSignature(globalSignalKSnapshot.liveSelfTelemetry(time.Now().UTC()), sourceEngine, source)
	return signatureState(live, currentSourceRecord(), sourceEngine, source)
}

// ── tool definitions (OpenRouter/OpenAI function-calling schemas) ──────────

// ── the tool registry ───────────────────────────────────────────────────

// mateTool is one Mate tool as one record (ADR 0172). The definition offered
// to the model, dispatch, the status line, result collection and availability
// all derive from the records in mateTools, so adding a tool is one record
// and one handler, with no switch to remember.
type mateTool struct {
	// name is the tool's one spelling. The registry stamps it into the
	// definition's function name, so function.Name stays empty.
	name     string
	function openRouterFunctionDef
	// effect says whether the tool only reads. A tool that has not said is
	// offered to no one but the operator in chat (ADR 0259).
	effect mateEffect
	// audiences says who besides the operator in chat may call the tool: alarm
	// reviews, watch reviews and outside assistants. Each audience is decided
	// here, one by one; an audience left undecided is not granted, and a tool
	// that does not only read is granted to none of them.
	audiences mateAudiences
	// drawsCard says the handler puts a card in the run's card sink for the
	// reply to carry. It is a fact about the handler, kept apart from effect:
	// a card changes no state, but a review has a live sink and must not
	// pick one up, so no review may call such a tool. An outside assistant
	// may, because its sink is nil and the tool then draws nothing (ADR 0259).
	drawsCard bool
	// execute runs the tool. The outcome is what the run's trace records about
	// how it ran (find_places: cache hit or miss); a tool with nothing to
	// report returns the zero outcome, which plainTool does for it.
	execute func(d assistantToolDeps, ctx context.Context, args json.RawMessage) (string, assistantToolOutcome, error)
	// describe renders the one-line status shown while the call runs.
	describe func(args json.RawMessage) string
	// subject says what the call looks at, in a few words with no verb, for a
	// line that lists several lookups ("tides near Mackay"). Every tool has one.
	subject func(args json.RawMessage) string
	// collect, when set, lifts something out of the tool's result into the
	// run's reply after the round (propose_changes, fill_form). A result it
	// cannot read is an error, never skipped.
	collect func(result string, reply *assistantReply) error
	// available, when set, says whether the tool is on offer for these deps.
	// Unavailable means absent from the request and refused by execute (web
	// search off, ADR 0159). Nil means always available.
	available func(d assistantToolDeps) bool
}

// mateEffect is what a tool does to the boat and to Helmcentral's state.
// Its zero value is undecided, which grants a tool to no audience.
type mateEffect uint8

const (
	effectUndecided mateEffect = iota
	// effectReads: reads the boat, Helmcentral's stores or the web, and changes
	// nothing.
	effectReads
	// effectActs: proposes or makes a change, remembers, starts work or fills
	// a form.
	effectActs
)

// mateAccess is a tool's decision for one audience. Its zero value is
// undecided, which is not granted.
type mateAccess uint8

const (
	accessUndecided mateAccess = iota
	accessDenied
	accessGranted
)

// mateAudiences holds a tool's decision for each audience besides the operator
// in chat.
type mateAudiences struct {
	alarmReview mateAccess
	watchReview mateAccess
	mcp         mateAccess
}

// The decisions most tools share.
var (
	audienceReviewsAndMCP = mateAudiences{alarmReview: accessGranted, watchReview: accessGranted, mcp: accessGranted}
	// A watch review may also search the web when the operator turns that on;
	// an alarm review and an outside assistant may not.
	audienceWatchReviewOnly = mateAudiences{alarmReview: accessDenied, watchReview: accessGranted, mcp: accessDenied}
	audienceMCPOnly         = mateAudiences{alarmReview: accessDenied, watchReview: accessDenied, mcp: accessGranted}
	audienceNobody          = mateAudiences{alarmReview: accessDenied, watchReview: accessDenied, mcp: accessDenied}
)

type mateAudience uint8

const (
	audienceAlarmReview mateAudience = iota
	audienceWatchReview
	audienceMCP
)

// reaches reports whether the tool may be called by the audience. It fails
// closed: the audience must be granted, the tool must only read, and a tool
// that draws a card never reaches a review, whose card sink is live.
func (t mateTool) reaches(a mateAudience) bool {
	if t.effect != effectReads {
		return false
	}
	if t.drawsCard && a != audienceMCP {
		return false
	}
	switch a {
	case audienceAlarmReview:
		return t.audiences.alarmReview == accessGranted
	case audienceWatchReview:
		return t.audiences.watchReview == accessGranted
	case audienceMCP:
		return t.audiences.mcp == accessGranted
	}
	return false
}

// reachesAudience reports whether the registry has a tool of that name that
// the audience may call.
func reachesAudience(name string, a mateAudience) bool {
	t := lookupMateTool(name)
	return t != nil && t.reaches(a)
}

// mateTools is every Mate tool, in the order the model is offered them.
// search_web stays last: it is the only conditional tool.
var mateTools = []mateTool{
	mateToolFindPlaces,
	mateToolAnchorageDetails,
	mateToolMarinaDetails,
	mateToolGetWindForecast,
	mateToolGetTides,
	mateToolEstimatePassage,
	mateToolRouteDistance,
	mateToolPlanTidalDeparture,
	mateToolAssessPassageWindow,
	mateToolReadHelp,
	mateToolSearchDocuments,
	mateToolReadDocument,
	mateToolReadInbox,
	mateToolSearchConversations,
	mateToolReadConversation,
	mateToolGetNearbyVessels,
	mateToolGetActiveAlarms,
	mateToolGetAlarmContext,
	mateToolGetUnusualReadings,
	mateToolCheckSignalKPaths,
	mateToolGetLastRecorded,
	mateToolGetPathHistory,
	mateToolShowTelemetryChart,
	mateToolShowWindRose,
	mateToolShowTile,
	mateToolListPassages,
	mateToolGetCruiseSummary,
	mateToolFindEquipment,
	mateToolListMaintenance,
	mateToolHotWaterStatus,
	mateToolGetMaintenanceLog,
	mateToolListAlarmRules,
	mateToolListWatches,
	mateToolGetWatchRuns,
	mateToolRunWatchNow,
	mateToolDescribeRecordType,
	mateToolListRecords,
	mateToolGetRecord,
	mateToolProposeChanges,
	mateToolLogInvoices,
	mateToolSavePlace,
	mateToolRememberFact,
	mateToolStartWatch,
	mateToolGetVesselParticulars,
	mateToolGetPlans,
	mateToolGetVesselStatus,
	mateToolInspectForm,
	mateToolFillForm,
	mateToolSearchWeb,
}

func lookupMateTool(name string) *mateTool {
	for i := range mateTools {
		if mateTools[i].name == name {
			return &mateTools[i]
		}
	}
	return nil
}

func mateToolAvailable(d assistantToolDeps, name string) bool {
	t := lookupMateTool(name)
	return t != nil && t.availableTo(d)
}

// availableTo reports whether the tool is on offer for these deps.
func (t mateTool) availableTo(d assistantToolDeps) bool {
	return t.available == nil || t.available(d)
}

// assistantToolDefinitions is the tool list offered to the model: the records
// available to d, rendered as OpenRouter function-calling schemas. Web search
// off means search_web is not in the request at all (ADR 0159).
func assistantToolDefinitions(d assistantToolDeps) []openRouterTool {
	tools := make([]openRouterTool, 0, len(mateTools))
	for _, t := range mateTools {
		if !t.availableTo(d) {
			continue
		}
		tools = append(tools, t.definition())
	}
	return tools
}

// definition renders the record as a function-calling schema, with the
// registry's name stamped in.
func (t mateTool) definition() openRouterTool {
	fn := t.function
	fn.Name = t.name
	return openRouterTool{Type: "function", Function: fn}
}

func (d assistantToolDeps) definitions() []openRouterTool { return assistantToolDefinitions(d) }

// ── dispatch ────────────────────────────────────────────────────────────

// execute runs one tool call by name and returns its result as compact
// JSON, capped at assistantMaxToolResultChars (see capToolResultJSON). ctx
// is the tool round's context: assistant_run.go's runToolRound now runs one
// round's calls concurrently, one goroutine per call, all sharing this same
// ctx, so a cancelled run (the operator closes the tab, or the run's own
// timeout fires) is visible to every executeXxx below before it starts, and
// between its outbound calls where it makes more than one. None of the
// place-names provider (placeNameProvider.SearchPlaces), InfluxDB
// (queryInfluxPathRange) or the weather/wave/tide provider interfaces
// (weatherProvider.FetchForecast and friends) take a context today, so a
// request already in flight when ctx
// is cancelled still runs to completion - threading a context through those
// layers is out of scope here (backend performance audit, Tier 3).
func (d assistantToolDeps) execute(ctx context.Context, name string, args json.RawMessage) (string, assistantToolOutcome, error) {
	t := lookupMateTool(name)
	if t == nil {
		return "", assistantToolOutcome{}, fmt.Errorf("unknown tool %q", name)
	}
	if !t.availableTo(d) {
		return "", assistantToolOutcome{}, fmt.Errorf("%s is not available: it is switched off in Settings", name)
	}
	return t.execute(d, ctx, args)
}

// plainTool adapts a tool with nothing to report about how it ran.
func plainTool(fn func(d assistantToolDeps, ctx context.Context, args json.RawMessage) (string, error)) func(d assistantToolDeps, ctx context.Context, args json.RawMessage) (string, assistantToolOutcome, error) {
	return func(d assistantToolDeps, ctx context.Context, args json.RawMessage) (string, assistantToolOutcome, error) {
		result, err := fn(d, ctx, args)
		return result, assistantToolOutcome{}, err
	}
}

// describeAssistantToolCall renders the one-line status the SSE stream
// shows while a tool call is in flight (assistant_run.go), so the operator
// sees "Looking up Tongue Bay…" rather than a bare tool name.
func describeAssistantToolCall(name string, args json.RawMessage) string {
	if t := lookupMateTool(name); t != nil {
		return t.describe(args)
	}
	return fmt.Sprintf("Running %s…", name)
}

// describeAssistantToolSubject is what a call looks at, from its tool's
// subject; empty for a tool the registry does not know.
func describeAssistantToolSubject(name string, args json.RawMessage) string {
	if t := lookupMateTool(name); t != nil && t.subject != nil {
		return t.subject(args)
	}
	return ""
}

// fixedSubject is the subject of a tool whose arguments do not change it.
func fixedSubject(s string) func(json.RawMessage) string {
	return func(json.RawMessage) string { return s }
}

// quotedSubject is the subject of a tool that searches for something: the
// noun alone, or the noun for the query the model gave.
func quotedSubject(noun string, query func(args json.RawMessage) string) func(json.RawMessage) string {
	return func(args json.RawMessage) string {
		if q := strings.TrimSpace(query(args)); q != "" {
			return noun + " for “" + q + "”"
		}
		return noun
	}
}

// assistantLocationArgs is the {lat, lon, name} shape shared by
// get_wind_forecast and get_tides' arguments.
type assistantLocationArgs struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Days int     `json:"days"`
	Name string  `json:"name"`
}

// assistantWindForecastArgs is get_wind_forecast's own argument shape:
// assistantLocationArgs plus an optional course_deg, the vessel's intended
// course over ground. get_tides has no use for a course, so it keeps using
// bare assistantLocationArgs; this extra field is exclusive to
// get_wind_forecast. CourseDeg is a pointer so "the model left it out" (no
// relative-angle fields in the result at all) is distinguishable from a
// genuine course of 0 (due north).
type assistantWindForecastArgs struct {
	assistantLocationArgs
	CourseDeg *float64 `json:"course_deg"`
}

// assistantLocationLabel names a location argument set for a status line:
// the model-supplied name when given, otherwise the raw coordinates.
func assistantLocationLabel(args json.RawMessage) string {
	var a assistantLocationArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return "the requested position"
	}
	if name := strings.TrimSpace(a.Name); name != "" {
		return name
	}
	return fmt.Sprintf("%.4f,%.4f", a.Lat, a.Lon)
}

// clampAssistantDays applies a tool's days default/ceiling: <=0 becomes
// def, anything past max is capped at max. Never an error - a model that
// asks for 30 days of tides gets 8, not a failed call.
func clampAssistantDays(days, def, max int) int {
	if days <= 0 {
		return def
	}
	if days > max {
		return max
	}
	return days
}

// toolFallbackSeq numbers capToolResultJSON's fallback text.
var toolFallbackSeq atomic.Uint64

// capToolResultJSON marshals result (a pointer to one of the assistant*
// Result structs below) to compact JSON and, if the encoding exceeds
// assistantMaxToolResultChars, repeatedly calls shrink - which trims one
// item from the least essential list on result (e.g. the oldest hourly row)
// and reports whether it removed anything - re-marshaling after each trim,
// until the result fits or shrink has nothing left to remove.
//
// This is a chat-context budget, not the kind of upstream data problem
// AGENTS.md's fallback policy is about: a tool result truncated with an
// explicit "truncated": true marker is a legible partial answer the model
// can still parse, not a fabricated one. If shrink can't get there (or
// there is nothing to shrink), a minimal, always-valid fallback object is
// returned rather than chopping raw JSON bytes at a byte boundary, which
// could hand the model unparseable text instead of a short one.
func capToolResultJSON(result any, shrink func() bool) (string, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("marshal tool result: %w", err)
	}

	for len(data) > assistantMaxToolResultChars {
		if shrink == nil || !shrink() {
			// The card sink keys cards by result text, so the fallback is
			// numbered: two calls that both fall back must not share a key.
			n := toolFallbackSeq.Add(1)
			return fmt.Sprintf(`{"truncated":true,"note":"result too large to return in full even after trimming","fallback":%d}`, n), nil
		}
		data, err = json.Marshal(result)
		if err != nil {
			return "", fmt.Errorf("marshal tool result: %w", err)
		}
	}

	return string(data), nil
}

// trimTailToFit drops the fewest trailing rows whose encoded sizes, with a
// separator each, add up to over bytes: one cut instead of an encoding of the
// whole result after every row.
func trimTailToFit[T any](rows []T, over int) []T {
	cut, freed := 0, 0
	for cut < len(rows) && (cut == 0 || freed < over) {
		cut++
		if b, err := json.Marshal(rows[len(rows)-cut]); err == nil {
			freed += len(b) + 1
		}
	}
	return rows[:len(rows)-cut]
}

type assistantStationInfo struct {
	Name     string  `json:"name"`
	ID       string  `json:"id"`
	State    string  `json:"state,omitempty"`
	Timezone string  `json:"timezone,omitempty"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	// DistanceNm and BearingDeg are left out for a modelled tide: the point is the
	// place, so no station is a distance or bearing from it.
	DistanceNm *float64 `json:"distance_nm,omitempty"`
	BearingDeg *int     `json:"bearing_deg,omitempty"`
}

func roundTo2(value float64) float64 { return math.Round(value*100) / 100 }

// resolveTideStation picks the nearest station to (lat, lon) from the
// selected tide provider and fetches its chart. Every failure is returned
// without a tool name, which each caller puts in front; nothing is guessed when
// a piece is missing.
func (d assistantToolDeps) resolveTideStation(lat, lon float64) (assistantResolvedTideStation, error) {
	provider, providerID, err := d.tides()
	if err != nil {
		return assistantResolvedTideStation{}, err
	}

	followsPos := tideProviderPositionBased(provider)
	station, ok := nearestStation(provider, lat, lon)
	if !ok {
		if followsPos {
			return assistantResolvedTideStation{}, fmt.Errorf("tide provider %q: there is no usable position to take the tide from", providerID)
		}
		return assistantResolvedTideStation{}, fmt.Errorf("tide provider %q has no stations", providerID)
	}

	res, err := provider.FetchTideChart(station.StationID)
	if err != nil {
		return assistantResolvedTideStation{}, fmt.Errorf("tide provider %q: %w", providerID, err)
	}

	// The station's own timezone is preferred (it's the zone tide times are
	// actually meaningful in); the zone found at the station's position
	// (zoneAt) is the fallback for a station whose catalog entry carries no
	// timezone or names one this binary's embedded zoneinfo (backend/tzdata.go)
	// doesn't recognise.
	var loc *time.Location
	var timeBasis string
	if tz := strings.TrimSpace(station.Timezone); tz != "" {
		if l, lerr := time.LoadLocation(tz); lerr == nil {
			loc, timeBasis = l, tz
		}
	}
	if loc == nil {
		z, zerr := zoneAt(station.Lat, station.Lon)
		if zerr != nil {
			return assistantResolvedTideStation{}, fmt.Errorf("the time zone at tide station %q is not known: %w", station.Name, zerr)
		}
		loc, timeBasis = z.Loc, z.Name
	}

	info := assistantStationInfo{
		Name:     station.Name,
		ID:       station.StationID,
		State:    station.State,
		Timezone: station.Timezone,
		Lat:      station.Lat,
		Lon:      station.Lon,
	}
	// The point of a position-based tide is the place, rounded for the cache:
	// there is no station to be a distance or bearing from it.
	if !followsPos {
		nm := roundTo1(haversineMeters(lat, lon, station.Lat, station.Lon) / metersPerNauticalMile)
		brg := int(math.Round(bearingDeg(lat, lon, station.Lat, station.Lon)))
		info.DistanceNm, info.BearingDeg = &nm, &brg
	}
	return assistantResolvedTideStation{
		providerID: providerID,
		chart:      res,
		loc:        loc,
		timeBasis:  timeBasis,
		datum:      tideProviderHeightDatum(provider),
		followsPos: followsPos,
		info:       info,
	}, nil
}

// assistantCitationTitle returns doc/hit's citable display name for the
// structured citation contract (Mate UI cycle: document sources as icons) -
// the system prompt tells Mate to cite a document it found via
// search_documents or read_document as a markdown link whose visible text is
// exactly this string, e.g. `[Yanmar 4JH Service Manual](/documents?document=<id>)`.
// Most uploaded documents never get an operator-set title, so this never
// hands back a blank string - the same title-or-filename fallback
// documentDisplayName (frontend/src/lib/document-display.ts) already applies
// on the Documents panel for the same reason: a blank title would render as
// an empty link.
func assistantCitationTitle(title, filename string) string {
	if t := strings.TrimSpace(title); t != "" {
		return t
	}
	return filename
}

// documentStore resolves d.documents into a ready *documentStore, or the
// same plain "not available" error search_documents and read_document both
// report - whichever of two ways the document library can be unset: d.documents
// itself is nil (assistantToolDeps' own zero value, a real possibility per
// its doc comment - calling a nil func panics, so this is checked first) or
// it returns a nil store (production's own globalDocumentStore, unset when
// no document library has ever been initialised).
func (d assistantToolDeps) documentStore(toolName string) (*documentStore, error) {
	if d.documents == nil {
		return nil, fmt.Errorf("%s: the document library is not available", toolName)
	}
	store := d.documents()
	if store == nil {
		return nil, fmt.Errorf("%s: the document library is not available", toolName)
	}
	return store, nil
}
