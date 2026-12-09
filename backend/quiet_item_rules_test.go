package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// PR 7a (ADR 0314): one derived rule per (item, held source group) raises
// "<Item> Silent" when the source stops sending.

func quietRuleTest(t *testing.T) *documentStore {
	t.Helper()
	store := vesselFixtureStore(t)
	invalidateSourceItems()
	return store
}

func newQuietTank(t *testing.T, store *documentStore, name, source string) equipmentItem {
	t.Helper()
	item, err := store.CreateEquipment(equipmentItem{Name: name, System: sourceSystem(sourceTank), Quantity: 1, Sources: oneSource(source)})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	return item
}

func quietRuleByID(rules []alarmRule, id string) (alarmRule, bool) {
	for _, r := range rules {
		if r.ID == id {
			return r, true
		}
	}
	return alarmRule{}, false
}

func TestQuietItemRuleIsOnePerItemAndGroupWithItsItem(t *testing.T) {
	store := quietRuleTest(t)
	tank := newQuietTank(t, store, "Diesel tank", "tanks.fuel.0")
	var quiet []alarmRule
	for _, r := range quietItemDerivedAlarmRules() {
		quiet = append(quiet, r)
	}
	if len(quiet) != 1 {
		t.Fatalf("one rule, got %+v", quiet)
	}
	r := quiet[0]
	if r.ID != "quiet:"+tank.ID+":tank" || r.ItemID != tank.ID || r.heldBy() != tank.ID {
		t.Fatalf("id/item: %+v", r)
	}
	if r.Path != quietItemPath(tank.ID, "tank") || r.Op != alarmOpAbove || r.Value != 0.5 {
		t.Fatalf("path/op: %+v", r)
	}
	if r.DwellSeconds != 60 || r.State != alarmStateWarn || !r.Enabled || r.Label != "Diesel tank Silent" {
		t.Fatalf("shape: %+v", r)
	}
	if !isQuietItemAlarmRuleID(r.ID) || isQuietItemAlarmRuleID("tank:"+tank.ID) {
		t.Fatal("only quiet: ids are quiet rules")
	}
	if _, ok := quietRuleByID(derivedAlarmRules(), r.ID); !ok {
		t.Fatal("derivedAlarmRules includes the quiet rule so the engine evaluates it")
	}
}

func TestQuietItemRuleForAnExtraSourceNamesItInTheTitle(t *testing.T) {
	store := quietRuleTest(t)
	heater, err := store.CreateEquipment(equipmentItem{
		Name: "Hot water heater", System: sourceSystem(sourceSwitch), Quantity: 1,
		Sources: sourcesMap("electrical.switches.hw", "environment.venus.7"),
	})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	rules := quietItemDerivedAlarmRules()
	if len(rules) != 2 {
		t.Fatalf("one per held source, got %+v", rules)
	}
	temp, ok := quietRuleByID(rules, "quiet:"+heater.ID+":temperature")
	if !ok || temp.Label != "Hot water heater Temperature Sensor Silent" {
		t.Fatalf("temperature rule: %+v", rules)
	}
	if own, ok := quietRuleByID(rules, "quiet:"+heater.ID+":switch"); !ok || own.Label != "Hot water heater Silent" {
		t.Fatalf("own rule: %+v", rules)
	}
}

func TestQuietItemRuleTitleForAnACMeter(t *testing.T) {
	if got := quietTitle("Generator", "ac"); got != "Generator AC Meter Silent" {
		t.Fatal(got)
	}
}

func TestQuietItemRuleRebuildsOnRename(t *testing.T) {
	store := quietRuleTest(t)
	tank := newQuietTank(t, store, "Diesel tank", "tanks.fuel.0")
	_ = quietItemDerivedAlarmRules()
	tank.Name = "Port diesel"
	if _, err := store.UpdateEquipment(tank.ID, tank); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	if r, ok := quietRuleByID(quietItemDerivedAlarmRules(), "quiet:"+tank.ID+":tank"); !ok || r.Label != "Port diesel Silent" {
		t.Fatalf("rename not picked up: %+v", r)
	}
}

