package main

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
)

// Review findings on the switch item (ADR 0311): the item for a switch chosen
// from the boat is made by the save, an unrelated item save isn't held up by a
// bad roles block, switch ids can't be ambiguous, and the registry leaves
// switches alone.

func itemCount(t *testing.T) int {
	t.Helper()
	items, err := globalDocumentStore.ListEquipment(equipmentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return len(items)
}

func TestSetupSaveMakesTheItemForASwitchFromTheBoat(t *testing.T) {
	s := newHWSetupRig(t)
	code, out := s.put(`{"hot_water_heater_source":"` + hwSwitchSource + `","floor_percent":40}`)
	if code != 200 {
		t.Fatalf("save: %d %+v", code, out)
	}
	id, _ := out["hot_water_heater"].(string)
	if id == "" || out["heater_name"] != "Hot water heater" || out["heater_source"] != hwSwitchSource {
		t.Fatalf("the answer names the new item, not blanks: %+v", out)
	}
	if _, has := out["hot_water_heater_source"]; has {
		t.Fatalf("the request-only field is in the answer: %+v", out)
	}
	if r := s.roles(); r.HotWaterHeater != id {
		t.Fatalf("role = %q, item = %q", r.HotWaterHeater, id)
	}
	item, err := globalDocumentStore.GetEquipment(id)
	if err != nil || item.Name != "Hot water heater" || tileSource(item) != hwSwitchSource || item.System != "electrical" {
		t.Fatalf("item: %+v %v", item, err)
	}
	if len(s.relayChecks) != 1 || s.relayChecks[0] != hwSwitchSource+".state" {
		t.Fatalf("the commands check ran once: %v", s.relayChecks)
	}
}

func TestSetupSaveMakesNoItemWhenAnythingIsRefused(t *testing.T) {
	s := newHWSetupRig(t)
	before := itemCount(t)

	s.relayAnswer = func(string) (bool, error) { return false, nil }
	if code, out := s.put(`{"hot_water_heater_source":"` + hwSwitchSource + `"}`); code != http.StatusBadRequest || out["field"] != "hot_water_heater_source" {
		t.Fatalf("a switch that takes no commands: %d %+v", code, out)
	}
	s.relayAnswer = func(string) (bool, error) { return false, errors.New("down") }
	if code, _ := s.put(`{"hot_water_heater_source":"` + hwSwitchSource + `"}`); code != http.StatusBadGateway {
		t.Fatalf("SignalK down: %d", code)
	}
	s.relayAnswer = func(string) (bool, error) { return true, nil }
	if code, _ := s.put(`{"hot_water_heater_source":"` + hwSwitchSource + `","morning_time":"25:00"}`); code != http.StatusBadRequest {
		t.Fatalf("bad timing: %d", code)
	}
	if code, _ := s.put(`{"hot_water_heater_source":"electrical.batteries.1"}`); code != http.StatusBadRequest {
		t.Fatalf("not a switch: %d", code)
	}
	if got := itemCount(t); got != before {
		t.Fatalf("a refused save left %d items behind", got-before)
	}
}

func TestSetupSaveRefusesASwitchAnItemOwnsNow(t *testing.T) {
	s := newHWSetupRig(t)
	owner := s.heaterItem(hwSwitchSource)
	before := itemCount(t)
	code, out := s.put(`{"hot_water_heater_source":"` + hwSwitchSource + `"}`)
	if code != http.StatusConflict || out["field"] != "hot_water_heater_source" || !strings.Contains(out["error"].(string), owner.Name) {
		t.Fatalf("owned switch: %d %+v", code, out)
	}
	if itemCount(t) != before || s.roles().HotWaterHeater != "" {
		t.Fatal("a refused save changed something")
	}
}

func TestSetupSaveRemovesTheNewItemWhenTheRolesWriteFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a read-only file doesn't stop root")
	}
	s := newHWSetupRig(t)
	s.seedRoles(vesselRoles{HouseBank: "bank-3"})
	before := itemCount(t)
	if err := os.Chmod(s.settingsPath, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(s.settingsPath, 0o644) })
	if code, _ := s.put(`{"hot_water_heater_source":"` + hwSwitchSource + `","floor_percent":40}`); code != http.StatusInternalServerError {
		t.Fatalf("code %d", code)
	}
	if itemCount(t) != before {
		t.Fatal("the item made for the failed save was left behind")
	}
	if s.rig.c.cfg.FloorPct != 50 {
		t.Fatal("the timings were kept")
	}
}

