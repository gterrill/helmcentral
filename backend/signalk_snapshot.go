package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// signalKSnapshot holds the current state of SignalK data as a nested tree,
// built by reassembling delta messages. It is thread-safe and provides a
// snapshot that remains compatible with the existing lookupString/lookupNumber/
// lookupBool functions.
type signalKSnapshot struct {
	mu sync.RWMutex
	// The unit each of the self vessel's paths declared in its meta
	// (signalk_units.go, ADR 0193). Meta never enters the tree.
	// rememberedUnits is the single map every reader consults; it holds the
	// current self vessel's units only. pendingUnits are the declarations
	// not yet written to unitStore, keyed by vessel and path.
	rememberedUnits map[string]string
	pendingUnits    map[unitKey]string
	unitStore       unitPersister
	unitNotify      chan struct{}
	unitFlushMu     sync.Mutex
	unitFlushDelay  time.Duration
	contexts        map[string]map[string]any  // context string → nested tree
	pathSeen        map[string]time.Time       // "<context>|<dotted path>" → last update time
	sourceSeen      map[string]sourceSeenEntry // "<context>|<$source>" → publishing history
	evidenceAt      time.Time                  // arrival of the newest evidence-stream frame with updates
	// acSourceSeen is, per self vessel, the latest reading of
	// each electrical.*.acSource path (anomaly_shore_power.go). Self only.
	acSourceSeen map[acSourceKey]acSourceEntry
	// batteryPublishers is, per "<context>|<battery id>", every $source that
	// has published any electrical.batteries.<id>.* path. The tree leaf only
	// keeps whoever wrote last, but several devices can share one instance
	// (a bank's shunt plus the chargers feeding it), and the impossible-
	// reading check must know all of them to tell a battery from a charger's
	// own input (sensor_names.go).
	batteryPublishers map[string]map[string]struct{}
	// deviceNames is, per self-vessel $source, the latest non-blank
	// electrical.<kind>.<id>.name each instance that source published carries
	// ("chargers.0" -> "Shore charger"): the name a Victron GX gives its own
	// devices. Kept for the same reason as batteryPublishers: a silent device
	// must keep the name it had.
	deviceNames     map[string]map[string]string
	selfCtx         string // which context is this vessel, per the stream's hello frame
	connected       bool
	lastMessage     time.Time
	lastSelfMessage time.Time // last delta for this vessel's own context, not other vessels' AIS

	// sentenceSeen tracks, per NMEA 0183 sentence type ("APB", "RMC", ...),
	// the receive time of the latest live (not cached-replay) update that
	// both named that sentence in
	// its source object AND carried at least one value outside the
	// "notifications." tree -- see applyDelta's own comment for why the
	// notifications-only case is deliberately excluded (ADR 0144). Not
	// context-scoped: an NMEA 0183 gateway reports as this vessel, and the
	// stale-notification check this feeds only ever asks about self.
	sentenceSeen map[string]time.Time

	// listenSince is when this process applied its first delta, i.e. began
	// actually observing the bus -- construction happens once at process
	// start, before the stream has necessarily connected at all, so it is not
	// a good proxy for "how long have we actually been listening." The zero
	// value means no delta has been applied yet. Used by the stale-sentence
	// check (ADR 0144) to give a sentence type never yet seen a grace period
	// before treating its absence as evidence of anything, rather than
	// declaring every notification stale the instant the process starts.
	listenSince time.Time

	// connectedSince is when the current stream connection was established
	// (zero while disconnected). contextHeard is the latest receive time of
	// any delta per vessel context; it dies with the context on eviction.
	// distressCleared latches AIS distress labels declared gone (ADR 0185).
	connectedSince time.Time
	contextHeard   map[string]time.Time
	// positionHeard is, per non-self vessel context, when a LIVE position last
	// arrived (a cached value replayed on reconnect is skipped, as for
	// sentenceSeen). It is the AIS feed's heartbeat. Eviction of a silent
	// vessel's tree does not clear it, so the heartbeat can still say how long
	// the receiver has been quiet; entries are dropped after
	// positionHeardKeepFor to bound the map.
	positionHeard   map[string]time.Time
	distressCleared map[string]struct{}

	// emptyPathObjectDropLog and emptyPathValueDropLog rate-limit the K-4
	// guard's log line in applyDelta. They are separate so routine object
	// drops cannot hide a non-object one.
	emptyPathObjectDropLog rateLimitedLog
	emptyPathValueDropLog  rateLimitedLog
}

// signalKEmptyPathLogInterval is how often the routine K-4 drop (an object
// over a branch) may write a log line. AIS static data repeats every few
// seconds, so each drop would flood the log.
const signalKEmptyPathLogInterval = 10 * time.Minute

// signalKEmptyPathValueLogInterval is how often a non-object K-4 drop may
// write a log line. A non-object over a branch is malformed or hostile and
// should stay visible.
const signalKEmptyPathValueLogInterval = time.Minute

// signalKSentenceSeenMaxDistinct caps how many distinct sentence type strings
// sentenceSeen may hold, the same "count cap survives a flood, ordinary boats
// never approach it" reasoning signalKContextMaxDistinctSources documents
// above, scaled down further: a real NMEA 0183 installation uses at most a
// few dozen distinct sentence mnemonics (RMC, GGA, APB, VDM, HDG, MWV, ...),
// so this is never reached in ordinary operation, while a malformed or
// hostile delta stream varying update.Source["sentence"] cannot grow this map
// without bound the way K-2 (backend security audit) found for sourceSeen.
// Once at the cap, a brand new sentence type is simply not recorded rather
// than evicting an older one -- there is no ordering reason to prefer a new
// arrival over an established one here the way evictExcessPaths' "oldest
// first" has for genuine path growth.
const signalKSentenceSeenMaxDistinct = 200

// signalKSourceMaxSentences bounds the sentence ids kept per $source; a real
// talker carries a dozen.
const signalKSourceMaxSentences = 32

// sourceSeenEntry tracks one $source's publishing history within a context:
// enough for the sensor-health "silent source" check (anomaly_sensor_health.go)
// to tell a source that has gone quiet mid-stream from one that never
// established a publishing cadence in the first place. Count is how many
// update blocks have carried it.
//
// First/Last are the OLDEST and NEWEST declared SignalK "timestamp" this
// process has seen from that source, not wall-clock arrival time (code
// review finding, the 2026-09-21 YachtDevices gateway outage) -- see
// applyDelta's own comment on why. An update with no parseable timestamp of
// its own falls back to arrival time, the same "arrival is all the evidence
// there is" contract pathAge and the telemetry view already use
// (signalk_paths.go).
//
// EngineBound and BusTyped classify the source for the silent-source check
// and are sticky: once any update sets one, it stays set. EngineBound means
// an update carried a propulsion.<id>.* path, so the source is an engine
// computer (or a gateway relaying one) that loses power at key-off. BusTyped
// means an update's source object carried a "type" (NMEA2000, NMEA0183),
// which only hardware bus inputs do; a bare-id $source that never had one is
// a server plugin's own output.
type sourceSeenEntry struct {
	First       time.Time
	Last        time.Time
	Count       int
	EngineBound bool
	BusTyped    bool
	// BusType is the source object's own "type" ("NMEA0183", "NMEA2000"),
	// latest non-empty value seen. The silent-source card reads it to tell a
	// serial NMEA 0183 talker from an NMEA 2000 device.
	BusType string
	// Sentences is the set of NMEA 0183 sentence ids ("RMC", "MWV") this
	// source has carried, bounded by signalKSourceMaxSentences. Treated as
	// immutable once stored: a new set is cloned, as with EngineLast.
	Sentences map[string]bool
	// EngineLast is, for every <id> in a propulsion.<id>.* path this source
	// has published, the newest declared timestamp of an update carrying it
	// (the same event time as Last). One source relaying several engines
	// (a gateway) is told apart per engine this way. Never mutated in place
	// (always replaced), so the copies sourcesFor hands out share it safely.
	EngineLast map[string]time.Time
	// Heard is the newest declared timestamp the evidence stream has seen from
	// this source (signalk_evidence_stream.go). It is no part of First, Last,
	// Count or the quiet threshold.
	Heard time.Time
}

