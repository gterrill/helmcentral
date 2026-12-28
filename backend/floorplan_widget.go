package main

import (
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
)

// The Floorplan tile (ADR 0322 §3) is a multi-instance widget: one uploaded
// plan and an ordered list of readings, on the layout item.

const floorplanWidgetIDPrefix = "floorplan:"

const (
	floorplanMaxReadings = 24
	floorplanIDMaxLen    = 64
	floorplanLabelYMin   = -0.15
	floorplanLabelYMax   = 1.15

	floorplanReadingEquipment = "equipment"
	floorplanReadingBuiltin   = "builtin"

	// floorplanTankSuffix is the one measure an equipment reading takes from
	// the item's tank source.
	floorplanTankSuffix = "currentLevel"
)

var floorplanBuiltins = map[string]bool{
	"house-bank": true, "dc-load": true, "solar": true, "true-wind": true,
	"pressure": true, "depth": true, "anchor": true,
}

type dashboardFloorplanConfig struct {
	// PlanID is empty while the tile is not configured.
	PlanID   string             `json:"plan_id"`
	Readings []floorplanReading `json:"readings"`
	// SecuritySwitch puts the security alarm's switch on the tile.
	SecuritySwitch bool `json:"security_switch,omitempty"`
}

type floorplanReading struct {
	Kind        string `json:"kind"`
	EquipmentID string `json:"equipment_id,omitempty"`
	Suffix      string `json:"suffix,omitempty"`
	Builtin     string `json:"builtin,omitempty"`
	Label       string `json:"label"`
	// Pin places the reading on the picture; nil puts it in the column.
	Pin *floorplanPin `json:"pin"`
}

type floorplanPin struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	LabelY float64 `json:"label_y"`
	Side   string  `json:"side"`
}

func validateFloorplanWidget(w dashboardLayoutItem) string {
	token := strings.TrimPrefix(w.ID, floorplanWidgetIDPrefix)
	if !embedWidgetTokenPattern.MatchString(token) {
		return "invalid floorplan widget id: " + w.ID
	}
	if w.Embed != nil || w.Gauge != nil || w.GaugeGroup != nil || w.Lamps != nil || w.Cluster != nil || w.PoiMap != nil {
		return "only floorplan config is allowed on a floorplan widget: " + w.ID
	}
	cfg := w.Floorplan
	if cfg == nil {
		return "floorplan widget requires floorplan config: " + w.ID
	}
	if len(cfg.PlanID) > floorplanIDMaxLen {
		return "floorplan plan id too long: " + w.ID
	}
	if len(cfg.Readings) > floorplanMaxReadings {
		return fmt.Sprintf("a floorplan holds at most %d readings: %s", floorplanMaxReadings, w.ID)
	}
	if cfg.Readings == nil {
		cfg.Readings = []floorplanReading{}
	}
	builtins := map[string]bool{}
	for i, r := range cfg.Readings {
		at := fmt.Sprintf("%s reading %d", w.ID, i+1)
		switch r.Kind {
		case floorplanReadingEquipment:
			if r.Builtin != "" {
				return "an equipment reading names no builtin: " + at
			}
			if r.EquipmentID == "" || len(r.EquipmentID) > equipmentIDMaxLen {
				return "floorplan reading needs an equipment item: " + at
			}
			if len(r.Suffix) > dashboardSuffixMaxLen || !dashboardSuffixPattern.MatchString(r.Suffix) {
				return "floorplan reading needs a measure: " + at
			}
		case floorplanReadingBuiltin:
			if r.EquipmentID != "" || r.Suffix != "" {
				return "a builtin reading names no equipment: " + at
			}
			if !floorplanBuiltins[r.Builtin] {
				return "unknown floorplan builtin: " + r.Builtin
			}
			if builtins[r.Builtin] {
				return "the same builtin twice: " + at
			}
			builtins[r.Builtin] = true
		default:
			return "unknown floorplan reading kind: " + r.Kind
		}
		if len(r.Label) > gaugeLabelMaxLen {
			return "floorplan reading label too long: " + at
		}
		if p := r.Pin; p != nil {
			// Written as inclusions so NaN fails them.
			if !isFraction(p.X) || !isFraction(p.Y) {
				return "floorplan pin must be on the picture: " + at
			}
			if !(p.LabelY >= floorplanLabelYMin && p.LabelY <= floorplanLabelYMax) {
				return fmt.Sprintf("floorplan pin label height must be between %g and %g: %s", floorplanLabelYMin, floorplanLabelYMax, at)
			}
			if p.Side != "left" && p.Side != "right" {
				return "floorplan pin side must be left or right: " + at
			}
		}
	}
	return ""
}

