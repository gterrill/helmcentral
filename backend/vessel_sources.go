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

// extraSourceGroups are the groups an item holds beside its own source, in the
// order they are listed. An item's own source is the one in none of them, so
// every reader that means "the item's own source" asks isExtraGroup or builds
// from this list; none may spell it "not the AC meter".
var extraSourceGroups = []sourceGroup{sourceAC, sourceTemperature}

// isExtraGroup reports whether g is held beside an item's own source.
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

// ownSourceItemsByID is the items that hold an own source, by item id. A source
// item list has one row per source, so an item that also holds an AC meter or a
// temperature sensor is listed again for each; a role names the item by its own
// source, so the extra rows are left out.
func ownSourceItemsByID(items []sourceItem) map[string]sourceItem {
	byID := make(map[string]sourceItem, len(items))
	for _, it := range items {
		if !isExtraGroup(it.Group) {
			byID[it.ID] = it
		}
	}
	return byID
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
	return newSourceItemFor(it, tileSource(it))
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