// noteSourcesHeard records, from an evidence-stream frame, that its sources are
// still sending. It only moves Heard on a source the main stream already
// knows: it never creates one, and touches nothing else. An update without a
// parseable timestamp, or one stamped more than signalKMaxFuture ahead, is
// ignored, as that timestamp would veto a silent verdict on no evidence.
func (s *signalKSnapshot) noteSourcesHeard(d signalKDelta, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(d.Updates) > 0 {
		s.evidenceAt = now
	}
	for _, update := range d.Updates {
		if update.SourceRef == "" || len(update.Values) == 0 || isOwnPublishSource(update.SourceRef) {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, update.Timestamp)
		if err != nil || at.After(now.Add(signalKMaxFuture)) {
			continue
		}
		// The same key applyDelta files the main stream's sources under.
		key := d.Context + "|" + update.SourceRef
		entry, ok := s.sourceSeen[key]
		if !ok || !at.After(entry.Heard) {
			continue
		}
		entry.Heard = at
		s.sourceSeen[key] = entry
	}
}

// evidenceLastHeard is when the newest evidence-stream frame carrying updates
// arrived, zero if none has.
func (s *signalKSnapshot) evidenceLastHeard() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.evidenceAt
}

// signalKSourceMaxEngineIDs bounds EngineLast so a hostile stream inventing
// propulsion ids cannot grow one source's entry without limit.
const signalKSourceMaxEngineIDs = 8

// propulsionEngineID is the <id> of a propulsion.<id>.* path, or "".
func propulsionEngineID(path string) string {
	rest, ok := strings.CutPrefix(path, "propulsion.")
	if !ok {
		return ""
	}
	id, _, ok := strings.Cut(rest, ".")
	if !ok {
		return ""
	}
	return id
}

// vesselContextPrefix separates vessel contexts from the other trees a
// subscribe=all stream carries (atons, aircraft, meteo).
const vesselContextPrefix = "vessels."

// mmsiContextMarker is the part of an MMSI-named context ("<kind>.urn:mrn:imo:mmsi:<MMSI>")
// shared by every kind SignalK files such a target under.
const mmsiContextMarker = "mmsi:"

// signalKDeltaMaxPathSegments caps how many dotted segments a single delta
// value's path may have before applyDelta rejects it outright, rather than
// ever building the nested tree for it.
//
// signalk_paths.go's own picker walk caps recursion depth at
// signalKPathMaxDepth with the reasoning this borrows directly: "SignalK
// trees are shallow; anything deeper is a malformed or cyclic payload, and a
// runaway walk on a boat computer is worse than a truncated picker." That
// walk only ever runs over a tree applyDelta already built, though, so it
// cannot protect against the tree itself being too deep to walk in the first
// place: a ~3.4MB delta with a 1.7-million-segment path fits comfortably
// under signalKStreamReadLimit's 4MB, and applyDelta's own segment loop is
// iterative, so it survives building a million-level-deep nested map. Every
// *recursive* walker over that tree afterwards -- deepCopyMap/deepCopyValue
// below, plus newestTimestamp and flattenNotificationLeaves elsewhere
// in this package -- then blows Go's ~1GB goroutine stack, which is a FATAL
// runtime error recover() cannot catch (K-1, backend security audit).
//
// The fix belongs here, at ingestion, so the deep tree is never built at
// all: rejecting one malformed value is far cheaper and more robust than
// trying to depth-limit every walker that might ever touch the tree. Reusing
// signalKPathMaxDepth's own value (rather than picking a new number) keeps
// the two bounds trivially consistent, since a tree's nesting depth and its
// paths' segment count are the same thing here.
const signalKDeltaMaxPathSegments = signalKPathMaxDepth

// signalKContextMaxDistinctPaths caps how many distinct dotted paths a
// single context's tree may hold, self included.
//
// evictStaleVesselContexts (below) only ever drops a WHOLE non-self vessel
// context -- deliberately never self, because this vessel's own data must
// not disappear just because it has gone quiet (e.g. sitting at anchor with
// nothing changing). That is the wrong tool against a device publishing an
// ever-growing set of DISTINCT paths under self -- no context key at all
// files a sender under self, per signalKDelta.Context's own doc comment --
// e.g. environment.sensor.<counter> at 10Hz: none of those paths individually
// look stale the instant after they arrive, and the whole context is very
// much alive, so neither existing eviction catches it. buildGaugeValuesPayload
// deep-copies the whole self tree once per second regardless, so an unbounded
// path count becomes unbounded per-second CPU and garbage, eventually
// starving the 1Hz tick and OOM-killing the box -- with nothing in the log to
// explain why (K-2, backend security audit).
//
// A pure age-based eviction (drop a path once its own pathSeen entry is
// older than some window) was considered and rejected: a real SignalK
// server can publish a static value -- design.length, mmsi, a tank's
// capacity -- exactly once at subscribe time and never again unless it
// changes, so an age cutoff would eventually evict genuinely-still-true
// vessel data on a perfectly ordinary, healthy boat with no attack
// happening at all. A count cap only ever activates once a context is
// already holding far more distinct paths than any real N2K/SignalK
// installation this codebase has measured (a 3,000-leaf tree,
// backend-perf-audit.md's own sample) -- so ordinary boat data never
// approaches it, while a flood is bounded well short of the sizes that made
// the growth catastrophic. Eviction order still leans on pathSeen's
// timestamps (oldest first, evictExcessPaths below), so if the cap is ever
// actually reached on a real boat, what goes first is whatever has gone
// longest without an update -- the least likely thing anyone is looking at
// right now.
const signalKContextMaxDistinctPaths = 10000

// signalKContextMaxDistinctSources caps how many distinct $source values a
// single context's sourceSeen history may hold, self included -- the same
// "count cap survives a flood, ordinary boats never approach it" reasoning
// signalKContextMaxDistinctPaths documents above, scaled down to match how
// few distinct $source strings even a large N2K/SignalK installation
// actually uses (one source per gateway/bus/plugin, not one per path).
// sourceSeen has no path-count-style eviction trigger of its own -- it is
// keyed by $source, not by path, so evictExcessPaths never touches it --
// and it is exempt from evictStaleVesselContexts' own age cutoff for self,
// the one context that eviction can never drop wholesale. Without this cap,
// a hostile or malformed delta stream that varies $source per message would
// grow sourceSeen without bound under self in exactly the way K-2 (backend
// security audit) already found for distinct paths.
const signalKContextMaxDistinctSources = 500

// signalKDelta is a SignalK delta message received over the WebSocket stream.
type signalKDelta struct {
	// omitempty on both string fields is load-bearing for publishing
	// (signalk_publish.go), not cosmetic: signalk-server silently DROPS a delta
	// carrying "context": "", while one that omits the key is filed under the
	// sending connection's own vessel. Without this the socket accepts the
	// frame and the server discards it, which is the hardest kind of failure to
	// see. Unmarshalling is unaffected — absent and empty both decode to "".
	Context string          `json:"context,omitempty"`
	Updates []signalKUpdate `json:"updates"`

	// Self is only populated on the server's opening hello frame, which names
	// this vessel's context and carries no updates. It is server-to-client
	// only, so it must never appear on a published delta.
	Self string `json:"self,omitempty"`
}

// signalKUpdate is an update within a delta message, containing timestamp,
// source, and one or more values.
type signalKUpdate struct {
	// Source is the full source object signalk-server sends -- talker, type,
	// label and, for an NMEA 0183-derived update, "sentence" (e.g. "APB",
	// "RMC"), read by applyDelta for both the stale-notification check's
	// sentenceSeen bookkeeping and the leaf's own copied "sentence" field
	// (ADR 0144). SourceRef ($source) is the flattened id string most of this
	// package reads instead; Source only matters for this one sub-field.
	Source    map[string]any `json:"source,omitempty"`
	SourceRef string         `json:"$source,omitempty"`
	Timestamp string         `json:"timestamp,omitempty"`
	Values    []signalKValue `json:"values"`
	Meta      []signalKMeta  `json:"meta,omitempty"`
}

