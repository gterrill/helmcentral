package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// vessel_sources.go is the vocabulary of an equipment item's SignalK source
// (ADR 0187). A source is the one SignalK node an item owns, written as the
// path of the instance, for example propulsion.port or
// electrical.batteries.1. Only the multi-instance groups have one: engines,
// batteries, alternators, solar controllers, tanks, generators, chargers,
// inverters, AC meters, switches and temperature sensors. The group a source belongs to is what the rest of the backend
// calls the item's kind, so no separate kind column exists to disagree with
// it.

type sourceGroup string

const (
	sourceEngine     sourceGroup = "engine"
	sourceBattery    sourceGroup = "battery"
	sourceAlternator sourceGroup = "alternator"
	sourceSolar      sourceGroup = "solar"
	sourceTank       sourceGroup = "tank"
	sourceGenerator  sourceGroup = "generator"
	sourceCharger    sourceGroup = "charger"
	sourceInverter   sourceGroup = "inverter"
	// sourceAC is an AC meter, electrical.ac.<id>, identified by a real-power
	// leaf. It is a second source an item can hold beside its own (ADR 0314): the
	// generator's real power comes from the generator item's AC meter.
	sourceAC sourceGroup = "ac"
	// sourceSwitch is a SignalK switch, electrical.switches.<id>, whose id may
	// hold dots. It is not listed in Discovery (a CZone bus has dozens); the
	// hot water heater role is where one is offered (ADR 0311).
	sourceSwitch sourceGroup = "switch"
	// sourceTemperature is a temperature sensor on a GX input,
	// environment.venus.<id>, identified by a temperature leaf. Like the AC
	// meter it is held beside an item's own source (ADR 0314, PR 5a). No tank
	// sensor is fitted on the boat yet, so the shape covers GX inputs only; it
	// widens when one is.
	sourceTemperature sourceGroup = "temperature"
)

// extraSourceGroups are the groups that are never an item's own source: an AC
// meter and a temperature sensor describe a piece of gear without being what it
// is. An item that holds only these has no own source. The own source of any
// other item is the group its kind stands for when it holds one there, else the
// first it holds in sourceGroupOrder (ownGroupOf), so a MultiPlus (kind
// inverter) that holds a charger and an inverter has its inverter as its own.
// A reader that means a particular group asks for that group; only the readers
// with none to ask for (category, a tile with no sourceGroup) use the own one.
var extraSourceGroups = []sourceGroup{sourceAC, sourceTemperature}

// isExtraGroup reports whether g can never be an item's own source.
func isExtraGroup(g sourceGroup) bool {
	for _, extra := range extraSourceGroups {
		if g == extra {
			return true
		}
	}
	return false
}

// extraGroupsSQL is the extra groups as the body of a SQL IN list: 'ac','temperature'.
func extraGroupsSQL() string {
	quoted := make([]string, len(extraSourceGroups))
	for i, g := range extraSourceGroups {
		quoted[i] = "'" + string(g) + "'"
	}
	return strings.Join(quoted, ",")
}

// sourceGroupRankSQL is a SQL CASE that ranks a source_group column by its place
// in sourceGroupOrder, so the first-ranked group is the own one.
func sourceGroupRankSQL(column string) string {
	var b strings.Builder
	b.WriteString("CASE " + column)
	for i, g := range sourceGroupOrder {
		fmt.Fprintf(&b, " WHEN '%s' THEN %d", g, i)
	}
	b.WriteString(" ELSE 999 END")
	return b.String()
}

// kindOwnGroups is the source group each item kind stands for: a Multi is of
// kind inverter and is known by its inverter. A kind with no entry (Other,
// Heater, Circuit, Vessel) stands for no group.
var kindOwnGroups = map[string]sourceGroup{
	profileKindEngine: sourceEngine, profileKindAlternator: sourceAlternator, profileKindGenerator: sourceGenerator,
	profileKindBattery: sourceBattery, profileKindTank: sourceTank, profileKindSolarCharger: sourceSolar,
	profileKindCharger: sourceCharger, profileKindInverter: sourceInverter,
}

// kindOwnGroupSQL is the group kindOwnGroups gives the kind of the item whose id
// is the SQL expression idExpr, as a SQL value: NULL for a kind with no group.
func kindOwnGroupSQL(idExpr string) string {
	var b strings.Builder
	b.WriteString("CASE (SELECT p.kind FROM equipment_profiles p WHERE p.id = (SELECT k.profile_id FROM equipment k WHERE k.id = " + idExpr + "))")
	for _, kind := range sortedKeys(kindOwnGroups) {
		fmt.Fprintf(&b, " WHEN '%s' THEN '%s'", kind, kindOwnGroups[kind])
	}
	b.WriteString(" END")
	return b.String()
}

