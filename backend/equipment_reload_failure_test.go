package main

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
)

// breakAlarmReload makes the next reload of the rules fail, as a failing disk
// would, without touching the equipment tables.
func breakAlarmReload(t *testing.T) {
	t.Helper()
	if _, err := globalDocumentStore.db.Exec(`DROP TABLE alarm_rule_seeded_sets`); err != nil {
		t.Fatalf("break the reload: %v", err)
	}
}

func TestEquipmentWritesReturnTheCommittedResultWhenTheReloadFails(t *testing.T) {
	withTestDocumentStore(t)
	withTempAlarmRules(t)
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Pump", Category: "general"})
	if err != nil {
		t.Fatal(err)
	}
	breakAlarmReload(t)

	updated, err := globalDocumentStore.UpdateEquipment(item.ID, equipmentItem{Name: "Pump 2", Category: "general"})
	if !errors.Is(err, errAlarmRulesNotReloaded) || updated.Name != "Pump 2" {
		t.Fatalf("update: item=%+v err=%v", updated, err)
	}
	created, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Fan", Category: "general"})
	if !errors.Is(err, errAlarmRulesNotReloaded) || created.ID == "" {
		t.Fatalf("create: item=%+v err=%v", created, err)
	}
	if _, err := globalDocumentStore.DeleteEquipment(created.ID, false); !errors.Is(err, errAlarmRulesNotReloaded) {
		t.Fatalf("delete: %v", err)
	}
	if _, err := globalDocumentStore.GetEquipment(created.ID); err == nil {
		t.Fatal("the delete committed, so the item is gone")
	}
}

func TestDeleteEquipmentHandlerClearsRolesWhenTheReloadFails(t *testing.T) {
	withTestDocumentStore(t)
	withTempAlarmRules(t)
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "House bank", Category: "general"})
	if err != nil {
		t.Fatal(err)
	}
	path := writeVesselTestSettings(t, "roles:\n  house_bank: "+item.ID+"\n")
	t.Setenv("SETTINGS_FILE", path)
	breakAlarmReload(t)

	c, rec := newDocumentEchoContext(http.MethodDelete, "/api/inventory/equipment/"+item.ID, "", item.ID)
	if err := deleteEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "the item was deleted") {
		t.Fatalf("a saved delete the engine has not seen is a 500 that says so: %d %s", rec.Code, rec.Body.String())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), item.ID) {
		t.Fatalf("the role still names the deleted item:\n%s", raw)
	}
}

func TestEquipmentHandlersReturnTheSavedItemWhenTheReloadFails(t *testing.T) {
	withTestDocumentStore(t)
	withTempAlarmRules(t)
	item, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "Pump", Category: "general"})
	if err != nil {
		t.Fatal(err)
	}
	breakAlarmReload(t)

	c, rec := newDocumentEchoContext(http.MethodPut, "/api/inventory/equipment/"+item.ID, `{"name":"Pump 2","category":"general","part_of":null,"sources":{}}`, item.ID)
	if err := updateEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "was saved") || !strings.Contains(rec.Body.String(), "Pump 2") {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
}
