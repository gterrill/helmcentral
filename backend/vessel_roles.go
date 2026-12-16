package main

import (
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// vessel_roles.go owns the "roles:" block of settings.yaml (ADR 0187). A role
// is a single-choice answer to "which of my equipment items is the ...": the
// house bank, the port alternator, the shore charger. Each is the id of an
// equipment item that owns a SignalK source of the right kind, so changing an
// item's source moves the role with it and nothing here holds a SignalK path.
//
// Nothing ships a default for any role: an absent block, or a role left blank,
// means that figure has no data. The generator's AC meter is no role: it is the
// ac source of the item the generator role names (ADR 0314).

type vesselRoles struct {
	// HouseBank is the battery item whose state of charge, voltage and current
	// the Battery & Power tile, the overnight model and the anomaly checks read.
	HouseBank string `yaml:"house_bank" json:"house_bank"`
	// PortAlternator and StarboardAlternator are alternator items. They must
	// differ.
	PortAlternator      string `yaml:"port_alternator" json:"port_alternator"`
	StarboardAlternator string `yaml:"starboard_alternator" json:"starboard_alternator"`
	// VoltageReadoutBattery is the battery item whose voltage the Battery &
	// Power tile shows as its extra voltage row.
	VoltageReadoutBattery string `yaml:"voltage_readout_battery" json:"voltage_readout_battery"`
	// ShoreCharger, Inverter and Generator are items of that kind.
	ShoreCharger string `yaml:"shore_charger" json:"shore_charger"`
	Inverter     string `yaml:"inverter" json:"inverter"`
	Generator    string `yaml:"generator" json:"generator"`
	// HotWaterHeater is the switch item that powers the hot water heater. The
	// item owns electrical.switches.<id>; the controller reads and writes its
	// .state. Nothing acts until it is chosen, and the switch must accept a
	// write (hot_water.go). An older block held the switch's path under
	// hot_water_relay; that key is ignored (ADR 0311).
	HotWaterHeater string `yaml:"hot_water_heater" json:"hot_water_heater"`
	// SolarItemsToWatch are the solar charger items whose spare charge the
	// heater's charging rule watches, each an equipment item id. The heater
	// reads the item's source, so a swap or a move of the source follows. The
	// alternators come from their own roles.
	SolarItemsToWatch []string `yaml:"solar_items_to_watch" json:"solar_items_to_watch"`
	// LegacySolarChargers is the list an older version stored, GX ids such as
	// "288". It is read so the file still parses and the entries can be named in
	// the log, never used, and never written back (rolesBlockMap drops it).
	LegacySolarChargers []string `yaml:"solar_chargers_to_watch,omitempty" json:"-"`
	// LegacyGeneratorAC is the generator_ac_instance an older version stored,
	// the <id> in electrical.ac.<id>. It is read so the file still parses and
	// the value can be named in the log, never used, and never written back. The
	// generator's AC meter is now a source of the generator item.
	LegacyGeneratorAC string `yaml:"generator_ac_instance,omitempty" json:"-"`
}

// hotWaterRelayRe is the shape of the heater's old switch path, kept to
// switch it off once. The path is spliced into a URL that carries a write, so
// each segment is also checked to be a plain name.
var hotWaterRelayRe = regexp.MustCompile(`^electrical\.switches\.[A-Za-z0-9_.-]+\.state$`)

const maxSolarItemsToWatch = 12

// solarSourceOf is the SignalK source of a solar charger item, and false for an
// item that isn't one. It is the one place that decides what counts as a solar
// charger, for the role's validation and for the heater's wiring.
func solarSourceOf(it sourceItem) (string, bool) {
	if it.Group != sourceSolar || it.Source == "" {
		return "", false
	}
	return it.Source, true
}

// legacySolarLog remembers which old solar lists have been reported, so each is
// logged once per process.
var legacySolarLog = struct {
	mu   sync.Mutex
	seen map[string]bool
}{seen: map[string]bool{}}

// noteLegacySolarChargers logs, once per distinct list, the GX ids an older
// version stored under solar_chargers_to_watch. They are ignored: the heater
// watches solar charger items, and the operator chooses them again.
func noteLegacySolarChargers(entries []string) {
	if len(entries) == 0 {
		return
	}
	key := strings.Join(entries, ",")
	legacySolarLog.mu.Lock()
	defer legacySolarLog.mu.Unlock()
	if legacySolarLog.seen[key] {
		return
	}
	legacySolarLog.seen[key] = true
	log.Printf("roles settings: solar_chargers_to_watch (%s) is from an older version and is ignored: the hot water heater now watches solar charger items, so choose the solar chargers again under Settings > Hot water", key)
}

// legacyGeneratorACLog remembers which old generator AC inputs have been
// reported, so each is logged once per process.
var legacyGeneratorACLog = struct {
	mu   sync.Mutex
	seen map[string]bool
}{seen: map[string]bool{}}

// noteLegacyGeneratorAC logs, once per distinct value, the generator AC input an
// older version stored. It is ignored: the generator's AC meter is a source of
// the generator item, and the operator assigns it under Discovery.
func noteLegacyGeneratorAC(value string) {
	value = strings.TrimSpace(value)
	// "none" said the boat has no such meter, so there is nothing to assign.
	if value == "" || value == roleNone {
		return
	}
	legacyGeneratorACLog.mu.Lock()
	defer legacyGeneratorACLog.mu.Unlock()
	if legacyGeneratorACLog.seen[value] {
		return
	}
	legacyGeneratorACLog.seen[value] = true
	log.Printf("roles settings: generator_ac_instance (%s) is from an older version and is ignored: the generator's AC meter is now a source of the generator item, so assign it to the generator item under Settings > SignalK > Discovery", value)
}

// plainPathSegments is true when every dotted segment is a name, never empty
// or a dot-only segment.
func plainPathSegments(path string) bool {
	for _, seg := range strings.Split(path, ".") {
		if seg == "" || strings.Trim(seg, ".") == "" {
			return false
		}
	}
	return true
}

// heaterCircuitRefusal is why a circuit can't be the hot water heater. The
// heater is one switch, and a circuit's switch carries everything on the circuit.
func heaterCircuitRefusal(name string) string {
	return name + " is a circuit; switching it switches everything on it. The heater needs a switch of its own."
}

// heaterPumpRefusal is why a pump item can't be the hot water heater: a tank
// pump is switched from its own tile and its alarm, never by the heater's rules.
func heaterPumpRefusal(name string) string {
	return name + " is a pump. The heater needs a switch of its own."
}

// heaterNoSwitchRefusal is why an item with no switch can't be the hot water
// heater. Part of means physically inside, so an item on a shared circuit gets
// no say here: the heater needs a switch of its own (ADR 0314).
func heaterNoSwitchRefusal(name string) string {
	return name + " has no switch of its own. A heater on a shared circuit can't be controlled: give it a switch of its own."
}

// heaterGeneratorRefusal is why a generator item can't be the hot water heater:
// the GX generator service owns the relay that starts the generator, so
// Helmcentral never writes it (ADR 0314).
func heaterGeneratorRefusal(name string) string {
	return name + " is a generator. The GX generator service drives its start relay, so Helmcentral never switches it. The heater needs a switch of its own."
}

// isGeneratorItem is the one test for a generator item, whose start relay the GX
// drives: it holds a generator source, or its profile kind is generator. The
// heater role, the wiring, the write guard and the setup form all ask it.
func isGeneratorItem(kind string, holdsGeneratorSource bool) bool {
	return holdsGeneratorSource || kind == profileKindGenerator
}

// holdsGenerator applies isGeneratorItem to the item id in holdings.
func holdsGenerator(holdings itemHoldings, id string) bool {
	for group, it := range holdings[id] {
		if isGeneratorItem(it.Kind, group == sourceGenerator) {
			return true
		}
	}
	return false
}

// isGenerator applies isGeneratorItem to a ref.
func (r equipmentRef) isGenerator() bool {
	return isGeneratorItem(r.Kind, r.sourceIn(string(sourceGenerator)) != "")
}

// roleGroup is the kind of item each role accepts.
type roleSpec struct {
	field string // the JSON/YAML key, which is also the field named in an error
	label string // how an error names it
	title string // how a list names it to the operator
	group sourceGroup
	get   func(*vesselRoles) *string
	// optional marks a part a boat can lack, so "none" is a valid answer.
	// The house bank and the voltage readout battery are not optional.
	optional bool
}

// roleNone is the stored answer "this boat has none". It is distinct from a
// blank role (not answered yet): it completes setup, and every reader treats
// it exactly like unset for data. No item id can equal it (ids are UUIDs).
const roleNone = "none"

var roleSpecs = []roleSpec{
	{"house_bank", "the house bank", "House bank", sourceBattery, func(r *vesselRoles) *string { return &r.HouseBank }, false},
	{"port_alternator", "the port alternator", "Port alternator", sourceAlternator, func(r *vesselRoles) *string { return &r.PortAlternator }, true},
	{"starboard_alternator", "the starboard alternator", "Starboard alternator", sourceAlternator, func(r *vesselRoles) *string { return &r.StarboardAlternator }, true},
	{"voltage_readout_battery", "the voltage readout battery", "Voltage readout battery", sourceBattery, func(r *vesselRoles) *string { return &r.VoltageReadoutBattery }, false},
	{"shore_charger", "the shore charger", "Shore charger", sourceCharger, func(r *vesselRoles) *string { return &r.ShoreCharger }, true},
	{"inverter", "the inverter", "Inverter", sourceInverter, func(r *vesselRoles) *string { return &r.Inverter }, true},
	{"generator", "the generator", "Generator", sourceGenerator, func(r *vesselRoles) *string { return &r.Generator }, true},
	// The heater has no "none": a boat with no heater simply doesn't set it up.
	{"hot_water_heater", "the hot water heater", "Hot water heater", sourceSwitch, func(r *vesselRoles) *string { return &r.HotWaterHeater }, false},
}

func normalizeVesselRoles(r vesselRoles) vesselRoles {
	for _, spec := range roleSpecs {
		p := spec.get(&r)
		*p = strings.TrimSpace(*p)
	}
	var ids []string
	seen := map[string]bool{}
	for _, p := range r.SolarItemsToWatch {
		if p = strings.TrimSpace(p); p != "" && !seen[p] {
			seen[p] = true
			ids = append(ids, p)
		}
	}
	r.SolarItemsToWatch = ids
	return r
}

// validateVesselRoles checks a roles block against the items that own a source:
// each role names an item that exists, owns a source, and is of the right kind;
// the two alternators differ. A blank role is always valid (not set). items is
// every item that currently owns a source.
//
// current, when not nil, is the block already saved. A role left exactly as it
// is not checked again: an item that lost its source since the role was chosen
// leaves that role unset in the vessel (loudly, in the log), and must not stop
// the operator saving an unrelated setting. Only a role being changed has to
// name a fitting item.
func validateVesselRoles(r vesselRoles, items []sourceItem, current *vesselRoles) *settingsValidationError {
	// An item may hold several sources, so each role asks for the item's source
	// in the group of its own spec: the inverter role finds a MultiPlus through
	// its inverter and the shore charger role through its charger.
	holdings := holdingsByID(items)
	for _, spec := range roleSpecs {
		id := *spec.get(&r)
		if id == "" {
			continue
		}
		if current != nil && *spec.get(current) == id {
			continue
		}
		if id == roleNone {
			if !spec.optional {
				return &settingsValidationError{Field: "roles." + spec.field, Message: spec.label + " can't be \"none\": choose an equipment item"}
			}
			continue
		}
		it, ok := holdings.in(id, spec.group)
		if spec.field == "hot_water_heater" {
			// An item that holds sources but no switch (a battery, or only a
			// sensor) gets the same answer, because the fix is the same.
			if !ok {
				if first, held := holdings.first(id); held {
					return &settingsValidationError{Field: "roles." + spec.field, Message: heaterNoSwitchRefusal(first.Name)}
				}
			} else if holdsGenerator(holdings, id) {
				return &settingsValidationError{Field: "roles." + spec.field, Message: heaterGeneratorRefusal(it.Name)}
			}
		}
		if !ok {
			if first, held := holdings.first(id); held {
				return &settingsValidationError{Field: "roles." + spec.field, Message: fmt.Sprintf("%s must be a %s item, and %q is assigned to %s", spec.label, spec.group, first.Name, first.Source)}
			}
			return &settingsValidationError{Field: "roles." + spec.field, Message: spec.label + " must be an equipment item that is assigned a SignalK source"}
		}
		if spec.field == "hot_water_heater" && it.Kind == profileKindCircuit {
			return &settingsValidationError{Field: "roles." + spec.field, Message: heaterCircuitRefusal(it.Name)}
		}
		if spec.field == "hot_water_heater" && it.Kind == profileKindPump {
			return &settingsValidationError{Field: "roles." + spec.field, Message: heaterPumpRefusal(it.Name)}
		}
	}
	if r.PortAlternator != "" && r.PortAlternator != roleNone && r.PortAlternator == r.StarboardAlternator {
		return &settingsValidationError{Field: "roles.starboard_alternator", Message: "port and starboard must be different alternators"}
	}
	if len(r.SolarItemsToWatch) > maxSolarItemsToWatch {
		return &settingsValidationError{Field: "roles.solar_items_to_watch", Message: fmt.Sprintf("choose at most %d solar chargers to watch", maxSolarItemsToWatch)}
	}
	for _, id := range r.SolarItemsToWatch {
		if current != nil && slices.Contains(current.SolarItemsToWatch, id) {
			continue
		}
		it, ok := holdings.first(id)
		if solar, held := holdings.in(id, sourceSolar); held {
			it, ok = solar, true
		}
		if !ok {
			return &settingsValidationError{Field: "roles.solar_items_to_watch", Message: fmt.Sprintf("%q must be a solar charger item, and no equipment item with a SignalK source has that id", id)}
		}
		if _, solar := solarSourceOf(it); !solar {
			return &settingsValidationError{Field: "roles.solar_items_to_watch", Message: fmt.Sprintf("%q must be a solar charger item, and it is assigned to %s", it.Name, it.Source)}
		}
	}
	return nil
}

// rolesBlockYAML is the "roles" key of an already-read settings map as YAML,
// nil when the key is absent or null.
func rolesBlockYAML(settings map[string]any) ([]byte, error) {
	raw, ok := settings["roles"]
	if !ok || raw == nil {
		return nil, nil
	}
	buf, err := yaml.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("roles settings: re-marshalling roles block: %w", err)
	}
	return buf, nil
}

