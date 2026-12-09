package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// PR 6a (ADR 0314): an equipment item may be part of one larger item. Part of
// means physically inside; an item may be part of the Vessel, and the Vessel
// is part of nothing.

func partOfPtr(s string) *string { return &s }

func newPart(t *testing.T, store *documentStore, name string, parent *string) equipmentItem {
	t.Helper()
	it, err := store.CreateEquipment(equipmentItem{Name: name, PartOf: parent})
	if err != nil {
		t.Fatalf("create %q: %v", name, err)
	}
	return it
}

// setPartOf saves item with its part_of changed, the way the editor does: the
// whole record, read fresh, with one field different.
func setPartOf(store *documentStore, id string, parent *string) error {
	it, err := store.GetEquipment(id)
	if err != nil {
		return err
	}
	it.PartOf = parent
	_, err = store.UpdateEquipment(id, it)
	return err
}

func partOfOf(t *testing.T, store *documentStore, id string) *string {
	t.Helper()
	it, err := store.GetEquipment(id)
	if err != nil {
		t.Fatal(err)
	}
	return it.PartOf
}

func TestPartOfSelfIsRefused(t *testing.T) {
	store := newTestDocumentStore(t)
	a := newPart(t, store, "Port engine", nil)
	if err := setPartOf(store, a.ID, &a.ID); !errors.Is(err, errEquipmentPartOfSelf) {
		t.Fatalf("want errEquipmentPartOfSelf, got %v", err)
	}
	if got := partOfOf(t, store, a.ID); got != nil {
		t.Fatalf("a refused save changed part_of: %v", *got)
	}
}

func TestPartOfALoopIsRefused(t *testing.T) {
	store := newTestDocumentStore(t)
	a := newPart(t, store, "A", nil)
	b := newPart(t, store, "B", &a.ID)
	if err := setPartOf(store, a.ID, &b.ID); !errors.Is(err, errEquipmentPartOfLoop) {
		t.Fatalf("A part of B part of A: want errEquipmentPartOfLoop, got %v", err)
	}
	c := newPart(t, store, "C", &b.ID)
	if err := setPartOf(store, a.ID, &c.ID); !errors.Is(err, errEquipmentPartOfLoop) {
		t.Fatalf("A -> B -> C -> A: want errEquipmentPartOfLoop, got %v", err)
	}
	if err := setPartOf(store, a.ID, nil); err != nil {
		t.Fatalf("clearing part_of is fine: %v", err)
	}
}

func TestPartOfTheVesselIsRefusedButAnItemMayBePartOfTheVessel(t *testing.T) {
	store := newTestDocumentStore(t)
	engine := newPart(t, store, "Port engine", nil)
	if err := setPartOf(store, alarmVesselItemID, &engine.ID); !errors.Is(err, errVesselPartOfNothing) {
		t.Fatalf("the Vessel part of an item: want errVesselPartOfNothing, got %v", err)
	}
	vessel := alarmVesselItemID
	if err := setPartOf(store, engine.ID, &vessel); err != nil {
		t.Fatalf("an item part of the Vessel is the operator's choice: %v", err)
	}
	if got := partOfOf(t, store, engine.ID); got == nil || *got != alarmVesselItemID {
		t.Fatalf("part_of: %v", got)
	}
	// The Vessel is still part of nothing, whatever the chain above it.
	if err := setPartOf(store, alarmVesselItemID, &vessel); err == nil {
		t.Fatal("the Vessel part of itself must be refused")
	}
}

func TestPartOfAMissingItemIsRefused(t *testing.T) {
	store := newTestDocumentStore(t)
	a := newPart(t, store, "A", nil)
	if err := setPartOf(store, a.ID, partOfPtr("no-such-item")); !errors.Is(err, errEquipmentPartOfMissing) {
		t.Fatalf("want errEquipmentPartOfMissing, got %v", err)
	}
	if _, err := store.CreateEquipment(equipmentItem{Name: "Orphan", PartOf: partOfPtr("no-such-item")}); !errors.Is(err, errEquipmentPartOfMissing) {
		t.Fatalf("create: want errEquipmentPartOfMissing, got %v", err)
	}
}

func TestPartOfAPartOfAPartIsAllowed(t *testing.T) {
	store := newTestDocumentStore(t)
	engine := newPart(t, store, "Engine", nil)
	bank := newPart(t, store, "Starter bank", &engine.ID)
	cell := newPart(t, store, "Bank sensor", &bank.ID)
	if got := partOfOf(t, store, cell.ID); got == nil || *got != bank.ID {
		t.Fatalf("part_of: %v", got)
	}
}

