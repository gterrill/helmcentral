package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func withTempAlarmRules(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "alarm-rules.json")
	t.Setenv("ALARM_RULES_FILE", path)

	// The rules live in the record store (ADR 0224). A store a test already
	// installed is kept; otherwise a fresh one is, so the tables start empty.
	store := globalDocumentStore
	if store == nil {
		var err error
		store, err = newDocumentStore(filepath.Join(t.TempDir(), "helmcentral.sqlite"))
		if err != nil {
			t.Fatalf("open record store: %v", err)
		}
		globalDocumentStore = store
		t.Cleanup(func() {
			globalDocumentStore = nil
			_ = store.Close()
		})
	}
	for _, stmt := range []string{`DELETE FROM alarm_rules`, `DELETE FROM alarm_rule_seeded_sets`} {
		if _, err := store.db.Exec(stmt); err != nil {
			t.Fatalf("clear alarm rules: %v", err)
		}
	}
	if err := loadAlarmRules(); err != nil {
		t.Fatalf("loadAlarmRules: %v", err)
	}
	// The ignore lists have their own store; a fresh install starts with both empty.
	withTempIgnoreStore(t)

	return path
}

// testEngine is the engine on propulsion.<instance>, made once per test.
func testEngine(t *testing.T, instance, name string) vesselEngineSetting {
	t.Helper()
	store := vesselFixtureStore(t)
	source := "propulsion." + instance
	items, err := store.ListEquipment(equipmentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if tileSource(it) == source {
			return vesselEngineSetting{Instance: instance, Name: name, EquipmentID: it.ID}
		}
	}
	created, err := store.CreateEquipment(equipmentItem{Name: name, Sources: oneSource(source)})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	return vesselEngineSetting{Instance: instance, Name: name, EquipmentID: created.ID}
}

func validRule() alarmRule {
	return alarmRule{
		Enabled:      true,
		ItemID:       alarmVesselItemID,
		Reading:      "electrical.batteries.house.voltage",
		Path:         "electrical.batteries.house.voltage", // what the engine reads; a store write drops it
		Label:        "House bank low",
		Op:           alarmOpBelow,
		Value:        11.8,
		Hysteresis:   0.3,
		DwellSeconds: 30,
		State:        alarmStateAlarm,
		Methods:      []string{"sound", "visual"},
	}
}

func TestCreateAlarmRuleAssignsIDAndPersists(t *testing.T) {
	path := withTempAlarmRules(t)

	created, err := createAlarmRule(validRule())
	if err != nil {
		t.Fatalf("createAlarmRule: %v", err)
	}
	if created.ID == "" {
		t.Fatalf("expected a generated id")
	}

	// The rules live in the database, not the old file (ADR 0224).
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("a rule write must not recreate %s", path)
	}

	// Reload from disk to prove persistence, not just in-memory state.
	alarmRulesMu.Lock()
	alarmRulesState = map[string]*alarmRule{}
	alarmRulesMu.Unlock()

	if err := loadAlarmRules(); err != nil {
		t.Fatalf("loadAlarmRules: %v", err)
	}
	reloaded, ok := getAlarmRule(created.ID)
	if !ok {
		t.Fatalf("rule did not survive a reload")
	}
	if reloaded.Path != created.Path || reloaded.Value != created.Value {
		t.Fatalf("reloaded rule differs: %+v vs %+v", reloaded, created)
	}
}

func TestLoadAlarmRulesOfAnEmptyStoreIsEmpty(t *testing.T) {
	withTempAlarmRules(t)

	if err := loadAlarmRules(); err != nil {
		t.Fatalf("an empty store is a fresh install, not an error: %v", err)
	}
	if len(listAlarmRules()) != 0 {
		t.Fatalf("expected no rules, got %d", len(listAlarmRules()))
	}
}

func TestListAlarmRulesIsOrderedForStableOutput(t *testing.T) {
	withTempAlarmRules(t)

	for _, label := range []string{"first", "second", "third"} {
		rule := validRule()
		rule.Label = label
		if _, err := createAlarmRule(rule); err != nil {
			t.Fatalf("createAlarmRule(%s): %v", label, err)
		}
	}

	first := listAlarmRules()
	second := listAlarmRules()
	if len(first) != 3 {
		t.Fatalf("expected 3 rules, got %d", len(first))
	}
	for i := range first {
		if first[i].ID != second[i].ID {
			t.Fatalf("listAlarmRules order is not stable at %d", i)
		}
	}
}

func TestUpdateAlarmRuleRejectsUnknownID(t *testing.T) {
	withTempAlarmRules(t)

	if _, err := updateAlarmRule("does-not-exist", validRule()); err == nil {
		t.Fatalf("expected an error updating an unknown rule")
	}
}

func TestUpdateAlarmRulePreservesIDAndCreatedAt(t *testing.T) {
	withTempAlarmRules(t)

	created, err := createAlarmRule(validRule())
	if err != nil {
		t.Fatalf("createAlarmRule: %v", err)
	}

	next := validRule()
	next.ID = "attempted-override"
	next.Value = 12.2
	updated, err := updateAlarmRule(created.ID, next)
	if err != nil {
		t.Fatalf("updateAlarmRule: %v", err)
	}

	if updated.ID != created.ID {
		t.Fatalf("id must not be reassignable by the payload: got %q, want %q", updated.ID, created.ID)
	}
	if !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("created_at must be preserved across updates")
	}
	if updated.Value != 12.2 {
		t.Fatalf("value: got %v, want 12.2", updated.Value)
	}
}

func TestDeleteAlarmRuleRemovesItFromDisk(t *testing.T) {
	withTempAlarmRules(t)

	created, err := createAlarmRule(validRule())
	if err != nil {
		t.Fatalf("createAlarmRule: %v", err)
	}
	if err := deleteAlarmRule(created.ID); err != nil {
		t.Fatalf("deleteAlarmRule: %v", err)
	}

	alarmRulesMu.Lock()
	alarmRulesState = map[string]*alarmRule{}
	alarmRulesMu.Unlock()
	if err := loadAlarmRules(); err != nil {
		t.Fatalf("loadAlarmRules: %v", err)
	}
	if _, ok := getAlarmRule(created.ID); ok {
		t.Fatalf("deleted rule came back after reload")
	}
}

