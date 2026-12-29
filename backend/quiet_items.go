package main

import (
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// quiet_items.go: a source on any item that stops sending is an alarm on that
// item (ADR 0314, PR 7a). When a device is silent is still judged by the
// device-level silent-source check (silentSources: key-off window, shore power,
// ignored devices, plugins). This file only turns the silent devices into
// verdicts per item source, so the alarm names the item instead of the gateway.

// quietItemInput is everything judgeQuietItems reads.
type quietItemInput struct {
	Refs []equipmentRef
	// Silent is the $source ids the silent-source check reports, after the
	// operator's ignored list.
	Silent []string
	// Alive is the $source ids that have sent within their own quiet threshold.
	// A device that is merely not in Silent (unwatched, ignored, excused) is not
	// in it, so it does not make a dead source look partly alive.
	Alive []string
	// Devices maps an item source path to the distinct $source ids that
	// published under it (itemSourceDevices).
	Devices map[string][]string
	// LastMessage is when the SignalK stream last spoke.
	LastMessage time.Time

	// The rest is read only for a part that runs with its item (PR 7b).
	//
	// Health is every device's publishing history, for the fixed 120 s a part
	// next to a running parent is judged by.
	Health []sourceHealth
	// Ignored is the operator's ignored devices and 0183 connections.
	Ignored map[string]bool
	// RunsWith is the profile ids whose profile says runs_with_item. A profile
	// that is missing or failed to load is not in it.
	RunsWith map[string]bool
	// Running is the running state of each parent item of a runs-with part,
	// by item id (partsParentRunning). A parent not in it is unknown.
	Running map[string]runState
	// RunningSince is when each running parent was first seen running
	// (runningSinceTracker), by item id. A part's silence is counted from the
	// later of its last reading and this, since the last reading may date from
	// before the parent stopped.
	RunningSince map[string]time.Time
}

// runState is whether an item is running, as far as it can be read.
type runState int

const (
	// runUnknown: the item's running can't be read. Zero, so a missing entry
	// reads as unknown and the part stays on the key-off window.
	runUnknown runState = iota
	runRunning
	runOff
)

// runningInput is what itemRunning reads. Each read returns ok false when the
// leaf is absent or its device is quiet, so a stale value never counts.
type runningInput struct {
	// Engines is engineStates, keyed by propulsion id.
	Engines map[string]engineStateInfo
	// GeneratorState reads the state text of a generator's source.
	GeneratorState func(source string) (string, bool)
	// RealPower reads the real power in watts of an AC meter's source.
	RealPower func(source string) (float64, bool)
}

// itemRunning is whether parent runs, from its own source group: an engine by
// engineStates, a generator by its state or its AC meter's power (the rule
// generator-tile.tsx applies). Any other group, an item with no source and the
// Vessel are unknown, and so is a lost engine.
func itemRunning(parent equipmentRef, in runningInput) runState {
	if parent.ID == "" || parent.ID == alarmVesselItemID || parent.Source == "" {
		return runUnknown
	}
	switch parent.Group {
	case sourceEngine:
		_, id, ok := parseSource(parent.Source)
		if !ok {
			return runUnknown
		}
		switch in.Engines[id].State {
		case engineStateRunning:
			return runRunning
		case engineStateOff:
			return runOff
		}
		return runUnknown
	case sourceGenerator:
		if ac := parent.Extras[string(sourceAC)]; ac != "" && in.RealPower != nil {
			if w, ok := in.RealPower(ac); ok && w > 0 {
				return runRunning
			}
		}
		if in.GeneratorState == nil {
			return runUnknown
		}
		state, ok := in.GeneratorState(parent.Source)
		if !ok {
			return runUnknown
		}
		switch strings.ToLower(strings.TrimSpace(state)) {
		case "running", "warm up", "warm uo", "cool down":
			return runRunning
		case "stopped":
			// The controller's state doesn't know a generator started at its
			// panel, so "stopped" alone is not off. Off also needs a fresh AC
			// meter reading of no power.
			if ac := parent.Extras[string(sourceAC)]; ac != "" && in.RealPower != nil {
				if w, ok := in.RealPower(ac); ok && w <= 0 {
					return runOff
				}
			}
		}
		return runUnknown
	}
	return runUnknown
}

// partsParentRunning reads the running state of the direct parent of every
// item whose profile runs with its item, by parent id. Only the direct parent
// counts; a parent that is not among refs is left out, which reads unknown.
func partsParentRunning(refs []equipmentRef, runsWith map[string]bool, in runningInput) map[string]runState {
	byID := make(map[string]equipmentRef, len(refs))
	for _, ref := range refs {
		byID[ref.ID] = ref
	}
	out := map[string]runState{}
	for _, ref := range refs {
		if ref.PartOf == "" || !runsWith[ref.ProfileID] {
			continue
		}
		if _, done := out[ref.PartOf]; done {
			continue
		}
		if parent, ok := byID[ref.PartOf]; ok {
			out[ref.PartOf] = itemRunning(parent, in)
		}
	}
	return out
}

// quietVerdict is one item's source group, quiet or not.
type quietVerdict struct {
	ItemID string
	Group  string
	// Path is the derived path the verdict is published on.
	Path string
	// Quiet is the value: any device of the source is reported silent.
	Quiet bool
	// Partial is true when the source is quiet and other devices under it still send.
	Partial bool
	// Body is the card text for a quiet source.
	Body string
	// SilentDevices are the quiet source's devices the silent check reports, so
	// the alarm can offer Ignore for each, as the shared card does.
	SilentDevices []string
}

// quietItemPath is the derived path one item source group's verdict is
// published on. The rule that watches it is quiet:<item>:<group>.
func quietItemPath(itemID, group string) string {
	return derivedPathPrefix + "anomaly.items." + itemID + "." + group + ".quiet"
}

// quietGroupNouns are what an extra source group is called in titles and
// bodies, as the editor's Sources list names it. An item's own source has none.
var quietGroupNouns = map[string]string{
	string(sourceAC):          "AC meter",
	string(sourceTemperature): "temperature sensor",
}

// quietTitle is the card title: "<Item> Silent" for the item's own source,
// "<Item> <Noun> Silent" for an extra one.
func quietTitle(name, group string) string {
	if noun, extra := quietGroupNouns[group]; extra {
		return name + " " + titleCaseWords(noun) + " Silent"
	}
	return name + " Silent"
}

func titleCaseWords(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if w == strings.ToUpper(w) {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// quietBody is the card text: whole source or just some of its readings.
func quietBody(name, group string, partial bool) string {
	if partial {
		return "Some of " + name + "'s readings have stopped."
	}
	if noun, extra := quietGroupNouns[group]; extra {
		return name + "'s " + noun + " has stopped sending."
	}
	return name + " has stopped sending."
}

// quietBodyWhileRunning is quietBody for a part beside a running parent.
func quietBodyWhileRunning(name, group string, partial bool, parent string) string {
	return strings.TrimSuffix(quietBody(name, group, partial), ".") + " while " + parent + " is running."
}

// partSilent is the part-next-to-a-running-parent judgement of one source's
// devices: those silent for over silentSourceQuietFor, with no watch gate and
// no cadence scaling, since the part's history is full of its parent's off
// periods. Ignored devices are not judged. alive counts the others that sent
// within the same 120 s.
func partSilent(devices []string, health map[string]sourceHealth, ignored map[string]bool, since, now time.Time) (silent []string, alive int) {
	for _, d := range devices {
		h, ok := health[d]
		if !ok || ignored[d] || h.Plugin || (h.BusType == busTypeNMEA0183 && ignored[healthConnection(h)]) {
			continue
		}
		// The same gate quietSources applies: a device not yet watched is not
		// judged.
		if h.Count < silentSourceMinUpdates || now.Sub(h.First) < silentSourceWatchAfter {
			continue
		}
		last := lastSent(h)
		if since.After(last) {
			last = since
		}
		if now.Sub(last) > silentSourceQuietFor {
			silent = append(silent, d)
		} else {
			alive++
		}
	}
	return silent, alive
}

// runningSinceTracker remembers when each parent was first seen running, so a
// part's silence is not counted from before its parent started. It lives in the
// detector, one per process: after a backend restart a parent already running
// is "since" the first tick that sees it.
type runningSinceTracker struct {
	mu    sync.Mutex
	since map[string]time.Time
}

func newRunningSinceTracker() *runningSinceTracker {
	return &runningSinceTracker{since: map[string]time.Time{}}
}

// observe records this tick's running states and returns the running-since time
// of every parent that runs now. A parent that is off or unknown, or no longer
// listed, forgets its time, so the next start begins again.
func (t *runningSinceTracker) observe(running map[string]runState, now time.Time) map[string]time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[string]time.Time{}
	for id := range t.since {
		if running[id] != runRunning {
			delete(t.since, id)
		}
	}
	for id, state := range running {
		if state != runRunning {
			continue
		}
		if _, ok := t.since[id]; !ok {
			t.since[id] = now
		}
		out[id] = t.since[id]
	}
	return out
}

// judgeQuietItems gives a verdict for every held source of every item that has
// at least one device under it. The Vessel row and items with no source are
// never judged; a source nobody has published gives no value. A dead stream
// gives no values at all, as the silent-source check itself does.
func judgeQuietItems(in quietItemInput, now time.Time) []quietVerdict {
	if now.Sub(in.LastMessage) > silentSourceStreamMaxAge {
		return nil
	}
	var out []quietVerdict
	names := make(map[string]string, len(in.Refs))
	for _, ref := range in.Refs {
		names[ref.ID] = ref.Name
	}
	var health map[string]sourceHealth
	for _, ref := range in.Refs {
		if ref.ID == "" || ref.ID == alarmVesselItemID {
			continue
		}
		// A part that runs with its item is judged by the item's running state,
		// not by the key-off window (ADR 0314, PR 7b). Only the direct parent
		// counts, and one whose running can't be read leaves the part on the 7a
		// rule below.
		parentState := runUnknown
		if ref.PartOf != "" && in.RunsWith[ref.ProfileID] {
			parentState = in.Running[ref.PartOf]
		}
		if parentState == runRunning && health == nil {
			health = make(map[string]sourceHealth, len(in.Health))
			for _, h := range in.Health {
				health[h.Source] = h
			}
		}
		for _, group := range ref.heldGroups() {
			if group == "" {
				continue
			}
			devices := in.Devices[ref.sourceIn(group)]
			if len(devices) == 0 {
				continue
			}
			if parentState == runOff {
				out = append(out, quietVerdict{ItemID: ref.ID, Group: group, Path: quietItemPath(ref.ID, group)})
				continue
			}
			if parentState == runRunning {
				silentDevices, alive := partSilent(devices, health, in.Ignored, in.RunningSince[ref.PartOf], now)
				v := quietVerdict{ItemID: ref.ID, Group: group, Path: quietItemPath(ref.ID, group), Quiet: len(silentDevices) > 0}
				if v.Quiet {
					v.Partial = alive > 0
					v.Body = quietBodyWhileRunning(ref.Name, group, v.Partial, names[ref.PartOf])
					v.SilentDevices = silentDevices
				}
				out = append(out, v)
				continue
			}
			silent, alive := 0, 0
			var silentDevices []string
			for _, d := range devices {
				if slices.Contains(in.Silent, d) {
					silent++
					silentDevices = append(silentDevices, d)
				} else if slices.Contains(in.Alive, d) {
					alive++
				}
			}
			v := quietVerdict{ItemID: ref.ID, Group: group, Path: quietItemPath(ref.ID, group), Quiet: silent > 0}
			if v.Quiet {
				v.Partial = alive > 0
				v.Body = quietBody(ref.Name, group, v.Partial)
				v.SilentDevices = silentDevices
			}
			out = append(out, v)
		}
	}
	return out
}

// itemSourceDevices lists, sorted, the distinct $source ids that published
// under an item's source path (self context). A server plugin and Helmcentral's
// own labels are not devices: the silent-source check never reports them, so
// counting them would make a quiet source look partly alive.
func (s *signalKSnapshot) itemSourceDevices(source string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.selfCtx == "" {
		return nil
	}
	node := s.nodeAtLocked(s.selfCtx, source)
	if node == nil {
		return nil
	}
	seen := map[string]bool{}
	collectLeafSources(node, seen)
	var out []string
	for src := range seen {
		if isOwnPublishSource(src) {
			continue
		}
		if !strings.Contains(src, ".") && !s.sourceSeen[s.selfCtx+"|"+src].BusTyped {
			continue // a plugin publishes under its bare id with no bus type
		}
		out = append(out, src)
	}
	sort.Strings(out)
	return out
}

func collectLeafSources(node map[string]any, into map[string]bool) {
	if src, ok := node["$source"].(string); ok && src != "" {
		into[src] = true
	}
	for key, child := range node {
		if key == "meta" || key == "$source" {
			continue
		}
		if m, ok := child.(map[string]any); ok {
			collectLeafSources(m, into)
		}
	}
}

// quietItemRefs reads the equipment refs the quiet judgement needs: a seam so
// the detector's tests can hand it items without a store.
var quietItemRefs = listEquipmentRefs

// computeAnomalyQuietItems writes one quiet value per item source group into
// reading, with the card body as its evidence, and returns silent without every
// device that publishes under any item source. If the equipment cannot be read
// it logs once, judges no item and returns silent whole: the shared card then
// keeps every device, so nothing goes unreported. raised is every device on
// either card, the shared one or an item's.
func computeAnomalyQuietItems(snapshot *signalKSnapshot, namer *sensorNamer, health []sourceHealth, silent []string, ignored map[string]bool, lastMessage, now time.Time, running *runningSinceTracker, reading *anomalyReading) (rest, raised []string) {
	refs, err := quietItemRefs()
	noteVesselRead("quiet items", err, "quiet items: could not read the equipment items, the shared silent card lists every device: %v")
	if err != nil {
		return silent, silent
	}
	devices := map[string][]string{}
	held := map[string]bool{}
	for _, ref := range refs {
		if ref.ID == "" || ref.ID == alarmVesselItemID {
			continue
		}
		for _, group := range ref.heldGroups() {
			source := ref.sourceIn(group)
			if _, done := devices[source]; done {
				continue
			}
			devices[source] = snapshot.itemSourceDevices(source)
			for _, d := range devices[source] {
				held[d] = true
			}
		}
	}
	var alive []string
	for _, h := range health {
		if sentWithinThreshold(h, now) {
			alive = append(alive, h.Source)
		}
	}
	in := quietItemInput{Refs: refs, Silent: silent, Alive: alive, Devices: devices, LastMessage: lastMessage, Health: health, Ignored: ignored}
	// A part that runs with its item is judged by the item's running state
	// (PR 7b); the snapshot is read only when some item is such a part.
	if runsWith := runsWithProfileIDs(); anyRunsWithPart(refs, runsWith) {
		in.RunsWith = runsWith
		in.Running = partsParentRunning(refs, runsWith, snapshotRunningInput(snapshot, health, now, now.Sub(lastMessage)))
		if running != nil {
			in.RunningSince = running.observe(in.Running, now)
		}
	}
	for _, v := range judgeQuietItems(in, now) {
		reading.Values[v.Path] = 0
		if v.Quiet {
			reading.Values[v.Path] = 1
			reading.Evidence[v.Path] = v.Body
			reading.Sensors[v.Path] = disambiguateSensorEntries(namer.silentSourceEntries(v.SilentDevices, health, now))
			raised = append(raised, v.SilentDevices...)
		}
	}
	for _, d := range silent {
		if !held[d] {
			rest = append(rest, d)
		}
	}
	raised = append(raised, rest...)
	slices.Sort(raised)
	return rest, slices.Compact(raised)
}
