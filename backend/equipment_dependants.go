package main

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/labstack/echo/v4"
)

// equipment_dependants.go answers "what stops working, or loses its source, if
// this equipment item is unmapped or deleted?" before the operator does it.
// The editor, Discovery and the tile picker ask for it ahead of any change
// that takes a source away from an item, and show it as a list to confirm.
//
// It is one function over the real stores, so a new consumer of an item has
// one place to register: a tile kind in collectDependantTiles, a role in
// roleSpecs, a rule kind in collectDependantRules, or a backend feature in
// dependantFeatures below.

const (
	dependantRuleStateOfCharge = "state_of_charge"
	dependantRuleZone          = "zone"
	dependantRuleOther         = "rule"

	ribbonPageName = "Indicator ribbon"
	ribbonTileID   = "ribbon"
)

type dependantTile struct {
	PageID   string `json:"page_id"`
	PageName string `json:"page_name"`
	TileID   string `json:"tile_id"`
	Title    string `json:"title"`
}

type dependantRole struct {
	Role  string `json:"role"`
	Label string `json:"label"`
}

type dependantAlarmRule struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

type dependantPart struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// equipmentDependants is everything that reads or follows one item. Every
// group is a non-nil slice so the JSON is arrays, never null.
type equipmentDependants struct {
	ItemID     string               `json:"item_id"`
	Tiles      []dependantTile      `json:"tiles"`
	Roles      []dependantRole      `json:"roles"`
	AlarmRules []dependantAlarmRule `json:"alarm_rules"`
	Features   []string             `json:"features"`
	// Parts are the items that are part of this one; a delete unlinks them.
	Parts []dependantPart `json:"parts"`
}

// dependantFeature is a backend feature that reads every mapped item of the
// listed kinds, named in the operator's words.
type dependantFeature struct {
	groups []sourceGroup
	label  string
}

// dependantFeatures is where a feature that reads mapped items registers. It
// applies only while the item owns a source: an unmapped item feeds nothing.
var dependantFeatures = []dependantFeature{
	{[]sourceGroup{sourceEngine}, "Anchor auto-raise"},
	{[]sourceGroup{sourceEngine}, "GNSS position jump check"},
	{[]sourceGroup{sourceEngine}, "Engine checks"},
	{[]sourceGroup{sourceEngine}, "Mate's passage fuel estimate"},
	{[]sourceGroup{sourceBattery}, "Battery names on alarms and tiles"},
	{[]sourceGroup{sourceSolar}, "Solar controller names on alarms and tiles"},
	{[]sourceGroup{sourceTank}, "The Tanks tile"},
}

// dependantACFeature is the line an item's AC meter earns when the item is the
// generator: the generator's real power comes from it.
const dependantACFeature = "Generator real power on the Generator tile"

// dependantTemperatureFeature is the line a temperature sensor earns when its
// item is the hot water heater: the Hot water tile shows it as the tank.
const dependantTemperatureFeature = "Tank temperature on the Hot water tile"

// equipmentDependantsFor computes the dependants of the whole item id, for a
// delete. It returns the store's not-found error for an item that does not
// exist.
func equipmentDependantsFor(id string) (equipmentDependants, error) {
	return equipmentDependantsForGroup(id, "")
}

