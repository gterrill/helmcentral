package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Mate sets an equipment item's sources through a changeset. It runs the same
// checks as saving the item page, and one more: a source it sets must be one
// the boat reports or Helmcentral has seen, never a guess.

const (
	mateTankSource   = "tanks.blackWater.1"
	mateSwitchSource = "electrical.switches.czone.macerator-pump-port"
)

// mateSourcesRig is a proposal env with the generic profiles, settings, and a
// boat that reports one black water tank and two switches.
type mateSourcesRig struct {
	*proposalEnv
	settings string
	tank     equipmentItem
}

func newMateSourcesRig(t *testing.T) *mateSourcesRig {
	t.Helper()
	env := newProposalEnv(t)
	useBoatDay(t, "2026-09-30")
	if err := seedGenericProfiles(env.docs.db); err != nil {
		t.Fatal(err)
	}
	newTestProfileStore(t)
	loadEngineProfiles()
	r := &mateSourcesRig{proposalEnv: env, settings: writeTestSettings(t, "127.0.0.1", 3000)}
	t.Setenv("SETTINGS_FILE", r.settings)
	withGlobalSnapshot(t, snapshotWithSelfValues(map[string]any{
		"tanks.blackWater.1.currentLevel":                  0.4,
		mateSwitchSource + ".state":                        0.0,
		"electrical.switches.gx.gxInternalRelay1.state":    0.0,
		"electrical.switches.gx.gxInternalRelay2.state":    0.0,
		"electrical.switches.czone.unwritable-light.state": 0.0,
	}))
	prev := hotWaterRelayCheck
	hotWaterRelayCheck = func(string) (bool, error) { return true, nil }
	t.Cleanup(func() { hotWaterRelayCheck = prev })
	invalidateSourceItems()
	invalidateEquipmentRefs()
	t.Cleanup(func() { invalidateSourceItems(); invalidateEquipmentRefs() })
	r.tank = env.equipment(t, equipmentItem{Name: "Black water", ProfileID: genericProfileID(profileKindTank), Sources: oneSource("tanks.blackWater.0")})
	invalidateSourceItems()
	invalidateEquipmentRefs()
	return r
}

func (r *mateSourcesRig) pump(t *testing.T, sources map[string]string) equipmentItem {
	t.Helper()
	partOf := r.tank.ID
	return r.equipment(t, equipmentItem{Name: "Macerator", ProfileID: genericProfileID(profileKindPump), PartOf: &partOf, Sources: sources})
}

func TestMateCreatesAPumpWithItsSwitch(t *testing.T) {
	r := newMateSourcesRig(t)
	args := fmt.Sprintf(`{"operations":[{"type":"equipment","action":"create","fields":{"name":"Macerator","profile_id":"generic.pump","part_of":%q,"sources":{"switch":%q}}}]}`, r.tank.ID, mateSwitchSource)
	r.applyOK(t, args)

	items, err := r.docs.ListEquipment(equipmentFilter{Query: "Macerator"})
	if err != nil || len(items) != 1 {
		t.Fatalf("items %v, err %v", items, err)
	}
	if got := sourceOf(items[0], sourceSwitch); got != mateSwitchSource {
		t.Fatalf("the pump's switch is %q", got)
	}
	cfgs, err := loadPumpConfigs(r.settings)
	if err != nil || len(cfgs) != 1 {
		t.Fatalf("the pump controller sees %d pumps right after the apply, err %v", len(cfgs), err)
	}
}

func TestMateGivesAnItemItsSwitchByUpdateAndThePumpIsControllable(t *testing.T) {
	r := newMateSourcesRig(t)
	pump := r.pump(t, nil)
	if cfgs, _ := loadPumpConfigs(r.settings); len(cfgs) != 0 {
		t.Fatalf("a pump with no switch is not controllable yet, got %d", len(cfgs))
	}
	r.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q}}}]}`, pump.ID, mateSwitchSource))

	got, _ := r.docs.GetEquipment(pump.ID)
	if sourceOf(got, sourceSwitch) != mateSwitchSource {
		t.Fatalf("sources %v", got.Sources)
	}
	if cfgs, err := loadPumpConfigs(r.settings); err != nil || len(cfgs) != 1 {
		t.Fatalf("loadPumpConfigs right after Mate's update: %d, %v", len(cfgs), err)
	}
}

func TestMateUpdateThatLeavesSourcesOutKeepsThem(t *testing.T) {
	r := newMateSourcesRig(t)
	pump := r.pump(t, oneSource(mateSwitchSource))
	r.advance()
	r.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"notes":"emptied weekly"}}]}`, pump.ID))
	got, _ := r.docs.GetEquipment(pump.ID)
	if sourceOf(got, sourceSwitch) != mateSwitchSource || got.Notes != "emptied weekly" {
		t.Fatalf("got %+v", got)
	}
}

