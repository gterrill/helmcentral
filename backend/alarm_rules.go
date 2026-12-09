package main

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Alarm severities are SignalK's notification states verbatim (ADR 0038), so
// rules Helmcentral raises and notifications other SignalK producers raise are
// the same vocabulary rather than two parallel ones.
const (
	alarmStateNormal    = "normal"
	alarmStateAlert     = "alert"
	alarmStateWarn      = "warn"
	alarmStateAlarm     = "alarm"
	alarmStateEmergency = "emergency"
)

// alarmStateRank orders severities for worst-wins merging when several rules
// cover one path. normal is the floor and is never raised by a rule.
var alarmStateRank = map[string]int{
	alarmStateNormal:    0,
	alarmStateAlert:     1,
	alarmStateWarn:      2,
	alarmStateAlarm:     3,
	alarmStateEmergency: 4,
}

const (
	alarmOpAbove    = "above"
	alarmOpBelow    = "below"
	alarmOpEqual    = "equal"
	alarmOpNotEqual = "notEqual"
	// alarmOpStale fires on absence rather than on a value: the path stopped
	// reporting. Under a delta stream a value persists until superseded, so a
	// dead sensor is otherwise indistinguishable from a steady one.
	alarmOpStale = "stale"
)

var alarmOperators = map[string]bool{
	alarmOpAbove:    true,
	alarmOpBelow:    true,
	alarmOpEqual:    true,
	alarmOpNotEqual: true,
	alarmOpStale:    true,
}

// SignalK's notification methods. "sound" and "visual" are the spec's values.
var alarmMethods = map[string]bool{"sound": true, "visual": true}

type alarmRule struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`

	// A rule watches one of three targets (ADR 0314), and never stores a path:
	//
	//   - an item: ItemID, SourceGroup and Reading. The path is the item's
	//     source in that group plus the reading, so the rule follows the item
	//     through a swap (ADR 0220) and a re-point within its group;
	//   - a role: Role (a vessel role such as house_bank) and Reading. The rule
	//     follows whichever item the role names; ItemID is empty;
	//   - the Vessel: ItemID is alarmVesselItemID and Reading is the full path,
	//     for depth, wind and every source no item owns.
	ItemID      string `json:"item_id,omitempty"`
	SourceGroup string `json:"source_group,omitempty"`
	Role        string `json:"role,omitempty"`
	Reading     string `json:"reading"`

	// Path is the SignalK path the rule reads now, worked out from the target
	// each time the rules are read (resolveAlarmRulePaths). It is never stored
	// and "" means the rule watches nothing. ItemName is the item or role's
	// item, for the list.
	Path     string `json:"path"`
	ItemName string `json:"item_name,omitempty"`
	Label    string `json:"label"`

	// resolvedItemID is the item a role rule follows now, set when the rules are
	// resolved (resolveAlarmRulePaths). It is never stored or sent.
	resolvedItemID string

	Op    string  `json:"op"`
	Value float64 `json:"value"`

	// Hysteresis is the deadband a value must re-cross before the alarm clears,
	// and DwellSeconds how long the condition must hold before it fires. Both
	// exist to stop a value hovering at the threshold producing an alarm storm
	// — the most common reason people switch marine alarms off entirely.
	Hysteresis   float64 `json:"hysteresis"`
	DwellSeconds int     `json:"dwell_seconds"`

	// StaleAfterSeconds makes an alarmOpStale rule fire on silence. On a
	// threshold rule it is the age past which the reading is not trusted: no
	// raise from it, and a live alarm is held rather than cleared by it.
	StaleAfterSeconds int `json:"stale_after_seconds"`

	// AlarmLevelValue, on a tank level rule (ADR 0214), is a second threshold
	// further into the bad side than Value. The rule is one alarm whose state is
	// State while only Value is passed and "alarm" once this one is too, and
	// that falls back to State when the level comes back past it by Hysteresis.
	AlarmLevelValue *float64 `json:"alarm_level_value,omitempty"`

	// CapacityPath, on a tank level rule (ADR 0214), is the tank's capacity
	// path. The engine reads it so the card can give a volume beside the level.
	CapacityPath string `json:"capacity_path,omitempty"`

	State   string   `json:"state"`
	Methods []string `json:"methods"`
	Notify  []string `json:"notify"`

	EscalateAfterSeconds int `json:"escalate_after_seconds"`

	// MateReviews asks Mate to review the alarm when it raises (ADR 0237). Off
	// unless the operator turns it on, and turning it on is the consent.
	MateReviews bool `json:"mate_reviews"`

	// SeededBy is the marker of the built-in set that created the rule, empty
	// for a rule the operator made. It is stored, never sent over the API.
	SeededBy string `json:"-"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// alarmRulesFile is the retired alarm-rules.json, read once by