// equipmentDependantsForGroup computes the dependants of the item id from the
// dashboard pages and ribbon, the roles block, the alarm rules (including the
// ones raised from gauge zones) and the feature table. A group limits it to what
// reads that one source of the item, for the editor asking before one source
// goes; "" is the whole item.
func equipmentDependantsForGroup(id string, only sourceGroup) (equipmentDependants, error) {
	out := equipmentDependants{ItemID: id,
		Tiles: []dependantTile{}, Roles: []dependantRole{}, AlarmRules: []dependantAlarmRule{}, Features: []string{}, Parts: []dependantPart{}}
	item, err := globalDocumentStore.GetEquipment(id)
	if err != nil {
		return out, err
	}
	ownGroup, _, _ := ownGroupOf(item.Sources, item.Kind)
	// A delete unlinks the item's parts, so only the whole-item question lists
	// them.
	if only == "" {
		if out.Parts, err = globalDocumentStore.PartsOf(id); err != nil {
			return out, err
		}
	}
	if out.Tiles, err = collectDependantTiles(id, item.Name, only, ownGroup, item.Sources[string(sourceTank)] != ""); err != nil {
		return out, err
	}

	roles, err := loadVesselRoles(getEnv("SETTINGS_FILE", "../settings.yaml"))
	if err != nil {
		return out, err
	}
	var roleFields []string
	for _, spec := range roleSpecs {
		if *spec.get(&roles) == id && (only == "" || spec.group == only) {
			out.Roles = append(out.Roles, dependantRole{Role: spec.field, Label: spec.title})
			roleFields = append(roleFields, spec.field)
		}
	}
	holdsGenerator := roles.Generator == id

	if slices.Contains(roles.SolarItemsToWatch, id) && (only == "" || only == sourceSolar) {
		out.Roles = append(out.Roles, dependantRole{Role: "solar_items_to_watch", Label: "Hot water solar charger"})
	}

	out.AlarmRules = collectDependantRules(id, ownGroup, roleFields, only)

	// Each source the question covers earns the features registered for its
	// group: the whole item asks every group it holds, a group only itself.
	for _, held := range sourceGroupOrder {
		if item.Sources[string(held)] == "" || (only != "" && only != held) {
			continue
		}
		for _, f := range dependantFeatures {
			for _, g := range f.groups {
				if g == held {
					out.Features = append(out.Features, f.label)
				}
			}
		}
	}
	if holdsGenerator && item.Sources[string(sourceAC)] != "" && (only == "" || only == sourceAC) {
		out.Features = append(out.Features, dependantACFeature)
	}
	if roles.HotWaterHeater == id && item.Sources[string(sourceTemperature)] != "" && (only == "" || only == sourceTemperature) {
		out.Features = append(out.Features, dependantTemperatureFeature)
	}
	// A tank pump's control needs its switch and the tank it sits in, so losing
	// either one ends it (loadPumpConfigs).
	pumpSide := item.Kind == profileKindPump && (only == "" || only == sourceSwitch)
	tankSide := only == "" || only == sourceTank
	if pumpSide || tankSide {
		refs, err := listEquipmentRefs()
		if err != nil {
			return out, err
		}
		if (pumpSide && pumpIsControlled(refs, roles.HotWaterHeater, id)) || (tankSide && tankHasControlledPump(refs, roles.HotWaterHeater, id)) {
			out.Features = append(out.Features, dependantPumpFeature)
		}
	}
	return out, nil
}

// dependantPumpFeature is the line a tank pump's switch or its tank earns: the
// Tanks tile stops controlling the pump.
const dependantPumpFeature = "Pump control on the Tanks tile"

func refsByID(refs []equipmentRef) map[string]equipmentRef {
	byID := make(map[string]equipmentRef, len(refs))
	for _, ref := range refs {
		byID[ref.ID] = ref
	}
	return byID
}

func pumpIsControlled(refs []equipmentRef, heaterID, id string) bool {
	byID := refsByID(refs)
	ref, ok := byID[id]
	if !ok {
		return false
	}
	_, controlled := controlledPumpTank(ref, heaterID, byID)
	return controlled
}

// tankHasControlledPump is true when the item holds a tank source and a
// controllable pump is part of it.
func tankHasControlledPump(refs []equipmentRef, heaterID, id string) bool {
	byID := refsByID(refs)
	if tank, ok := byID[id]; !ok || tank.sourceIn(string(sourceTank)) == "" {
		return false
	}
	for _, ref := range refs {
		if ref.PartOf != id {
			continue
		}
		if _, controlled := controlledPumpTank(ref, heaterID, byID); controlled {
			return true
		}
	}
	return false
}

