package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

/*
Who holds an alarm rule (ADR 0314).

A rule stores a target, never a path: an item (item_id, source_group,
reading), a role (role, reading) or the Vessel (item_id "vessel", the full path
as the reading). The path is worked out here each time the rules are read.

The Vessel holds every source no item has claimed. An item that is created, or
moved onto a source, claims the Vessel's rules on that source; an item that is
deleted, or leaves its group, hands them back with the full path.
*/

// alarmVesselItemID is the reserved item id of the Vessel, like roleNone: no
// item id can equal it (ids are UUIDs).
const alarmVesselItemID = "vessel"

// alarmReadingAnomaly starts a reading that is one of Helmcentral's own checks
// on an engine rather than a leaf of its source. It resolves to the engine's
// derived anomaly path, so the check follows the engine item through a swap.
const alarmReadingAnomaly = "anomaly."

// alarmStateOfChargeReading is a battery's state of charge, a ratio whatever
// unit the boat has declared.
const alarmStateOfChargeReading = "capacity.stateOfCharge"

// alarmUnitRoleStateOfCharge tells alarmDisplayFor the figures are a ratio.
const alarmUnitRoleStateOfCharge = "house_bank_soc"

type alarmTarget int

const (
	alarmTargetVessel alarmTarget = iota
	alarmTargetItem
	alarmTargetRole
)

func (r alarmRule) target() alarmTarget {
	switch {
	case r.Role != "":
		return alarmTargetRole
	case r.ItemID == alarmVesselItemID:
		return alarmTargetVessel
	}
	return alarmTargetItem
}

// unitRole is the hint alarmDisplayFor takes: a state-of-charge rule is a ratio.
func (r alarmRule) unitRole() string {
	if r.Reading == alarmStateOfChargeReading && (r.Role == "house_bank" || r.SourceGroup == string(sourceBattery)) {
		return alarmUnitRoleStateOfCharge
	}
	return ""
}

// alarmReadingPath is the path of reading on source, "" when there is none.
func alarmReadingPath(source, reading string) string {
	if source == "" || reading == "" {
		return ""
	}
	if rest, ok := strings.CutPrefix(reading, alarmReadingAnomaly); ok {
		group, instance, parsed := parseSource(source)
		if !parsed || group != sourceEngine || rest == "" {
			return ""
		}
		return derivedPathPrefix + "anomaly.engines." + instance + "." + rest
	}
	return source + "." + reading
}

// alarmPathReading is alarmReadingPath the other way: the source a path sits
// under and the reading on it. ok is false for a path no item can own.
func alarmPathReading(path string) (source, reading string, ok bool) {
	if rest, found := strings.CutPrefix(path, derivedPathPrefix+"anomaly.engines."); found {
		instance, tail, cut := strings.Cut(rest, ".")
		source = "propulsion." + instance
		if _, _, parsed := parseSource(source); !cut || tail == "" || !parsed {
			return "", "", false
		}
		return source, alarmReadingAnomaly + tail, true
	}
	source, found := sourceOfPath(path)
	if !found || len(path) <= len(source)+1 {
		return "", "", false
	}
	return source, path[len(source)+1:], true
}

// validateAlarmRuleTargetShape checks that the rule names exactly one target.
func validateAlarmRuleTargetShape(rule *alarmRule) error {
	if rule.Reading == "" {
		return fmt.Errorf("alarm rule requires a reading")
	}
	if strings.HasPrefix(rule.Reading, ".") || strings.HasSuffix(rule.Reading, ".") || strings.ContainsAny(rule.Reading, " \t\n") {
		return fmt.Errorf("the reading %q is not a SignalK reading", rule.Reading)
	}
	switch rule.target() {
	case alarmTargetRole:
		if rule.ItemID != "" || rule.SourceGroup != "" {
			return fmt.Errorf("a rule that watches a role names no item or source group")
		}
		if _, ok := alarmRoleSpec(rule.Role); !ok {
			return fmt.Errorf("unknown role %q", rule.Role)
		}
	case alarmTargetVessel:
		if rule.SourceGroup != "" {
			return fmt.Errorf("a rule on the vessel names no source group")
		}
	default:
		if rule.ItemID == "" {
			return fmt.Errorf("choose what the alarm watches: an item, a role or the vessel")
		}
		if rule.SourceGroup != "" && !validSourceGroup(sourceGroup(rule.SourceGroup)) {
			return fmt.Errorf("unknown source group %q", rule.SourceGroup)
		}
	}
	return nil
}

func alarmRoleSpec(role string) (roleSpec, bool) {
	for _, spec := range roleSpecs {
		if spec.field == role {
			return spec, true
		}
	}
	return roleSpec{}, false
}