func TestMateSourceHeldByAnotherItemIsRefusedNamingIt(t *testing.T) {
	r := newMateSourcesRig(t)
	r.equipment(t, equipmentItem{Name: "Cabin light", Sources: oneSource(mateSwitchSource)})
	pump := r.pump(t, nil)
	msg := proposeError(t, r.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q}}}]}`, pump.ID, mateSwitchSource))
	for _, want := range []string{"sources", mateSwitchSource, `"Cabin light"`, "move it on that item's page"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the refusal %q lacks %q", msg, want)
		}
	}
	if got, _ := r.docs.GetEquipment(pump.ID); len(got.Sources) != 0 {
		t.Fatalf("a refusal wrote %v", got.Sources)
	}
}

func TestMateGuessedSourceIsRefused(t *testing.T) {
	r := newMateSourcesRig(t)
	pump := r.pump(t, nil)
	for _, source := range []string{"electrical.switches.czone.invented-pump", "tanks.blackWater.9"} {
		group, _, _ := parseSource(source)
		msg := proposeError(t, r.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{%q:%q}}}]}`, pump.ID, string(group), source))
		if !strings.Contains(msg, "sources") || !strings.Contains(msg, source) || !strings.Contains(msg, "isn't reported") {
			t.Errorf("%s: refusal %q", source, msg)
		}
	}
}

func TestMateSourceTheBoatReportsIsAcceptedInADiscoveryGroup(t *testing.T) {
	r := newMateSourcesRig(t)
	tank := r.equipment(t, equipmentItem{Name: "Black water 2", ProfileID: genericProfileID(profileKindTank)})
	r.advance()
	r.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"tank":%q}}}]}`, tank.ID, mateTankSource))
	if got, _ := r.docs.GetEquipment(tank.ID); sourceOf(got, sourceTank) != mateTankSource {
		t.Fatalf("sources %v", got.Sources)
	}
}

func TestMateSwitchThatTakesNoCommandsIsAccepted(t *testing.T) {
	r := newMateSourcesRig(t)
	hotWaterRelayCheck = func(string) (bool, error) { return false, nil }
	pump := r.pump(t, nil)
	r.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":"electrical.switches.czone.unwritable-light"}}}]}`, pump.ID))
	if got, _ := r.docs.GetEquipment(pump.ID); sourceOf(got, sourceSwitch) != "electrical.switches.czone.unwritable-light" {
		t.Fatalf("sources %v", got.Sources)
	}
}

func TestMateSourceWithNoSignalKDataIsRefusedSayingSo(t *testing.T) {
	r := newMateSourcesRig(t)
	pump := r.pump(t, nil)
	withGlobalSnapshot(t, newSignalKSnapshot())
	msg := proposeError(t, r.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q}}}]}`, pump.ID, mateSwitchSource))
	if !strings.Contains(msg, "no SignalK data") {
		t.Fatalf("refusal %q", msg)
	}
}

func TestMateChangingTheHeatersSwitchTakesAnAdmin(t *testing.T) {
	r := newMateSourcesRig(t)
	heater := r.equipment(t, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	seedHeaterRole(t, heater.ID)
	p := r.propose(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q}}}]}`, heater.ID, hwSwitchSource2))

	code, body := applyProposalAs(t, roleReadwrite, p.ID)
	if code != http.StatusForbidden || !strings.Contains(body, "only an admin can change or remove it") {
		t.Fatalf("a write user: %d %s", code, body)
	}
	if got, _ := r.docs.GetEquipment(heater.ID); sourceOf(got, sourceSwitch) != hwSwitchSource {
		t.Fatalf("the heater's switch changed anyway: %v", got.Sources)
	}
	if got, _ := r.asst.GetProposal(p.ID); got.Status != assistantProposalPending {
		t.Fatalf("a refusal leaves the proposal pending, got %q", got.Status)
	}
	if code, body = applyProposalAs(t, roleAdmin, p.ID); code != http.StatusOK {
		t.Fatalf("an admin: %d %s", code, body)
	}
	if got, _ := r.docs.GetEquipment(heater.ID); sourceOf(got, sourceSwitch) != hwSwitchSource2 {
		t.Fatalf("the admin's apply did not change it: %v", got.Sources)
	}
}

