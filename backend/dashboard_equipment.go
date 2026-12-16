package main

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

// dashboard_equipment.go is how a tile that shows a piece of equipment finds
// its readings (ADR 0187, phase 2). The tile stores the id of an equipment
// item and, per slot, a suffix such as oilPressure or fuel.rate. The path is
// the item's SignalK source plus the suffix, worked out each time it is read,
// so mapping an item to another source moves every tile that shows it. Gauge
// zones are read the same way, from the gauge of the item's profile with the
// same suffix, so a tile and the alarm raised from its zones can never
// disagree.

// dashboardSuffixPattern is what a slot suffix may hold. It is spliced onto a
// source to make a SignalK path, so no leading dot, no spaces.
var dashboardSuffixPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)

const dashboardSuffixMaxLen = 96

// equipmentRef is an equipment item as a tile sees it: its name, the sources it
// holds (if any) and the profile it follows.
type equipmentRef struct {
	ID   string
	Name string
	// Source and Group are the item's own source: the group its kind stands for,
	// else the first it holds in sourceGroupOrder, never an extra group (ownGroupOf). Empty for an item
	// that holds none, or only an AC meter or a temperature sensor.
	Source    string
	Group     sourceGroup
	ProfileID string
	// Kind is the item's profile kind, "" when unknown.
	Kind string
	// PartOf is the id of the one larger item this sits inside, "" for none.
	PartOf string
	// Extras are every other source the item holds, by group: its AC meter, its
	// temperature sensor and any second group such as a MultiPlus's inverter
	// beside its charger (ADR 0314).
	Extras map[string]string
	// PumpLimitS is a pump's time limit in seconds, 0 for the default.
	PumpLimitS int
}

// newEquipmentRef is the ref of an item that holds sources, by group.
func newEquipmentRef(id, name, profileID, partOf, kind string, sources map[string]string) equipmentRef {
	ref := equipmentRef{ID: id, Name: strings.TrimSpace(name), ProfileID: profileID, Kind: kind, PartOf: strings.TrimSpace(partOf)}
	own, source, ok := ownGroupOf(sources, kind)
	if ok {
		ref.Source, ref.Group = source, own
	}
	for group, source := range sources {
		if source = strings.TrimSpace(source); source == "" || (ok && sourceGroup(group) == own) {
			continue
		}
		if _, _, valid := parseSource(source); !valid {
			continue
		}
		if ref.Extras == nil {
			ref.Extras = map[string]string{}
		}
		ref.Extras[group] = source
	}
	return ref
}

// sourceIn is the item's source in group, "" when it holds none there.
func (r equipmentRef) sourceIn(group string) string {
	if r.Source != "" && group == string(r.Group) {
		return r.Source
	}
	return r.Extras[group]
}

// sourceFor is the source a tile or lamp reads: the item's own source when it
// names no group, else the source the item holds in that group. A group the item
// does not hold gives "", never the own source.
func (r equipmentRef) sourceFor(group string) string {
	group = strings.TrimSpace(group)
	if group == "" {
		return r.Source
	}
	return r.sourceIn(group)
}

// otherGroup is the source group a tile or lamp reads when it is not the item's
// own source: "" for no group or for the item's own group, so the two spellings
// of the own source are one rule everywhere.
func (r equipmentRef) otherGroup(group string) string {
	group = strings.TrimSpace(group)
	if r.Source != "" && group == string(r.Group) {
		return ""
	}
	return group
}

// onlyGroup is the one source group the item holds, "" when it holds none or
// more than one: the group a rule that names none means.
func (r equipmentRef) onlyGroup() string {
	held := r.heldGroups()
	if len(held) == 1 {
		return held[0]
	}
	return ""
}

// heldGroups lists the source groups the item holds, its own first and then the
// rest in the order of sourceGroupOrder.
func (r equipmentRef) heldGroups() []string {
	var groups []string
	if r.Source != "" {
		groups = append(groups, string(r.Group))
	}
	for _, g := range sourceGroupOrder {
		if r.Extras[string(g)] != "" {
			groups = append(groups, string(g))
		}
	}
	return groups
}