func sortedKeys(m map[string]sourceGroup) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ownGroupOf is the group and source an item that holds sources is known by:
// the group its kind stands for when it holds a source there, else the first
// group in sourceGroupOrder that is not an extra group. ok is false for an item
// that holds none, or only extras. The one rule: the Go readers and
// equipmentSourceOf both follow it.
func ownGroupOf(sources map[string]string, kind string) (group sourceGroup, source string, ok bool) {
	if g, has := kindOwnGroups[kind]; has {
		if s := strings.TrimSpace(sources[string(g)]); s != "" {
			return g, s, true
		}
	}
	for _, g := range sourceGroupOrder {
		if isExtraGroup(g) {
			continue
		}
		if s := strings.TrimSpace(sources[string(g)]); s != "" {
			return g, s, true
		}
	}
	return "", "", false
}

// itemHoldings is every source an item holds, by item id and then group, from a
// source item list that has one row per source.
type itemHoldings map[string]map[sourceGroup]sourceItem

func holdingsByID(items []sourceItem) itemHoldings {
	out := make(itemHoldings, len(items))
	for _, it := range items {
		if out[it.ID] == nil {
			out[it.ID] = map[sourceGroup]sourceItem{}
		}
		out[it.ID][it.Group] = it
	}
	return out
}

// in is the item's row in group.
func (h itemHoldings) in(id string, group sourceGroup) (sourceItem, bool) {
	it, ok := h[id][group]
	return it, ok
}

// first is the item's own row, else its first row in the group order: the one
// to name it by when a message has no group to ask for.
func (h itemHoldings) first(id string) (sourceItem, bool) {
	for _, g := range sourceGroupOrder {
		if it, ok := h[id][g]; ok && !isExtraGroup(g) {
			return it, true
		}
	}
	for _, g := range sourceGroupOrder {
		if it, ok := h[id][g]; ok {
			return it, true
		}
	}
	return sourceItem{}, false
}

// sourceGroupOrder is the order groups are listed in, in Discovery and
// anywhere else a list of kinds is shown. Discovery skips sourceSwitch.
var sourceGroupOrder = []sourceGroup{
	sourceEngine, sourceBattery, sourceAlternator, sourceSolar,
	sourceTank, sourceGenerator, sourceCharger, sourceInverter, sourceAC, sourceTemperature, sourceSwitch,
}

// sourceKindNouns is how a kind is worded in a sentence to the operator. The
// one table: the setup status and the one-off conversion both read it, and a
// test checks that every group has an entry.
var sourceKindNouns = map[sourceGroup]string{
	sourceEngine: "engine", sourceBattery: "battery", sourceAlternator: "alternator", sourceSolar: "solar controller",
	sourceTank: "tank", sourceGenerator: "generator", sourceCharger: "charger", sourceInverter: "inverter",
	sourceSwitch: "switch", sourceAC: "AC meter", sourceTemperature: "temperature sensor",
}

type sourceShape struct {
	group sourceGroup
	re    *regexp.Regexp
}

// Instance ids are plain: letters, digits, _ and -, no slashes, since the id is
// spliced into SignalK paths. Only a switch's id may hold dots (gx.relay2,
// bank.1.3), each part plain and none empty.
var sourceShapes = []sourceShape{
	{sourceEngine, regexp.MustCompile(`^propulsion\.([A-Za-z0-9_-]+)$`)},
	{sourceBattery, regexp.MustCompile(`^electrical\.batteries\.([A-Za-z0-9_-]+)$`)},
	{sourceAlternator, regexp.MustCompile(`^electrical\.alternator\.([A-Za-z0-9_-]+)$`)},
	{sourceSolar, regexp.MustCompile(`^electrical\.solar\.([A-Za-z0-9_-]+)$`)},
	{sourceTank, regexp.MustCompile(`^tanks\.([A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)$`)},
	{sourceGenerator, regexp.MustCompile(`^electrical\.generator\.([A-Za-z0-9_-]+)$`)},
	{sourceCharger, regexp.MustCompile(`^electrical\.chargers\.([A-Za-z0-9_-]+)$`)},
	{sourceInverter, regexp.MustCompile(`^electrical\.inverters\.([A-Za-z0-9_-]+)$`)},
	{sourceAC, regexp.MustCompile(`^electrical\.ac\.([A-Za-z0-9_-]+)$`)},
	{sourceTemperature, regexp.MustCompile(`^environment\.venus\.([A-Za-z0-9_-]+)$`)},
	{sourceSwitch, regexp.MustCompile(`^electrical\.switches\.([A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*)$`)},
}

// parseSource splits a source into its group and instance. For a tank the
// instance is "<category>.<id>" (fuel.2), the key the tank tile has always
// used; for a switch it is the whole id after electrical.switches., dots
// included. ok is false for anything that is not one of the eleven shapes.
func parseSource(source string) (group sourceGroup, instance string, ok bool) {
	for _, shape := range sourceShapes {
		if m := shape.re.FindStringSubmatch(source); m != nil {
			// A switch's own leaves are .state and .name, so an id ending in one
			// is a leaf of another switch, not a switch.
			if shape.group == sourceSwitch && switchIDEndsInALeaf(m[1]) {
				return "", "", false
			}
			return shape.group, m[1], true
		}
	}
	return "", "", false
}

