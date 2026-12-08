package main

import (
	"database/sql"
	"fmt"
	"testing"
	"time"
)

// holdersTest opens the record store with no rules and no items.
func holdersTest(t *testing.T) {
	t.Helper()
	t.Setenv("SETTINGS_FILE", writeTestSettings(t, "127.0.0.1", 3000))
	vesselFixtureStore(t)
	withTempAlarmRules(t)
	invalidateSourceItems()
}

func vesselRuleOn(t *testing.T, path string) alarmRule {
	t.Helper()
	r := validRule()
	r.ItemID, r.Reading, r.Path = alarmVesselItemID, path, ""
	created, err := createAlarmRule(r)
	if err != nil {
		t.Fatalf("create the vessel rule on %s: %v", path, err)
	}
	return created
}

func mustGetRule(t *testing.T, id string) alarmRule {
	t.Helper()
	r, ok := getAlarmRule(id)
	if !ok {
		t.Fatalf("rule %s is gone", id)
	}
	return r
}

func TestAnItemClaimsTheVesselsRulesOnItsSource(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	other := vesselRuleOn(t, "tanks.fuel.9.currentLevel")

	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)

	got := mustGetRule(t, rule.ID)
	if got.ItemID != tank || got.SourceGroup != string(sourceTank) || got.Reading != "currentLevel" {
		t.Fatalf("the rule should belong to the tank now: %+v", got)
	}
	if got.Path != "tanks.fuel.2.currentLevel" || got.ItemName != "Fuel starboard" {
		t.Fatalf("the path is resolved, not stored: path %q name %q", got.Path, got.ItemName)
	}
	if o := mustGetRule(t, other.ID); o.ItemID != alarmVesselItemID || o.Path != "tanks.fuel.9.currentLevel" {
		t.Fatalf("a rule on another source stays with the Vessel: %+v", o)
	}
}

func TestDeletingAnItemReleasesItsRulesToTheVessel(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)

	if _, err := globalDocumentStore.DeleteEquipment(tank, false); err != nil {
		t.Fatal(err)
	}
	got := mustGetRule(t, rule.ID)
	if got.ItemID != alarmVesselItemID || got.SourceGroup != "" || got.Reading != "tanks.fuel.2.currentLevel" || got.Path != "tanks.fuel.2.currentLevel" {
		t.Fatalf("the rule should be back on the Vessel with its full path: %+v", got)
	}
}

func TestDeletingAnItemWithNoSourceDeletesItsRules(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	giver := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	taker, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Spare"})
	if err != nil {
		t.Fatal(err)
	}
	taker.Sources = oneSource("tanks.fuel.2")
	if _, err := globalDocumentStore.UpdateEquipmentTakingSource(taker.ID, taker, giver, "move"); err != nil {
		t.Fatal(err)
	}

	if _, err := globalDocumentStore.DeleteEquipment(giver, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := getAlarmRule(rule.ID); ok {
		t.Fatal("a rule whose item is deleted with no source has nowhere to go and is deleted")
	}
}

func TestADeleteReloadsTheRuleCache(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	if mustGetRule(t, rule.ID).ItemID != tank {
		t.Fatal("not claimed")
	}
	if _, err := globalDocumentStore.DeleteEquipment(tank, false); err != nil {
		t.Fatal(err)
	}
	// No manual refresh: the store write reloaded the copy the engine reads.
	if mustGetRule(t, rule.ID).ItemID != alarmVesselItemID {
		t.Fatal("the engine's copy still has the rule on a deleted item")
	}
}

func TestARePointWithinTheGroupKeepsTheRules(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)

	item, _ := globalDocumentStore.GetEquipment(tank)
	item.Sources = oneSource("tanks.fuel.7")
	if _, err := globalDocumentStore.UpdateEquipment(tank, item); err != nil {
		t.Fatal(err)
	}
	got := mustGetRule(t, rule.ID)
	if got.ItemID != tank || got.Path != "tanks.fuel.7.currentLevel" {
		t.Fatalf("the rule follows the item to its new source: %+v", got)
	}
}