// checkAlarmRuleTarget checks the rule's target against the store: the item
// exists and has a source of the group, the role names an item, and the
// Vessel is not asked to hold a source an item owns. A new enabled rule that
// would watch nothing is refused. A rule that exists and keeps its target (prev
// is the stored rule, nil for a new one) may be saved as it is, so it can still
// be switched off, reworded or given another threshold; so may a disabled one.
// A changed target is always checked. It fills in source_group.
func checkAlarmRuleTarget(q sqlQueryer, rule *alarmRule, prev *alarmRule) error {
	refs, err := equipmentRefsQ(q)
	if err != nil {
		return err
	}
	byID := map[string]equipmentRef{}
	bySource := map[string]equipmentRef{}
	for _, ref := range refs {
		byID[ref.ID] = ref
		if ref.Source != "" {
			bySource[ref.Source] = ref
		}
		for _, source := range ref.Extras {
			bySource[source] = ref
		}
	}
	unchanged := prev != nil && prev.ItemID == rule.ItemID && prev.Role == rule.Role && prev.Reading == rule.Reading && prev.SourceGroup == rule.SourceGroup
	lenient := unchanged || !rule.Enabled
	switch rule.target() {
	case alarmTargetVessel:
		if unchanged {
			return nil
		}
		if source, _, ok := alarmPathReading(rule.Reading); ok {
			if owner, owned := bySource[source]; owned {
				return fmt.Errorf("%s is on the equipment item %q: choose that item and the reading on it", source, owner.Name)
			}
		}
	case alarmTargetItem:
		ref, ok := byID[rule.ItemID]
		if !ok {
			return fmt.Errorf("no equipment item with id %q", rule.ItemID)
		}
		if rule.SourceGroup != "" && !validSourceGroup(sourceGroup(rule.SourceGroup)) {
			return fmt.Errorf("unknown source group %q", rule.SourceGroup)
		}
		held := ref.heldGroups()
		if len(held) == 0 {
			if !lenient {
				return fmt.Errorf("%q has no SignalK source, so a rule on it would watch nothing: give it one first", ref.Name)
			}
			if rule.SourceGroup == "" {
				return fmt.Errorf("%q has no SignalK source, so choose the source group the rule is for", ref.Name)
			}
			return nil
		}
		if rule.SourceGroup == "" {
			if len(held) > 1 {
				return fmt.Errorf("%q holds more than one source: choose which of its sources the rule watches", ref.Name)
			}
			rule.SourceGroup = held[0]
			return nil
		}
		if ref.sourceIn(rule.SourceGroup) == "" {
			// A rule that keeps the group it had may stay on a source the item has
			// since lost, so it can still be switched off or reworded. Pointing a
			// rule at a group the item doesn't hold is refused, even when it is off.
			if unchanged {
				return nil
			}
			return fmt.Errorf("%q holds no %s source: choose one of %s", ref.Name, rule.SourceGroup, strings.Join(held, " or "))
		}
	case alarmTargetRole:
		spec, _ := alarmRoleSpec(rule.Role)
		roles, err := loadVesselRoles(getEnv("SETTINGS_FILE", "../settings.yaml"))
		if err != nil {
			return fmt.Errorf("resolving %s: %w", rule.Role, err)
		}
		id := *spec.get(&roles)
		ref, ok := byID[id]
		if id == "" || id == roleNone || !ok || len(ref.heldGroups()) == 0 {
			if !lenient {
				return fmt.Errorf("choose %s in Settings first: this rule follows it", spec.label)
			}
			return nil
		}
		if ref.sourceIn(string(spec.group)) == "" {
			return fmt.Errorf("%s must be a %s item", spec.label, spec.group)
		}
	}
	return nil
}

// resolveAlarmRulePaths gives each rule the path it reads now. A rule that
// resolves to nothing has Path "": it watches nothing and the list says so.
func resolveAlarmRulePaths(rules []alarmRule) []alarmRule {
	var refs []equipmentRef
	for _, r := range rules {
		if r.target() != alarmTargetVessel {
			var err error
			refs, err = listEquipmentRefs()
			noteVesselRead("alarm rules", err, "alarm rules: could not read the equipment items, so item rules watch nothing: %v")
			break
		}
	}
	return resolveAlarmRulePathsWith(rules, refs, func() (vesselRoles, error) {
		roles, err := loadVesselRoles(getEnv("SETTINGS_FILE", "../settings.yaml"))
		noteVesselRead("alarm rule roles", err, "alarm rules: could not read the roles, so role rules watch nothing: %v")
		return roles, err
	})
}