// signalKValue is a single path-value pair within an update.
type signalKValue struct {
	Path  string `json:"path"`
	Value any    `json:"value"`
}

// newSignalKSnapshot creates a new empty snapshot.
func newSignalKSnapshot() *signalKSnapshot {
	return &signalKSnapshot{
		contexts:          make(map[string]map[string]any),
		rememberedUnits:   make(map[string]string),
		pendingUnits:      make(map[unitKey]string),
		unitNotify:        make(chan struct{}, 1),
		pathSeen:          make(map[string]time.Time),
		sourceSeen:        make(map[string]sourceSeenEntry),
		acSourceSeen:      make(map[acSourceKey]acSourceEntry),
		batteryPublishers: make(map[string]map[string]struct{}),
		deviceNames:       make(map[string]map[string]string),
		sentenceSeen:      make(map[string]time.Time),
		contextHeard:      make(map[string]time.Time),
		positionHeard:     make(map[string]time.Time),
		distressCleared:   make(map[string]struct{}),

		emptyPathObjectDropLog: rateLimitedLog{now: time.Now, logf: log.Printf, interval: signalKEmptyPathLogInterval},
		emptyPathValueDropLog:  rateLimitedLog{now: time.Now, logf: log.Printf, interval: signalKEmptyPathValueLogInterval},
	}
}

// radarTargetDeltaPath reports whether path is one of the radar plugin's
// target nodes, "radars.<radar id>.targets.<target id>". The plugin still
// publishes them on the bus for Helmcam; nothing here reads one, and their
// ids climb without end (about 6,000 measured), so applyDelta drops them
// before they reach the tree rather than storing and later evicting them.
func radarTargetDeltaPath(path string) bool {
	segments := strings.SplitN(path, ".", 4)
	return len(segments) >= 3 && segments[0] == "radars" && segments[2] == "targets"
}

// applyDelta merges a delta message into the snapshot's tree. Deltas carry flat
// dotted paths; they are reassembled into the nested shape the SignalK REST tree
// has so lookupString/lookupNumber/lookupBool keep working unchanged.
//
// now is the receive time, recorded against every path in the delta so stale()
// can report a sensor that stopped reporting. It is a parameter rather than an
// internal time.Now() so callers can drive it deterministically, matching stale().
func (s *signalKSnapshot) applyDelta(d signalKDelta, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// The first delta this process ever applies, across every context --
	// construction happens at process start, before the stream has
	// necessarily connected, so this is the earliest point "how long have we
	// been listening" can honestly be measured from (ADR 0144's
	// stale-sentence grace period, nmeaNotificationIsStale below).
	if s.listenSince.IsZero() {
		s.listenSince = now
	}

	if _, ok := s.contexts[d.Context]; !ok {
		s.contexts[d.Context] = make(map[string]any)
	}
	tree := s.contexts[d.Context]

	for _, update := range d.Updates {
		// Meta rides in updates of its own, with no values and no $source.
		s.applyMetaLocked(d.Context, update.Meta)

		// Tracked once per update block, independent of which (if any)
		// individual values below get kept: the silent-source check cares
		// about this $source's publishing cadence, not which paths a given
		// block happened to carry (a block that is entirely radar targets,
		// dropped below, is still a real heartbeat from that source).
		//
		// Helmcentral's own deltas (its notifications, the engine stop it
		// writes) are skipped: they come back on this stream, but they are not
		// a device on the network speaking. Counted, they would make a quiet
		// engine read running, and an alarm of ours would vouch for a
		// connection that may be dead.
		if update.SourceRef != "" && len(update.Values) > 0 && !isOwnPublishSource(update.SourceRef) {
			key := d.Context + "|" + update.SourceRef
			entry := s.sourceSeen[key]

			// First/Last must reflect the update's own declared timestamp,
			// not now (arrival), or a SignalK reconnect replaying a dead
			// source's whole retained state defeats the silent-source check
			// entirely: every one of those replayed values arrives "now",
			// so arrival-based bookkeeping can never tell a source that died
			// days ago from one reporting normally this instant (code
			// review finding, the 2026-09-21 YachtDevices gateway outage --
			// that gateway's replayed values carried their own long-stale
			// timestamps, exactly what this reads instead). Falls back to
			// arrival only when the update itself carries no parseable
			// timestamp, matching pathAge's own preference
			// (signalk_paths.go).
			eventAt := now
			if update.Timestamp != "" {
				if parsed, err := time.Parse(time.RFC3339, update.Timestamp); err == nil {
					eventAt = parsed
				}
			}
			if entry.Count == 0 || eventAt.Before(entry.First) {
				entry.First = eventAt
			}
			if eventAt.After(entry.Last) {
				entry.Last = eventAt
			}
			entry.Count++
			if t, _ := update.Source["type"].(string); t != "" {
				entry.BusTyped = true
				entry.BusType = t
			}
			if sent, _ := update.Source["sentence"].(string); sent != "" && !entry.Sentences[sent] &&
				len(entry.Sentences) < signalKSourceMaxSentences {
				next := maps.Clone(entry.Sentences)
				if next == nil {
					next = map[string]bool{}
				}
				next[sent] = true
				entry.Sentences = next
			}
			for _, val := range update.Values {
				if isACSourcePath(val.Path) {
					s.noteACSourceLocked(d.Context, update.SourceRef, val.Path, val.Value, eventAt)
				}
				if strings.HasPrefix(val.Path, "propulsion.") {
					entry.EngineBound = true
				}
				if id := propulsionEngineID(val.Path); id != "" {
					prev, known := entry.EngineLast[id]
					if (known || len(entry.EngineLast) < signalKSourceMaxEngineIDs) && (!known || eventAt.After(prev)) {
						next := maps.Clone(entry.EngineLast)
						if next == nil {
							next = map[string]time.Time{}
						}
						next[id] = eventAt
						entry.EngineLast = next
					}
				}
			}
			s.sourceSeen[key] = entry
		}

		// ADR 0144: record when this NMEA 0183 sentence type last carried
		// vessel data, at the receive time, since staleness is measured
		// against this process's clock and a SignalK host a little behind it
		// must not age every live sentence by its skew. An update whose own
		// timestamp is already older than the stale window is skipped
		// instead: signalk-server replays cached values when a stream
		// connects, and a replayed APB from when the route stopped is not
		// evidence the route is still running.
		//
		// Updates that only touch notifications. don't count. The
		// Notifications API re-emits a notification with its original APB
		// source and a new timestamp whenever any client acknowledges or
		// silences it, and that is not the plotter still sending the route.
		if sentence, _ := update.Source["sentence"].(string); sentence != "" {
			carriesRealData := false
			for _, val := range update.Values {
				if val.Path != notificationsRoot && !strings.HasPrefix(val.Path, notificationsRoot+".") {
					carriesRealData = true
					break
				}
			}
			if carriesRealData {
				ts, err := time.Parse(time.RFC3339Nano, update.Timestamp)
				replayed := err == nil && now.Sub(ts) > nmeaNotificationStaleAfter
				_, known := s.sentenceSeen[sentence]
				if !replayed && (known || len(s.sentenceSeen) < signalKSentenceSeenMaxDistinct) {
					s.sentenceSeen[sentence] = now
				}
			}
		}

		for _, val := range update.Values {
			// Radar target nodes are never read here and grow without end
			// (radarTargetDeltaPath), so they never reach the tree or
			// pathSeen.
			if radarTargetDeltaPath(val.Path) {
				continue
			}

			// An empty path carries top-level scalars (e.g. name) which the REST
			// tree presents unwrapped, so they must not gain a "value" key.
			if val.Path == "" {
				s.pathSeen[d.Context+"|"+val.Path] = now
				if valMap, ok := val.Value.(map[string]any); ok {
					for k, v := range valMap {
						// A real dotted-path delta may already have built a whole
						// branch at this key (e.g. "navigation"). The empty-path
						// merge exists only to carry unwrapped top-level SCALARS
						// like name, never to replace a subtree wholesale (K-4,
						// backend security audit) -- the alternative is a single
						// hostile or malformed {"path":"","value":{"navigation":0}}
						// delta quietly destroying everything navigation ever held.
						if _, isBranch := tree[k].(map[string]any); isBranch {
							const held = " (%d more since the last line)"
							if _, isObject := v.(map[string]any); isObject {
								s.emptyPathObjectDropLog.log(held,
									"signalk snapshot: dropping empty-path merge of %q under %s: an object would replace an existing branch", k, d.Context)
							} else {
								s.emptyPathValueDropLog.log(held,
									"signalk snapshot: dropping empty-path merge of %q under %s: a non-object value would replace an existing branch (malformed or hostile payload)", k, d.Context)
							}
							continue
						}
						tree[k] = v
					}
				}
				continue
			}

			segments := strings.Split(val.Path, ".")
			if len(segments) > signalKDeltaMaxPathSegments {
				// Reject the whole value before the tree is ever built, rather
				// than truncate the path or depth-limit the walk below -- see
				// signalKDeltaMaxPathSegments's doc comment for why the deep
				// tree must never exist in the first place (K-1, backend
				// security audit). %.80s keeps one hostile multi-megabyte path
				// from also blowing out the log.
				log.Printf("signalk snapshot: dropping delta value for %s: path has %d segments, more than the %d cap (malformed or hostile payload): %.80s...",
					d.Context, len(segments), signalKDeltaMaxPathSegments, val.Path)
				continue
			}

			s.pathSeen[d.Context+"|"+val.Path] = now
			if update.SourceRef != "" && isNumericSignalKValue(val.Value) {
				s.noteBatteryPublisherLocked(d.Context, val.Path, update.SourceRef)
			}
			if update.SourceRef != "" {
				s.noteDeviceNameLocked(d.Context, val.Path, update.SourceRef, val.Value)
			}

			current := tree
			for i, segment := range segments {
				child, ok := current[segment].(map[string]any)
				if !ok {
					// Either absent, or a scalar left by an empty-path merge that
					// a later delta has revealed to be a branch. Replacing is the
					// only way to keep the tree walkable.
					child = make(map[string]any)
					current[segment] = child
				}

				if i < len(segments)-1 {
					current = child
					continue
				}

				child["value"] = val.Value
				if update.Timestamp != "" {
					child["timestamp"] = update.Timestamp
				}
				if update.SourceRef != "" {
					child["$source"] = update.SourceRef
				}
				// signalk-server's REST tree carries an NMEA 0183 leaf's
				// sentence beside value/$source/timestamp, but the delta
				// stream only has it inside the update's source object. The
				// stale-notification check (ADR 0144) reads it off the leaf,
				// so copy it across or a delta-fed leaf would never have one.
				// An update with no sentence drops an earlier one: the tag
				// must name whoever wrote the leaf last, not whoever once did.
				if sentence, _ := update.Source["sentence"].(string); sentence != "" {
					child["sentence"] = sentence
				} else {
					delete(child, "sentence")
				}
			}
		}
	}

	s.lastMessage = now
	if (d.Context == vesselContextPrefix+"self" || (s.selfCtx != "" && d.Context == s.selfCtx)) && carriesNonNotificationValue(d) {
		s.lastSelfMessage = now
	}
	// A beacon is filed under whatever context SignalK gives its MMSI
	// ("vessels.", "sar.", "atons." ...), so any MMSI-named context counts.
	if strings.HasPrefix(d.Context, vesselContextPrefix) || strings.Contains(d.Context, mmsiContextMarker) {
		for _, update := range d.Updates {
			if len(update.Values) == 0 {
				continue
			}
			// A cached value replayed on reconnect carries the time it was
			// first written; that is not the beacon being heard now, the same
			// reasoning as sentenceSeen above (ADR 0144).
			if ts, err := time.Parse(time.RFC3339Nano, update.Timestamp); err == nil && now.Sub(ts) > distressBeaconGoneAfter {
				continue
			}
			s.contextHeard[d.Context] = now
			break
		}
	}
	s.notePositionHeardLocked(d, now)
}