func TestAChangeOfGroupReleasesTheRulesToTheVessel(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)

	item, _ := globalDocumentStore.GetEquipment(tank)
	item.Sources = oneSource("electrical.batteries.5")
	if _, err := globalDocumentStore.UpdateEquipment(tank, item); err != nil {
		t.Fatal(err)
	}
	got := mustGetRule(t, rule.ID)
	if got.ItemID != alarmVesselItemID || got.Path != "tanks.fuel.2.currentLevel" {
		t.Fatalf("a different group releases the rule with the path it had: %+v", got)
	}
}

func TestClearingAnItemsSourceReleasesItsRules(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	item, _ := globalDocumentStore.GetEquipment(tank)
	item.Sources = oneSource("")
	if _, err := globalDocumentStore.UpdateEquipment(tank, item); err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, rule.ID); got.ItemID != alarmVesselItemID || got.Path != "tanks.fuel.2.currentLevel" {
		t.Fatalf("the source returns to the Vessel with its rules: %+v", got)
	}
}

func TestAnUpdateClaimsTheNewSourcesRules(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.7.currentLevel")
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	item, _ := globalDocumentStore.GetEquipment(tank)
	item.Sources = oneSource("tanks.fuel.7")
	if _, err := globalDocumentStore.UpdateEquipment(tank, item); err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, rule.ID); got.ItemID != tank {
		t.Fatalf("the rule on the source the item moved onto should be claimed: %+v", got)
	}
}

// Only a path under a source an item can own is claimed: depth, wind and the
// like have no item, so they stay with the Vessel whatever is created.
func TestRulesOnPathsNoItemCanOwnStayWithTheVessel(t *testing.T) {
	holdersTest(t)
	depth := vesselRuleOn(t, "environment.depth.belowTransducer")
	newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	engine, _ := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Port engine", Sources: oneSource("propulsion.port")})
	if _, err := globalDocumentStore.DeleteEquipment(engine.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, depth.ID); got.ItemID != alarmVesselItemID || got.Path != "environment.depth.belowTransducer" {
		t.Fatalf("the depth rule never moves: %+v", got)
	}
}

// A switch's id holds dots, so its state leaf is split off by name: a rule on
// .state belongs to the switch, a rule on .current has no source to belong to.
func TestASwitchStateRuleIsClaimedAndCurrentIsNot(t *testing.T) {
	holdersTest(t)
	state := vesselRuleOn(t, "electrical.switches.bank.1.3.state")
	current := vesselRuleOn(t, "electrical.switches.bank.1.3.current")
	sw, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Bilge pump", Sources: oneSource("electrical.switches.bank.1.3")})
	if err != nil {
		t.Fatal(err)
	}
	got := mustGetRule(t, state.ID)
	if got.ItemID != sw.ID || got.Reading != "state" || got.Path != "electrical.switches.bank.1.3.state" {
		t.Fatalf("the state rule should belong to the switch: %+v", got)
	}
	if c := mustGetRule(t, current.ID); c.ItemID != alarmVesselItemID {
		t.Fatalf("a path that is not under a source stays with the Vessel: %+v", c)
	}
}

func TestAnItemRuleResolvesThroughTheItemsCurrentSource(t *testing.T) {
	holdersTest(t)
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	r := validRule()
	r.ItemID, r.Reading, r.Path = tank, "currentLevel", ""
	created, err := createAlarmRule(r)
	if err != nil {
		t.Fatal(err)
	}
	if created.SourceGroup != string(sourceTank) {
		t.Fatalf("the group is taken from the item: %q", created.SourceGroup)
	}
	if got := mustGetRule(t, created.ID); got.Path != "tanks.fuel.2.currentLevel" {
		t.Fatalf("got %q", got.Path)
	}
}

func TestARuleCannotWatchAnItemThatIsGone(t *testing.T) {
	holdersTest(t)
	r := validRule()
	r.ItemID, r.SourceGroup, r.Reading, r.Path = "no-such-item", string(sourceTank), "currentLevel", ""
	if _, err := createAlarmRule(r); err == nil {
		t.Fatal("a rule on an item that does not exist must be refused")
	}
}