func TestValidateAlarmRuleRejectsBadInput(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*alarmRule)
	}{
		{"blank reading", func(r *alarmRule) { r.Reading = "  " }},
		{"blank label", func(r *alarmRule) { r.Label = "" }},
		{"unknown operator", func(r *alarmRule) { r.Op = "sideways" }},
		{"unknown state", func(r *alarmRule) { r.State = "panic" }},
		{"normal is not a raisable state", func(r *alarmRule) { r.State = "normal" }},
		{"negative hysteresis", func(r *alarmRule) { r.Hysteresis = -1 }},
		{"negative dwell", func(r *alarmRule) { r.DwellSeconds = -5 }},
		{"unknown method", func(r *alarmRule) { r.Methods = []string{"telepathy"} }},
	}

	for _, tc := range cases {
		rule := validRule()
		tc.mutate(&rule)
		if err := validateAlarmRule(&rule); err == nil {
			t.Fatalf("%s: expected a validation error", tc.name)
		}
	}
}

func TestValidateAlarmRuleAcceptsStaleRuleWithoutThreshold(t *testing.T) {
	// A staleness rule fires on absence, so it has no threshold to compare.
	rule := validRule()
	rule.Op = alarmOpStale
	rule.Value = 0

	if err := validateAlarmRule(&rule); err != nil {
		t.Fatalf("stale rule should not require a threshold: %v", err)
	}
}

// Hysteresis exists to stop a value hovering at the threshold from producing an
// alarm storm, which is the most common reason people switch marine alarms off.
func TestValidateAlarmRuleTrimsAndDefaultsMethods(t *testing.T) {
	rule := validRule()
	rule.Reading = "  environment.depth.belowTransducer  "
	rule.Label = "  Shallow  "
	rule.Methods = nil

	if err := validateAlarmRule(&rule); err != nil {
		t.Fatalf("validateAlarmRule: %v", err)
	}
	if rule.Reading != "environment.depth.belowTransducer" {
		t.Fatalf("reading not trimmed: %q", rule.Reading)
	}
	if rule.Label != "Shallow" {
		t.Fatalf("label not trimmed: %q", rule.Label)
	}
	if len(rule.Methods) == 0 {
		t.Fatalf("expected a default notification method rather than a silent alarm")
	}
}

// --- heavy-weather seed set (ADR 0070) ---

func TestSeedHeavyWeatherRules_CreatesThemDisabled(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedHeavyWeatherRules(); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	rules := listAlarmRules()
	if len(rules) == 0 {
		t.Fatal("expected the heavy-weather set to be created")
	}
	for _, rule := range rules {
		// Every threshold here is one crew's number from a 1999 book, not
		// something measured on this boat. Enabling them unasked would be
		// asserting a confidence nobody has earned yet.
		if rule.Enabled {
			t.Fatalf("seeded rule %q must ship disabled", rule.Label)
		}
		if rule.DwellSeconds <= 0 {
			t.Fatalf("seeded rule %q needs a dwell; alarm storms are why people switch alarms off", rule.Label)
		}
		if !isDerivedPath(rule.Path) {
			t.Fatalf("seeded rule %q binds %q, which is not a derived path", rule.Label, rule.Path)
		}
	}
}

// Seeding is keyed on a marker in the file, not on the file being empty, so
// a set the operator deleted on purpose never comes back. Unexpected state is
// usually deliberate.
func TestSeedHeavyWeatherRules_RunsOnceAndDoesNotResurrectDeleted(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedHeavyWeatherRules(); err != nil {
		t.Fatalf("first seed failed: %v", err)
	}
	first := listAlarmRules()
	if len(first) < 2 {
		t.Fatalf("expected several seeded rules, got %d", len(first))
	}

	if err := deleteAlarmRule(first[0].ID); err != nil {
		t.Fatalf("deleting a seeded rule failed: %v", err)
	}
	remaining := len(listAlarmRules())

	if err := seedHeavyWeatherRules(); err != nil {
		t.Fatalf("second seed failed: %v", err)
	}
	if got := len(listAlarmRules()); got != remaining {
		t.Fatalf("re-seeding changed the rule count from %d to %d", remaining, got)
	}

	// And the marker survives a reload from disk.
	if err := loadAlarmRules(); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if err := seedHeavyWeatherRules(); err != nil {
		t.Fatalf("third seed failed: %v", err)
	}
	if got := len(listAlarmRules()); got != remaining {
		t.Fatalf("seeding after a reload changed the rule count to %d, want %d", got, remaining)
	}
}

// The three overlapping rate/tendency rules moved to the Law of Storms
// ladder (ADR 0095, alarm_seed_law_of_storms.go); only the two patterns
// nothing else covers -- the squash zone and the tropical anomaly -- stay
// seeded from here.
func TestSeedHeavyWeatherRules_KeepsSquashZoneAndTropicalAnomalyOnly(t *testing.T) {
	withTempAlarmRules(t)
	if err := seedHeavyWeatherRules(); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	rules := listAlarmRules()
	if len(rules) != 2 {
		t.Fatalf("expected exactly 2 heavy-weather rules, got %d: %+v", len(rules), rules)
	}

	byLabel := map[string]alarmRule{}
	for _, rule := range rules {
		byLabel[rule.Label] = rule
		if rule.Path == pressureRatePath {
			t.Fatalf("seeded rule %q still binds the retired pressureRate path", rule.Label)
		}
	}

	squash, ok := byLabel["Squash zone"]
	if !ok {
		t.Fatalf("expected a 'Squash zone' rule")
	}
	if squash.Op != alarmOpAbove || squash.Value != 0.5 {
		t.Fatalf("squash-zone rule should be 'above 0.5', got %q %v", squash.Op, squash.Value)
	}

	tropical, ok := byLabel["Tropical barometer anomaly"]
	if !ok {
		t.Fatalf("expected a 'Tropical barometer anomaly' rule")
	}
	if tropical.Op != alarmOpBelow || tropical.Value != -1.5*pascalsPerMillibar {
		t.Fatalf("tropical-anomaly rule should be 'below -150', got %q %v", tropical.Op, tropical.Value)
	}
	// 0.3 * pascalsPerMillibar is 30.000000000000004 in float64, not a clean
	// 30 -- an exact-equality check here would be testing a rounding
	// artifact of the multiplication, not the threshold itself.
	if math.Abs(tropical.Hysteresis-0.3*pascalsPerMillibar) > 1e-9 {
		t.Fatalf("tropical-anomaly hysteresis = %v, want ~%v", tropical.Hysteresis, 0.3*pascalsPerMillibar)
	}
}