// positionReplayAfter is how old an update's own timestamp may be before it
// counts as a cached value replayed on reconnect and not a live report.
const positionReplayAfter = 10 * time.Minute

// positionHeardKeepFor bounds positionHeard: a vessel not heard for this long
// is forgotten.
const positionHeardKeepFor = 30 * 24 * time.Hour

// notePositionHeardLocked records a live navigation.position from another
// vessel. An update whose own timestamp is old is a replay and is skipped
// (ADR 0144), or a dead receiver would look heard again after every reconnect.
func (s *signalKSnapshot) notePositionHeardLocked(d signalKDelta, now time.Time) {
	if !strings.HasPrefix(d.Context, vesselContextPrefix) || d.Context == s.selfCtx || d.Context == vesselContextPrefix+"self" {
		return
	}
	for _, update := range d.Updates {
		if ts, err := time.Parse(time.RFC3339Nano, update.Timestamp); err == nil && now.Sub(ts) > positionReplayAfter {
			continue
		}
		for _, val := range update.Values {
			if val.Path == "navigation.position" {
				if s.positionHeard == nil {
					s.positionHeard = make(map[string]time.Time)
				}
				s.positionHeard[d.Context] = now
				return
			}
		}
	}
}

// snapshotWholeTreeCopies counts operations that deep-copy an entire
// context's tree -- treeFor, and vesselsTree's per-vessel copy -- rather
// than one of the leaf/branch accessors added for backend-perf-audit.md
// Tier 1 #2 (nodeAt, vesselNotificationBranches). Tests use it to assert
// that evaluating N alarm rules, or building the gauge-values payload, no
// longer costs O(N) whole-tree copies -- the "dozens a second" the audit
// measured at 1.2ms/1.4MB/8k allocs per copy of a 3,000-leaf tree. Atomic
// because the delta stream writer and every reader touch it concurrently;
// one atomic add is immaterial next to the copy it counts.
var snapshotWholeTreeCopies int64

// treeFor returns a deep copy of the tree for the given context, or nil if
// the context is unknown. The returned map can be safely mutated without
// affecting the snapshot.
func (s *signalKSnapshot) treeFor(context string) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	tree, ok := s.contexts[context]
	if !ok {
		return nil
	}

	// Handlers read this concurrently with the stream writing; returning the
	// live map would race.
	atomic.AddInt64(&snapshotWholeTreeCopies, 1)
	return deepCopyMap(tree)
}

// deepCopyMap creates a deep copy of a map[string]any, recursively copying
// nested maps and slices.
func deepCopyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}

	result := make(map[string]any, len(m))
	for k, v := range m {
		result[k] = deepCopyValue(v)
	}
	return result
}

// deepCopyValue recursively copies a value, handling maps, slices, and scalars.
func deepCopyValue(v any) any {
	switch typedV := v.(type) {
	case map[string]any:
		return deepCopyMap(typedV)
	case []any:
		result := make([]any, len(typedV))
		for i, item := range typedV {
			result[i] = deepCopyValue(item)
		}
		return result
	default:
		// Scalars (string, float64, bool, nil, etc.) copy by value
		return v
	}
}

// setSelfContext records which context is this vessel. Deltas carry the real
// context ("vessels.urn:mrn:..."), never the literal "vessels.self", so without
// this the self tree is unreachable. Some servers report self unprefixed.
func (s *signalKSnapshot) setSelfContext(context string) {
	trimmed := strings.TrimSpace(context)
	if trimmed == "" {
		return
	}
	if !strings.HasPrefix(trimmed, vesselContextPrefix) {
		trimmed = vesselContextPrefix + trimmed
	}

	s.mu.Lock()
	changed := s.selfCtx != trimmed
	s.selfCtx = trimmed
	if changed {
		// Units belong to the vessel that declared them.
		s.rememberedUnits = make(map[string]string)
		s.acSourceSeen = make(map[acSourceKey]acSourceEntry)
	}
	store := s.unitStore
	s.mu.Unlock()

	if changed && store != nil {
		if err := s.reloadUnits(trimmed); err != nil {
			log.Printf("signalk snapshot: could not load remembered units for %s: %v", trimmed, err)
		}
	}
}