func TestMateHeaterSwitchMustTakeCommands(t *testing.T) {
	r := newMateSourcesRig(t)
	heater := r.equipment(t, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	seedHeaterRole(t, heater.ID)
	hotWaterRelayCheck = func(string) (bool, error) { return false, nil }
	// The heater's switch is judged only when the changeset is applied, not
	// while SQLite holds its write transaction at propose.
	p := r.propose(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q}}}]}`, heater.ID, hwSwitchSource2))
	code, body := applyProposalAs(t, roleAdmin, p.ID)
	if code != http.StatusBadRequest || !strings.Contains(body, "doesn't accept commands") {
		t.Fatalf("an admin applying a switch that takes no commands: %d %s", code, body)
	}
	if got, _ := r.docs.GetEquipment(heater.ID); sourceOf(got, sourceSwitch) != hwSwitchSource {
		t.Fatalf("the heater's switch changed anyway: %v", got.Sources)
	}
}

func TestMateHeaterProposalDoesNotAskSignalKWhileProposing(t *testing.T) {
	r := newMateSourcesRig(t)
	heater := r.equipment(t, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	seedHeaterRole(t, heater.ID)
	asked := false
	hotWaterRelayCheck = func(string) (bool, error) { asked = true; return true, nil }
	r.propose(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q}}}]}`, heater.ID, hwSwitchSource2))
	if asked {
		t.Fatal("SignalK was asked inside the changeset transaction")
	}
}

func TestMateMalformedSourcesOnTheHeaterItemFailPlainly(t *testing.T) {
	r := newMateSourcesRig(t)
	heater := r.equipment(t, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	seedHeaterRole(t, heater.ID)
	// Mate's own tool refuses this at propose; a stored proposal can still hold it.
	good := runPropose(t, r.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q}}}]}`, heater.ID, hwSwitchSource2))
	bad := assistantProposal{ID: "bad-sources", Status: assistantProposalPending, Ops: []changeOp{{Type: recordTypeEquipment, Action: changeUpdate, ID: heater.ID, BaseVersion: good.Ops[0].BaseVersion, Fields: map[string]any{"sources": map[string]any{"switch": 5.0}}}}}
	msg := r.saveOnMessage(t, "Here is the change. Tap Apply.", bad)
	if len(msg.Proposals) != 1 {
		t.Fatalf("saved %d proposals", len(msg.Proposals))
	}
	code, body := applyProposalAs(t, roleReadwrite, msg.Proposals[0].ID)
	if code == http.StatusForbidden || !strings.Contains(body, "sources") {
		t.Fatalf("a write user applying malformed sources should get the validation error, got %d %s", code, body)
	}
}

func TestMateWronglyKeyedSourcesOnTheHeaterItemGetTheFormatError(t *testing.T) {
	r := newMateSourcesRig(t)
	heater := r.equipment(t, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	seedHeaterRole(t, heater.ID)
	good := runPropose(t, r.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q}}}]}`, heater.ID, hwSwitchSource2))
	bad := assistantProposal{ID: "bad-key", Status: assistantProposalPending, Ops: []changeOp{{Type: recordTypeEquipment, Action: changeUpdate, ID: heater.ID, BaseVersion: good.Ops[0].BaseVersion, Fields: map[string]any{"sources": map[string]any{"switches": hwSwitchSource2}}}}}
	msg := r.saveOnMessage(t, "Here is the change. Tap Apply.", bad)
	code, body := applyProposalAs(t, roleReadwrite, msg.Proposals[0].ID)
	if code == http.StatusForbidden || !strings.Contains(body, "key it by its group") {
		t.Fatalf("a write user applying wrongly keyed sources should get the format error, got %d %s", code, body)
	}
}

func TestMateNullSourcesAreRefusedAtProposeOnCreateAndUpdate(t *testing.T) {
	r := newMateSourcesRig(t)
	pump := r.pump(t, oneSource(mateSwitchSource))
	r.advance()
	for name, args := range map[string]string{
		"update": fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":null}}]}`, pump.ID),
		"create": `{"operations":[{"type":"equipment","action":"create","fields":{"name":"Spare","sources":null}}]}`,
	} {
		msg := proposeError(t, r.deps, args)
		if !strings.Contains(msg, "sources") || !strings.Contains(msg, "send {} to give the item none") {
			t.Errorf("%s: refusal %q", name, msg)
		}
	}
	if got, _ := r.docs.GetEquipment(pump.ID); sourceOf(got, sourceSwitch) != mateSwitchSource {
		t.Fatalf("a refused null cleared the sources: %v", got.Sources)
	}
}

func TestMateCannotSetAGeneratorSourceOnTheHeaterItem(t *testing.T) {
	r := newMateSourcesRig(t)
	withGlobalSnapshot(t, snapshotWithSelfValues(map[string]any{"electrical.generator.1.state": "stopped", hwSwitchSource + ".state": 0.0}))
	heater := r.equipment(t, equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	seedHeaterRole(t, heater.ID)
	msg := proposeError(t, r.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"sources":{"switch":%q,"generator":"electrical.generator.1"}}}]}`, heater.ID, hwSwitchSource))
	if !strings.Contains(msg, "can't become a generator") {
		t.Fatalf("refusal %q", msg)
	}
}
