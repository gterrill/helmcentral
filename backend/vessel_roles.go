package main

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// vessel_roles.go owns the "roles:" block of settings.yaml (ADR 0187). A role
// is a single-choice answer to "which of my equipment items is the ...": the
// house bank, the port alternator, the shore charger. Each is the id of an
// equipment item that owns a SignalK source of the right kind, so changing an
// item's source moves the role with it and nothing here holds a SignalK path.
//
// Nothing ships a default for any role: an absent block, or a role left blank,
// means that figure has no data. Generator AC input is the one role that is
// not an item: it is an electrical.ac.<id> instance (an AC meter), which no
// item kind owns, so it stays the bare instance id it always was.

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
	// GeneratorACInstance is the <id> in electrical.ac.<id>, the AC input that
	// measures the generator's real power.
	GeneratorACInstance string `yaml:"generator_ac_instance" json:"generator_ac_instance"`
	// HotWaterRelay is the SignalK path of the switch that powers the hot
	// water heater, electrical.switches.<...>.state. Like the generator's AC
	// input it names no equipment item: switches are not items. Nothing acts
	// until it is chosen, and it must accept a write (hot_water.go).
	HotWaterRelay string `yaml:"hot_water_relay" json:"hot_water_relay"`
	// SolarChargersToWatch are the GX solar chargers whose spare charge the
	// heater's charging rule watches, each an id such as "288" or the path
	// electrical.solar.<id>.operationMode. The alternators come from their own
	// roles.
	SolarChargersToWatch []string `yaml:"solar_chargers_to_watch" json:"solar_chargers_to_watch"`
}

// hotWaterRelayRe and hotWaterSourceRe are the shapes the two hot water roles
// take. The relay path is spliced into a URL that carries a write, so each
// segment is also checked to be a plain name.
var (
	hotWaterRelayRe = regexp.MustCompile(`^electrical\.switches\.[A-Za-z0-9_.-]+\.state$`)
	hotWaterSolarRe = regexp.MustCompile(`^electrical\.solar\.[A-Za-z0-9_-]+\.operationMode$`)
)

const maxSolarChargersToWatch = 12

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
// it exactly like unset for data. No item id can equal it (ids are UUIDs), and
// no instance id is called "none" in practice, so it is reserved for the
// generator's AC input too.
const roleNone = "none"

var roleSpecs = []roleSpec{
	{"house_bank", "the house bank", "House bank", sourceBattery, func(r *vesselRoles) *string { return &r.HouseBank }, false},
	{"port_alternator", "the port alternator", "Port alternator", sourceAlternator, func(r *vesselRoles) *string { return &r.PortAlternator }, true},
	{"starboard_alternator", "the starboard alternator", "Starboard alternator", sourceAlternator, func(r *vesselRoles) *string { return &r.StarboardAlternator }, true},
	{"voltage_readout_battery", "the voltage readout battery", "Voltage readout battery", sourceBattery, func(r *vesselRoles) *string { return &r.VoltageReadoutBattery }, false},
	{"shore_charger", "the shore charger", "Shore charger", sourceCharger, func(r *vesselRoles) *string { return &r.ShoreCharger }, true},
	{"inverter", "the inverter", "Inverter", sourceInverter, func(r *vesselRoles) *string { return &r.Inverter }, true},
	{"generator", "the generator", "Generator", sourceGenerator, func(r *vesselRoles) *string { return &r.Generator }, true},
}

func normalizeVesselRoles(r vesselRoles) vesselRoles {
	for _, spec := range roleSpecs {
		p := spec.get(&r)
		*p = strings.TrimSpace(*p)
	}
	r.GeneratorACInstance = strings.TrimSpace(r.GeneratorACInstance)
	r.HotWaterRelay = strings.TrimSpace(r.HotWaterRelay)
	var sources []string
	seen := map[string]bool{}
	for _, p := range r.SolarChargersToWatch {
		if p = strings.TrimSpace(p); p != "" && !seen[p] {
			seen[p] = true
			sources = append(sources, p)
		}
	}
	r.SolarChargersToWatch = sources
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
	byID := map[string]sourceItem{}
	for _, it := range items {
		byID[it.ID] = it
	}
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
		it, ok := byID[id]
		if !ok {
			return &settingsValidationError{Field: "roles." + spec.field, Message: spec.label + " must be an equipment item that is assigned a SignalK source"}
		}
		if it.Group != spec.group {
			return &settingsValidationError{Field: "roles." + spec.field, Message: fmt.Sprintf("%s must be a %s item, and %q is assigned to %s", spec.label, spec.group, it.Name, it.Source)}
		}
	}
	if r.PortAlternator != "" && r.PortAlternator != roleNone && r.PortAlternator == r.StarboardAlternator {
		return &settingsValidationError{Field: "roles.starboard_alternator", Message: "port and starboard must be different alternators"}
	}
	if r.GeneratorACInstance != "" && !alternatorInstanceIDRe.MatchString(r.GeneratorACInstance) {
		return &settingsValidationError{Field: "roles.generator_ac_instance", Message: "the generator's AC input must be an instance id (letters, digits, _ or -)"}
	}
	if r.HotWaterRelay != "" && (!hotWaterRelayRe.MatchString(r.HotWaterRelay) || !plainPathSegments(r.HotWaterRelay)) {
		return &settingsValidationError{Field: "roles.hot_water_relay", Message: "the hot water heater relay must be a switch's state path, such as electrical.switches.<name>.state"}
	}
	if len(r.SolarChargersToWatch) > maxSolarChargersToWatch {
		return &settingsValidationError{Field: "roles.solar_chargers_to_watch", Message: fmt.Sprintf("choose at most %d solar chargers to watch", maxSolarChargersToWatch)}
	}
	for _, p := range r.SolarChargersToWatch {
		if solarOperationModePath(p) == "" {
			return &settingsValidationError{Field: "roles.solar_chargers_to_watch", Message: fmt.Sprintf("%q is not a solar charger id, such as 288", p)}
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
	if relay, ok := block["hot_water_relay"].(string); ok {
		out.HotWaterRelay = relay
	}
	if list, ok := block["solar_chargers_to_watch"].([]any); ok {
		var chargers []string
		for _, v := range list {
			s, ok := v.(string)
			if !ok {
				chargers = nil
				break
			}
			chargers = append(chargers, s)
		}
		out.SolarChargersToWatch = chargers
	}
	return normalizeVesselRoles(out)
}

// solarOperationModePath is the GX path of a watched solar charger, from its
// id or from the path itself, or "" when the entry is neither.
func solarOperationModePath(entry string) string {
	if alternatorInstanceIDRe.MatchString(entry) {
		return "electrical.solar." + entry + ".operationMode"
	}
	if hotWaterSolarRe.MatchString(entry) && plainPathSegments(entry) {
		return entry
	}
	return ""
}