// equipmentReadings lists the tile's equipment readings. A nil config has none.
func (c *dashboardFloorplanConfig) equipmentReadings() []floorplanReading {
	if c == nil {
		return nil
	}
	var out []floorplanReading
	for _, r := range c.Readings {
		if r.Kind == floorplanReadingEquipment {
			out = append(out, r)
		}
	}
	return out
}

// floorplanEquipmentReadings lists the equipment readings of every floorplan
// tile in widgets.
func floorplanEquipmentReadings(widgets []dashboardLayoutItem) []floorplanReading {
	var out []floorplanReading
	for _, w := range widgets {
		out = append(out, w.Floorplan.equipmentReadings()...)
	}
	return out
}

// floorplanSlot is the slot an equipment reading binds. A tank's level comes
// from the item's tank source, whatever the item's own source is.
func floorplanSlot(suffix string, holdsTank bool) dashboardGaugeConfig {
	slot := dashboardGaugeConfig{Suffix: suffix}
	if suffix == floorplanTankSuffix && holdsTank {
		slot.SourceGroup = string(sourceTank)
	}
	return slot
}

// floorplanSlot is the slot for a reading of one of the indexed items.
func (ix equipmentIndex) floorplanSlot(r floorplanReading) dashboardGaugeConfig {
	return floorplanSlot(r.Suffix, ix.items[r.EquipmentID].sourceIn(string(sourceTank)) != "")
}

// floorplanReadingPath is the SignalK path an equipment reading binds. ok is
// false for an item that is gone or holds no source for it.
func (ix equipmentIndex) floorplanReadingPath(r floorplanReading) (string, bool) {
	resolved, _, ok := ix.resolveSlot(r.EquipmentID, ix.floorplanSlot(r))
	return resolved.Path, ok
}

// checkFloorplanTilesLocked judges the floorplan tiles of a save against what
// exists now. previous holds the widgets whose plans and readings are accepted
// as they are: for an edit, the same page's before this save; for a create,
// every page's, since the new page may be a copy. So a plan gone missing or a
// profile edited since never stops a page saving or being copied. The caller
// holds dashboardPagesMu.
func checkFloorplanTilesLocked(widgets, previous []dashboardLayoutItem) (int, string) {
	hadPlan := map[string]bool{}
	for _, w := range previous {
		if w.Floorplan != nil {
			hadPlan[w.Floorplan.PlanID] = true
		}
	}
	for _, w := range widgets {
		if w.Floorplan == nil {
			continue
		}
		id := w.Floorplan.PlanID
		if id != "" && !hadPlan[id] && !floorplanExists(id) {
			return http.StatusBadRequest, "unknown floorplan: " + id
		}
	}

	had := floorplanEquipmentReadings(previous)
	var added []floorplanReading
	for _, r := range floorplanEquipmentReadings(widgets) {
		if !slices.ContainsFunc(had, func(h floorplanReading) bool {
			return h.EquipmentID == r.EquipmentID && h.Suffix == r.Suffix
		}) {
			added = append(added, r)
		}
	}
	if len(added) == 0 {
		return 0, ""
	}
	refs, err := listEquipmentRefs()
	if err != nil {
		log.Printf("floorplan tile: %v", err)
		return http.StatusInternalServerError, "The equipment items can't be read, so the readings can't be checked. See Settings > Logs."
	}
	profiles, _ := engineProfiles()
	ix := newEquipmentIndex(refs, profiles)
	for _, r := range added {
		item, exists := ix.items[r.EquipmentID]
		if !exists {
			// Deleted since: the tile says so, as the other tiles do.
			continue
		}
		if ix.floorplanSlot(r).SourceGroup == string(sourceTank) {
			continue
		}
		if item.Source != "" {
			if _, ok := profileGaugeFor(ix.profiles[item.ProfileID], r.Suffix); ok {
				continue
			}
		}
		return http.StatusBadRequest, fmt.Sprintf("%s has no %q reading: choose one its profile describes, or a tank's level", item.Name, r.Suffix)
	}
	return 0, ""
}

// floorplanPagesLocked names the pages with a tile that uses the plan. The
// caller holds dashboardPagesMu.
func floorplanPagesLocked(planID string) []string {
	var names []string
	for _, page := range orderedDashboardPagesLocked() {
		if slices.ContainsFunc(page.Widgets, func(w dashboardLayoutItem) bool {
			return w.Floorplan != nil && w.Floorplan.PlanID == planID
		}) {
			names = append(names, page.Name)
		}
	}
	return names
}