// importLegacyAlarmRules (alarm_rules_import.go).
type alarmRulesFile struct {
	Rules []*alarmRule `json:"rules"`

	// SeededSets records which built-in rule sets had been offered, so the
	// import can carry the markers into alarm_rule_seeded_sets.
	SeededSets []string `json:"seeded_sets,omitempty"`
}

var (
	alarmRulesMu         sync.RWMutex
	alarmRulesState      = map[string]*alarmRule{}
	alarmRulesSeededSets []string
)

// alarmRulesFilePath is where releases before ADR 0224 kept the rules. It is
// only the source of the one-time import now.
func alarmRulesFilePath() string {
	return cacheFilePath("ALARM_RULES_FILE", "data/alarm-rules.json")
}

// loadAlarmRules fills the in-memory copy from the database.
func loadAlarmRules() error {
	store, err := alarmRuleStore()
	if err != nil {
		return err
	}
	return refreshAlarmRules(store)
}

// sortAlarmRules gives the API a stable order. CreatedAt
// alone is not enough — rules created in the same millisecond would tie.
func sortAlarmRules(list []*alarmRule) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].ID < list[j].ID
		}
		return list[i].CreatedAt.Before(list[j].CreatedAt)
	})
}

// listAlarmRules is every stored rule with its path resolved from its target
// (alarm_rule_holders.go), so a reader sees what the rule watches now.
func listAlarmRules() []alarmRule {
	return resolveAlarmRulePaths(listStoredAlarmRules())
}

// listStoredAlarmRules is the rules as stored: targets, with no path.
func listStoredAlarmRules() []alarmRule {
	alarmRulesMu.RLock()
	defer alarmRulesMu.RUnlock()

	list := make([]*alarmRule, 0, len(alarmRulesState))
	for _, rule := range alarmRulesState {
		list = append(list, rule)
	}
	sortAlarmRules(list)

	out := make([]alarmRule, 0, len(list))
	for _, rule := range list {
		out = append(out, *rule)
	}
	return out
}

// getAlarmRule is one stored rule with its path resolved.
func getAlarmRule(id string) (alarmRule, bool) {
	rule, ok := getStoredAlarmRule(id)
	if !ok {
		return alarmRule{}, false
	}
	return resolveAlarmRulePaths([]alarmRule{rule})[0], true
}

func getStoredAlarmRule(id string) (alarmRule, bool) {
	alarmRulesMu.RLock()
	defer alarmRulesMu.RUnlock()

	rule, ok := alarmRulesState[id]
	if !ok {
		return alarmRule{}, false
	}
	return *rule, true
}

func createAlarmRule(rule alarmRule) (alarmRule, error) {
	if err := validateAlarmRule(&rule); err != nil {
		return alarmRule{}, err
	}
	store, err := alarmRuleStore()
	if err != nil {
		return alarmRule{}, err
	}
	err = store.writeAlarmRules(lockAlarmRulesCreate, func(tx *sql.Tx, now time.Time) error {
		if err := checkAlarmRuleTarget(tx, &rule, nil); err != nil {
			return err
		}
		rule.ID = uuid.NewString()
		rule.CreatedAt = now
		rule.UpdatedAt = now
		return insertAlarmRuleTx(tx, rule)
	})
	if err != nil {
		return alarmRule{}, err
	}
	return resolvedAlarmRule(rule), nil
}