func TestPartOfDeletingTheParentUnlinksItsParts(t *testing.T) {
	withTestDocumentStore(t)
	store := globalDocumentStore
	engine := newPart(t, store, "Port engine", nil)
	bank := newPart(t, store, "Port starter battery", &engine.ID)

	c, rec := newDocumentEchoContext(http.MethodDelete, "/api/inventory/equipment/"+engine.ID, "", engine.ID)
	t.Setenv("SETTINGS_FILE", writeTestSettings(t, "127.0.0.1", 3000))
	if err := deleteEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete status %d: %s", rec.Code, rec.Body.String())
	}
	got, err := store.GetEquipment(bank.ID)
	if err != nil {
		t.Fatalf("the part must survive its parent: %v", err)
	}
	if got.PartOf != nil {
		t.Fatalf("part_of after the parent went: %v", *got.PartOf)
	}
}

func TestPartOfDeletingTheParentThroughAChangesetUnlinksItsParts(t *testing.T) {
	env := newProposalEnv(t)
	engine := env.equipment(t, equipmentItem{Name: "Port engine"})
	bank := env.equipment(t, equipmentItem{Name: "Port starter battery", PartOf: &engine.ID})
	env.advance()
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"delete","id":%q}]}`, engine.ID))
	got, err := env.docs.GetEquipment(bank.ID)
	if err != nil {
		t.Fatalf("the part must survive: %v", err)
	}
	if got.PartOf != nil {
		t.Fatalf("part_of after the parent went: %v", *got.PartOf)
	}
}

func TestPartOfDeletingThePartLeavesTheParent(t *testing.T) {
	store := newTestDocumentStore(t)
	engine := newPart(t, store, "Port engine", nil)
	bank := newPart(t, store, "Port starter battery", &engine.ID)
	if _, err := store.DeleteEquipment(bank.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetEquipment(engine.ID); err != nil {
		t.Fatalf("the parent must stay: %v", err)
	}
}

func TestPartOfAnUpdateMustCarryTheKeyAndNullClearsIt(t *testing.T) {
	withTestDocumentStore(t)
	store := globalDocumentStore
	engine := newPart(t, store, "Port engine", nil)
	bank := newPart(t, store, "Port starter battery", &engine.ID)

	code, out := putSourcesItem(t, bank.ID, `{"name":"Port starter battery","sources":{}}`)
	if code != http.StatusBadRequest || out["field"] != "part_of" || !strings.Contains(fmt.Sprint(out["message"]), "part_of is required on an update; send null for none") {
		t.Fatalf("want a 400 naming part_of, got %d %v", code, out)
	}
	if got := partOfOf(t, store, bank.ID); got == nil || *got != engine.ID {
		t.Fatalf("the refused save changed part_of: %v", got)
	}

	code, out = putSourcesItem(t, bank.ID, `{"name":"Port starter battery","sources":{},"part_of":null}`)
	if code != http.StatusOK {
		t.Fatalf("null clears: %d %v", code, out)
	}
	if got := partOfOf(t, store, bank.ID); got != nil {
		t.Fatalf("null left %v", *got)
	}

	code, _ = putSourcesItem(t, bank.ID, fmt.Sprintf(`{"name":"Port starter battery","sources":{},"part_of":%q}`, engine.ID))
	if code != http.StatusOK {
		t.Fatalf("set: %d", code)
	}
	code, _ = putSourcesItem(t, bank.ID, `{"name":"Port starter battery","sources":{},"part_of":""}`)
	if code != http.StatusOK || partOfOf(t, store, bank.ID) != nil {
		t.Fatalf("an empty string clears too: %d", code)
	}
}

func TestPartOfTheItemJSONAlwaysCarriesTheKey(t *testing.T) {
	withTestDocumentStore(t)
	store := globalDocumentStore
	engine := newPart(t, store, "Port engine", nil)
	bank := newPart(t, store, "Port starter battery", &engine.ID)

	got := getItemJSON(t, engine.ID)
	if v, ok := got["part_of"]; !ok || v != nil {
		t.Fatalf("an item that is part of nothing carries part_of: null, got %#v (present %v)", v, ok)
	}
	if got := getItemJSON(t, bank.ID); got["part_of"] != engine.ID {
		t.Fatalf("part_of: %#v", got["part_of"])
	}
}

func TestPartOfAPostMayLeaveItOut(t *testing.T) {
	withTestDocumentStore(t)
	engine := newPart(t, globalDocumentStore, "Port engine", nil)
	c, rec := newDocumentEchoContext(http.MethodPost, "/api/inventory/equipment", fmt.Sprintf(`{"name":"Starter","part_of":%q}`, engine.ID), "")
	if err := createEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("create with part_of: %d %s", rec.Code, rec.Body.String())
	}
	c, rec = newDocumentEchoContext(http.MethodPost, "/api/inventory/equipment", `{"name":"Spare pump"}`, "")
	if err := createEquipmentHandler(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("create without part_of: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPartOfARefusedParentIsA400OnThePartOfField(t *testing.T) {
	withTestDocumentStore(t)
	store := globalDocumentStore
	a := newPart(t, store, "A", nil)
	b := newPart(t, store, "B", &a.ID)
	for name, body := range map[string]struct{ id, json string }{
		"self":    {a.ID, fmt.Sprintf(`{"name":"A","sources":{},"part_of":%q}`, a.ID)},
		"loop":    {a.ID, fmt.Sprintf(`{"name":"A","sources":{},"part_of":%q}`, b.ID)},
		"missing": {a.ID, `{"name":"A","sources":{},"part_of":"nope"}`},
		"vessel":  {alarmVesselItemID, fmt.Sprintf(`{"name":"Vessel","profile_id":"generic.vessel","sources":{},"part_of":%q}`, a.ID)},
	} {
		code, out := putSourcesItem(t, body.id, body.json)
		if code != http.StatusBadRequest || out["field"] != "part_of" {
			t.Errorf("%s: want a 400 on part_of, got %d %v", name, code, out)
		}
	}
}

func TestPartOfASourceTakeKeepsTheTakersParent(t *testing.T) {
	store := newTestDocumentStore(t)
	engine := newPart(t, store, "Port engine", nil)
	giver, err := store.CreateEquipment(equipmentItem{Name: "Fuel port", Sources: oneSource("tanks.fuel.0")})
	if err != nil {
		t.Fatal(err)
	}
	taker, err := store.CreateEquipment(equipmentItem{Name: "Spare tank", PartOf: &engine.ID})
	if err != nil {
		t.Fatal(err)
	}
	taker.Sources = oneSource("tanks.fuel.0")
	if _, err := store.UpdateEquipmentTakingSource(taker.ID, taker, giver.ID, "move"); err != nil {
		t.Fatal(err)
	}
	if got := partOfOf(t, store, taker.ID); got == nil || *got != engine.ID {
		t.Fatalf("the taker's part_of after a move: %v", got)
	}

	// A swap between two parts keeps each one's own parent.
	other := newPart(t, store, "Other", nil)
	a, _ := store.CreateEquipment(equipmentItem{Name: "Tank A", PartOf: &engine.ID, Sources: oneSource("tanks.fuel.1")})
	b, _ := store.CreateEquipment(equipmentItem{Name: "Tank B", PartOf: &other.ID, Sources: oneSource("tanks.fuel.2")})
	a.Sources = oneSource("tanks.fuel.2")
	if _, err := store.UpdateEquipmentTakingSource(a.ID, a, b.ID, "swap"); err != nil {
		t.Fatal(err)
	}
	if got := partOfOf(t, store, a.ID); got == nil || *got != engine.ID {
		t.Fatalf("a after the swap: %v", got)
	}
	if got := partOfOf(t, store, b.ID); got == nil || *got != other.ID {
		t.Fatalf("b after the swap: %v", got)
	}
}

func TestPartOfMateKeepsItOnAnUpdateThatLeavesItOut(t *testing.T) {
	env := newProposalEnv(t)
	engine := env.equipment(t, equipmentItem{Name: "Port engine"})
	bank := env.equipment(t, equipmentItem{Name: "Port starter battery", PartOf: &engine.ID})
	env.advance()
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"notes":"AGM"}}]}`, bank.ID))
	got, _ := env.docs.GetEquipment(bank.ID)
	if got.PartOf == nil || *got.PartOf != engine.ID || got.Notes != "AGM" {
		t.Fatalf("an update that leaves part_of out must keep it: %+v", got.PartOf)
	}
}