// collectDependantTiles lists, once each, the tiles that show the item: an
// engine cluster or gauge group that follows it, a cluster whose fuel bar
// reads it as a tank, and a lamp strip or the ribbon with a lamp for it. When
// the pages couldn't be read the answer is errDashboardPagesUnreadable, not an
// empty list.
func collectDependantTiles(id, itemName string, only, ownGroup sourceGroup, holdsTank bool) ([]dependantTile, error) {
	tiles := []dependantTile{}
	dashboardPagesMu.RLock()
	defer dashboardPagesMu.RUnlock()
	if dashboardPagesLoadErr != nil {
		return tiles, errDashboardPagesUnreadable
	}

	for _, page := range orderedDashboardPagesLocked() {
		for _, w := range page.Widgets {
			title, uses := dependantTileTitle(w, id, itemName)
			if uses && tileReadsGroup(tileReadGroups(w.Cluster, w.GaugeGroup, w.Lamps, w.Floorplan, id, ownGroup, holdsTank), only, ownGroup) {
				tiles = append(tiles, dependantTile{PageID: page.ID, PageName: page.Name, TileID: w.ID, Title: title})
			}
		}
	}
	if r := dashboardRibbonState; r != nil && lampsUse(r.Lamps, id) &&
		tileReadsGroup(tileReadGroups(nil, nil, &dashboardLampStripConfig{Lamps: r.Lamps}, nil, id, ownGroup, holdsTank), only, ownGroup) {
		tiles = append(tiles, dependantTile{PageName: ribbonPageName, TileID: ribbonTileID, Title: firstNonEmpty(r.Title, "Indicator lamps")})
	}
	return tiles, nil
}

// tileReadGroups is the source groups a tile's slots and lamps read of item id:
// "" for the own source, else the group. Empty when none of its slots or lamps
// names the item (a fuel bar or an alternator footer id).
func tileReadGroups(c *dashboardClusterConfig, g *dashboardGaugeGroupConfig, l *dashboardLampStripConfig, f *dashboardFloorplanConfig, id string, ownGroup sourceGroup, holdsTank bool) map[string]bool {
	groups := map[string]bool{}
	note := func(item, group string) {
		if item != id {
			return
		}
		if group = strings.TrimSpace(group); group == string(ownGroup) {
			group = ""
		}
		groups[group] = true
	}
	slot := func(tileItem string, s dashboardGaugeConfig) { note(slotItem(tileItem, s), s.SourceGroup) }
	if c != nil {
		slot(c.EquipmentID, c.Ring)
		slot(c.EquipmentID, c.Centre)
		for _, corner := range c.Corners {
			for _, row := range corner.Rows {
				slot(c.EquipmentID, row)
			}
		}
		for _, s := range c.Arcs.slots() {
			if s != nil {
				slot(c.EquipmentID, *s)
			}
		}
		for _, s := range c.Footer.readSlots() {
			if s != nil {
				slot(c.EquipmentID, *s)
			}
		}
	}
	if g != nil && g.EquipmentKind != "" {
		for _, s := range g.Gauges {
			slot(g.EquipmentID, s)
		}
	}
	if l != nil {
		for _, lamp := range l.Lamps {
			note(lamp.EquipmentID, lamp.SourceGroup)
		}
	}
	// holdsTank is item id's; note drops the readings of every other item.
	for _, r := range f.equipmentReadings() {
		slot(r.EquipmentID, floorplanSlot(r.Suffix, holdsTank))
	}
	return groups
}

// tileReadsGroup says whether a tile that reads the given groups of an item
// answers a dependants question. The whole item is every tile. The own group
// skips a tile whose readings of the item are all on another source, and an
// other group wants a reading on it.
func tileReadsGroup(groups map[string]bool, only, ownGroup sourceGroup) bool {
	switch {
	case only == "":
		return true
	case only == ownGroup:
		return len(groups) == 0 || groups[""]
	}
	return groups[string(only)]
}

func lampsUse(lamps []dashboardLamp, id string) bool {
	for _, l := range lamps {
		if l.EquipmentID == id {
			return true
		}
	}
	return false
}