func (s *signalKSnapshot) selfContext() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.selfCtx
}

// selfTree stands in for GET /signalk/v1/api/vessels/self. It deliberately
// takes the two locks in sequence rather than nesting them: recursive RLock
// deadlocks whenever a writer is queued between the two acquisitions.
func (s *signalKSnapshot) selfTree() map[string]any {
	self := s.selfContext()
	if self == "" {
		return nil
	}
	return s.treeFor(self)
}

// nodeAt resolves a dotted SignalK path to its node within the self tree --
// the map carrying "value" and, when the source declared one, "meta" or
// "timestamp" -- so a caller can read metadata about a path (its unit, its
// freshest timestamp) without pulling in the value snapshotAlarmReader hands
// back. Returns nil for an unknown path or before the self tree exists, the
// same "absent, not a guess" answer selfTree itself gives.
//
// Walks the live tree under one RLock and copies only the node found,
// instead of selfTree's whole-tree deep copy just to throw away everything
// but that one node -- backend-perf-audit.md Tier 1 #2, paid once per
// enabled alarm rule and once per gauge-bound path on every tick before
// this.
func (s *signalKSnapshot) nodeAt(path string) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.selfCtx == "" {
		return nil
	}
	return s.nodeAtLocked(s.selfCtx, path)
}

// nodeAtContext is nodeAt's counterpart for an arbitrary context, not just
// self -- the leaf reader signalKCollisionNotifications uses to read one AIS
// target's COG, SOG, nav status, ship type and position for the COLREGS
// encounter line (collision_colregs.go, ADR 0098), each read costing one
// small node copy rather than treeFor's whole-context deep copy of
// everything else AIS publishes about that target (backend-perf-audit.md
// Tier 1 #2, the same lesson vesselNotificationBranches already applied to
// this file).
func (s *signalKSnapshot) nodeAtContext(context, path string) map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.nodeAtLocked(context, path)
}

// nodeAtLocked is nodeAt's walk, callable only while s.mu is already held.
// It reaches into s.contexts directly rather than through a locking
// accessor: nothing here may call a method that itself takes s.mu, since a
// recursive RLock deadlocks whenever a writer is queued between the two
// acquisitions (the same hazard selfTree's own comment documents).
func (s *signalKSnapshot) nodeAtLocked(context, path string) map[string]any {
	tree, ok := s.contexts[context]
	if !ok {
		return nil
	}

	segments := strings.Split(strings.TrimSpace(path), ".")
	if len(segments) == 0 || segments[0] == "" {
		return nil
	}

	var current any = tree
	for _, segment := range segments {
		asMap, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		next, ok := asMap[segment]
		if !ok {
			return nil
		}
		current = next
	}

	node, ok := current.(map[string]any)
	if !ok {
		return nil
	}
	// Handlers read this concurrently with the stream writing; returning the
	// live map would race. Unlike treeFor this does not count toward
	// snapshotWholeTreeCopies: copying one node, not the whole tree, is
	// exactly the point of this accessor.
	return deepCopyMap(node)
}

// vesselsTree stands in for GET /signalk/v1/api/vessels, which is keyed by bare
// vessel id rather than by delta context.
func (s *signalKSnapshot) vesselsTree() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	vessels := make(map[string]any, len(s.contexts))
	for context, tree := range s.contexts {
		if !strings.HasPrefix(context, vesselContextPrefix) {
			continue
		}
		atomic.AddInt64(&snapshotWholeTreeCopies, 1)
		vessels[strings.TrimPrefix(context, vesselContextPrefix)] = deepCopyMap(tree)
	}
	return vessels
}

// vesselNotificationBranches returns, for every vessel context (self
// included), a deep copy of just its notifications subtree, keyed by bare
// vessel id the same way vesselsTree is.
//
// signalKCollisionNotifications is the only caller, and a target's
// notifications.navigation.closestApproach leaf is the only field of
// another vessel's tree this host ever reads (ADR 0057) -- copying the
// whole tree per target, everything AIS publishes about it included, bought
// nothing and cost more every week the snapshot ran (Tier 1 #3: nothing
// evicted a stale AIS context before this).
func (s *signalKSnapshot) vesselNotificationBranches() map[string]map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make(map[string]map[string]any, len(s.contexts))
	for context, tree := range s.contexts {
		if !strings.HasPrefix(context, vesselContextPrefix) {
			continue
		}
		root, ok := tree[notificationsRoot].(map[string]any)
		if !ok {
			continue
		}
		out[strings.TrimPrefix(context, vesselContextPrefix)] = map[string]any{
			notificationsRoot: deepCopyMap(root),
		}
	}
	return out
}

// stale returns true if the path was never seen for the context, or if
// now.Sub(seen) > maxAge. The caller must pass now explicitly so tests
// can be deterministic.
func (s *signalKSnapshot) stale(context, path string, maxAge time.Duration, now time.Time) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pathKey := context + "|" + path
	seen, ok := s.pathSeen[pathKey]
	if !ok {
		return true
	}

	return now.Sub(seen) > maxAge
}

// setConnected sets the connected status.
func (s *signalKSnapshot) setConnected(connected bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.connected = connected
	if connected {
		// The stream replays its retained values on connect, stamped with
		// their old or new times alike: the first AC source reading after a
		// connect is a first sighting, as after a restart.
		s.acSourceSeen = make(map[acSourceKey]acSourceEntry)
	}
	if !connected {
		s.connectedSince = time.Time{}
	}
}

// status returns the current connected status and the time of the last
// message received.
func (s *signalKSnapshot) status() (connected bool, lastMessage time.Time) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.connected, s.lastMessage
}

// carriesNonNotificationValue reports whether the delta holds a value outside
// the notifications tree. Helmcentral's own alarms come back off the stream as
// notifications on the boat's context, and are not proof the instruments are
// talking.
func carriesNonNotificationValue(d signalKDelta) bool {
	for _, update := range d.Updates {
		for _, val := range update.Values {
			if val.Path != notificationsRoot && !strings.HasPrefix(val.Path, notificationsRoot+".") {
				return true
			}
		}
	}
	return false
}

// selfStatus is status for this vessel's own context only. Other vessels'
// AIS keeps lastMessage fresh while the own-ship feed is dead.
func (s *signalKSnapshot) selfStatus() (connected bool, lastSelfMessage time.Time) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.connected, s.lastSelfMessage
}

// knownContexts returns a sorted slice of all contexts that have received
// at least one delta. If no contexts have been applied, returns an empty slice.
func (s *signalKSnapshot) knownContexts() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.contexts) == 0 {
		return []string{}
	}

	result := make([]string, 0, len(s.contexts))
	for ctx := range s.contexts {
		result = append(result, ctx)
	}

	sort.Strings(result)
	return result
}

// sourceBusType is the declared bus type of one $source under context, a
// single-key lookup under the read lock.
func (s *signalKSnapshot) sourceBusType(context, source string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sourceSeen[context+"|"+source].BusType
}

// sourceHeardAge is how long ago $source last published anything under
// context, by the declared timestamp of its newest update, and false for a
// source this process has never heard. A device that publishes only on change
// (a plain relay) keeps its value's own age for days, so this is the age of
// the publisher, not of any one value.
func (s *signalKSnapshot) sourceHeardAge(context, source string, now time.Time) (time.Duration, bool) {
	s.mu.RLock()
	entry, ok := s.sourceSeen[context+"|"+source]
	s.mu.RUnlock()
	if !ok || entry.Count == 0 {
		return 0, false
	}
	return clampAge(now.Sub(entry.Last)), true
}

// sourcesFor returns a copy of every $source seen under context, keyed by
// the bare source id (not "<context>|<$source>"). A copy, like nodeAt's, so
// a caller (anomaly_sensor_health.go's silentSources) can iterate it without
// holding the snapshot lock across its own arithmetic.
func (s *signalKSnapshot) sourcesFor(context string) map[string]sourceSeenEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sourcesLocked(context)
}

// sourcesAndACFor is sourcesFor plus the AC input state, read under one lock
// so the two describe the same instant.
func (s *signalKSnapshot) sourcesAndACFor(context string) (map[string]sourceSeenEntry, acSourceState) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sourcesLocked(context), s.acSourceLocked()
}

