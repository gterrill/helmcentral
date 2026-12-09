package main

import (
	"reflect"
	"strings"
	"sync"
)

// quiet_item_rules.go: the derived rule behind "<Item> Silent" (ADR 0314,
// PR 7a). One rule per item and held source group watches the quiet value the
// anomaly detector publishes for it (quiet_items.go).

const (
	quietItemRuleIDPrefix = "quiet:"
	quietItemDwellSeconds = 60
	// quietItemSourcesReason is why a quiet rule is not a rule to edit.
	quietItemSourcesReason = "this alarm comes from the item's sources; it is raised when one of them stops sending, so there is nothing to edit"
)

func isQuietItemAlarmRuleID(id string) bool {
	return strings.HasPrefix(id, quietItemRuleIDPrefix)
}

// quietItemDerivedAlarmRules is one rule per item and held source group. The
// Vessel and an item with no source have none. The result is reused while the
// refs it was built from are the same, since every card refresh and every
// ownership check asks for it.
func quietItemDerivedAlarmRules() []alarmRule {
	refs, err := listEquipmentRefs()
	noteVesselRead("quiet item rules", err, "quiet items: could not read the equipment items, none are raised: %v")

	quietRuleMemo.mu.Lock()
	defer quietRuleMemo.mu.Unlock()
	if err != nil {
		// A failed read must not drop the rules: the engine would clear every
		// live alarm and raise it again, unacknowledged, once the read recovers.
		// Hold the last good rules, or none if there never were any.
		return quietRuleMemo.rules
	}
	if quietRuleMemo.valid && reflect.DeepEqual(quietRuleMemo.refs, refs) {
		return quietRuleMemo.rules
	}

	var rules []alarmRule
	for _, ref := range refs {
		if ref.ID == "" || ref.ID == alarmVesselItemID {
			continue
		}
		for _, group := range ref.heldGroups() {
			if group == "" {
				continue // a source Helmcentral doesn't recognise has no group to name
			}
			rules = append(rules, alarmRule{
				ID:           quietItemRuleIDPrefix + ref.ID + ":" + group,
				ItemID:       ref.ID,
				Enabled:      true,
				Path:         quietItemPath(ref.ID, group),
				Label:        quietTitle(ref.Name, group),
				Op:           alarmOpAbove,
				Value:        0.5,
				DwellSeconds: quietItemDwellSeconds,
				State:        alarmStateWarn,
				Methods:      []string{"visual", "sound"},
			})
		}
	}
	if err == nil {
		quietRuleMemo.valid, quietRuleMemo.refs, quietRuleMemo.rules = true, refs, rules
	}
	return rules
}

var quietRuleMemo struct {
	mu    sync.Mutex
	valid bool
	refs  []equipmentRef
	rules []alarmRule
}

// listedDerivedAlarmRules is the derived rules an operator or Mate may see in a
// rules list: the quiet rules are left out, since they follow the item's
// sources and have nothing to edit. They still raise and show as alarms.
func listedDerivedAlarmRules() []alarmRule {
	var out []alarmRule
	for _, r := range derivedAlarmRules() {
		if !isQuietItemAlarmRuleID(r.ID) {
			out = append(out, r)
		}
	}
	return out
}

// quietItemSourceOf is the SignalK source a quiet rule id watches
// (quiet:<item>:<group>), "" when the item or the group is gone.
func quietItemSourceOf(ruleID string) string {
	rest := strings.TrimPrefix(ruleID, quietItemRuleIDPrefix)
	i := strings.LastIndex(rest, ":")
	if i < 0 {
		return ""
	}
	refs, err := listEquipmentRefs()
	noteVesselRead("quiet item source", err, "quiet items: could not read the equipment items, an alarm names no source: %v")
	if err != nil {
		return ""
	}
	for _, ref := range refs {
		if ref.ID == rest[:i] {
			return ref.sourceIn(rest[i+1:])
		}
	}
	return ""
}