// --- forecast-warnings seed set (plan: fold the forecast warning into the
// alarm system; ADR 0087) ---

func TestSeedForecastWarningsRules_CreatesFourEnabledRules(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedForecastWarningsRules(); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	rules := listAlarmRules()
	if len(rules) != 4 {
		t.Fatalf("expected 4 forecast-warnings rules, got %d", len(rules))
	}

	byLabel := map[string]alarmRule{}
	for _, rule := range rules {
		byLabel[rule.Label] = rule
		// The source is the official warning itself, not an uncalibrated
		// heuristic (contrast the heavy-weather set above), so these ship live.
		if !rule.Enabled {
			t.Fatalf("seeded rule %q must ship enabled", rule.Label)
		}
		if rule.Hysteresis != 0 {
			t.Fatalf("%s: expected zero hysteresis, got %v", rule.Label, rule.Hysteresis)
		}
	}

	wind, ok := byLabel["Forecast wind warning"]
	if !ok {
		t.Fatal("expected a 'Forecast wind warning' rule")
	}
	if wind.Path != forecastWindWarningLevelPath || wind.Op != alarmOpAbove || wind.Value != 0.5 || wind.DwellSeconds != 0 || wind.State != alarmStateWarn {
		t.Fatalf("unexpected wind rule: %+v", wind)
	}

	gale, ok := byLabel["Forecast gale or storm warning"]
	if !ok {
		t.Fatal("expected a 'Forecast gale or storm warning' rule")
	}
	if gale.Path != forecastWindWarningLevelPath || gale.Op != alarmOpAbove || gale.Value != 1.5 || gale.DwellSeconds != 0 || gale.State != alarmStateAlarm {
		t.Fatalf("unexpected gale rule: %+v", gale)
	}

	surf, ok := byLabel["Forecast surf warning"]
	if !ok {
		t.Fatal("expected a 'Forecast surf warning' rule")
	}
	if surf.Path != forecastSurfWarningPath || surf.Op != alarmOpAbove || surf.Value != 0.5 || surf.DwellSeconds != 0 || surf.State != alarmStateAlert {
		t.Fatalf("unexpected surf rule: %+v", surf)
	}

	unavailable, ok := byLabel["Forecast warnings unavailable"]
	if !ok {
		t.Fatal("expected a 'Forecast warnings unavailable' rule")
	}
	if unavailable.Path != forecastWindWarningLevelPath || unavailable.Op != alarmOpStale || unavailable.StaleAfterSeconds != 1800 || unavailable.DwellSeconds != 120 || unavailable.State != alarmStateAlert {
		t.Fatalf("unexpected unavailable rule: %+v", unavailable)
	}
}

// Mirrors TestSeedHeavyWeatherRules_RunsOnceAndDoesNotResurrectDeleted:
// seeding is keyed on a marker in the file, not on the file being empty, so
// a rule the operator deletes on purpose never comes back.
func TestSeedForecastWarningsRules_RunsOnceAndDoesNotResurrectDeleted(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedForecastWarningsRules(); err != nil {
		t.Fatalf("first seed failed: %v", err)
	}
	first := listAlarmRules()
	if len(first) != 4 {
		t.Fatalf("expected 4 seeded rules, got %d", len(first))
	}

	if err := deleteAlarmRule(first[0].ID); err != nil {
		t.Fatalf("deleting a seeded rule failed: %v", err)
	}
	remaining := len(listAlarmRules())

	if err := seedForecastWarningsRules(); err != nil {
		t.Fatalf("second seed failed: %v", err)
	}
	if got := len(listAlarmRules()); got != remaining {
		t.Fatalf("re-seeding changed the rule count from %d to %d", remaining, got)
	}

	// And the marker survives a reload from disk.
	if err := loadAlarmRules(); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if err := seedForecastWarningsRules(); err != nil {
		t.Fatalf("third seed failed: %v", err)
	}
	if got := len(listAlarmRules()); got != remaining {
		t.Fatalf("seeding after a reload changed the rule count to %d, want %d", got, remaining)
	}
}

// The two seed sets are keyed on independent markers: an installation that
// already has the heavy-weather marker but not the forecast-warnings one
// must still get the forecast-warnings set on its next boot.
func TestSeedForecastWarningsRules_SeedsIndependentlyOfHeavyWeatherMarker(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedHeavyWeatherRules(); err != nil {
		t.Fatalf("seeding heavy weather failed: %v", err)
	}
	afterHeavyWeather := len(listAlarmRules())

	if err := seedForecastWarningsRules(); err != nil {
		t.Fatalf("seeding forecast warnings failed: %v", err)
	}

	rules := listAlarmRules()
	if len(rules) != afterHeavyWeather+4 {
		t.Fatalf("expected the forecast-warnings set to add 4 rules on top of the heavy-weather set, got %d total (was %d)", len(rules), afterHeavyWeather)
	}
}

// --- Law of Storms seed set (ADR 0095) ---

func TestSeedLawOfStormsRules_CreatesSevenRulesWithTheStormSignatureDisabled(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedLawOfStormsRules(); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	rules := listAlarmRules()
	if len(rules) != 7 {
		t.Fatalf("expected 7 law-of-storms rules, got %d", len(rules))
	}

	for _, rule := range rules {
		if rule.Label == "Storm signature" {
			if rule.Enabled {
				t.Fatalf("the storm-signature rule must ship disabled: the source page hedges it, and a 4mb fall under 1009mb is routine on a temperate coast")
			}
			continue
		}
		if !rule.Enabled {
			t.Fatalf("seeded rule %q must ship enabled", rule.Label)
		}
	}
}

