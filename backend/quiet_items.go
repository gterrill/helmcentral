package main

import (
	"slices"
	"sort"
	"strings"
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

// judgeQuietItems gives a verdict for every held source of every item that has
// at least one device under it. The Vessel row and items with no source are
// never judged; a source nobody has published gives no value. A dead stream
// gives no values at all, as the silent-source check itself does.
func judgeQuietItems(in quietItemInput, now time.Time) []quietVerdict {
	if now.Sub(in.LastMessage) > silentSourceStreamMaxAge {
		return nil
	}
	var out []quietVerdict
	for _, ref := range in.Refs {
		if ref.ID == "" || ref.ID == alarmVesselItemID {
			continue
		}
		for _, group := range ref.heldGroups() {
			if group == "" {
				continue
			}
			devices := in.Devices[ref.sourceIn(group)]
			if len(devices) == 0 {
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
// keeps every device, so nothing goes unreported.
func computeAnomalyQuietItems(snapshot *signalKSnapshot, namer *sensorNamer, health []sourceHealth, silent []string, lastMessage, now time.Time, reading *anomalyReading) []string {
	refs, err := quietItemRefs()
	noteVesselRead("quiet items", err, "quiet items: could not read the equipment items, the shared silent card lists every device: %v")
	if err != nil {
		return silent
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
		if now.Sub(h.Last) <= sourceQuietThreshold(h) {
			alive = append(alive, h.Source)
		}
	}
	for _, v := range judgeQuietItems(quietItemInput{Refs: refs, Silent: silent, Alive: alive, Devices: devices, LastMessage: lastMessage}, now) {
		reading.Values[v.Path] = 0
		if v.Quiet {
			reading.Values[v.Path] = 1
			reading.Evidence[v.Path] = v.Body
			reading.Sensors[v.Path] = disambiguateSensorEntries(namer.silentSourceEntries(v.SilentDevices, health, now))
		}
	}
	var rest []string
	for _, d := range silent {
		if !held[d] {
			rest = append(rest, d)
		}
	}
	return rest
}