func TestPartOfMateCanSetAndClearItAndACreateCanSetIt(t *testing.T) {
	env := newProposalEnv(t)
	engine := env.equipment(t, equipmentItem{Name: "Port engine"})
	bank := env.equipment(t, equipmentItem{Name: "Port starter battery"})
	env.advance()
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"part_of":%q}}]}`, bank.ID, engine.ID))
	if got := partOfOf(t, env.docs, bank.ID); got == nil || *got != engine.ID {
		t.Fatalf("set by update: %v", got)
	}
	env.advance()
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"part_of":null}}]}`, bank.ID))
	if got := partOfOf(t, env.docs, bank.ID); got != nil {
		t.Fatalf("cleared by update: %v", *got)
	}
	env.advance()
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"create","fields":{"name":"Starboard starter","part_of":%q}}]}`, engine.ID))
	items, _ := env.docs.ListEquipment(equipmentFilter{Query: "Starboard starter"})
	if len(items) != 1 || items[0].PartOf == nil || *items[0].PartOf != engine.ID {
		t.Fatalf("set by create: %+v", items)
	}
}

func TestPartOfMateALoopIsAFieldError(t *testing.T) {
	env := newProposalEnv(t)
	engine := env.equipment(t, equipmentItem{Name: "Port engine"})
	bank := env.equipment(t, equipmentItem{Name: "Port starter battery", PartOf: &engine.ID})
	env.advance()
	msg := proposeError(t, env.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"part_of":%q}}]}`, engine.ID, bank.ID))
	if !strings.Contains(msg, "part_of:") {
		t.Fatalf("a loop must be a part_of field error, got %s", msg)
	}
	msg = proposeError(t, env.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"part_of":%q}}]}`, engine.ID, engine.ID))
	if !strings.Contains(msg, "part_of:") {
		t.Fatalf("self must be a part_of field error, got %s", msg)
	}
	msg = proposeError(t, env.deps, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"part_of":%q}}]}`, alarmVesselItemID, engine.ID))
	if !strings.Contains(msg, "part_of:") {
		t.Fatalf("the Vessel part of an item must be a part_of field error, got %s", msg)
	}
}