// decodeRolesYAML decodes a roles block; nil is the zero value (nothing set).
// A block that does not parse is an error, not "nothing set".
func decodeRolesYAML(buf []byte) (vesselRoles, error) {
	var result vesselRoles
	if buf == nil {
		return result, nil
	}
	if err := yaml.Unmarshal(buf, &result); err != nil {
		return vesselRoles{}, fmt.Errorf("roles settings: parsing roles block: %w", err)
	}
	noteLegacySolarChargers(result.LegacySolarChargers)
	result.LegacySolarChargers = nil
	noteLegacyGeneratorAC(result.LegacyGeneratorAC)
	result.LegacyGeneratorAC = ""
	return normalizeVesselRoles(result), nil
}

// parseRolesBlock decodes the "roles" key of an already-read settings map.
func parseRolesBlock(settings map[string]any) (vesselRoles, error) {
	buf, err := rolesBlockYAML(settings)
	if err != nil {
		return vesselRoles{}, err
	}
	return decodeRolesYAML(buf)
}

// rolesBlockMap turns r into the generic map settings.yaml stores under
// "roles".
func rolesBlockMap(r vesselRoles) (map[string]any, error) {
	r.LegacySolarChargers = nil
	r.LegacyGeneratorAC = ""
	buf, err := yaml.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("roles settings: marshalling roles block: %w", err)
	}
	var generic map[string]any
	if err := yaml.Unmarshal(buf, &generic); err != nil {
		return nil, fmt.Errorf("roles settings: round-tripping roles block: %w", err)
	}
	return generic, nil
}