func TestOneOrphanRuleDoesNotBlockTheReload(t *testing.T) {
	holdersTest(t)
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	r := validRule()
	r.ItemID, r.Reading, r.Path = tank, "currentLevel", ""
	orphan, err := createAlarmRule(r)
	if err != nil {
		t.Fatal(err)
	}
	healthy := vesselRuleOn(t, "environment.depth.belowTransducer")
	// An item removed behind the rules' back, as a restore or a hand edit would.
	if _, err := globalDocumentStore.db.Exec(`DELETE FROM equipment WHERE id = ?`, tank); err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	if err := loadAlarmRules(); err != nil {
		t.Fatalf("one orphan must not stop the other rules loading: %v", err)
	}
	if h := mustGetRule(t, healthy.ID); h.Path != "environment.depth.belowTransducer" {
		t.Fatalf("the other rule loads as it was: %+v", h)
	}
	got := mustGetRule(t, orphan.ID)
	if got.ItemID != tank || got.Path != "" {
		t.Fatalf("the orphan watches nothing and is never re-pointed: %+v", got)
	}
}

func TestAVesselRuleOnAnItemsPathIsRefused(t *testing.T) {
	holdersTest(t)
	newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	r := validRule()
	r.ItemID, r.Reading, r.Path = alarmVesselItemID, "tanks.fuel.2.currentLevel", ""
	if _, err := createAlarmRule(r); err == nil {
		t.Fatal("the Vessel does not hold a source an item owns: choose the item")
	}
}

func TestARoleRuleFollowsTheItemTheRoleNames(t *testing.T) {
	holdersTest(t)
	bank, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Lithium bank", Sources: oneSource("electrical.batteries.512")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	settingsPath := getEnv("SETTINGS_FILE", "")
	if code, body := postSettings(t, settingsPath, func(p *settingsPayload) { p.Roles = &vesselRoles{HouseBank: bank.ID} }); code != 200 {
		t.Fatalf("got %d %v", code, body)
	}
	r := validRule()
	r.ItemID, r.Path, r.Reading, r.Role = "", "", "capacity.stateOfCharge", "house_bank"
	created, err := createAlarmRule(r)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustGetRule(t, created.ID); got.Path != "electrical.batteries.512.capacity.stateOfCharge" {
		t.Fatalf("got %q", got.Path)
	}
	// An item's claim never takes a role rule: it follows the role, not the item.
	other, _ := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Other bank", Sources: oneSource("electrical.batteries.3")})
	if code, _ := postSettings(t, settingsPath, func(p *settingsPayload) { p.Roles = &vesselRoles{HouseBank: other.ID} }); code != 200 {
		t.Fatal("roles save refused")
	}
	if got := mustGetRule(t, created.ID); got.Path != "electrical.batteries.3.capacity.stateOfCharge" {
		t.Fatalf("choosing another bank moves the rule: %q", got.Path)
	}
}

// staleVesselRuleOnAnItemsPath is a rule a restore or an old version left with
// the Vessel on a path an item now owns.
func staleVesselRuleOnAnItemsPath(t *testing.T) (alarmRule, string) {
	t.Helper()
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	r := validRule()
	r.ItemID, r.SourceGroup, r.Reading, r.Path = alarmVesselItemID, "", "tanks.fuel.2.currentLevel", ""
	r.ID, r.CreatedAt, r.UpdatedAt = "stale-vessel-rule", time.Now(), time.Now()
	err := globalDocumentStore.writeAlarmRules(testTxOp, func(tx *sql.Tx, _ time.Time) error {
		return insertAlarmRuleTx(tx, r)
	})
	if err != nil {
		t.Fatal(err)
	}
	return mustGetRule(t, r.ID), tank
}