func TestQuietItemRuleIsReusedWhileTheRefsAreTheSame(t *testing.T) {
	store := quietRuleTest(t)
	newQuietTank(t, store, "Diesel tank", "tanks.fuel.0")
	a, b := quietItemDerivedAlarmRules(), quietItemDerivedAlarmRules()
	if len(a) != 1 || len(b) != 1 || &a[0] != &b[0] {
		t.Fatal("the memo should hand back the same slice")
	}
}

func TestQuietItemRuleDropsWhenTheSourceIsClearedAndTheLiveAlarmGoes(t *testing.T) {
	store := quietRuleTest(t)
	tank := newQuietTank(t, store, "Diesel tank", "tanks.fuel.0")
	rules := quietItemDerivedAlarmRules()
	engine := newAlarmEngine()
	read := func(string) alarmSample { return alarmSample{Value: 1, Present: true, LastSeen: alarmNow} }
	engine.evaluate(rules, read, alarmNow)
	engine.evaluate(rules, read, alarmNow.Add(61*1e9))
	if len(engine.active()) != 1 {
		t.Fatalf("raised: %+v", engine.active())
	}
	tank.Sources = map[string]string{}
	if _, err := store.UpdateEquipment(tank.ID, tank); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	rules = quietItemDerivedAlarmRules()
	if len(rules) != 0 {
		t.Fatalf("the rule goes with the source: %+v", rules)
	}
	engine.evaluate(rules, read, alarmNow.Add(62*1e9))
	if len(engine.active()) != 0 {
		t.Fatalf("a rule that is gone leaves no live alarm, as with tanks: %+v", engine.active())
	}
}

func TestQuietItemRulesAreNeverChartedNorReviewed(t *testing.T) {
	if !isBuiltInAlarmCheck("quiet:abc:tank") {
		t.Fatal("quiet rules are built-in checks: no chart, no review")
	}
	rule := alarmRule{ID: "quiet:abc:tank", Path: quietItemPath("abc", "tank"), Label: "X Silent", Op: alarmOpAbove, Value: 0.5}
	if _, ok := alarmChartSpecFor(alarmEvent{Kind: alarmEventRaised, Rule: rule}, alarmNow); ok {
		t.Fatal("no chart")
	}
}

func TestQuietItemRulesAreHiddenFromTheDrawerList(t *testing.T) {
	store := quietRuleTest(t)
	tank := newQuietTank(t, store, "Diesel tank", "tanks.fuel.0")
	withTempAlarmRules(t)
	c, rec := newDashboardPagesRequest(t, http.MethodGet, "/api/alarm-rules", nil)
	if err := listAlarmRulesHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "quiet:") || strings.Contains(rec.Body.String(), tank.ID+":tank") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestQuietItemRulesAreHiddenFromMatesRuleList(t *testing.T) {
	env := alarmProposalEnv(t)
	newQuietTank(t, env.docs, "Diesel tank", "tanks.fuel.0")
	raw, _, err := env.deps.execute(context.Background(), "list_alarm_rules", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "quiet:") || strings.Contains(raw, "Diesel tank Silent") {
		t.Fatalf("Mate does not list quiet rules: %s", raw)
	}
}

func TestQuietItemRulesRefuseAnEditOverREST(t *testing.T) {
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		c, rec := newDashboardPagesRequest(t, method, "/api/alarm-rules/quiet:abc:tank", map[string]any{})
		c.SetParamNames("id")
		c.SetParamValues("quiet:abc:tank")
		var err error
		if method == http.MethodPut {
			err = updateAlarmRuleHandler(c)
		} else {
			err = deleteAlarmRuleHandler(c)
		}
		if err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "comes from the item's sources") {
			t.Fatalf("%s: %d %s", method, rec.Code, rec.Body.String())
		}
	}
}