func (s *signalKSnapshot) sourcesLocked(context string) map[string]sourceSeenEntry {
	prefix := context + "|"
	result := make(map[string]sourceSeenEntry)
	for key, entry := range s.sourceSeen {
		source, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		result[source] = entry
	}
	return result
}

// Caps on batteryPublishers, in the spirit of signalKSentenceSeenMaxDistinct:
// a real boat has a dozen battery instances and a few devices on each.
const (
	signalKBatteryMaxInstances  = 64
	signalKBatteryMaxPublishers = 16
	// Caps on deviceNames: sources tracked, and instances per source.
	signalKDeviceNameMaxSources   = 128
	signalKDeviceNameMaxInstances = 16
)

// isNumericSignalKValue reports whether a delta value is a number. Booleans,
// strings and objects on a battery path are not readings.
func isNumericSignalKValue(v any) bool {
	switch v.(type) {
	case float64, float32, int, int64, json.Number:
		return true
	}
	return false
}

// noteBatteryPublisherLocked records source as a publisher of the
// electrical.batteries.<id> instance path names, if it names one. Must be
// called with s.mu held for writing. Past a cap a new entry is dropped, not
// an old one evicted.
//
// Publishers are deliberately never aged out. A solar charger that stops
// publishing at dusk leaves its last panel voltage (76 V) in the tree, and if
// the charger stopped counting as a publisher that stale leaf would be
// checked as a battery and raise a false impossible-reading alarm. Naming
// has the same need: a silent shunt must keep the name it had when its
// silent-source alarm was raised. Only numeric values register (the caller
// checks), so one stray empty value cannot make a source a publisher.
func (s *signalKSnapshot) noteBatteryPublisherLocked(context, path, source string) {
	rest, ok := strings.CutPrefix(path, "electrical.batteries.")
	if !ok {
		return
	}
	id, _, ok := strings.Cut(rest, ".")
	if !ok || id == "" {
		return
	}
	key := context + "|" + id
	set := s.batteryPublishers[key]
	if set == nil {
		if len(s.batteryPublishers) >= signalKBatteryMaxInstances {
			return
		}
		set = make(map[string]struct{})
		s.batteryPublishers[key] = set
	}
	if _, known := set[source]; known || len(set) >= signalKBatteryMaxPublishers {
		return
	}
	set[source] = struct{}{}
}

// batteryPublishersFor lists, sorted, every $source that has published a
// number on any path of electrical.batteries.<id> under context since this
// process started.
func (s *signalKSnapshot) batteryPublishersFor(context, id string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	set := s.batteryPublishers[context+"|"+id]
	out := make([]string, 0, len(set))
	for source := range set {
		out = append(out, source)
	}
	sort.Strings(out)
	return out
}

// batteryInstancesPublishedBy lists, sorted, the battery instances under
// context that source has published to.
func (s *signalKSnapshot) batteryInstancesPublishedBy(context, source string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	prefix := context + "|"
	var out []string
	for key, set := range s.batteryPublishers {
		id, ok := strings.CutPrefix(key, prefix)
		if !ok {
			continue
		}
		if _, published := set[source]; published {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// noteDeviceNameLocked records the name an electrical.<kind>.<id>.name leaf
// gives source's instance on the self vessel. Only that exact shape counts:
// deeper names belong to something the source relays (a switch bank's
// circuit, electrical.switches.bank.1.3.name), and shallower ones to the
// system as a whole (the GX's electrical.venus.name is the boat's name). A
// blank or null name clears it, as clearing the name on the GX does. Must be
// called with s.mu held for writing. Past a cap a new entry is dropped.
func (s *signalKSnapshot) noteDeviceNameLocked(context, path, source string, value any) {
	if s.selfCtx == "" || context != s.selfCtx {
		return
	}
	rest, ok := strings.CutPrefix(path, "electrical.")
	if !ok {
		return
	}
	instance, ok := strings.CutSuffix(rest, ".name")
	if !ok || strings.Count(instance, ".") != 1 {
		return
	}
	name, _ := value.(string)
	names := s.deviceNames[source]
	if name = strings.TrimSpace(name); name == "" {
		delete(names, instance)
		return
	}
	if names == nil {
		if len(s.deviceNames) >= signalKDeviceNameMaxSources {
			return
		}
		names = make(map[string]string)
		s.deviceNames[source] = names
	}
	if _, known := names[instance]; !known && len(names) >= signalKDeviceNameMaxInstances {
		return
	}
	names[instance] = name
}

// deviceNameOf is the one name source's self-vessel electrical instances
// carry, or "" when it has published none or they disagree.
func (s *signalKSnapshot) deviceNameOf(source string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var only string
	for _, name := range s.deviceNames[source] {
		if only != "" && name != only {
			return ""
		}
		only = name
	}
	return only
}

// lastSeen reports when a path last carried an update, or the zero time if it
// never has. Alarm rules use it to tell a live sensor from a frozen one.
func (s *signalKSnapshot) lastSeen(context, path string) time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pathSeen[context+"|"+path]
}

// lastOtherVesselPositionSeen is when any vessel other than this one last sent
// a position, in range or not, or the zero time if none has. A vessel whose
// name is in excludedNames is this one and does not count. It is the AIS
// feed's heartbeat: the nearby list can be empty because the sea is empty or
// because the receiver has stopped, and only this tells the two apart.
func (s *signalKSnapshot) lastOtherVesselPositionSeen(excludedNames []string) time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var latest time.Time
	for context, seen := range s.positionHeard {
		if !seen.After(latest) || context == s.selfCtx {
			continue
		}
		// SignalK may publish this vessel under a second context. Its reports
		// would keep the heartbeat alive however silent the receiver is.
		if name := lookupString(s.contexts[context], "name"); matchesExcludedName(name, excludedNames) {
			continue
		}
		latest = seen
	}
	return latest
}

// lastSentenceSeen reports when an NMEA 0183 sentence type was last observed
// carrying real vessel data over the delta stream (receive time, with
// cached-value replays skipped), and whether it
// has ever been seen at all. Used by the stale-notification check (ADR 0144)
// to tell a route the plotter has stopped steering from one still actively
// reporting.
func (s *signalKSnapshot) lastSentenceSeen(sentence string) (time.Time, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen, ok := s.sentenceSeen[sentence]
	return seen, ok
}

// listeningSince reports when this process applied its first delta, or the
// zero time if it never has -- see the field's own doc comment on the
// struct for why construction time would be the wrong answer.
func (s *signalKSnapshot) listeningSince() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listenSince
}

// markStreamConnected records when the current SignalK stream connection was
// established; setConnected(false) clears it, so it measures the present
// connection, not the process (ADR 0185).
func (s *signalKSnapshot) markStreamConnected(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connectedSince = at
}

// distressView is what the AIS distress clear (ADR 0185) reads in one locked
// call: whether silence can be trusted at all -- the stream is connected, the
// current connection is older than window, and it has delivered something
// within fresh -- the latest heard time of just the contexts asked about, which
// of the candidate labels are latched, and the latched labels that are not
// candidates any more (their notification has left the tree).
type distressView struct {
	trusted bool
	heard   map[string]time.Time
	latched map[string]bool
	orphans []string
}

func (s *signalKSnapshot) distressView(now time.Time, window, fresh time.Duration, contexts map[string]string) distressView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := distressView{latched: map[string]bool{}, heard: map[string]time.Time{}}
	for label := range s.distressCleared {
		if _, candidate := contexts[label]; candidate {
			v.latched[label] = true
		} else {
			v.orphans = append(v.orphans, label)
		}
	}
	if !s.connected || s.connectedSince.IsZero() || now.Sub(s.connectedSince) <= window {
		return v
	}
	if s.lastMessage.IsZero() || now.Sub(s.lastMessage) > fresh {
		return v
	}
	v.trusted = true
	for _, context := range contexts {
		// Any context carrying the same MMSI counts, whatever kind SignalK
		// filed it under: never declare a beacon gone that is still heard.
		i := strings.Index(context, mmsiContextMarker)
		for heardContext, at := range s.contextHeard {
			if heardContext == context || (i >= 0 && strings.HasSuffix(heardContext, context[i:])) {
				if at.After(v.heard[context]) {
					v.heard[context] = at
				}
			}
		}
	}
	return v
}