// switchIDEndsInALeaf reports whether a switch id's last segment is state or name.
func switchIDEndsInALeaf(id string) bool {
	last := id[strings.LastIndex(id, ".")+1:]
	return last == "state" || last == "name"
}

// switchSourcesOverlap reports whether two switch sources are one a dotted
// prefix of the other (bank.1 and bank.1.3). A path under the shorter one could
// then be read as the longer switch's, so no two items may own such a pair.
func switchSourcesOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+".") || strings.HasPrefix(b, a+".")
}

// sourcePath builds the source of an instance in a group.
func sourcePath(group sourceGroup, instance string) string {
	switch group {
	case sourceEngine:
		return "propulsion." + instance
	case sourceBattery:
		return "electrical.batteries." + instance
	case sourceAlternator:
		return "electrical.alternator." + instance
	case sourceSolar:
		return "electrical.solar." + instance
	case sourceTank:
		return "tanks." + instance
	case sourceGenerator:
		return "electrical.generator." + instance
	case sourceCharger:
		return "electrical.chargers." + instance
	case sourceInverter:
		return "electrical.inverters." + instance
	case sourceAC:
		return "electrical.ac." + instance
	case sourceSwitch:
		return "electrical.switches." + instance
	case sourceTemperature:
		return "environment.venus." + instance
	}
	return ""
}

// validSourceGroup reports whether g is one of the eleven groups.
func validSourceGroup(g sourceGroup) bool {
	for _, known := range sourceGroupOrder {
		if g == known {
			return true
		}
	}
	return false
}

// validateSource checks that a non-blank source is one of the eleven shapes.
// A blank source means the item owns none and is always valid.
func validateSource(source string) error {
	if source == "" {
		return nil
	}
	if _, _, ok := parseSource(source); !ok {
		return fmt.Errorf("%q is not a SignalK source an item can own (an engine, battery, alternator, solar controller, tank, generator, charger, inverter, AC meter, switch or temperature sensor)", source)
	}
	return nil
}

// sourceSystem is the inventory system a new item for a group starts in.
func sourceSystem(group sourceGroup) string {
	switch group {
	case sourceEngine:
		return "propulsion"
	case sourceTank:
		return "fuel"
	default:
		return "electrical"
	}
}

// sourceHourMeterPath is the live hour meter a source carries, or "". Engines
// publish propulsion.<id>.runTime and the generator electrical.generator.<id>.runtime
// (both in seconds); no other group has one.
func sourceHourMeterPath(source string) string {
	group, _, ok := parseSource(source)
	if !ok {
		return ""
	}
	switch group {
	case sourceEngine:
		return source + ".runTime"
	case sourceGenerator:
		return source + ".runtime"
	}
	return ""
}

// sourceItem is an equipment item that owns a SignalK source, reduced to what
// the rest of the backend reads off it.
type sourceItem struct {
	ID        string
	Name      string
	Source    string
	Group     sourceGroup
	Instance  string
	ProfileID string
	// Kind is the item's kind, from its profile's stored kind column; "" when it
	// has no profile or the profile is gone. Only sourceItemsQ fills it.
	Kind        string
	CapacityAh  float64
	Cells       int
	WarnVoltage float64
	HighVoltage float64
	// A tank's own alarm levels (ADR 0214); zero is blank.
	TankWarnPercent  float64
	TankAlarmPercent float64
	TankAlarmsOff    bool
}

func newSourceItem(it equipmentItem) (sourceItem, bool) {
	return newSourceItemFor(it, ownSource(it))
}

// newSourceItemFor is the sourceItem of one source an item holds. An item that
// holds extra sources (an AC meter, a temperature sensor) beside its own gives
// one of these per source.
func newSourceItemFor(it equipmentItem, source string) (sourceItem, bool) {
	source = strings.TrimSpace(source)
	group, instance, ok := parseSource(source)
	if !ok {
		return sourceItem{}, false
	}
	return sourceItem{
		ID: it.ID, Name: strings.TrimSpace(it.Name), Source: source,
		Group: group, Instance: instance, ProfileID: it.ProfileID,
		CapacityAh: it.CapacityAh, Cells: it.Cells,
		WarnVoltage: it.WarnVoltage, HighVoltage: it.HighVoltage,
		TankWarnPercent: it.TankWarnPercent, TankAlarmPercent: it.TankAlarmPercent, TankAlarmsOff: it.TankAlarmsOff,
	}, true
}

// sortSourceItems orders items by group, then instance (numeric ids by value).
func sortSourceItems(items []sourceItem) {
	rank := map[sourceGroup]int{}
	for i, g := range sourceGroupOrder {
		rank[g] = i
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Group != items[j].Group {
			return rank[items[i].Group] < rank[items[j].Group]
		}
		return instanceLess(items[i].Instance, items[j].Instance)
	})
}