func TestQuietItemRulesRefuseAnEditThroughMate(t *testing.T) {
	env := alarmProposalEnv(t)
	msg := proposeError(t, env.deps, `{"operations":[{"type":"alarm_rule","action":"update","id":"quiet:abc:tank","fields":{"enabled":false}}]}`)
	if !strings.Contains(msg, "comes from the item's sources") {
		t.Fatalf("refusal %q", msg)
	}
}

func TestQuietItemAlarmBodyIsTheMessageNotTheThreshold(t *testing.T) {
	rule := alarmRule{ID: "quiet:abc:tank", Path: quietItemPath("abc", "tank"), Label: "Diesel tank Silent", Op: alarmOpAbove, Value: 0.5, Enabled: true, State: alarmStateWarn}
	globalAnomalySlot.set(anomalyReading{
		Values: map[string]float64{rule.Path: 1}, Evidence: map[string]string{rule.Path: "Diesel tank has stopped sending."},
		ComputedAt: alarmNow,
	})
	t.Cleanup(func() { globalAnomalySlot.set(anomalyReading{}) })
	engine := newAlarmEngine()
	read := func(string) alarmSample { return alarmSample{Value: 1, Present: true, LastSeen: alarmNow} }
	engine.evaluate([]alarmRule{rule}, read, alarmNow)
	engine.evaluate([]alarmRule{rule}, read, alarmNow.Add(61*1e9))
	active := engine.active()
	if len(active) != 1 || active[0].Message != "Diesel tank has stopped sending." || active[0].Label != "Diesel tank Silent" {
		t.Fatalf("%+v", active)
	}
}

// A failed equipment read must not clear a live alarm: the rules held from the
// last good read keep the status, and nothing is raised a second time.
func TestAFailedEquipmentReadKeepsALiveAcknowledgedQuietAlarm(t *testing.T) {
	store := quietRuleTest(t)
	tank := newQuietTank(t, store, "Diesel tank", "tanks.fuel.0")
	rules := quietItemDerivedAlarmRules()
	engine := newAlarmEngine()
	read := func(string) alarmSample { return alarmSample{Value: 1, Present: true, LastSeen: alarmNow} }
	engine.evaluate(rules, read, alarmNow)
	engine.evaluate(rules, read, alarmNow.Add(61*time.Second))
	if !engine.acknowledge("quiet:"+tank.ID+":tank", alarmNow.Add(62*time.Second)) {
		t.Fatal("could not acknowledge")
	}
	_ = store.db.Close()
	invalidateSourceItems()
	rules = quietItemDerivedAlarmRules()
	events := engine.evaluate(rules, read, alarmNow.Add(63*time.Second))
	events = append(events, engine.evaluate(rules, read, alarmNow.Add(130*time.Second))...)
	for _, e := range events {
		if e.Kind == alarmEventRaised || e.Kind == alarmEventCleared {
			t.Fatalf("unexpected %s", e.Kind)
		}
	}
	active := engine.active()
	if len(active) != 1 || active[0].Phase != alarmPhaseAcknowledged {
		t.Fatalf("the acknowledged alarm holds: %+v", active)
	}
}

func TestAFailedEquipmentReadWithNoEarlierReadGivesNoQuietRules(t *testing.T) {
	store := quietRuleTest(t)
	quietRuleMemo.mu.Lock()
	quietRuleMemo.valid, quietRuleMemo.refs, quietRuleMemo.rules = false, nil, nil
	quietRuleMemo.mu.Unlock()
	_ = store.db.Close()
	invalidateSourceItems()
	if rules := quietItemDerivedAlarmRules(); len(rules) != 0 {
		t.Fatalf("%+v", rules)
	}
}

func TestAnItemWithAnUnrecognisedSourceGetsNoQuietRuleAndNoValue(t *testing.T) {
	ref := equipmentRef{ID: "odd", Name: "Odd", Source: "nonsense.path"} // Group is ""
	got := judgeQuietItems(quietInput([]equipmentRef{ref}, []string{"x"}, map[string][]string{"nonsense.path": {"x"}}), quietTestNow)
	if len(got) != 0 {
		t.Fatalf("no verdict: %+v", got)
	}
}