// Getting a threshold's unit conversion wrong is the difference between a
// rule that fires on a gale and one that never fires at all, the same stakes
// TestSeedHeavyWeatherRules_KeepsSquashZoneAndTropicalAnomalyOnly's own
// comment describes.
func TestSeedLawOfStormsRules_ThresholdsAreInSIUnits(t *testing.T) {
	withTempAlarmRules(t)
	if err := seedLawOfStormsRules(); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	byLabel := map[string]alarmRule{}
	for _, rule := range listAlarmRules() {
		byLabel[rule.Label] = rule
	}

	up6, ok := byLabel["Barometer up 6 mb in three hours"]
	if !ok || up6.Path != pressureChange3hPath || up6.Op != alarmOpAbove || up6.Value != 600 || up6.Hysteresis != 50 || up6.DwellSeconds != 900 || up6.State != alarmStateWarn {
		t.Fatalf("unexpected up-6mb rule (ok=%v): %+v", ok, up6)
	}

	down6, ok := byLabel["Barometer down 6 mb in three hours"]
	if !ok || down6.Path != pressureChange3hPath || down6.Op != alarmOpBelow || down6.Value != -600 || down6.Hysteresis != 50 || down6.DwellSeconds != 900 || down6.State != alarmStateWarn {
		t.Fatalf("unexpected down-6mb rule (ok=%v): %+v", ok, down6)
	}

	up10, ok := byLabel["Barometer up 10 mb in three hours"]
	if !ok || up10.Path != pressureChange3hPath || up10.Op != alarmOpAbove || up10.Value != 1000 || up10.Hysteresis != 50 || up10.DwellSeconds != 900 || up10.State != alarmStateAlarm {
		t.Fatalf("unexpected up-10mb rule (ok=%v): %+v", ok, up10)
	}

	down10, ok := byLabel["Barometer down 10 mb in three hours"]
	if !ok || down10.Path != pressureChange3hPath || down10.Op != alarmOpBelow || down10.Value != -1000 || down10.Hysteresis != 50 || down10.DwellSeconds != 900 || down10.State != alarmStateAlarm {
		t.Fatalf("unexpected down-10mb rule (ok=%v): %+v", ok, down10)
	}

	storm, ok := byLabel["Storm signature"]
	if !ok || storm.Path != stormIndexPath || storm.Op != alarmOpAbove || storm.Value != 0.5 || storm.DwellSeconds != 1800 || storm.State != alarmStateAlert || storm.Enabled {
		t.Fatalf("unexpected storm-signature rule (ok=%v): %+v", ok, storm)
	}

	severe, ok := byLabel["Severe thunderstorm signature"]
	if !ok || severe.Path != severeThunderstormIndexPath || severe.Op != alarmOpAbove || severe.Value != 0.5 || severe.DwellSeconds != 900 || severe.State != alarmStateAlarm || !severe.Enabled {
		t.Fatalf("unexpected severe-thunderstorm rule (ok=%v): %+v", ok, severe)
	}

	bomb, ok := byLabel["Weather bomb"]
	if !ok || bomb.Path != pressureChange24hPath || bomb.Op != alarmOpBelow || bomb.Value != -2400 || bomb.Hysteresis != 100 || bomb.DwellSeconds != 1800 || bomb.State != alarmStateEmergency || !bomb.Enabled {
		t.Fatalf("unexpected weather-bomb rule (ok=%v): %+v", ok, bomb)
	}
}

// Mirrors TestSeedForecastWarningsRules_RunsOnceAndDoesNotResurrectDeleted:
// seeding is keyed on a marker in the file, not on the file being empty, so
// a rule the operator deletes on purpose never comes back.
func TestSeedLawOfStormsRules_RunsOnceAndDoesNotResurrectDeleted(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedLawOfStormsRules(); err != nil {
		t.Fatalf("first seed failed: %v", err)
	}
	first := listAlarmRules()
	if len(first) != 7 {
		t.Fatalf("expected 7 seeded rules, got %d", len(first))
	}

	if err := deleteAlarmRule(first[0].ID); err != nil {
		t.Fatalf("deleting a seeded rule failed: %v", err)
	}
	remaining := len(listAlarmRules())

	if err := seedLawOfStormsRules(); err != nil {
		t.Fatalf("second seed failed: %v", err)
	}
	if got := len(listAlarmRules()); got != remaining {
		t.Fatalf("re-seeding changed the rule count from %d to %d", remaining, got)
	}

	// And the marker survives a reload from disk.
	if err := loadAlarmRules(); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if err := seedLawOfStormsRules(); err != nil {
		t.Fatalf("third seed failed: %v", err)
	}
	if got := len(listAlarmRules()); got != remaining {
		t.Fatalf("seeding after a reload changed the rule count to %d, want %d", got, remaining)
	}
}

// The three seed sets are keyed on independent markers: an installation that
// already has the other two markers but not this one must still get the
// law-of-storms set on its next boot.
func TestSeedLawOfStormsRules_SeedsIndependentlyOfTheOtherMarkers(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedHeavyWeatherRules(); err != nil {
		t.Fatalf("seeding heavy weather failed: %v", err)
	}
	if err := seedForecastWarningsRules(); err != nil {
		t.Fatalf("seeding forecast warnings failed: %v", err)
	}
	before := len(listAlarmRules())

	if err := seedLawOfStormsRules(); err != nil {
		t.Fatalf("seeding law-of-storms failed: %v", err)
	}

	rules := listAlarmRules()
	if len(rules) != before+7 {
		t.Fatalf("expected the law-of-storms set to add 7 rules on top of the others, got %d total (was %d)", len(rules), before)
	}
}

// findAlarmRule returns the persisted rule with the given id, or ok=false.
// Used by the anomaly seed tests below to check a rule survived seeding
// under its own fixed ID (code review finding 7), rather than under
// whatever ID createAlarmRule would otherwise have assigned it.
func findAlarmRule(t *testing.T, id string) (alarmRule, bool) {
	t.Helper()
	for _, rule := range listAlarmRules() {
		if rule.ID == id {
			return rule, true
		}
	}
	return alarmRule{}, false
}

// --- Anomaly detection seed set (anomaly-v1) --------------------------------