func updateAlarmRule(id string, next alarmRule) (alarmRule, error) {
	if err := validateAlarmRule(&next); err != nil {
		return alarmRule{}, err
	}
	store, err := alarmRuleStore()
	if err != nil {
		return alarmRule{}, err
	}
	err = store.writeAlarmRules(lockAlarmRulesUpdate, func(tx *sql.Tx, now time.Time) error {
		existing, err := alarmRuleByIDQ(tx, id)
		if errors.Is(err, errAlarmRuleNotFound) {
			return fmt.Errorf("no alarm rule with id %q", id)
		}
		if err != nil {
			return err
		}
		if err := checkAlarmRuleTarget(tx, &next, &existing); err != nil {
			return err
		}
		// Identity, origin and creation time belong to the server, not the payload.
		next.ID = existing.ID
		next.SeededBy = existing.SeededBy
		next.CreatedAt = existing.CreatedAt
		next.UpdatedAt = now
		return updateAlarmRuleTx(tx, next)
	})
	if err != nil {
		return alarmRule{}, err
	}
	return resolvedAlarmRule(next), nil
}

func deleteAlarmRule(id string) error {
	store, err := alarmRuleStore()
	if err != nil {
		return err
	}
	return store.writeAlarmRules(lockAlarmRulesDelete, func(tx *sql.Tx, _ time.Time) error {
		if err := deleteAlarmRuleTx(tx, id); errors.Is(err, errAlarmRuleNotFound) {
			return fmt.Errorf("no alarm rule with id %q", id)
		} else {
			return err
		}
	})
}

// validateAlarmRule normalizes in place and reports the first problem. It is
// deliberately strict: a rule that does not do what its author meant is worse
// than no rule, because it is trusted and silent. It checks the rule's own
// shape; checkAlarmRuleTarget checks the item and role against the store.
func validateAlarmRule(rule *alarmRule) error {
	rule.ItemID = strings.TrimSpace(rule.ItemID)
	rule.SourceGroup = strings.TrimSpace(rule.SourceGroup)
	rule.Role = strings.TrimSpace(rule.Role)
	rule.Reading = strings.TrimSpace(rule.Reading)
	rule.Path, rule.ItemName = "", ""
	if err := validateAlarmRuleTargetShape(rule); err != nil {
		return err
	}

	rule.Label = strings.TrimSpace(rule.Label)
	if rule.Label == "" {
		return fmt.Errorf("alarm rule requires a label")
	}

	rule.Op = strings.TrimSpace(rule.Op)
	if !alarmOperators[rule.Op] {
		return fmt.Errorf("unknown alarm operator %q", rule.Op)
	}

	rule.State = strings.TrimSpace(rule.State)
	if _, ok := alarmStateRank[rule.State]; !ok {
		return fmt.Errorf("unknown alarm state %q", rule.State)
	}
	if rule.State == alarmStateNormal {
		return fmt.Errorf("%q is the cleared state and cannot be raised by a rule", alarmStateNormal)
	}

	if rule.Hysteresis < 0 {
		return fmt.Errorf("hysteresis cannot be negative")
	}
	if rule.DwellSeconds < 0 {
		return fmt.Errorf("dwell seconds cannot be negative")
	}
	if rule.StaleAfterSeconds < 0 {
		return fmt.Errorf("stale seconds cannot be negative")
	}
	if rule.EscalateAfterSeconds < 0 {
		return fmt.Errorf("escalate seconds cannot be negative")
	}

	for _, method := range rule.Methods {
		if !alarmMethods[method] {
			return fmt.Errorf("unknown notification method %q", method)
		}
	}
	if len(rule.Methods) == 0 {
		// An alarm nobody can see or hear is not an alarm.
		rule.Methods = []string{"visual"}
	}

	if rule.Op == alarmOpStale && rule.StaleAfterSeconds == 0 {
		rule.StaleAfterSeconds = 60
	}

	return nil
}