// dependantTileTitle says whether widget w shows the item, and what the tile is
// called: its own title, else the item's name, else the kind of tile.
func dependantTileTitle(w dashboardLayoutItem, id, itemName string) (string, bool) {
	if c := w.Cluster; c != nil {
		uses := c.EquipmentID == id || (id != "" && c.Footer.alternator() == id)
		if c.Fuel != nil {
			for _, bar := range c.Fuel.Bars {
				if bar.TankID == id {
					uses = true
				}
			}
		}
		return firstNonEmpty(c.Title, titleIfOwner(c.EquipmentID == id, itemName), "Engine cluster"), uses
	}
	if g := w.GaugeGroup; g != nil {
		return firstNonEmpty(g.Title, titleIfOwner(g.EquipmentID == id, itemName), "Gauge group"), g.EquipmentKind != "" && g.EquipmentID == id
	}
	if l := w.Lamps; l != nil {
		return firstNonEmpty(l.Title, "Indicator lamps"), lampsUse(l.Lamps, id)
	}
	if w.Floorplan != nil {
		return "Floorplan", slices.ContainsFunc(w.Floorplan.equipmentReadings(),
			func(r floorplanReading) bool { return r.EquipmentID == id })
	}
	return "", false
}

func titleIfOwner(owner bool, name string) string {
	if owner {
		return name
	}
	return ""
}

// collectDependantRules lists the alarm rules that follow the item: every rule
// stored on it, rules that follow a role the item holds, and the ones raised
// from a tank's levels, an item's profile zones or a plain gauge's zones, which
// all carry the item id and the source group they read.
func collectDependantRules(id string, ownGroup sourceGroup, roleFields []string, only sourceGroup) []dependantAlarmRule {
	rules := []dependantAlarmRule{}
	seen := map[string]bool{}
	add := func(r alarmRule, kind string) {
		if seen[r.ID] {
			return
		}
		seen[r.ID] = true
		rules = append(rules, dependantAlarmRule{ID: r.ID, Label: r.Label, Kind: kind})
	}
	// A tank's levels belong to the item's tank source: asked of the whole item
	// or of the tank group, whatever its own group is.
	tankAsked := only == "" || only == sourceTank
	holdsRole := map[string]bool{}
	for _, f := range roleFields {
		holdsRole[f] = true
	}
	for _, r := range listAlarmRules() {
		switch {
		case r.Role != "" && holdsRole[r.Role]:
			if r.Reading == alarmStateOfChargeReading {
				add(r, dependantRuleStateOfCharge)
			} else {
				add(r, dependantRuleOther)
			}
		case r.ItemID == id && (only == "" || r.SourceGroup == string(only)):
			add(r, dependantRuleOther)
		}
	}
	// A zone rule is on the source its slot reads: the slot's source group, or
	// the item's own group when it names none.
	for _, r := range zoneDerivedAlarmRules() {
		if r.ItemID == id && (only == "" || firstNonEmpty(r.SourceGroup, string(ownGroup)) == string(only)) {
			add(r, dependantRuleZone)
		}
	}
	if !tankAsked {
		return rules
	}
	for _, r := range tankDerivedAlarmRules() {
		if r.ItemID == id {
			add(r, dependantRuleOther)
		}
	}
	return rules
}

// GET /api/inventory/equipment/:id/dependants
//
// With ?group=ac (or any source group) it lists only what reads that source of
// the item; with none it is the whole item, as a delete needs.
func equipmentDependantsHandler(c echo.Context) error {
	only := sourceGroup(strings.TrimSpace(c.QueryParam("group")))
	if only != "" && !validSourceGroup(only) {
		return c.JSON(http.StatusBadRequest, map[string]string{"field": "group", "message": "unknown source group " + string(only)})
	}
	dependants, err := equipmentDependantsForGroup(c.Param("id"), only)
	if errors.Is(err, errDashboardPagesUnreadable) {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": dashboardPagesUnreadableMessage})
	}
	if err != nil {
		return writeDocumentError(c, err)
	}
	return c.JSON(http.StatusOK, dependants)
}