// clearRolesForItem blanks every role that names itemID and saves the block, so
// deleting an item leaves no role pointing at an id that no longer exists. It
// returns the roles it cleared. A settings file that cannot be read or written
// is an error: the caller must not report a clean delete.
func clearRolesForItem(settingsPath, itemID string) ([]string, error) {
	settingsWriteMu.Lock()
	defer settingsWriteMu.Unlock()
	settings, err := readSettings(settingsPath)
	if err != nil {
		return nil, fmt.Errorf("roles settings: reading %s: %w", settingsPath, err)
	}
	roles, err := parseRolesBlock(settings)
	if err != nil {
		return nil, err
	}
	var cleared []string
	for _, spec := range roleSpecs {
		if p := spec.get(&roles); *p == itemID {
			*p = ""
			cleared = append(cleared, spec.field)
		}
	}
	if kept := slices.DeleteFunc(slices.Clone(roles.SolarItemsToWatch), func(id string) bool { return id == itemID }); len(kept) != len(roles.SolarItemsToWatch) {
		roles.SolarItemsToWatch = kept
		cleared = append(cleared, "solar_items_to_watch")
	}
	if len(cleared) == 0 {
		return nil, nil
	}
	block, err := rolesBlockMap(roles)
	if err != nil {
		return nil, err
	}
	settings["roles"] = block
	if err := writeSettings(settingsPath, settings); err != nil {
		return nil, fmt.Errorf("roles settings: saving after clearing %v: %w", cleared, err)
	}
	return cleared, nil
}

// heaterRolesFromRaw reads the hot water heater's two roles straight from the
// raw roles map, for a block that doesn't decode as a whole. A field of the
// wrong type reads as not set.
func heaterRolesFromRaw(settings map[string]any) vesselRoles {
	var out vesselRoles
	block, ok := settings["roles"].(map[string]any)
	if !ok {
		return out
	}
	if heater, ok := block["hot_water_heater"].(string); ok {
		out.HotWaterHeater = heater
	}
	if list, ok := block["solar_items_to_watch"].([]any); ok {
		var chargers []string
		for _, v := range list {
			s, ok := v.(string)
			if !ok {
				chargers = nil
				break
			}
			chargers = append(chargers, s)
		}
		out.SolarItemsToWatch = chargers
	}
	return normalizeVesselRoles(out)
}