// applyDistressLatch latches, releases and prunes distress labels in one write.
func (s *signalKSnapshot) applyDistressLatch(latch, release, prune []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, label := range latch {
		s.distressCleared[label] = struct{}{}
	}
	for _, label := range release {
		delete(s.distressCleared, label)
	}
	for _, label := range prune {
		delete(s.distressCleared, label)
	}
}

// distressLatched reports whether a distress label was already declared gone.
func (s *signalKSnapshot) distressLatched(label string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.distressCleared[label]
	return ok
}

// vesselContextStaleAfter is how long a non-self vessel context may go
// without a fresh delta before evictStaleVesselContexts drops it. Before
// this, nothing ever evicted a context (collision_ais.go used to document
// exactly that): every AIS target this box had ever heard from stayed in
// the tree forever, so every whole-tree copy in this file got a little
// slower every week it ran (backend-perf-audit.md Tier 1 #3). An hour is
// comfortably longer than an ordinary AIS gap -- a target passing behind an
// island, a VHF duty-cycle silence -- while still bounding growth to
// "vessels heard within about the last hour," the same order of magnitude
// as collisionTargetMaxAge's own "gone quiet" gate elsewhere in this
// package.
const vesselContextStaleAfter = 1 * time.Hour

// evictStaleVesselContexts drops every non-self vessel context whose newest
// pathSeen entry is older than vesselContextStaleAfter, taking every
// pathSeen entry for that context with it. A context with no pathSeen entry
// at all counts as stale too -- the same "no evidence of freshness" rule
// stale() already applies to one path, applied here to a whole context. self
// is never a candidate, whatever its own pathSeen ages look like: it is this
// vessel, not a contact that can go out of range. Non-vessel contexts
// (atons, aircraft, meteo) are left alone too -- they are not the "every AIS
// target ever heard" growth this exists to bound, and nothing in this
// package's hot paths copies them the way selfTree/vesselsTree do vessels.
//
// pathSeen stays the flat "<context>|<path>" map it always was, keyed by
// path rather than by context first, so every direct pathSeen[...] access
// this package's tests already make keeps working unchanged. Finding each
// context's newest entry costs one pass over the whole map; cheap enough at
// the sweeper's one-minute cadence (startVesselContextSweeper) that
// restructuring pathSeen was not worth the churn to those tests.
//
// Returns the evicted contexts, sorted, so a caller can log exactly what
// left.
func (s *signalKSnapshot) evictStaleVesselContexts(now time.Time) []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	newest := map[string]time.Time{}
	for key, seen := range s.pathSeen {
		context, _, ok := strings.Cut(key, "|")
		if !ok {
			continue
		}
		if seen.After(newest[context]) {
			newest[context] = seen
		}
	}

	// Heard times of non-vessel MMSI contexts are not covered by the vessel
	// eviction below; bound them here.
	for context, at := range s.contextHeard {
		if !strings.HasPrefix(context, vesselContextPrefix) && now.Sub(at) > vesselContextStaleAfter {
			delete(s.contextHeard, context)
		}
	}

	for context, at := range s.positionHeard {
		if now.Sub(at) > positionHeardKeepFor {
			delete(s.positionHeard, context)
		}
	}

	var evicted []string
	for context := range s.contexts {
		if context == "" || context == s.selfCtx || !strings.HasPrefix(context, vesselContextPrefix) {
			continue
		}
		if now.Sub(newest[context]) > vesselContextStaleAfter {
			evicted = append(evicted, context)
		}
	}
	sort.Strings(evicted)

	selfName := lookupString(s.contexts[s.selfCtx], "name")
	for _, context := range evicted {
		// This boat's second context was excluded from the heartbeat by name;
		// once its tree is gone that name is too, so its entry goes with it.
		if matchesExcludedName(lookupString(s.contexts[context], "name"), []string{selfName}) {
			delete(s.positionHeard, context)
		}
		delete(s.contexts, context)
		delete(s.contextHeard, context)
		prefix := context + "|"
		for key := range s.pathSeen {
			if strings.HasPrefix(key, prefix) {
				delete(s.pathSeen, key)
			}
		}
		// sourceSeen is keyed "<context>|<$source>", the same shape as
		// pathSeen's own "<context>|<path>" -- an evicted context must lose
		// these too, or a contact heard once leaks one entry per $source it
		// ever used for as long as the process runs.
		for key := range s.sourceSeen {
			if strings.HasPrefix(key, prefix) {
				delete(s.sourceSeen, key)
			}
		}
		for key := range s.batteryPublishers {
			if strings.HasPrefix(key, prefix) {
				delete(s.batteryPublishers, key)
			}
		}
	}

	return evicted
}

// deletePathLocked removes the leaf a dotted path resolves to from context's
// tree -- applyDelta's own segment-walk, run in reverse: every segment
// except the last is a branch map to descend into, and the last is the key
// to remove from its parent (the map itself carries "value"/"timestamp"/
// "$source", so deleting that key removes the whole leaf in one step). Must
// be called with s.mu already held for writing.
//
// A path with no matching leaf (already evicted, or the tree's shape has
// since changed under it) is a silent no-op: eviction racing an unrelated
// delta for the same path is an expected, harmless overlap, not an error.
func (s *signalKSnapshot) deletePathLocked(context, path string) {
	tree, ok := s.contexts[context]
	if !ok {
		return
	}

	segments := strings.Split(path, ".")
	current := tree
	for i, segment := range segments {
		if i == len(segments)-1 {
			delete(current, segment)
			return
		}
		child, ok := current[segment].(map[string]any)
		if !ok {
			return
		}
		current = child
	}
}

// evictExcessPaths bounds every context (self included) at
// signalKContextMaxDistinctPaths distinct paths, dropping the
// least-recently-updated ones first until each is back at the cap -- see
// signalKContextMaxDistinctPaths's own doc comment for why a count cap,
// rather than an age cutoff, is the trigger here. Returns how many paths
// were evicted per context, so a caller can log exactly what left.
func (s *signalKSnapshot) evictExcessPaths() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()

	type seenPath struct {
		path string
		seen time.Time
	}
	byContext := map[string][]seenPath{}
	for key, seen := range s.pathSeen {
		context, path, ok := strings.Cut(key, "|")
		if !ok {
			continue
		}
		byContext[context] = append(byContext[context], seenPath{path: path, seen: seen})
	}

	evicted := map[string]int{}
	for context, paths := range byContext {
		if len(paths) <= signalKContextMaxDistinctPaths {
			continue
		}

		sort.Slice(paths, func(i, j int) bool { return paths[i].seen.Before(paths[j].seen) })

		excess := len(paths) - signalKContextMaxDistinctPaths
		for i := 0; i < excess; i++ {
			delete(s.pathSeen, context+"|"+paths[i].path)
			s.deletePathLocked(context, paths[i].path)
		}
		evicted[context] = excess
	}

	return evicted
}

// evictExcessSources bounds every context (self included) at
// signalKContextMaxDistinctSources distinct $source entries in sourceSeen,
// dropping the least-recently-seen ones first until each is back at the
// cap. Mirrors evictExcessPaths exactly, one map over: same shape of key,
// same age-ordered eviction, same "return what was evicted per context so
// the caller can log it" contract.
func (s *signalKSnapshot) evictExcessSources() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()

	type seenSource struct {
		source string
		seen   time.Time
	}
	byContext := map[string][]seenSource{}
	for key, entry := range s.sourceSeen {
		context, source, ok := strings.Cut(key, "|")
		if !ok {
			continue
		}
		byContext[context] = append(byContext[context], seenSource{source: source, seen: entry.Last})
	}

	evicted := map[string]int{}
	for context, sources := range byContext {
		if len(sources) <= signalKContextMaxDistinctSources {
			continue
		}

		sort.Slice(sources, func(i, j int) bool { return sources[i].seen.Before(sources[j].seen) })

		excess := len(sources) - signalKContextMaxDistinctSources
		for i := 0; i < excess; i++ {
			delete(s.sourceSeen, context+"|"+sources[i].source)
		}
		evicted[context] = excess
	}

	return evicted
}

