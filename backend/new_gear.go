package main

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// new_gear.go is the optional "New on the boat" setup step (ADR 0313): sources
// the boat has reported steadily that no equipment item owns and the operator
// has not ignored. Nothing is stored for it beyond the ignore list. Whether a
// source has settled is read from the source registry's first and last seen per
// path, which it already keeps (ADR 0196).

// newGearSettle is how long a source must have been reporting, first seen to
// last seen, before it is offered. A passing reading (a phone's hotspot, a
// switch that flickered for a moment) is never asked about.
const newGearSettle = 10 * time.Minute

// newGearCurrent is how far behind the newest sighting a source's last may be
// and still count as reporting now. The registry saves a path at most every 5
// minutes (sourceRegistryWriteInterval), so a stored last can lag that much.
const newGearCurrent = 15 * time.Minute

// newGearControl is the control the Settings checklist lands on for this step.
const newGearControl = "new-gear"

// newGearSource is one thing to ask about: the path of a source under the
// equipment groups (propulsion.2, electrical.switches.gx.relay2).
type newGearSource struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	KindLabel string `json:"kind_label"`
}

// newGearDetail is what the step carries for the page: the sources to ask
// about, the paths already ignored (so one can be restored), whether the heater
// is set up (so the page does not offer it twice), and why the answers are
// blocked, when they are.
type newGearDetail struct {
	Sources        []newGearSource `json:"sources"`
	Ignored        []string        `json:"ignored"`
	HeaterSetUp    bool            `json:"heater_set_up"`
	AnswersBlocked string          `json:"answers_blocked,omitempty"`
}

// newGearInput is what the step reads beyond the vessel and discovery: the
// source record, the items that own sources, and the ignored paths.
type newGearInput struct {
	Record  sourceRecord
	Items   []sourceItem
	Ignored map[string]bool
}

// newGearIgnoredPaths is the operator's ignore list for this step, as a set.
func newGearIgnoredPaths() map[string]bool {
	return globalIgnoreStore.set(ignoredNewGearList)
}

// newGearOwned reports whether an item owns source. A switch also counts as
// owned when it is a dotted prefix of an item's switch, or has one as its
// prefix: a reading under it could belong to either, and the item could not be
// made anyway (switchSourcesOverlap).
func newGearOwned(items []sourceItem, group sourceGroup, source string) bool {
	for _, it := range items {
		if it.Source == source {
			return true
		}
		if group == sourceSwitch && it.Group == sourceSwitch && switchSourcesOverlap(it.Source, source) {
			return true
		}
	}
	return false
}

// newGearSources lists the settled, unowned, un-ignored sources. A source is
// judged by the paths of its kind's signature only, so a numbered instance with
// one stray reading, or a switch that has no state, is never offered.
func newGearSources(disc discoveryResponse, in newGearInput) []newGearSource {
	chargerInput := map[string]bool{}
	for _, g := range disc.Groups {
		for _, r := range g.Rows {
			if g.Kind == string(sourceBattery) && r.ChargerInput {
				chargerInput[r.Source] = true
			}
		}
	}

	type span struct{ first, last time.Time }
	spans := map[string]*span{}
	groups := map[string]sourceGroup{}
	for path, last := range in.Record.Last {
		source, ok := sourceOfPath(path)
		if !ok {
			continue
		}
		group, _, ok := parseSource(source)
		if !ok || isExtraGroup(group) {
			// An extra source (an AC meter, a temperature sensor) is only ever
			// assigned to an item that exists: there is no Create item for it, so
			// it is not new gear.
			continue
		}
		leaf := strings.TrimPrefix(path, source+".")
		isSignature := false
		for _, l := range sourceSignatures[group].leaves {
			isSignature = isSignature || l == leaf
		}
		if !isSignature {
			continue
		}
		first, ok := in.Record.First[path]
		if !ok || first.After(last) {
			first = last
		}
		groups[source] = group
		if s := spans[source]; s == nil {
			spans[source] = &span{first: first, last: last}
		} else {
			if first.Before(s.first) {
				s.first = first
			}
			if last.After(s.last) {
				s.last = last
			}
		}
	}

	// "Reporting now" is judged against the newest sighting of anything but a
	// switch, not the wall clock: a switch is counted at every scan while it is
	// listed, so it would keep moving when the feed is down. With the whole feed
	// down the newest sighting stops moving, so the list stays as it was.
	var newest, newestAny time.Time
	for path, last := range in.Record.Last {
		if last.After(newestAny) {
			newestAny = last
		}
		if !strings.HasPrefix(path, "electrical.switches.") && last.After(newest) {
			newest = last
		}
	}
	if newest.IsZero() {
		newest = newestAny
	}

	out := []newGearSource{}
	for source, s := range spans {
		group := groups[source]
		switch {
		case s.last.Sub(s.first) < newGearSettle:
		case !in.Record.Now.IsZero() && in.Record.Now.Sub(s.last) > sourceListLookback:
		case newest.Sub(s.last) > newGearCurrent:
		case in.Ignored[source] || chargerInput[source] || newGearOwned(in.Items, group, source):
		default:
			out = append(out, newGearSource{Path: source, Kind: string(group), KindLabel: sourceKindNouns[group]})
		}
	}
	order := map[string]int{}
	for i, g := range sourceGroupOrder {
		order[string(g)] = i
	}
	sort.Slice(out, func(i, j int) bool {
		if order[out[i].Kind] != order[out[j].Kind] {
			return order[out[i].Kind] < order[out[j].Kind]
		}
		_, a, _ := parseSource(out[i].Path)
		_, b, _ := parseSource(out[j].Path)
		if a == b {
			return out[i].Path < out[j].Path
		}
		return instanceLess(a, b)
	})
	return out
}