func TestSeedAnomalyRules_BaseSetNeedsNoVesselSetup(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedAnomalyRules(vesselView{}); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	rules := listAlarmRules()
	if len(rules) != 2 {
		t.Fatalf("expected only the 2 base rules (impossible + silent source) with no vessel setup, got %d: %+v", len(rules), rules)
	}
	byID := map[string]alarmRule{}
	for _, rule := range rules {
		byID[rule.ID] = rule
		if rule.Path != anomalySensorOutOfRangeCountPath && rule.Path != anomalySensorSilentSourceCountPath {
			t.Fatalf("unexpected rule seeded with no vessel setup: %+v", rule)
		}
		if !rule.Enabled {
			t.Fatalf("%s must ship enabled -- it needs no setup and no tuning", rule.Label)
		}
	}
	// The rules must persist under their own fixed IDs (code review finding
	// 7), not whatever createAlarmRule would otherwise assign.
	if _, ok := byID[anomalyImpossibleRuleID]; !ok {
		t.Fatalf("expected a rule persisted under the fixed id %q, got %+v", anomalyImpossibleRuleID, rules)
	}
	if _, ok := byID[anomalySilentSourceRuleID]; !ok {
		t.Fatalf("expected a rule persisted under the fixed id %q, got %+v", anomalySilentSourceRuleID, rules)
	}
}

func TestSeedAnomalyRules_FrozenNeedsAtLeastOneEngine(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedAnomalyRules(vesselView{
		Engines: []vesselEngineSetting{testEngine(t, "port", "Port")},
	}); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	rule, ok := findAlarmRule(t, anomalyFrozenRuleID)
	if !ok {
		t.Fatalf("expected the frozen rule persisted under its fixed id %q once at least one engine is configured", anomalyFrozenRuleID)
	}
	if rule.Path != anomalySensorFrozenCountPath || !rule.Enabled || rule.Op != alarmOpAbove {
		t.Fatalf("unexpected frozen rule: %+v", rule)
	}
}

func TestSeedAnomalyRules_BatteryNeedsACompleteHouseBank(t *testing.T) {
	withTempAlarmRules(t)

	// A house bank is chosen but has no linked profile at all yet.
	incomplete := vesselView{
		HouseBank: &vesselHouseBankSetting{Path: "electrical.batteries.0", CapacityAh: 400, Cells: 8},
	}
	if err := seedAnomalyRules(incomplete); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}
	for _, rule := range listAlarmRules() {
		if rule.ID == anomalyFullBankWarnRuleID {
			t.Fatalf("did not expect the full-bank-charging rule with no linked battery profile: %+v", rule)
		}
	}
}

func TestSeedAnomalyRules_BatterySeedsOnceTheProfileIsComplete(t *testing.T) {
	withTempAlarmRules(t)
	equipmentID := setupBatteryTestStore(t)
	setupBatteryProfileFixture(t)

	vessel := vesselView{
		HouseBank: &vesselHouseBankSetting{Path: "electrical.batteries.0", EquipmentID: equipmentID, CapacityAh: 400, Cells: 8},
	}
	if err := seedAnomalyRules(vessel); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	warn, ok := findAlarmRule(t, anomalyFullBankWarnRuleID)
	if !ok || !warn.Enabled || warn.Value != 0.5 || warn.Path != anomalyBatteryFullBankChargingPath || warn.Label != "Charging into a full house bank" {
		t.Fatalf("unexpected/missing full-bank warn rule under its fixed id %q: %+v", anomalyFullBankWarnRuleID, warn)
	}
	trip, ok := findAlarmRule(t, anomalyFullBankAlarmRuleID)
	if !ok || trip.Enabled || trip.Label != "House bank overcharge risk" {
		t.Fatalf("unexpected/missing near-trip rule under its fixed id %q: %+v", anomalyFullBankAlarmRuleID, trip)
	}
}

// TestSeedAnomalyRules_EngineResidualRulesKeepFixedIDs covers the dynamic
// (per-instance) half of code review finding 7: the twin-residual pair's
// IDs are built from the engine's own instance id (anomalyEngineSeedRules),
// and must survive seeding unchanged the same way the fixed top-level
// rules do -- not just for one arbitrarily-chosen quantity, but for all
// four seeded pairs, so re-seeding after (say) an app restart recognises
// the exact same rules rather than creating a duplicate set under fresh
// UUIDs (which alarmRulesSeededSets' own marker prevents by short-
// circuiting, but only ever worked because the marker doesn't depend on
// IDs -- this test is what actually pins the ID side down).
func TestSeedAnomalyRules_EngineResidualRulesKeepFixedIDs(t *testing.T) {
	withTempAlarmRules(t)

	vessel := vesselView{Engines: []vesselEngineSetting{
		testEngine(t, "port", "Port"),
		testEngine(t, "starboard", "Starboard"),
	}}
	if err := seedAnomalyRules(vessel); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	for _, seed := range anomalyResidualSeeds {
		highID := fmt.Sprintf("helmcentral:anomaly-%s-port-high", seed.IDSuffix)
		lowID := fmt.Sprintf("helmcentral:anomaly-%s-port-low", seed.IDSuffix)
		if _, ok := findAlarmRule(t, highID); !ok {
			t.Fatalf("expected a residual rule persisted under its fixed id %q", highID)
		}
		if _, ok := findAlarmRule(t, lowID); !ok {
			t.Fatalf("expected a residual rule persisted under its fixed id %q", lowID)
		}
	}
}

func TestSeedAnomalyRules_TwoEnginesSeedOnlyTheFirstEnginesResiduals(t *testing.T) {
	withTempAlarmRules(t)

	vessel := vesselView{Engines: []vesselEngineSetting{
		testEngine(t, "port", "Port"),
		testEngine(t, "starboard", "Starboard"),
	}}
	if err := seedAnomalyRules(vessel); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	portResidual := 0
	starboardResidual := 0
	for _, rule := range listAlarmRules() {
		switch {
		case strings.Contains(rule.Path, "anomaly.engines.port."):
			portResidual++
			if rule.Enabled {
				t.Fatalf("expected twin residual rules seeded disabled: %+v", rule)
			}
		case strings.Contains(rule.Path, "anomaly.engines.starboard."):
			starboardResidual++
		}
	}
	// 4 quantities x 2 (high/low) = 8.
	if portResidual != 8 {
		t.Fatalf("expected 8 residual rules for port, got %d", portResidual)
	}
	if starboardResidual != 0 {
		t.Fatalf("expected no residual rules seeded for starboard (mirror of port on a twin), got %d", starboardResidual)
	}
}

