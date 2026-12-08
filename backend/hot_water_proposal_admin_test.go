package main

import (
	"net/http"
	"strings"
	"testing"
)

// A Mate changeset that deletes the heater's item is the heater's switch being
// removed, so applying it takes an admin, as deleting the item by hand does
// (ADR 0311). Other deletes are unchanged.

func applyProposalAs(t *testing.T, role, id string) (int, string) {
	t.Helper()
	c, rec := newAssistantEchoContext(http.MethodPost, "/api/assistant/proposals/"+id+"/apply", "", id)
	c.Set("hc_session_role", role)
	if err := applyAssistantProposalHandler(c); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rec.Body.String()
}

func seedHeaterRole(t *testing.T, itemID string) {
	t.Helper()
	path := writeTestSettings(t, "127.0.0.1", 3000)
	t.Setenv("SETTINGS_FILE", path)
	settingsWriteMu.Lock()
	defer settingsWriteMu.Unlock()
	settings, err := readSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	block, err := rolesBlockMap(vesselRoles{HotWaterHeater: itemID})
	if err != nil {
		t.Fatal(err)
	}
	settings["roles"] = block
	if err := writeSettings(path, settings); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyAnAdminAppliesAChangesetThatDeletesTheHeaterItem(t *testing.T) {
	env := newProposalEnv(t)
	useBoatDay(t, "2026-09-30")
	heater, err := env.docs.CreateEquipment(equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	if err != nil {
		t.Fatal(err)
	}
	seedHeaterRole(t, heater.ID)
	p := env.propose(t, `{"operations":[{"type":"equipment","action":"delete","id":"`+heater.ID+`"}]}`)

	code, body := applyProposalAs(t, roleReadwrite, p.ID)
	if code != http.StatusForbidden || !strings.Contains(body, "only an admin can change or remove it") {
		t.Fatalf("a write user: %d %s", code, body)
	}
	if _, err := env.docs.GetEquipment(heater.ID); err != nil {
		t.Fatalf("the heater item was deleted anyway: %v", err)
	}
	if got, _ := env.asst.GetProposal(p.ID); got.Status != assistantProposalPending {
		t.Fatalf("a refusal must leave the proposal pending for an admin, got %q", got.Status)
	}

	if code, body = applyProposalAs(t, roleAdmin, p.ID); code != http.StatusOK {
		t.Fatalf("an admin: %d %s", code, body)
	}
	if _, err := env.docs.GetEquipment(heater.ID); err == nil {
		t.Fatal("the admin's apply did not delete the item")
	}
}

func TestAWriteUserAppliesAChangesetThatDeletesAnotherItem(t *testing.T) {
	env := newProposalEnv(t)
	useBoatDay(t, "2026-09-30")
	heater, err := env.docs.CreateEquipment(equipmentItem{Name: "Hot water heater", Sources: oneSource(hwSwitchSource)})
	if err != nil {
		t.Fatal(err)
	}
	spare, err := env.docs.CreateEquipment(equipmentItem{Name: "Spare impeller"})
	if err != nil {
		t.Fatal(err)
	}
	seedHeaterRole(t, heater.ID)
	p := env.propose(t, `{"operations":[{"type":"equipment","action":"delete","id":"`+spare.ID+`"}]}`)
	if code, body := applyProposalAs(t, roleReadwrite, p.ID); code != http.StatusOK {
		t.Fatalf("an unrelated delete: %d %s", code, body)
	}
	if _, err := env.docs.GetEquipment(heater.ID); err != nil {
		t.Fatalf("the heater item went with it: %v", err)
	}
}