// vesselContextSweepInterval is how often startVesselContextSweeper checks
// for stale vessel contexts to evict. A one-minute cadence keeps the scan
// (one pass over pathSeen, see evictStaleVesselContexts) cheap enough not to
// measure while staying well under vesselContextStaleAfter's own hour.
const vesselContextSweepInterval = 1 * time.Minute

// startVesselContextSweeper runs evictStaleVesselContexts, evictExcessPaths
// and evictExcessSources on vesselContextSweepInterval until ctx is
// cancelled (backend-perf-audit.md Tier 1 #3, "the snapshot never forgets";
// K-2, backend security audit, extends the same sweep to per-path and
// per-source growth within a context that never itself goes stale). A
// dedicated ticker rather than
// piggybacking on the stream watchdog's 15s tick: the sweep's cadence has no
// reason to track the watchdog's, and keeping them separate means changing
// one interval can never accidentally change the other.
func startVesselContextSweeper(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			evicted := globalSignalKSnapshot.evictStaleVesselContexts(now.UTC())
			if len(evicted) > 0 {
				log.Printf("signalk snapshot: evicted %d stale vessel context(s): %s", len(evicted), strings.Join(evicted, ", "))
			}

			if excessByContext := globalSignalKSnapshot.evictExcessPaths(); len(excessByContext) > 0 {
				contexts := make([]string, 0, len(excessByContext))
				for context := range excessByContext {
					contexts = append(contexts, context)
				}
				sort.Strings(contexts)

				parts := make([]string, 0, len(contexts))
				for _, context := range contexts {
					parts = append(parts, fmt.Sprintf("%s (%d)", context, excessByContext[context]))
				}
				log.Printf("signalk snapshot: evicted excess distinct paths, oldest-updated-first, to stay under %d per context: %s",
					signalKContextMaxDistinctPaths, strings.Join(parts, ", "))
			}

			if excessByContext := globalSignalKSnapshot.evictExcessSources(); len(excessByContext) > 0 {
				contexts := make([]string, 0, len(excessByContext))
				for context := range excessByContext {
					contexts = append(contexts, context)
				}
				sort.Strings(contexts)

				parts := make([]string, 0, len(contexts))
				for _, context := range contexts {
					parts = append(parts, fmt.Sprintf("%s (%d)", context, excessByContext[context]))
				}
				log.Printf("signalk snapshot: evicted excess distinct sources, oldest-seen-first, to stay under %d per context: %s",
					signalKContextMaxDistinctSources, strings.Join(parts, ", "))
			}
		}
	}
}

// reconcileNotifications replaces the notifications subtree held for context
// with the server's REST copy, keeping any leaf a delta updated at or after
// readStartedAt (ADR 0086).
//
// Nothing else ever re-reads the server: the snapshot is fed only by the
// delta stream (signalk_stream.go), so a notification the server has
// forgotten -- a restart that emptied its NotificationManager, a clear the
// instant+minPeriod stream dropped inside one debounce window, or its
// 60-120s clean() sweep -- stays live here until that exact path happens to
// change again. This is the periodic correction against the REST tree that
// closes that gap. server == nil means the server holds no notifications for
// that context at all (a 404).
//
// Returns the dotted notification paths (relative to "notifications") whose
// leaf was removed or whose liveness (notificationValueIsLive) changed,
// sorted, so the caller can log exactly what it corrected.
func (s *signalKSnapshot) reconcileNotifications(context string, server map[string]any, readStartedAt time.Time) []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	tree, ok := s.contexts[context]
	if !ok {
		// The syncer only ever asks about contexts it already holds; this must
		// never manufacture one.
		return nil
	}

	ours := map[string]map[string]any{}
	if root, ok := tree[notificationsRoot].(map[string]any); ok {
		flattenNotificationLeaves(root, nil, ours)
	}
	serverLeaves := map[string]map[string]any{}
	flattenNotificationLeaves(server, nil, serverLeaves)

	paths := make(map[string]bool, len(ours)+len(serverLeaves))
	for path := range ours {
		paths[path] = true
	}
	for path := range serverLeaves {
		paths[path] = true
	}

	kept := map[string]map[string]any{}
	var changed []string

	for path := range paths {
		key := context + "|" + notificationsRoot + "." + path
		seen := s.pathSeen[key]
		ourLeaf, weHold := ours[path]
		serverLeaf, serverHas := serverLeaves[path]

		// A delta that arrived after the read began is newer than anything the
		// read can say, so our copy wins regardless of what the server answered.
		if !seen.IsZero() && !seen.Before(readStartedAt) {
			if weHold {
				kept[path] = ourLeaf
			}
			continue
		}

		if serverHas {
			newLeaf := deepCopyMap(serverLeaf)
			kept[path] = newLeaf
			s.pathSeen[key] = readStartedAt

			oldLive := weHold && leafNotificationIsLive(ourLeaf)
			if oldLive != leafNotificationIsLive(newLeaf) {
				changed = append(changed, path)
			}
			continue
		}

		// The server no longer has this leaf at all: it is gone, whether or not
		// it was live. paths only ever contains this branch when weHold is true
		// (otherwise neither side carries the leaf and it was never unioned in).
		delete(s.pathSeen, key)
		changed = append(changed, path)
	}

	if len(kept) == 0 {
		delete(tree, notificationsRoot)
	} else {
		root := map[string]any{}
		for path, leaf := range kept {
			setNotificationLeaf(root, strings.Split(path, "."), leaf)
		}
		tree[notificationsRoot] = root
	}

	sort.Strings(changed)
	return changed
}

// flattenNotificationLeaves walks a notifications subtree, collecting every
// leaf -- a map node carrying a "value" key, any value including nil -- keyed
// by its dotted path relative to the walk's root. A branch node's own child
// that is a map without a "value" key (typically a schema "meta" block
// describing the branch) is descended into like any other child and
// contributes no leaf, which is exactly what dropping it means.
func flattenNotificationLeaves(node map[string]any, prefix []string, out map[string]map[string]any) {
	if node == nil {
		return
	}
	if _, ok := node["value"]; ok {
		out[strings.Join(prefix, ".")] = node
		return
	}
	for key, child := range node {
		asMap, ok := child.(map[string]any)
		if !ok {
			continue
		}
		flattenNotificationLeaves(asMap, append(append([]string{}, prefix...), key), out)
	}
}

// setNotificationLeaf writes leaf at a dotted path within root, creating
// branch maps as it goes -- the same walk applyDelta uses to reassemble a
// flat delta path into the nested REST shape.
func setNotificationLeaf(root map[string]any, segments []string, leaf map[string]any) {
	current := root
	for i, segment := range segments {
		if i == len(segments)-1 {
			current[segment] = leaf
			return
		}
		child, ok := current[segment].(map[string]any)
		if !ok {
			child = make(map[string]any)
			current[segment] = child
		}
		current = child
	}
}

// leafNotificationIsLive reports whether a flattened notification leaf (the
// map carrying "value" plus timestamp/$source/meta) is currently live,
// tolerating a leaf whose "value" is nil or not a map -- notificationValueIsLive
// requires a map to read "state" off.
func leafNotificationIsLive(leaf map[string]any) bool {
	value, ok := leaf["value"].(map[string]any)
	if !ok {
		return false
	}
	return notificationValueIsLive(value)
}

// treeAndUnits copies context's tree and the self vessel's unit map under one
// read lock, for a walk that then runs outside it.
func (s *signalKSnapshot) treeAndUnits(context string) (map[string]any, map[string]string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tree, ok := s.contexts[context]
	if !ok {
		return nil, nil
	}
	atomic.AddInt64(&snapshotWholeTreeCopies, 1)
	units := make(map[string]string, len(s.rememberedUnits))
	for path, u := range s.rememberedUnits {
		units[path] = u
	}
	return deepCopyMap(tree), units
}