// resolveAlarmRulePathsQ is resolveAlarmRulePaths inside a transaction.
func resolveAlarmRulePathsQ(q sqlQueryer, rules []alarmRule) ([]alarmRule, error) {
	refs, err := equipmentRefsQ(q)
	if err != nil {
		return nil, err
	}
	return resolveAlarmRulePathsWith(rules, refs, func() (vesselRoles, error) {
		return loadVesselRoles(getEnv("SETTINGS_FILE", "../settings.yaml"))
	}), nil
}

func resolveAlarmRulePathsWith(rules []alarmRule, refs []equipmentRef, loadRoles func() (vesselRoles, error)) []alarmRule {
	byID := make(map[string]equipmentRef, len(refs))
	for _, ref := range refs {
		byID[ref.ID] = ref
	}
	var roles vesselRoles
	rolesLoaded, rolesOK := false, false
	out := make([]alarmRule, len(rules))
	for i, r := range rules {
		r.Path, r.ItemName, r.resolvedItemID = "", "", ""
		switch r.target() {
		case alarmTargetVessel:
			r.Path = r.Reading
		case alarmTargetItem:
			if ref, ok := byID[r.ItemID]; ok {
				r.ItemName = ref.Name
				r.Path = alarmReadingPath(ref.sourceIn(r.SourceGroup), r.Reading)
			}
		case alarmTargetRole:
			if !rolesLoaded {
				var err error
				roles, err = loadRoles()
				rolesLoaded, rolesOK = true, err == nil
			}
			spec, known := alarmRoleSpec(r.Role)
			if !rolesOK || !known {
				break
			}
			id := *spec.get(&roles)
			if ref, ok := byID[id]; ok && id != roleNone {
				r.ItemName = ref.Name
				if source := ref.sourceIn(string(spec.group)); source != "" {
					r.Path = alarmReadingPath(source, r.Reading)
					r.resolvedItemID = ref.ID
				}
			}
		}
		out[i] = r
	}
	return out
}

// resolvedAlarmRule is one rule with its path.
func resolvedAlarmRule(r alarmRule) alarmRule {
	return resolveAlarmRulePaths([]alarmRule{r})[0]
}

// claimVesselRulesTx hands the item the Vessel's rules on its source: each
// becomes a rule on the item with the reading left after the source.
func claimVesselRulesTx(tx alarmSQLExecer, now time.Time, itemID, source string) error {
	group, _, ok := parseSource(source)
	if !ok {
		return nil
	}
	rules, err := listAlarmRulesQ(tx)
	if err != nil {
		return err
	}
	for _, r := range rules {
		if r.target() != alarmTargetVessel {
			continue
		}
		onSource, reading, ok := alarmPathReading(r.Reading)
		if !ok || onSource != source {
			continue
		}
		r.ItemID, r.SourceGroup, r.Reading, r.UpdatedAt = itemID, string(group), reading, now
		if err := updateAlarmRuleTx(tx, r); err != nil {
			return fmt.Errorf("claim alarm rules: %w", err)
		}
	}
	return nil
}

// releaseItemRulesTx gives the item's rules back to the Vessel with the full
// path they have on their source. sources is what the item held, by group; only
// limits the release to one group, "" meaning every group. A rule whose source
// has gone has no path to give: it is deleted when deleteOrphans, else left
// where it is.
func releaseItemRulesTx(tx alarmSQLExecer, now time.Time, itemID string, sources map[string]string, only sourceGroup, deleteOrphans bool) error {
	rules, err := listAlarmRulesQ(tx)
	if err != nil {
		return err
	}
	for _, r := range rules {
		if r.target() != alarmTargetItem || r.ItemID != itemID {
			continue
		}
		if only != "" && r.SourceGroup != string(only) {
			continue
		}
		path := alarmReadingPath(sources[r.SourceGroup], r.Reading)
		switch {
		case path != "":
			r.ItemID, r.SourceGroup, r.Reading, r.UpdatedAt = alarmVesselItemID, "", path, now
			if err := updateAlarmRuleTx(tx, r); err != nil {
				return fmt.Errorf("release alarm rules: %w", err)
			}
		case deleteOrphans:
			if err := deleteAlarmRuleTx(tx, r.ID); err != nil {
				return fmt.Errorf("release alarm rules: %w", err)
			}
		}
	}
	return nil
}

// alarmHolder is one thing a rule can watch, for the Watches list.
type alarmHolder struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	SourceGroup string `json:"source_group,omitempty"`
	Source      string `json:"source,omitempty"`
	// GroupLabel is how the source is worded beside the item's name ("AC meter",
	// "Temperature sensor"), set on the entry of an extra source of an item that
	// holds it beside another source.
	GroupLabel string `json:"group_label,omitempty"`
}

