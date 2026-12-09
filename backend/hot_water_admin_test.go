package main

import (
	"net/http"
	"strings"
	"testing"
)

// Changing the heater is admin only (ADR 0308, 0309), so changing or removing
// the heater's switch through its equipment item is too (ADR 0311). Items that
// aren't the heater's stay open to anyone who can write.

func saveItemAs(t *testing.T, role, id, body string) (int, string) {
	t.Helper()
	c, rec := newDocumentEchoContext(http.MethodPut, "/api/inventory/equipment/"+id, body, id)
	c.Set("hc_session_role", role)
	if err := updateEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String()
}

func deleteItemAs(t *testing.T, role, id string) (int, string) {
	t.Helper()
	c, rec := newDocumentEchoContext(http.MethodDelete, "/api/inventory/equipment/"+id, "", id)
	c.Set("hc_session_role", role)
	if err := deleteEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String()
}

func TestAWriteUserCannotChangeTheHeatersSwitchThroughItsItem(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	other := s.heaterItem(hwSwitchSource2)
	spare, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Spare"})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})

	// A source edit.
	code, body := saveItemAs(t, roleReadwrite, heater.ID, `{"name":"Hot water heater","part_of":null,"sources":{"switch":"electrical.switches.venus-0"}}`)
	if code != http.StatusForbidden || !strings.Contains(body, "admin") {
		t.Fatalf("source edit: %d %s", code, body)
	}
	// A swap onto the heater item, and a swap that hands it another switch.
	swapOnto := `{"name":"Hot water heater","part_of":null,"sources":{"switch":"` + hwSwitchSource2 + `"},"take_source_from":"` + other.ID + `","take_source_mode":"swap"}`
	if code, body = saveItemAs(t, roleReadwrite, heater.ID, swapOnto); code != http.StatusForbidden {
		t.Fatalf("swap onto the heater item: %d %s", code, body)
	}
	swapOff := `{"name":"Other","part_of":null,"sources":{"switch":"` + hwSwitchSource + `"},"take_source_from":"` + heater.ID + `","take_source_mode":"swap"}`
	if code, body = saveItemAs(t, roleReadwrite, other.ID, swapOff); code != http.StatusForbidden {
		t.Fatalf("swap off the heater item: %d %s", code, body)
	}
	// A move that takes the switch away.
	move := `{"name":"Spare","part_of":null,"sources":{"switch":"` + hwSwitchSource + `"},"take_source_from":"` + heater.ID + `","take_source_mode":"move"}`
	if code, body = saveItemAs(t, roleReadwrite, spare.ID, move); code != http.StatusForbidden {
		t.Fatalf("move off the heater item: %d %s", code, body)
	}
	// Deleting the heater item.
	if code, body = deleteItemAs(t, roleReadwrite, heater.ID); code != http.StatusForbidden {
		t.Fatalf("delete: %d %s", code, body)
	}
	if got, err := globalDocumentStore.GetEquipment(heater.ID); err != nil || tileSource(got) != hwSwitchSource {
		t.Fatalf("a refused change touched the heater item: %+v %v", got, err)
	}
	if s.roles().HotWaterHeater != heater.ID {
		t.Fatal("a refused delete cleared the role")
	}
	if len(s.relayChecks) != 0 {
		t.Fatalf("SignalK is not asked for a user who can't make the change: %v", s.relayChecks)
	}
}

func TestAWriteUserStillSavesAndRenamesTheHeaterItemWithoutTouchingItsSwitch(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	if code, body := saveItemAs(t, roleReadwrite, heater.ID, `{"name":"Immersion heater","part_of":null,"sources":{"switch":"`+hwSwitchSource+`"}}`); code != http.StatusOK {
		t.Fatalf("a rename: %d %s", code, body)
	}
}

func TestAWriteUserCanSaveAndDeleteUnrelatedItems(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	bank, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Bank", Sources: oneSource("electrical.batteries.1")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	if code, body := saveItemAs(t, roleReadwrite, bank.ID, `{"name":"Bank","part_of":null,"sources":{"battery":"electrical.batteries.2"}}`); code != http.StatusOK {
		t.Fatalf("an unrelated source edit: %d %s", code, body)
	}
	if code, body := deleteItemAs(t, roleReadwrite, bank.ID); code != http.StatusNoContent {
		t.Fatalf("an unrelated delete: %d %s", code, body)
	}
}

func TestAnAdminCanChangeAndDeleteTheHeaterItem(t *testing.T) {
	s := newHWSetupRig(t)
	heater := s.heaterItem(hwSwitchSource)
	s.seedRoles(vesselRoles{HotWaterHeater: heater.ID})
	if code, body := saveItemAs(t, roleAdmin, heater.ID, `{"name":"Hot water heater","part_of":null,"sources":{"switch":"`+hwSwitchSource2+`"}}`); code != http.StatusOK {
		t.Fatalf("admin source edit: %d %s", code, body)
	}
	if code, body := deleteItemAs(t, roleAdmin, heater.ID); code != http.StatusNoContent {
		t.Fatalf("admin delete: %d %s", code, body)
	}
	if s.roles().HotWaterHeater != "" {
		t.Fatal("the role was not cleared")
	}
}