// equipmentIndex is every item by id plus every profile by id, read once and
// used for a whole walk of the dashboard pages.
type equipmentIndex struct {
	items    map[string]equipmentRef
	bySource map[string]equipmentRef
	// holders is every source any item holds, the extra ones too, with the group
	// it holds it in (ADR 0314, PR 8c).
	holders  map[string]sourceHolder
	profiles map[string]engineProfile
}

// sourceHolder is the item that holds a source and the group it holds it in.
type sourceHolder struct {
	item  equipmentRef
	group sourceGroup
}

func newEquipmentIndex(refs []equipmentRef, profiles []engineProfile) equipmentIndex {
	ix := equipmentIndex{
		items:    make(map[string]equipmentRef, len(refs)),
		bySource: make(map[string]equipmentRef, len(refs)),
		holders:  make(map[string]sourceHolder, len(refs)),
		profiles: make(map[string]engineProfile, len(profiles)),
	}
	for _, ref := range refs {
		ix.items[ref.ID] = ref
		if ref.Source != "" {
			ix.bySource[ref.Source] = ref
		}
		for _, group := range ref.heldGroups() {
			ix.holders[ref.sourceIn(group)] = sourceHolder{item: ref, group: sourceGroup(group)}
		}
	}
	for _, p := range profiles {
		ix.profiles[p.ID] = p
	}
	return ix
}

// holderOfPath is the item that holds the source a path is, or sits under, and
// the group it holds it in. The longest held source wins, matched on whole
// segments. ok is false for a path under no item's source.
func (ix equipmentIndex) holderOfPath(path string) (sourceHolder, bool) {
	path = strings.TrimSpace(path)
	var best sourceHolder
	bestLen, found := 0, false
	for source, h := range ix.holders {
		if (path == source || strings.HasPrefix(path, source+".")) && len(source) > bestLen {
			best, bestLen, found = h, len(source), true
		}
	}
	return best, found
}

// EquipmentRefs reads every item's id, name, source and profile.
func (s *documentStore) EquipmentRefs() ([]equipmentRef, error) {
	defer lockDocumentsEquipmentRefs.held(&s.mu).release()
	return equipmentRefsQ(s.db)
}