// newGearStep is the optional step. A record that could not be read blocks it
// with the reason, never an empty list: nothing can be said to be new when what
// the boat has reported cannot be read. While SignalK is down the list stays,
// since the record is Helmcentral's own, and the answers are blocked, because
// making the heater's item asks SignalK whether the switch takes commands.
func newGearStep(vessel vesselView, disc discoveryResponse, in newGearInput) setupStep {
	step := setupStep{
		ID: "new_gear", Title: "New on the boat", Optional: true,
		Target: setupTarget{"signalk", newGearControl},
	}
	if in.Record.Err != nil {
		step.State = setupBlocked
		step.Detail = "Helmcentral couldn't read its record of what the boat has reported, so it can't say what is new: " + in.Record.Err.Error()
		return step
	}
	detail := &newGearDetail{
		Sources:     newGearSources(disc, in),
		Ignored:     make([]string, 0, len(in.Ignored)),
		HeaterSetUp: vessel.RoleItems["hot_water_heater"] != "",
	}
	for path := range in.Ignored {
		detail.Ignored = append(detail.Ignored, path)
	}
	sort.Strings(detail.Ignored)
	step.NewGear = detail
	if len(detail.Sources) == 0 {
		step.State, step.Detail = setupDone, "Nothing new is reporting."
		return step
	}
	if !disc.Connected {
		detail.AnswersBlocked = "Waiting for SignalK to reconnect."
	}
	step.State, step.Announce = setupTodo, true
	n := len(detail.Sources)
	switch {
	case !disc.Connected && n == 1:
		step.Detail = "1 source was reporting steadily when SignalK last sent data, and no item owns it."
	case !disc.Connected:
		step.Detail = fmt.Sprintf("%d sources were reporting steadily when SignalK last sent data, and no item owns them.", n)
	case n == 1:
		step.Detail = "1 source has been reporting steadily, is reporting now, and no item owns it."
	default:
		step.Detail = fmt.Sprintf("%d sources have been reporting steadily, are reporting now, and no item owns them.", n)
	}
	return step
}

// POST /api/setup/new-gear/ignored {"path": "electrical.switches.gx.relay2"}.
// Idempotent. Only a source path under an equipment group is kept.
func ignoreNewGearHandler(c echo.Context) error {
	var req struct {
		Path string `json:"path"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "path required"})
	}
	if _, _, ok := parseSource(path); !ok {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": path + " is not an equipment source"})
	}
	if err := globalIgnoreStore.add(ignoredNewGearList, path, time.Now().UTC()); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, newGearIgnoredResponse())
}

// DELETE /api/setup/new-gear/ignored/:path: ask about the source again. It is
// listed again at once if it still qualifies. Idempotent.
func unignoreNewGearHandler(c echo.Context) error {
	path, err := url.PathUnescape(c.Param("path"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "malformed path"})
	}
	if err := globalIgnoreStore.remove(ignoredNewGearList, strings.TrimSpace(path)); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	return c.JSON(http.StatusOK, newGearIgnoredResponse())
}

func newGearIgnoredResponse() map[string]any {
	entries := globalIgnoreStore.entries(ignoredNewGearList)
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Key)
	}
	return map[string]any{"ignored": paths}
}
