package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
)

// Review fixes for PR 4c.

func TestRetargetingARuleToAGroupTheItemDoesNotHoldIsRefused(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: oneSource(acGen)})
	rule := itemRuleOn(t, gen.ID, "generator", "state")

	rule.SourceGroup = "ac"
	if _, err := updateAlarmRule(rule.ID, rule); err == nil {
		t.Fatal("changing only the source group to one the item does not hold must be refused")
	}
	if got := mustGetRule(t, rule.ID); got.SourceGroup != "generator" {
		t.Fatalf("the rule is untouched: %+v", got)
	}
}

func TestADisabledRuleWithAnUnknownGroupIsRefused(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: oneSource(acGen)})
	rule := itemRuleOn(t, gen.ID, "generator", "state")

	rule.Enabled, rule.SourceGroup = false, "bogus"
	if _, err := updateAlarmRule(rule.ID, rule); err == nil {
		t.Fatal("an unknown group is refused even on a disabled rule")
	}
	// The check itself refuses it too, whatever called it.
	r := validRule()
	r.ItemID, r.SourceGroup, r.Reading, r.Enabled = gen.ID, "bogus", "state", false
	if err := checkAlarmRuleTarget(store.db, &r, nil); err == nil {
		t.Fatal("checkAlarmRuleTarget must refuse an unknown group")
	}
}

func TestAnUnchangedRuleOnAnACMeterTheItemLostCanStillBeEdited(t *testing.T) {
	holdersTest(t)
	store := globalDocumentStore
	gen := mustCreate(t, store, equipmentItem{Name: "Genset", Sources: sourcesMap(acGen, acMeter0)})
	rule := itemRuleOn(t, gen.ID, "ac", "phase.A.realPower")
	gen.Sources = oneSource(acGen)
	if _, err := store.UpdateEquipment(gen.ID, gen); err != nil {
		t.Fatal(err)
	}
	// Clearing the meter released the rule to the Vessel; put one back on the item
	// the way an older save would have left it: still on the item, watching nothing.
	spare := mustCreate(t, store, equipmentItem{Name: "Spare"})
	spare.Sources = oneSource(acMeter0)
	if _, err := store.UpdateEquipment(spare.ID, spare); err != nil {
		t.Fatal(err)
	}
	orphan := itemRuleOn(t, spare.ID, "ac", "phase.A.realPower")
	spare.Sources = map[string]string{}
	if _, err := store.UpdateEquipment(spare.ID, spare); err != nil {
		t.Fatal(err)
	}
	_ = rule
	// The rule went back to the Vessel when the meter left. Build the orphan by hand.
	_, err := store.db.Exec(`UPDATE alarm_rules SET item_id = ?, source_group = 'ac', path = 'phase.A.realPower' WHERE id = ?`, gen.ID, orphan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := loadAlarmRules(); err != nil {
		t.Fatal(err)
	}
	edit := mustGetRule(t, orphan.ID)
	edit.Value = 0.4
	edit.Label = "Renamed"
	if got, err := updateAlarmRule(edit.ID, edit); err != nil || got.Value != 0.4 {
		t.Fatalf("an unchanged rule on a group the item no longer holds can still be edited: %+v %v", got, err)
	}
}

func TestAnACOnlyItemPinsTheUnitAndMatchesTheVesselRule(t *testing.T) {
	env := alarmProposalEnv(t)
	t.Setenv("SETTINGS_FILE", writeTestSettings(t, "127.0.0.1", 3000))
	prev := alarmRuleUnitFor
	alarmRuleUnitFor = func(path string) string {
		if path == "electrical.ac.0.phase.A.realPower" {
			return "W"
		}
		return prev(path)
	}
	t.Cleanup(func() { alarmRuleUnitFor = prev })
	meter := env.equipment(t, equipmentItem{Name: "Shore meter", Sources: oneSource(acMeter0)})
	invalidateSourceItems()

	tx, err := globalDocumentStore.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	pinned, err := pinAlarmRuleUnit(tx, changeOp{Type: "alarm_rule", Action: changeCreate, Fields: map[string]any{
		"item_id": meter.ID, "reading": "phase.A.realPower", "value": 1000.0,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if pinned["unit"] != "W" {
		t.Fatalf("an AC-only item pins the unit of its meter: %v", pinned)
	}

	vesselRule := alarmRule{ItemID: alarmVesselItemID, Reading: "electrical.ac.0.phase.A.realPower"}
	itemRule := alarmRule{ItemID: meter.ID, Reading: "phase.A.realPower"}
	if !sameAlarmTarget(tx, vesselRule, itemRule) {
		t.Fatal("a Vessel rule on the meter is the same check as the item's rule with no group named")
	}
}

func TestTheOldGeneratorACLogLineIsLeftOutForNone(t *testing.T) {
	legacyGeneratorACLog.mu.Lock()
	legacyGeneratorACLog.seen = map[string]bool{}
	legacyGeneratorACLog.mu.Unlock()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	noteLegacyGeneratorAC("none")
	if buf.Len() != 0 {
		t.Fatalf("none means the boat has no generator meter: there is nothing to assign, got %q", buf.String())
	}
	noteLegacyGeneratorAC("5")
	if !strings.Contains(buf.String(), "generator_ac_instance (5)") {
		t.Fatalf("a real value is still named: %q", buf.String())
	}
}

func TestTheOldVesselBlocksGeneratorACIsLogged(t *testing.T) {
	legacyGeneratorACLog.mu.Lock()
	legacyGeneratorACLog.seen = map[string]bool{}
	legacyGeneratorACLog.mu.Unlock()
	f := newConvertFixture(t)
	withTempAlarmRules(t)
	logs := captureLog(t)

	if err := convertLegacyVessel(f.path, f.store); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "generator_ac_instance (5)") {
		t.Fatalf("the conversion names the value it drops: %q", logs.String())
	}
}