type alarmRoleHolder struct {
	Role        string `json:"role"`
	Label       string `json:"label"`
	SourceGroup string `json:"source_group"`
	ItemID      string `json:"item_id,omitempty"`
	ItemName    string `json:"item_name,omitempty"`
}

// GET /api/alarm-rules/holders
func alarmRuleHoldersHandler(c echo.Context) error {
	refs, err := listEquipmentRefs()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	roles, err := loadVesselRoles(getEnv("SETTINGS_FILE", "../settings.yaml"))
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
	items := []alarmHolder{}
	byID := map[string]equipmentRef{}
	for _, ref := range refs {
		byID[ref.ID] = ref
		held := ref.heldGroups()
		for _, group := range held {
			h := alarmHolder{ID: ref.ID, Name: ref.Name, SourceGroup: group, Source: ref.sourceIn(group)}
			// The item's own source reads as the item's name; any other source it
			// holds (its AC meter, its inverter beside a charger) needs telling apart.
			if len(held) > 1 && sourceGroup(group) != ref.Group {
				noun := sourceKindNouns[sourceGroup(group)]
				h.GroupLabel = strings.ToUpper(noun[:1]) + noun[1:]
			}
			items = append(items, h)
		}
	}
	// The Vessel is a row like any item, so a rename shows here. A missing row
	// is a store fault, not something to paper over with a made-up name.
	vessel, ok := byID[alarmVesselItemID]
	if !ok {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "the Vessel item is missing from the equipment list"})
	}
	roleList := []alarmRoleHolder{}
	for _, spec := range roleSpecs {
		h := alarmRoleHolder{Role: spec.field, Label: spec.title, SourceGroup: string(spec.group)}
		if id := *spec.get(&roles); id != "" && id != roleNone {
			if ref, ok := byID[id]; ok {
				h.ItemID, h.ItemName = id, ref.Name
			}
		}
		roleList = append(roleList, h)
	}
	return c.JSON(http.StatusOK, map[string]any{
		"vessel": alarmHolder{ID: alarmVesselItemID, Name: vessel.Name},
		"items":  items,
		"roles":  roleList,
	})
}

// alarmRuleNeedsItem is true for a rule on the Vessel whose path sits under a
// source an item owns, or with no reading to resolve: it was stored before
// rules followed items and must be reopened to choose its item.
func alarmRuleNeedsItem(r alarmRule, refs []equipmentRef) bool {
	if r.target() != alarmTargetVessel {
		return false
	}
	if r.Reading == "" {
		return true
	}
	source, _, ok := alarmPathReading(r.Reading)
	if !ok {
		return false
	}
	for _, ref := range refs {
		if ref.Source == source {
			return true
		}
		for _, extra := range ref.Extras {
			if extra == source {
				return true
			}
		}
	}
	return false
}

// sameAlarmTarget reports whether two rules watch the same thing. A rule on the
// Vessel that sits on the reading an item rule names, under that item's own
// source, is the same check from before rules followed items; it moves onto the
// item when the item is next saved. The same reading under another source is a
// different rule that happens to share an id.
func sameAlarmTarget(q sqlQueryer, existing, rule alarmRule) bool {
	if existing.ItemID == rule.ItemID && existing.Role == rule.Role && existing.Reading == rule.Reading {
		return true
	}
	if existing.target() == alarmTargetVessel && rule.target() == alarmTargetItem {
		if _, reading, ok := alarmPathReading(existing.Reading); !ok || reading != rule.Reading {
			return false
		}
		ref, ok := lookupEquipmentRefQ(q, rule.ItemID)
		group := rule.SourceGroup
		if group == "" {
			group = ref.onlyGroup()
		}
		return ok && alarmReadingPath(ref.sourceIn(group), rule.Reading) == existing.Reading
	}
	return false
}

// lookupEquipmentRefQ is one item's ref through q.
func lookupEquipmentRefQ(q sqlQueryer, id string) (equipmentRef, bool) {
	refs, err := equipmentRefsQ(q)
	if err != nil {
		return equipmentRef{}, false
	}
	for _, ref := range refs {
		if ref.ID == id {
			return ref, true
		}
	}
	return equipmentRef{}, false
}

// heldBy is the equipment item the rule is on: its own item, or the item its
// role names now. "" for a Vessel rule and for a rule with no item, so an alarm
// is never given an item by guessing from its path.
func (r alarmRule) heldBy() string {
	switch r.target() {
	case alarmTargetItem:
		return r.ItemID
	case alarmTargetRole:
		return r.resolvedItemID
	}
	return ""
}
