package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// The Vessel is a real equipment item (ADR 0314, PR 3b): seeded, renamable,
// never deleted, no source, always on generic.vessel.

func countVesselRows(t *testing.T, ds *documentStore) int {
	t.Helper()
	var n int
	if err := ds.db.QueryRow(`SELECT COUNT(*) FROM equipment WHERE id = ?`, alarmVesselItemID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFreshStoreSeedsTheVesselRowOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "documents.sqlite")
	ds, err := newDocumentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ds.GetEquipment(alarmVesselItemID)
	if err != nil {
		t.Fatalf("a fresh store must hold the Vessel: %v", err)
	}
	if got.Name != "Vessel" || got.ProfileID != "generic.vessel" || tileSource(got) != "" || got.System != "other" || got.Status != "deployed" {
		t.Fatalf("seeded row: %+v", got)
	}
	// A rename survives a reopen, and the row is not duplicated.
	renamed := got
	renamed.Name = "Test Boat"
	if _, err := ds.UpdateEquipment(alarmVesselItemID, renamed); err != nil {
		t.Fatal(err)
	}
	ds.Close()
	ds, err = newDocumentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ds.Close()
	if n := countVesselRows(t, ds); n != 1 {
		t.Fatalf("want one vessel row after reopen, got %d", n)
	}
	if got, _ := ds.GetEquipment(alarmVesselItemID); got.Name != "Test Boat" {
		t.Fatalf("a rename must survive a reopen, got %q", got.Name)
	}
	// A row deleted directly comes back on the next open.
	if _, err := ds.db.Exec(`DELETE FROM equipment WHERE id = ?`, alarmVesselItemID); err != nil {
		t.Fatal(err)
	}
	ds.Close()
	ds, err = newDocumentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ds.Close()
	if got, err := ds.GetEquipment(alarmVesselItemID); err != nil || got.Name != "Vessel" {
		t.Fatalf("a deleted Vessel row must come back: %+v %v", got, err)
	}
}

func TestTheVesselCannotBeDeleted(t *testing.T) {
	ds := withProfilesAndStore(t)
	if _, err := ds.DeleteEquipment(alarmVesselItemID, false); err == nil || !strings.Contains(err.Error(), "can't be deleted") {
		t.Fatalf("store delete: %v", err)
	}
	c, rec := newDocumentEchoContext(http.MethodDelete, "/api/inventory/equipment/vessel", "", alarmVesselItemID)
	_ = deleteEquipmentHandler(c)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "The Vessel can't be deleted") {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body.String())
	}
	if n := countVesselRows(t, ds); n != 1 {
		t.Fatalf("the row must stay, got %d", n)
	}
}

func TestMateCannotDeleteTheVesselAndItsRulesStay(t *testing.T) {
	env := newProposalEnv(t)
	withTempAlarmRules(t)
	rule, err := createAlarmRule(alarmRule{Enabled: true, ItemID: alarmVesselItemID, Reading: "environment.depth.belowTransducer", Label: "Shallow", Op: alarmOpBelow, Value: 2, State: alarmStateWarn})
	if err != nil {
		t.Fatal(err)
	}
	msg := proposeError(t, env.deps, `{"operations":[{"type":"equipment","action":"delete","id":"vessel"}]}`)
	if !strings.Contains(msg, "can't be deleted") {
		t.Errorf("message %q", msg)
	}
	if n := countVesselRows(t, env.docs); n != 1 {
		t.Fatalf("the row must stay, got %d", n)
	}
	if got := mustGetRule(t, rule.ID); got.ItemID != alarmVesselItemID {
		t.Errorf("the Vessel's rule must be untouched: %+v", got)
	}
}