func TestSeedAnomalyRules_ThreeEnginesSeedEveryEnginesResiduals(t *testing.T) {
	withTempAlarmRules(t)

	vessel := vesselView{Engines: []vesselEngineSetting{
		testEngine(t, "port", "Port"),
		testEngine(t, "center", "Center"),
		testEngine(t, "starboard", "Starboard"),
	}}
	if err := seedAnomalyRules(vessel); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	counts := map[string]int{}
	for _, rule := range listAlarmRules() {
		for _, instance := range []string{"port", "center", "starboard"} {
			if strings.Contains(rule.Path, "anomaly.engines."+instance+".") {
				counts[instance]++
			}
		}
	}
	for _, instance := range []string{"port", "center", "starboard"} {
		if counts[instance] != 8 {
			t.Fatalf("expected 8 residual rules for %s with 3 engines configured, got %d", instance, counts[instance])
		}
	}
}

func TestSeedAnomalyRules_RunsRepeatedlyWithoutDuplicating(t *testing.T) {
	withTempAlarmRules(t)
	vessel := vesselView{Engines: []vesselEngineSetting{
		testEngine(t, "port", "Port"), testEngine(t, "starboard", "Starboard"),
	}}

	if err := seedAnomalyRules(vessel); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	first := len(listAlarmRules())

	if err := seedAnomalyRules(vessel); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if got := len(listAlarmRules()); got != first {
		t.Fatalf("re-seeding changed the rule count from %d to %d", first, got)
	}
}

// TestSeedAnomalyRules_RenamingAnEngineDoesNotReseedOrOrphanItsRules covers
// code review finding 6's seeding half: anomalyEngineSeedMarker used to be
// keyed on the operator's own editable display name, so renaming "Port" to
// "Port Main" and saving again (an ordinary vessel-settings save, which
// calls seedAnomalyRules every time) would look like a brand new engine --
// a second marker, a second set of 8 residual rules bound to the new name's
// path, and the original 8 left behind bound to a path nothing publishes to
// any more. The marker (and the residual path under it) must follow the
// stable Signal K instance id, so a rename re-seeds nothing at all.
func TestSeedAnomalyRules_RenamingAnEngineDoesNotReseedOrOrphanItsRules(t *testing.T) {
	withTempAlarmRules(t)
	vessel := vesselView{Engines: []vesselEngineSetting{
		testEngine(t, "port", "Port"), testEngine(t, "starboard", "Starboard"),
	}}
	if err := seedAnomalyRules(vessel); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	first := len(listAlarmRules())

	renamed := vesselView{Engines: []vesselEngineSetting{
		testEngine(t, "port", "Port Main"), testEngine(t, "starboard", "Starboard"),
	}}
	if err := seedAnomalyRules(renamed); err != nil {
		t.Fatalf("seed after rename: %v", err)
	}

	if got := len(listAlarmRules()); got != first {
		t.Fatalf("renaming the engine and re-seeding changed the rule count from %d to %d (a second set was seeded under the new name)", first, got)
	}
	for _, rule := range listAlarmRules() {
		if strings.Contains(rule.Path, "anomaly.engines.port main.") {
			t.Fatalf("expected no rules seeded under the renamed display name's own path, got %+v", rule)
		}
	}
}

func TestSeedAnomalyRules_AddingAnEngineLaterSeedsItsOwnRules(t *testing.T) {
	withTempAlarmRules(t)

	// Start with a single engine: only the frozen rule, no residual pair
	// yet (needs >= 2).
	if err := seedAnomalyRules(vesselView{Engines: []vesselEngineSetting{testEngine(t, "port", "Port")}}); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	beforeSecondEngine := len(listAlarmRules())

	// The operator adds starboard and saves again.
	vessel := vesselView{Engines: []vesselEngineSetting{
		testEngine(t, "port", "Port"), testEngine(t, "starboard", "Starboard"),
	}}
	if err := seedAnomalyRules(vessel); err != nil {
		t.Fatalf("second seed: %v", err)
	}

	after := len(listAlarmRules())
	if after != beforeSecondEngine+8 {
		t.Fatalf("expected exactly 8 new residual rules once a second engine was added, got %d new (was %d, now %d)", after-beforeSecondEngine, beforeSecondEngine, after)
	}
}

func TestSeedAnomalyRules_DoesNotResurrectADeletedRule(t *testing.T) {
	withTempAlarmRules(t)

	if err := seedAnomalyRules(vesselView{}); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	rules := listAlarmRules()
	if err := deleteAlarmRule(rules[0].ID); err != nil {
		t.Fatalf("deleting a seeded rule: %v", err)
	}
	remaining := len(listAlarmRules())

	if err := seedAnomalyRules(vesselView{}); err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if got := len(listAlarmRules()); got != remaining {
		t.Fatalf("re-seeding resurrected a deleted rule: got %d, want %d", got, remaining)
	}
}