// equipmentRefsQ is EquipmentRefs on a queryer the caller already holds the
// store lock for, such as a transaction.
func equipmentRefsQ(q sqlQueryer) ([]equipmentRef, error) {
	rows, err := q.Query(`SELECT e.id, e.name, ` + equipmentSourcesExpr + `, e.profile_id, e.part_of, (SELECT p.kind FROM equipment_profiles p WHERE p.id = e.profile_id), e.pump_limit_s FROM equipment e`)
	if err != nil {
		return nil, fmt.Errorf("list equipment refs: %w", err)
	}
	defer rows.Close()
	var refs []equipmentRef
	for rows.Next() {
		var id, name, sources, profileID string
		var kind sql.NullString
		var partOf sql.NullString
		var pumpLimitS int
		if err := rows.Scan(&id, &name, &sources, &profileID, &partOf, &kind, &pumpLimitS); err != nil {
			return nil, fmt.Errorf("list equipment refs: %w", err)
		}
		ref := newEquipmentRef(id, name, profileID, partOf.String, kind.String, sourcesFromList(sources))
		ref.PumpLimitS = pumpLimitS
		refs = append(refs, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list equipment refs: %w", err)
	}
	return refs, nil
}

var equipmentRefsCache = struct {
	mu    sync.Mutex
	store *documentStore
	at    time.Time
	refs  []equipmentRef
	ok    bool
	// generation counts invalidations, so a read that straddled one is not
	// cached.
	generation uint64
}{}

// equipmentRefsReadDone is a test seam, called between the read and the store.
var equipmentRefsReadDone func()

func invalidateEquipmentRefs() {
	equipmentRefsCache.mu.Lock()
	equipmentRefsCache.generation++
	equipmentRefsCache.ok = false
	equipmentRefsCache.refs = nil
	equipmentRefsCache.mu.Unlock()
}

func listEquipmentRefs() ([]equipmentRef, error) {
	store := globalDocumentStore
	if store == nil {
		return nil, nil
	}
	equipmentRefsCache.mu.Lock()
	if equipmentRefsCache.ok && equipmentRefsCache.store == store && time.Since(equipmentRefsCache.at) < sourceItemsTTL {
		refs := equipmentRefsCache.refs
		equipmentRefsCache.mu.Unlock()
		return refs, nil
	}
	generation := equipmentRefsCache.generation
	equipmentRefsCache.mu.Unlock()

	refs, err := store.EquipmentRefs()
	if err != nil {
		return nil, err
	}
	if equipmentRefsReadDone != nil {
		equipmentRefsReadDone()
	}
	equipmentRefsCache.mu.Lock()
	// An invalidate that landed during the read means these refs may predate
	// the edit: return them to this caller, but do not cache them as fresh.
	if equipmentRefsCache.generation == generation {
		equipmentRefsCache.store, equipmentRefsCache.refs, equipmentRefsCache.at, equipmentRefsCache.ok = store, refs, time.Now(), true
	}
	equipmentRefsCache.mu.Unlock()
	return refs, nil
}

// currentEquipmentIndex reads the items and profiles as they stand now. An
// unreadable store is logged once and reads as empty, so every tile shows no
// data rather than a stale answer.
func currentEquipmentIndex() equipmentIndex {
	refs, err := listEquipmentRefs()
	noteVesselRead("dashboard equipment", err, "dashboard tiles: could not read the equipment items: %v")
	profiles, _ := engineProfiles()
	return newEquipmentIndex(refs, profiles)
}

// splitSourcePath splits a SignalK path into the source of the instance it
// sits under and the rest, for example propulsion.port.fuel.rate into
// propulsion.port and fuel.rate. ok is false for a path under none of the
// eight multi-instance groups, or one that is only a source.
func splitSourcePath(path string) (source, suffix string, ok bool) {
	segments := strings.Split(strings.TrimSpace(path), ".")
	for n := 2; n <= 3 && n < len(segments); n++ {
		candidate := strings.Join(segments[:n], ".")
		if _, _, found := parseSource(candidate); found {
			return candidate, strings.Join(segments[n:], "."), true
		}
	}
	return "", "", false
}

// profileGaugeFor is the gauge of a profile that reads suffix.
func profileGaugeFor(p engineProfile, suffix string) (engineProfileGauge, bool) {
	for _, g := range p.Gauges {
		if g.PathSuffix == suffix {
			return g, true
		}
	}
	return engineProfileGauge{}, false
}

// profileZonesToStored turns a profile gauge's zones into the from/to bands a
// tile draws, anchored to the scale. A zone whose threshold is not set (a slot
// the manufacturer does not publish) is left out: it must never become a band
// at a number nobody chose.
func profileZonesToStored(zones []engineProfileZone, min, max float64) []gaugeZone {
	var out []gaugeZone
	for _, z := range zones {
		if z.Threshold == nil {
			continue
		}
		if z.Direction == "below" {
			out = append(out, gaugeZone{From: min, To: *z.Threshold, State: z.State})
		} else {
			out = append(out, gaugeZone{From: *z.Threshold, To: max, State: z.State})
		}
	}
	return out
}

// gaugeScale is the scale a slot's zones are anchored to: the slot's own
// minimum and maximum when it sets them, else the profile gauge's, else 0..100.
// It is the one place that rule lives; resolving a slot, building an alarm and
// moving a tile's zones onto a profile all call it.
func gaugeScale(slotMin, slotMax *float64, gauge *engineProfileGauge) (min, max float64) {
	min, max = 0, 100
	switch {
	case slotMin != nil:
		min = *slotMin
	case gauge != nil && gauge.Min != nil:
		min = *gauge.Min
	}
	switch {
	case slotMax != nil:
		max = *slotMax
	case gauge != nil && gauge.Max != nil:
		max = *gauge.Max
	}
	return min, max
}

// gaugeHasZones reports whether a profile gauge holds any zone with a
// threshold. A zone with none is a slot the manufacturer leaves blank and
// counts for nothing.
func gaugeHasZones(g engineProfileGauge) bool {
	for _, z := range g.Zones {
		if z.Threshold != nil {
			return true
		}
	}
	return false
}

// resolveSlot turns a slot on a tile that shows item equipmentID into a gauge
// with a path and the profile's zones. ok is false when the item does not
// exist, owns no source, or the slot names no reading.
//
// When the profile has a gauge for the reading and its zones apply (they win
// whenever the profile has any, and are all there is when the slot holds none),
// the quantity and unit are the profile's, because its thresholds are in that
// unit, and the returned slot carries the scale its zones were anchored to. A
// slot that still holds zones of its own, with none on the profile to hold
// them, keeps them, and its own unit and scale.
func (ix equipmentIndex) resolveSlot(equipmentID string, slot dashboardGaugeConfig) (dashboardGaugeConfig, equipmentRef, bool) {
	// A footer slot may read another item than the tile's own.
	if slot.EquipmentID != "" {
		equipmentID = slot.EquipmentID
	}
	item, found := ix.items[equipmentID]
	group := item.otherGroup(slot.SourceGroup)
	source := item.sourceFor(group)
	if !found || source == "" || strings.TrimSpace(slot.Suffix) == "" {
		return dashboardGaugeConfig{}, item, false
	}
	suffix := strings.TrimSpace(slot.Suffix)
	out := slot
	out.Path = source + "." + suffix
	// Zones the slot still holds stay unless the profile's replace them below.
	// A profile gauge is keyed to the item's own source, so a slot on another
	// source group never takes it.
	if profile, ok := ix.profiles[item.ProfileID]; ok && group == "" {
		if gauge, ok := profileGaugeFor(profile, suffix); ok && (len(slot.Zones) == 0 || gaugeHasZones(gauge)) {
			min, max := gaugeScale(slot.Min, slot.Max, &gauge)
			out.Quantity, out.Unit = gauge.Quantity, gauge.Unit
			out.Min, out.Max = &min, &max
			out.Zones = profileZonesToStored(gauge.Zones, min, max)
		}
	}
	return out, item, true
}

// itemReading is the gauge an alarm is raised from for one reading of an item:
// built from the item and its profile's gauge alone, so what the alarm says and
// where it fires never depends on which tile happened to show the reading.
// ok is false when the item has no source or the profile has no such gauge.
func (ix equipmentIndex) itemReading(item equipmentRef, suffix string) (dashboardGaugeConfig, bool) {
	profile, found := ix.profiles[item.ProfileID]
	if !found || item.Source == "" {
		return dashboardGaugeConfig{}, false
	}
	gauge, found := profileGaugeFor(profile, suffix)
	if !found {
		return dashboardGaugeConfig{}, false
	}
	min, max := gaugeScale(nil, nil, &gauge)
	return dashboardGaugeConfig{
		Path:     item.Source + "." + suffix,
		Label:    strings.TrimSpace(item.Name + " " + firstNonEmpty(gauge.Label, suffix)),
		Display:  gauge.Display,
		Quantity: gauge.Quantity,
		Unit:     gauge.Unit,
		Min:      &min,
		Max:      &max,
		Zones:    profileZonesToStored(gauge.Zones, min, max),
	}, true
}

// resolveTank gives the level and capacity readings of the tank item tankID.
func (ix equipmentIndex) resolveTank(tankID string) (level, capacity string, ok bool) {
	item, found := ix.items[tankID]
	source := item.sourceIn(string(sourceTank))
	if !found || source == "" {
		return "", "", false
	}
	return source + ".currentLevel", source + ".capacity", true
}

// resolveLamp gives the path a lamp reads: its own, or its item's source plus
// the suffix.
func (ix equipmentIndex) resolveLamp(l dashboardLamp) (string, bool) {
	if l.EquipmentID == "" {
		path := strings.TrimSpace(l.Path)
		return path, path != ""
	}
	item, found := ix.items[l.EquipmentID]
	source := item.sourceFor(item.otherGroup(l.SourceGroup))
	if !found || source == "" || strings.TrimSpace(l.Suffix) == "" {
		return "", false
	}
	return source + "." + strings.TrimSpace(l.Suffix), true
}