func TestTheVesselOwnsNoSource(t *testing.T) {
	ds := withProfilesAndStore(t)
	v, _ := ds.GetEquipment(alarmVesselItemID)
	v.Sources = oneSource("tanks.fuel.2")
	if _, err := ds.UpdateEquipment(alarmVesselItemID, v); err == nil {
		t.Fatal("the store must refuse a source on the Vessel")
	}
	body := `{"name":"Vessel","profile_id":"generic.vessel","part_of":null,"sources":{"tank":"tanks.fuel.2"}}`
	c, rec := newDocumentEchoContext(http.MethodPut, "/api/inventory/equipment/vessel", body, alarmVesselItemID)
	_ = updateEquipmentHandler(c)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("PUT with a source: %d %s", rec.Code, rec.Body.String())
	}

	tank, err := ds.CreateEquipment(equipmentItem{Name: "Fuel", Sources: oneSource("tanks.fuel.2")})
	if err != nil {
		t.Fatal(err)
	}
	// Vessel as taker.
	v, _ = ds.GetEquipment(alarmVesselItemID)
	v.Sources = oneSource("tanks.fuel.2")
	if _, err := ds.UpdateEquipmentTakingSource(alarmVesselItemID, v, tank.ID, "move"); err == nil {
		t.Error("the Vessel must not take a source")
	}
	// Vessel as giver.
	other, err := ds.CreateEquipment(equipmentItem{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	other.Sources = oneSource("tanks.fuel.2")
	if _, err := ds.UpdateEquipmentTakingSource(other.ID, other, alarmVesselItemID, "move"); err == nil {
		t.Error("the Vessel must not give a source")
	}
	if got, _ := ds.GetEquipment(tank.ID); tileSource(got) != "tanks.fuel.2" {
		t.Errorf("the tank keeps its source, got %q", tileSource(got))
	}
}

func TestTheVesselKeepsItsProfileAndCanBeRenamed(t *testing.T) {
	ds := withProfilesAndStore(t)
	v, _ := ds.GetEquipment(alarmVesselItemID)
	if v.Kind != "vessel" {
		t.Fatalf("kind %q", v.Kind)
	}
	for _, profile := range []string{"generic.heater", ""} {
		changed := v
		changed.ProfileID = profile
		if _, err := ds.UpdateEquipment(alarmVesselItemID, changed); err == nil {
			t.Errorf("a profile change to %q must be refused", profile)
		}
	}
	renamed := v
	renamed.Name = "Test Boat"
	renamed.Notes = "Hull number 7"
	got, err := ds.UpdateEquipment(alarmVesselItemID, renamed)
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got.Name != "Test Boat" || got.Notes != "Hull number 7" || got.ProfileID != "generic.vessel" {
		t.Fatalf("after rename: %+v", got)
	}
}

func TestGenericVesselIsStillRefusedOnAnyOtherItem(t *testing.T) {
	ds := withProfilesAndStore(t)
	if _, err := ds.CreateEquipment(equipmentItem{Name: "X", ProfileID: "generic.vessel"}); err == nil {
		t.Error("create")
	}
	item, _ := ds.CreateEquipment(equipmentItem{Name: "Pump"})
	if _, err := ds.UpdateEquipment(item.ID, equipmentItem{Name: "Pump", ProfileID: "generic.vessel"}); err == nil {
		t.Error("update")
	}
}

func TestTheHoldersVesselNameFollowsARename(t *testing.T) {
	holdersTest(t)
	v, _ := globalDocumentStore.GetEquipment(alarmVesselItemID)
	v.Name = "Test Boat"
	if _, err := globalDocumentStore.UpdateEquipment(alarmVesselItemID, v); err != nil {
		t.Fatal(err)
	}
	invalidateEquipmentRefs()
	c, rec := newDocumentEchoContext(http.MethodGet, "/api/alarm-rules/holders", "", "")
	if err := alarmRuleHoldersHandler(c); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Vessel alarmHolder   `json:"vessel"`
		Items  []alarmHolder `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Vessel.ID != alarmVesselItemID || out.Vessel.Name != "Test Boat" {
		t.Fatalf("vessel entry %+v", out.Vessel)
	}
	for _, it := range out.Items {
		if it.ID == alarmVesselItemID {
			t.Fatalf("the Vessel must be listed once, in vessel only: %s", rec.Body.String())
		}
	}
	if strings.Count(rec.Body.String(), `"id":"vessel"`) != 1 {
		t.Fatalf("want exactly one vessel entry: %s", rec.Body.String())
	}
}

func TestTheVesselCannotBeChosenForAnyRole(t *testing.T) {
	ds := withProfilesAndStore(t)
	items, err := sourceItemsQ(ds.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.ID == alarmVesselItemID {
			t.Fatalf("the Vessel owns no source, so it is no source item: %+v", it)
		}
	}
	for _, spec := range roleSpecs {
		r := vesselRoles{}
		*spec.get(&r) = alarmVesselItemID
		if verr := validateVesselRoles(r, items, nil); verr == nil {
			t.Errorf("%s accepted the Vessel", spec.field)
		}
	}
	if verr := validateVesselRoles(vesselRoles{SolarItemsToWatch: []string{alarmVesselItemID}}, items, nil); verr == nil {
		t.Error("solar_items_to_watch accepted the Vessel")
	}
}

// itemsWithoutVessel drops the seeded Vessel row from a list, for the tests
// that count the items they made themselves.
func itemsWithoutVessel(items []equipmentItem) []equipmentItem {
	out := make([]equipmentItem, 0, len(items))
	for _, it := range items {
		if it.ID != alarmVesselItemID {
			out = append(out, it)
		}
	}
	return out
}

func TestTheVesselStaysDeployedAndOutOfBins(t *testing.T) {
	ds := withProfilesAndStore(t)
	zone, err := ds.CreateZone("Lazarette")
	if err != nil {
		t.Fatal(err)
	}
	bin, err := ds.CreateBin(zone.ID, "LAZ-01", "")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := ds.GetEquipment(alarmVesselItemID)

	stored := v
	stored.Status = "stored"
	if _, err := ds.UpdateEquipment(alarmVesselItemID, stored); err == nil || !strings.Contains(err.Error(), "deployed") {
		t.Errorf("stored must be refused: %v", err)
	}
	binned := v
	binned.BinID = &bin.ID
	if _, err := ds.UpdateEquipment(alarmVesselItemID, binned); err == nil || !strings.Contains(err.Error(), "bin") {
		t.Errorf("a bin must be refused: %v", err)
	}
	// A location (zone) without a bin is still fine.
	located := v
	located.ZoneID = &zone.ID
	if _, err := ds.UpdateEquipment(alarmVesselItemID, located); err != nil {
		t.Errorf("a zone is allowed: %v", err)
	}

	body := `{"name":"Vessel","profile_id":"generic.vessel","status":"stored","part_of":null,"sources":{}}`
	c, rec := newDocumentEchoContext(http.MethodPut, "/api/inventory/equipment/vessel", body, alarmVesselItemID)
	_ = updateEquipmentHandler(c)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "deployed") {
		t.Errorf("PUT stored: %d %s", rec.Code, rec.Body.String())
	}
}

func TestMateCannotStoreOrBinTheVessel(t *testing.T) {
	env := newProposalEnv(t)
	zone, err := env.docs.CreateZone("Lazarette")
	if err != nil {
		t.Fatal(err)
	}
	bin, err := env.docs.CreateBin(zone.ID, "LAZ-01", "")
	if err != nil {
		t.Fatal(err)
	}
	for field, body := range map[string]string{
		"status": `{"operations":[{"type":"equipment","action":"update","id":"vessel","fields":{"status":"stored"}}]}`,
		"bin_id": `{"operations":[{"type":"equipment","action":"update","id":"vessel","fields":{"bin_id":"` + bin.ID + `"}}]}`,
	} {
		msg := proposeError(t, env.deps, body)
		if !strings.Contains(msg, field) {
			t.Errorf("%s: message %q", field, msg)
		}
	}
	if got, _ := env.docs.GetEquipment(alarmVesselItemID); got.Status != "deployed" || got.BinID != nil {
		t.Errorf("the Vessel must be untouched: %+v", got)
	}
}