// TestSeedAnomalySet_ResumesAfterAPartialFailure covers code review finding
// 6: seedAnomalySet used to create every rule in a set one at a time and
// only record the set's marker once all of them succeeded. A failure
// partway through (a disk-full write, a transient I/O error) left the rules
// that DID save on disk with no marker recorded, so a retry -- the next
// restart, or the next vessel-settings save -- called the old per-rule create
// again for the same fixed IDs and failed forever with "id already in use",
// never finishing the set. Simulates the exact state a partial failure
// leaves behind (rule A saved, rule B and the marker not) and checks the
// retry finishes the set instead of repeating the same fatal error.
func TestSeedAnomalySet_ResumesAfterAPartialFailure(t *testing.T) {
	withTempAlarmRules(t)

	rules := []alarmRule{
		{ID: "test:seed-a", Label: "Seed A", Enabled: true, ItemID: alarmVesselItemID, Reading: "helmcentral.test.a", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn},
		{ID: "test:seed-b", Label: "Seed B", Enabled: true, ItemID: alarmVesselItemID, Reading: "helmcentral.test.b", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn},
	}

	// Simulate the first attempt getting partway through the set before
	// failing: rule A saved, rule B never created, the marker never
	// recorded.
	if _, err := insertFixedIDAlarmRuleForTest(t, rules[0]); err != nil {
		t.Fatalf("simulating the first partial attempt: %v", err)
	}

	if err := seedAnomalySet("test-marker", rules); err != nil {
		t.Fatalf("seedAnomalySet on retry: %v", err)
	}

	if _, ok := getAlarmRule("test:seed-b"); !ok {
		t.Fatalf("expected rule B to be created on the retry")
	}
	found := false
	for _, m := range alarmRulesSeededSets {
		if m == "test-marker" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected the marker to be recorded once the retry finished the set, got %+v", alarmRulesSeededSets)
	}
}

// TestSeedAnomalySet_RefusesAGenuineIDConflict is the flip side of the
// resume behaviour above: an id collision against a rule with a genuinely
// different definition (a different path -- not the same set resuming) must
// stay a fatal error, not be silently treated as "already done".
func TestSeedAnomalySet_RefusesAGenuineIDConflict(t *testing.T) {
	withTempAlarmRules(t)

	if _, err := insertFixedIDAlarmRuleForTest(t, alarmRule{
		ID: "test:seed-conflict", Label: "Something else entirely", Enabled: true,
		ItemID: alarmVesselItemID, Reading: "helmcentral.unrelated.path", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn,
	}); err != nil {
		t.Fatalf("seeding the pre-existing conflicting rule: %v", err)
	}

	rules := []alarmRule{
		{ID: "test:seed-conflict", Label: "Seed Conflict", Enabled: true, ItemID: alarmVesselItemID, Reading: "helmcentral.test.conflict", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn},
	}
	if err := seedAnomalySet("test-marker-conflict", rules); err == nil {
		t.Fatalf("expected a genuine id conflict (different path under the same id) to stay a fatal error")
	}
}

// An old seed on the Vessel is the same check as the item seed only when its
// path lies under that item's own source; the same id on another path is a
// collision.
func TestSeedAnomalySet_AVesselRuleOnAnotherSourceIsAnIDConflict(t *testing.T) {
	holdersTest(t)
	engine, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Port engine", Sources: oneSource("propulsion.0")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	if _, err := insertFixedIDAlarmRuleForTest(t, alarmRule{
		ID: "test:seed-collision", Label: "Other engine", Enabled: true,
		ItemID: alarmVesselItemID, Reading: derivedPathPrefix + "anomaly.engines.1.oilPressureResidual", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn,
	}); err != nil {
		t.Fatal(err)
	}
	seed := []alarmRule{{
		ID: "test:seed-collision", Label: "Port engine", Enabled: true,
		ItemID: engine.ID, SourceGroup: "engine", Reading: "anomaly.oilPressureResidual", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn,
	}}
	if err := seedAnomalySet("test-marker-collision", seed); err == nil {
		t.Fatal("the same id on another engine's path is a genuine conflict")
	}
}

func TestSeedAnomalySet_AVesselRuleOnTheItemsOwnSourceIsTheSameCheck(t *testing.T) {
	holdersTest(t)
	engine, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Port engine", Sources: oneSource("propulsion.0")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	if _, err := insertFixedIDAlarmRuleForTest(t, alarmRule{
		ID: "test:seed-same", Label: "Port engine", Enabled: true,
		ItemID: alarmVesselItemID, Reading: derivedPathPrefix + "anomaly.engines.0.oilPressureResidual", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn,
	}); err != nil {
		t.Fatal(err)
	}
	seed := []alarmRule{{
		ID: "test:seed-same", Label: "Port engine", Enabled: true,
		ItemID: engine.ID, SourceGroup: "engine", Reading: "anomaly.oilPressureResidual", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn,
	}}
	if err := seedAnomalySet("test-marker-same", seed); err != nil {
		t.Fatalf("the earlier seed of the same check is skipped, not refused: %v", err)
	}
}

// TestSeedAnomalySet_ConcurrentCallsRecordTheMarkerOnce is code review
// finding 9: the "already seeded" check ran under an RLock that was
// released before the rules were created and the marker itself appended, so
// two goroutines racing seedAnomalySet for the same not-yet-seeded marker
// could both pass the check and both append it, leaving
// alarmRulesSeededSets holding the same marker twice (and writing the rules
// file out from under each other while doing it). Run with -race:
//
//	go test -race -run TestSeedAnomalySet_ConcurrentCallsRecordTheMarkerOnce ./...
func TestSeedAnomalySet_ConcurrentCallsRecordTheMarkerOnce(t *testing.T) {
	withTempAlarmRules(t)

	rules := []alarmRule{
		{ID: "test:seed-concurrent", Label: "Seed Concurrent", Enabled: true, ItemID: alarmVesselItemID, Reading: "helmcentral.test.concurrent", Op: alarmOpAbove, Value: 1, DwellSeconds: 10, State: alarmStateWarn},
	}

	const n = 50
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			if err := seedAnomalySet("test-marker-concurrent", rules); err != nil {
				t.Errorf("seedAnomalySet: %v", err)
			}
		}()
	}
	wg.Wait()

	alarmRulesMu.RLock()
	count := 0
	for _, m := range alarmRulesSeededSets {
		if m == "test-marker-concurrent" {
			count++
		}
	}
	alarmRulesMu.RUnlock()
	if count != 1 {
		t.Fatalf("expected the marker recorded exactly once, got %d (alarmRulesSeededSets=%+v)", count, alarmRulesSeededSets)
	}
}

func alarmRuleBody(t *testing.T, method, id, body string) (int, string) {
	t.Helper()
	target := "/api/alarm-rules"
	if id != "" {
		target += "/" + id
	}
	c, rec := newDocumentEchoContext(method, target, body, id)
	var err error
	if method == http.MethodPost {
		err = createAlarmRuleHandler(c)
	} else {
		err = updateAlarmRuleHandler(c)
	}
	if err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String()
}