func quietSlotRule(path string) alarmRule {
	return alarmRule{ID: "quiet:abc:tank", Path: path, Label: "Diesel tank Silent", Op: alarmOpAbove, Value: 0.5, Enabled: true, State: alarmStateWarn, ItemID: "abc"}
}

func setQuietSlot(t *testing.T, path, body string, sensors []sensorHealthEntry, at time.Time) {
	t.Helper()
	globalAnomalySlot.set(anomalyReading{
		Values: map[string]float64{path: 1}, Evidence: map[string]string{path: body},
		Sensors: map[string][]sensorHealthEntry{path: sensors}, ComputedAt: at,
	})
	t.Cleanup(func() { globalAnomalySlot.set(anomalyReading{}) })
}

// The card's words follow the evidence while the alarm is live: when the source
// goes from partly to wholly silent, the message changes and an event says so.
func TestQuietItemAlarmMessageFollowsTheEvidenceWhileLive(t *testing.T) {
	rule := quietSlotRule(quietItemPath("abc", "tank"))
	setQuietSlot(t, rule.Path, "Some of Diesel tank's readings have stopped.", nil, alarmNow.Add(61*time.Second))
	engine := newAlarmEngine()
	read := func(string) alarmSample { return alarmSample{Value: 1, Present: true, LastSeen: alarmNow} }
	engine.evaluate([]alarmRule{rule}, read, alarmNow)
	engine.evaluate([]alarmRule{rule}, read, alarmNow.Add(61*time.Second))
	setQuietSlot(t, rule.Path, "Some of Diesel tank's readings have stopped.", nil, alarmNow.Add(62*time.Second))
	if got := engine.active()[0].Message; got != "Some of Diesel tank's readings have stopped." {
		t.Fatalf("raise message %q", got)
	}
	// An unchanged tick says nothing.
	if events := engine.evaluate([]alarmRule{rule}, read, alarmNow.Add(62*time.Second)); len(events) != 0 {
		t.Fatalf("no change, no event: %+v", events)
	}
	setQuietSlot(t, rule.Path, "Diesel tank has stopped sending.", nil, alarmNow.Add(63*time.Second))
	events := engine.evaluate([]alarmRule{rule}, read, alarmNow.Add(63*time.Second))
	if len(events) != 1 || events[0].Kind != alarmEventChanged {
		t.Fatalf("want one changed event: %+v", events)
	}
	if got := engine.active()[0].Message; got != "Diesel tank has stopped sending." {
		t.Fatalf("live message %q", got)
	}
}

// The shared card's per-device Ignore moves to the item alarm: the alarm carries
// the silent device's sensor entry, at raise and live.
func TestQuietItemAlarmCarriesTheSilentDevicesSensorEntry(t *testing.T) {
	rule := quietSlotRule(quietItemPath("abc", "tank"))
	entry := sensorHealthEntry{Identifier: "n2k.tank.1", Name: "Fuel sender", Label: "Fuel sender", Text: "Fuel sender has stopped sending"}
	setQuietSlot(t, rule.Path, "Diesel tank has stopped sending.", []sensorHealthEntry{entry}, alarmNow.Add(61*time.Second))
	engine := newAlarmEngine()
	read := func(string) alarmSample { return alarmSample{Value: 1, Present: true, LastSeen: alarmNow} }
	engine.evaluate([]alarmRule{rule}, read, alarmNow)
	engine.evaluate([]alarmRule{rule}, read, alarmNow.Add(61*time.Second))
	active := engine.active()
	if len(active) != 1 || len(active[0].Sensors) != 1 || active[0].Sensors[0].Identifier != "n2k.tank.1" {
		t.Fatalf("at raise: %+v", active)
	}
	live := withLiveSensorEvidence(active, alarmNow.Add(61*time.Second))
	if len(live[0].LiveSensors) != 1 || live[0].LiveSensors[0].Identifier != "n2k.tank.1" {
		t.Fatalf("live: %+v", live[0].LiveSensors)
	}
}