func TestSetupSaveRefusesAnItemAndASwitchTogether(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	code, _ := s.put(`{"hot_water_heater":"` + item.ID + `","hot_water_heater_source":"` + hwSwitchSource2 + `"}`)
	if code != http.StatusBadRequest {
		t.Fatalf("code %d", code)
	}
}

// ----- an unrelated save is not held up by the roles block -----

func TestAnUnrelatedSourceEditSavesWhateverTheRolesBlockSays(t *testing.T) {
	s := newHWSetupRig(t)
	bank, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Bank", Sources: oneSource("electrical.batteries.1")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.breakRoles("some-other-item")
	if code, body := putItem(t, bank.ID, `{"name":"Bank","part_of":null,"sources":{"battery":"electrical.batteries.2"}}`); code != http.StatusOK {
		t.Fatalf("an unrelated battery edit: %d %s", code, body)
	}
}

func TestTheHeaterItemIsStillCheckedWhateverTheRolesBlockSays(t *testing.T) {
	s := newHWSetupRig(t)
	item := s.heaterItem(hwSwitchSource)
	s.breakRoles(item.ID)
	if code, body := putItem(t, item.ID, `{"name":"Hot water heater","part_of":null,"sources":{"battery":"electrical.batteries.4"}}`); code != http.StatusBadRequest {
		t.Fatalf("the heater item moved to a battery: %d %s", code, body)
	}
}

// ----- a switch id can't be ambiguous -----

func TestASwitchIdEndingInALeafIsNotASwitch(t *testing.T) {
	for _, source := range []string{
		"electrical.switches.bank.1.3.state",
		"electrical.switches.venus-0.name",
		"electrical.switches.state",
	} {
		if _, _, ok := parseSource(source); ok {
			t.Errorf("%s was read as a switch", source)
		}
		if err := validateSource(source); err == nil {
			t.Errorf("%s was accepted as a source", source)
		}
	}
}

func TestSwitchSourcesThatContainEachOtherAreRefused(t *testing.T) {
	newHWSetupRig(t)
	if _, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Circuit", Sources: oneSource("electrical.switches.bank.1.3")}); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"electrical.switches.bank.1", "electrical.switches.bank.1.3.4", "electrical.switches.bank"} {
		_, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Other", Sources: oneSource(source)})
		if !errors.Is(err, errEquipmentSourceInvalid) || !strings.Contains(err.Error(), "overlaps") {
			t.Errorf("%s: %v", source, err)
		}
	}
	// A neighbour that only shares leading letters is fine.
	if _, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Next", Sources: oneSource("electrical.switches.bank.1.30")}); err != nil {
		t.Errorf("bank.1.30 is not inside bank.1.3: %v", err)
	}
	// So is the same source, which is the taken-source error's business.
	_, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Twin", Sources: oneSource("electrical.switches.bank.1.3")})
	if !isEquipmentSourceTaken(err) {
		t.Errorf("same source: %v", err)
	}
}

// ----- the seed and the Discovery history leave switches out -----
// The registry itself tracks a switch's state leaf for "New on the boat"
// (trackedSourceOfPath, ADR 0313); new_gear_test.go covers that.

func TestTheSeedLeavesSwitchesOut(t *testing.T) {
	if _, ok := recordedSourceOfPath("electrical.switches.bank.1.3.state"); ok {
		t.Error("a switch path is recorded")
	}
	if source, ok := recordedSourceOfPath("propulsion.port.revolutions"); !ok || source != "propulsion.port" {
		t.Errorf("an engine path: %q %v", source, ok)
	}
	if strings.Contains(historyFluxRegex(), "switches") {
		t.Errorf("the seed asks for switches: %s", historyFluxRegex())
	}
}

func TestSetupSaveMakesTheHeaterItemOnTheGenericHeaterProfile(t *testing.T) {
	s := newHWSetupRig(t)
	code, out := s.put(`{"hot_water_heater_source":"` + hwSwitchSource + `","floor_percent":40}`)
	if code != 200 {
		t.Fatalf("save: %d %+v", code, out)
	}
	id, _ := out["hot_water_heater"].(string)
	item, err := globalDocumentStore.GetEquipment(id)
	if err != nil || item.ProfileID != "generic.heater" {
		t.Fatalf("the heater item must be a Heater, got profile %q (%v)", item.ProfileID, err)
	}
}