func TestTheAlarmRuleAPIRefusesAPathAndAPathRole(t *testing.T) {
	holdersTest(t)
	base := `"label":"x","op":"below","value":1,"state":"warn","enabled":true`
	for name, extra := range map[string]string{
		"path":      `"path":"environment.depth.belowTransducer","item_id":"vessel","reading":"environment.depth.belowTransducer"`,
		"path_role": `"path_role":"house_bank_soc","role":"house_bank","reading":"capacity.stateOfCharge"`,
	} {
		code, body := alarmRuleBody(t, http.MethodPost, "", "{"+base+","+extra+"}")
		if code != http.StatusBadRequest || !strings.Contains(body, name) {
			t.Errorf("%s: got %d %s", name, code, body)
		}
	}
	// A rule that is read back and edited has its derived path stripped by the form; one that still carries it is refused on update too.
	rule := vesselRuleOn(t, "environment.depth.belowTransducer")
	code, body := alarmRuleBody(t, http.MethodPut, rule.ID, `{`+base+`,"item_id":"vessel","reading":"environment.depth.belowTransducer","path":"x"}`)
	if code != http.StatusBadRequest {
		t.Errorf("update with a path: got %d %s", code, body)
	}
}

func TestTheAlarmRuleAPIReturnsTheResolvedPathAndTheItemName(t *testing.T) {
	holdersTest(t)
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	code, body := alarmRuleBody(t, http.MethodPost, "", `{"label":"Fuel low","op":"below","value":0.2,"state":"warn","enabled":true,"item_id":"`+tank+`","reading":"currentLevel"}`)
	if code != http.StatusCreated || !strings.Contains(body, `"path":"tanks.fuel.2.currentLevel"`) || !strings.Contains(body, `"item_name":"Fuel starboard"`) {
		t.Fatalf("got %d %s", code, body)
	}
	c, rec := newDocumentEchoContext(http.MethodGet, "/api/alarm-rules", "", "")
	if err := listAlarmRulesHandler(c); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Body.String(), `"path":"tanks.fuel.2.currentLevel"`) {
		t.Fatalf("the list should carry the derived path: %s", rec.Body.String())
	}
}

func TestTheListMarksARuleStoredBeforeRulesFollowedItems(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	// The item is made behind the rule's back, so the Vessel still holds it.
	if _, err := globalDocumentStore.db.Exec(`INSERT INTO equipment (id, name, category, system, status, created_at, updated_at) VALUES ('t1','Fuel starboard','general','fuel','deployed',1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := globalDocumentStore.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES ('t1','tank','tanks.fuel.2')`); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	c, rec := newDocumentEchoContext(http.MethodGet, "/api/alarm-rules", "", "")
	if err := listAlarmRulesHandler(c); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Rules []struct {
			ID        string `json:"id"`
			NeedsItem bool   `json:"needs_item"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range out.Rules {
		if r.ID == rule.ID {
			found = true
			if !r.NeedsItem {
				t.Fatalf("a Vessel rule on an item's path needs its item chosen: %s", rec.Body.String())
			}
		} else if r.NeedsItem {
			t.Fatalf("only the old rule needs choosing again: %s", rec.Body.String())
		}
	}
	if !found {
		t.Fatalf("the rule is missing from the list: %s", rec.Body.String())
	}
}

func TestARoleRuleNeedsAKnownRoleAndNoItem(t *testing.T) {
	holdersTest(t)
	for name, mutate := range map[string]func(*alarmRule){
		"unknown role":  func(r *alarmRule) { r.Role = "bogus" },
		"role and item": func(r *alarmRule) { r.Role, r.ItemID = "house_bank", "t1" },
		"nothing":       func(r *alarmRule) { r.ItemID, r.Role = "", "" },
		"vessel group":  func(r *alarmRule) { r.SourceGroup = "tank" },
	} {
		r := validRule()
		mutate(&r)
		if err := validateAlarmRule(&r); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}

func TestTheHoldersListHasTheVesselItemsAndRoles(t *testing.T) {
	holdersTest(t)
	newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	if _, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Unmapped"}); err != nil {
		t.Fatal(err)
	}
	c, rec := newDocumentEchoContext(http.MethodGet, "/api/alarm-rules/holders", "", "")
	if err := alarmRuleHoldersHandler(c); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"vessel":{"id":"vessel"`) || !strings.Contains(body, `"Fuel starboard"`) || strings.Contains(body, "Unmapped") || !strings.Contains(body, `"role":"house_bank"`) {
		t.Fatalf("got %s", body)
	}
}

// The engine checks Helmcentral raises on each engine are readings of that
// engine's item, so a swap moves them with it (decision 3 of the plan).
func TestTheAnomalyEngineRulesFollowAnEngineThroughASwap(t *testing.T) {
	holdersTest(t)
	port, starboard := testEngine(t, "port", "Port"), testEngine(t, "starboard", "Starboard")
	if err := seedAnomalyRules(vesselView{Engines: []vesselEngineSetting{port, starboard}}); err != nil {
		t.Fatal(err)
	}
	id := "helmcentral:anomaly-coolant-temperature-port-high"
	rule, ok := getAlarmRule(id)
	if !ok || rule.ItemID != port.EquipmentID || rule.SourceGroup != string(sourceEngine) || rule.Reading != "anomaly.temperatureResidual" {
		t.Fatalf("the check should be a reading of the port engine item: %+v", rule)
	}
	if want := anomalyEngineResidualPath("port", "temperature"); rule.Path != want {
		t.Fatalf("path %q, want %q", rule.Path, want)
	}

	item, _ := globalDocumentStore.GetEquipment(port.EquipmentID)
	item.Sources = oneSource("propulsion.starboard")
	if _, err := globalDocumentStore.UpdateEquipmentTakingSource(port.EquipmentID, item, starboard.EquipmentID, "swap"); err != nil {
		t.Fatal(err)
	}
	rule = mustGetRule(t, id)
	if want := anomalyEngineResidualPath("starboard", "temperature"); rule.ItemID != port.EquipmentID || rule.Path != want {
		t.Fatalf("after the swap the port engine's check reads %q (want %q): %+v", rule.Path, want, rule)
	}
}