func TestAnOldVesselRuleOnAnItemsPathCanStillBeSwitchedOffAndEdited(t *testing.T) {
	holdersTest(t)
	rule, _ := staleVesselRuleOnAnItemsPath(t)

	rule.Enabled = false
	if _, err := updateAlarmRule(rule.ID, rule); err != nil {
		t.Fatalf("switching it off must work: %v", err)
	}
	rule.Value = 0.4
	rule.Label = "Fuel low (renamed)"
	got, err := updateAlarmRule(rule.ID, rule)
	if err != nil || got.Value != 0.4 || got.Label != "Fuel low (renamed)" {
		t.Fatalf("a threshold change and a rename must work: %+v %v", got, err)
	}
	if got.ItemID != alarmVesselItemID {
		t.Fatalf("it stays with the Vessel: %+v", got)
	}
}

func TestAnOldVesselRuleCannotBeRePointedOntoAnotherOwnedPath(t *testing.T) {
	holdersTest(t)
	rule, _ := staleVesselRuleOnAnItemsPath(t)
	newTankItem(t, "Fuel port", "tanks.fuel.1", 0, 0, false)
	rule.Reading = "tanks.fuel.1.currentLevel"
	if _, err := updateAlarmRule(rule.ID, rule); err == nil {
		t.Fatal("a changed target is checked again, so the Vessel cannot take an owned path")
	}
}

func TestAnEnabledRuleCannotBeRePointedAtASourcelessItem(t *testing.T) {
	holdersTest(t)
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	bare, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Spare tank"})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	r := validRule()
	r.ItemID, r.Reading, r.Path = tank, "currentLevel", ""
	created, err := createAlarmRule(r)
	if err != nil {
		t.Fatal(err)
	}
	created.ItemID, created.SourceGroup = bare.ID, string(sourceTank)
	if _, err := updateAlarmRule(created.ID, created); err == nil {
		t.Fatal("an enabled rule must not be re-pointed at an item with no source")
	}
	created.ItemID, created.Enabled = "", false
	created.Role, created.Reading = "house_bank", "capacity.stateOfCharge"
	created.SourceGroup = ""
	if _, err := updateAlarmRule(created.ID, created); err != nil {
		// a disabled rule may still be saved before the role is chosen
		t.Fatalf("a switched-off rule may be re-pointed: %v", err)
	}
}

func TestAnEnabledRuleCannotBeRePointedAtAnUnchosenRole(t *testing.T) {
	holdersTest(t)
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	r := validRule()
	r.ItemID, r.Reading, r.Path = tank, "currentLevel", ""
	created, err := createAlarmRule(r)
	if err != nil {
		t.Fatal(err)
	}
	created.ItemID, created.SourceGroup = "", ""
	created.Role, created.Reading = "house_bank", "capacity.stateOfCharge"
	if _, err := updateAlarmRule(created.ID, created); err == nil {
		t.Fatal("an enabled rule must not be re-pointed at a role nobody has chosen")
	}
}

func TestMateCanSwitchOffAnOldVesselRuleOnAnItemsPath(t *testing.T) {
	env := alarmProposalEnv(t)
	t.Setenv("SETTINGS_FILE", writeTestSettings(t, "127.0.0.1", 3000))
	env.equipment(t, equipmentItem{Name: "Fuel starboard", Sources: oneSource("tanks.fuel.2")})
	invalidateSourceItems()
	seed := seedBuiltInRule(t, alarmRule{Enabled: true, ItemID: alarmVesselItemID, Reading: "tanks.fuel.2.currentLevel", Label: "Fuel low", Op: alarmOpBelow, Value: 0.2, DwellSeconds: 30, State: alarmStateWarn})
	env.advance()
	p := env.propose(t, fmt.Sprintf(`{"operations":[{"type":"alarm_rule","action":"update","id":%q,"fields":{"enabled":false}}]}`, seed.ID))
	env.advance()
	if _, err := env.apply(p.ID); err != nil {
		t.Fatalf("Mate must be able to switch it off: %v", err)
	}
	if got := mustGetRule(t, seed.ID); got.Enabled {
		t.Fatalf("still on: %+v", got)
	}
}