func TestPartOfMateDeleteEffectsNameTheParts(t *testing.T) {
	env := newProposalEnv(t)
	engine := env.equipment(t, equipmentItem{Name: "Port engine"})
	env.equipment(t, equipmentItem{Name: "Port starter battery", PartOf: &engine.ID})
	env.equipment(t, equipmentItem{Name: "Port alternator", PartOf: &engine.ID})
	env.advance()
	p := env.propose(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"delete","id":%q}]}`, engine.ID))
	if got, want := p.Ops[0].Description, "Delete Port engine (unlinks its 2 parts, which stay as items of their own)"; got != want {
		t.Fatalf("description %q, want %q", got, want)
	}
}

func TestPartOfSnapshotCarriesTheField(t *testing.T) {
	store := newTestDocumentStore(t)
	engine := newPart(t, store, "Port engine", nil)
	bank := newPart(t, store, "Port starter battery", &engine.ID)
	snap := equipmentSnapshot(bank)
	if snap.Fields["part_of"] != engine.ID {
		t.Fatalf("snapshot part_of: %#v", snap.Fields["part_of"])
	}
	if v, ok := equipmentSnapshot(engine).Fields["part_of"]; !ok || v != nil {
		t.Fatalf("an item part of nothing snapshots part_of nil, got %#v (present %v)", v, ok)
	}
	var found bool
	for _, f := range equipmentRecordType().Fields {
		if f.Name == "part_of" {
			found = true
			if !f.Writable || !f.Nullable || f.Ref != recordTypeEquipment || f.Kind != kindID {
				t.Fatalf("part_of field: %+v", f)
			}
		}
	}
	if !found {
		t.Fatal("equipment records have no part_of field")
	}
}

func TestPartOfDependantsListTheParts(t *testing.T) {
	f := setUpDependants(t)
	bank := newPart(t, globalDocumentStore, "Port starter battery", &f.engineID)
	got, err := equipmentDependantsFor(f.engineID)
	if err != nil {
		t.Fatal(err)
	}
	want := []dependantPart{{ID: bank.ID, Name: "Port starter battery"}}
	if !reflect.DeepEqual(got.Parts, want) {
		t.Fatalf("parts: %+v, want %+v", got.Parts, want)
	}
	none, err := equipmentDependantsFor(bank.ID)
	if err != nil {
		t.Fatal(err)
	}
	if none.Parts == nil || len(none.Parts) != 0 {
		t.Fatalf("an item with no parts lists a non-nil empty slice: %#v", none.Parts)
	}
	grouped, err := equipmentDependantsForGroup(f.engineID, sourceAC)
	if err != nil {
		t.Fatal(err)
	}
	if grouped.Parts == nil || len(grouped.Parts) != 0 {
		t.Fatalf("a group question lists no parts: %#v", grouped.Parts)
	}
}

func TestPartOfSchemaSetupCanRunAgain(t *testing.T) {
	store := newTestDocumentStore(t)
	engine := newPart(t, store, "Port engine", nil)
	bank := newPart(t, store, "Starter", &engine.ID)
	if err := applyEquipmentSourceColumns(store.db); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if got := partOfOf(t, store, bank.ID); got == nil || *got != engine.ID {
		t.Fatalf("a rerun must leave data alone: %v", got)
	}
}

func TestPartOfSchemaStartsEveryItemAtNullAndIsIndexed(t *testing.T) {
	store := newTestDocumentStore(t)
	var n int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM equipment WHERE part_of IS NOT NULL`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("every item starts at null: %d %v", n, err)
	}
	var name string
	err := store.db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'index' AND name = 'equipment_part_of'`).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		t.Fatal("equipment_part_of index is missing")
	}
	if err != nil {
		t.Fatal(err)
	}
	// The table itself refuses a self-parent and a parented Vessel.
	a := newPart(t, store, "A", nil)
	if _, err := store.db.Exec(`UPDATE equipment SET part_of = id WHERE id = ?`, a.ID); err == nil {
		t.Fatal("the CHECK must refuse part_of = id")
	}
	if _, err := store.db.Exec(`UPDATE equipment SET part_of = ? WHERE id = 'vessel'`, a.ID); err == nil {
		t.Fatal("the CHECK must refuse a parented Vessel")
	}
	if _, err := store.db.Exec(`UPDATE equipment SET part_of = 'vessel' WHERE id = ?`, a.ID); err != nil {
		t.Fatalf("an item part of the Vessel is allowed by the table: %v", err)
	}
}

func TestPartOfTheHeaterWithNoSwitchGetsTheNewWording(t *testing.T) {
	const want = "Hot water tank has no switch of its own. A heater on a shared circuit can't be controlled: give it a switch of its own."
	items := []sourceItem{
		{ID: "b1", Name: "Hot water tank", Source: "electrical.batteries.1", Group: sourceBattery, Instance: "1"},
		{ID: "t1", Name: "Sensor only", Source: "environment.venus.24", Group: sourceTemperature, Instance: "24"},
	}
	invalid := validateVesselRoles(vesselRoles{HotWaterHeater: "b1"}, items, nil)
	if invalid == nil || invalid.Field != "roles.hot_water_heater" || invalid.Message != want {
		t.Fatalf("roles validation: %+v", invalid)
	}
	invalid = validateVesselRoles(vesselRoles{HotWaterHeater: "t1"}, items, nil)
	if invalid == nil || invalid.Message != "Sensor only has no switch of its own. A heater on a shared circuit can't be controlled: give it a switch of its own." {
		t.Fatalf("an item with only a sensor: %+v", invalid)
	}
}

func TestPartOfTheHeaterSetupPutUsesTheSameWording(t *testing.T) {
	s := newHWSetupRig(t)
	bank, err := globalDocumentStore.CreateEquipment(equipmentItem{Name: "House bank", Sources: oneSource("electrical.batteries.1")})
	if err != nil {
		t.Fatal(err)
	}
	invalidateSourceItems()
	code, out := s.put(`{"hot_water_heater":"` + bank.ID + `"}`)
	want := "House bank has no switch of its own. A heater on a shared circuit can't be controlled: give it a switch of its own."
	if code != http.StatusBadRequest || out["field"] != "hot_water_heater" || out["error"] != want {
		t.Fatalf("setup PUT: %d %+v", code, out)
	}
}

func TestPartOfDeletingTheParentMovesThePartsVersionOn(t *testing.T) {
	env := newProposalEnv(t)
	engine := env.equipment(t, equipmentItem{Name: "Port engine"})
	bank := env.equipment(t, equipmentItem{Name: "Port starter battery", PartOf: &engine.ID})
	oldVersion := unixVersion(bank.UpdatedAt)
	env.advance()

	// Mate drafts a change to the part while it is still part of the engine.
	stale := env.propose(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"update","id":%q,"fields":{"notes":"AGM"}}]}`, bank.ID))
	env.advance()
	env.applyOK(t, fmt.Sprintf(`{"operations":[{"type":"equipment","action":"delete","id":%q}]}`, engine.ID))

	got, err := env.docs.GetEquipment(bank.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PartOf != nil {
		t.Fatalf("part_of: %v", *got.PartOf)
	}
	if unixVersion(got.UpdatedAt) == oldVersion {
		t.Fatalf("the unlinked part keeps its old version %s", oldVersion)
	}
	if _, err := env.apply(stale.ID); err == nil {
		t.Fatal("a change built on the part's old version must be refused as stale")
	}
}
