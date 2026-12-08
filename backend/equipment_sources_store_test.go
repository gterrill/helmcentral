package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// mustBeConstraint fails unless err is SQLite refusing the row on a constraint,
// so a missing table does not pass for a refusal.
func mustBeConstraint(t *testing.T, err error, what string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "constraint") {
		t.Fatalf("%s: want a constraint error, got %v", what, err)
	}
}

func sourceRowCount(t *testing.T, store *documentStore, where string, args ...any) int {
	t.Helper()
	var n int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM equipment_sources `+where, args...).Scan(&n); err != nil {
		t.Fatalf("count equipment_sources: %v", err)
	}
	return n
}

func TestEquipmentSourcesTableRefusesASecondRowForTheSameItemAndGroup(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Port engine", Sources: oneSource("propulsion.port")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, 'engine', 'propulsion.starboard')`, item.ID)
	mustBeConstraint(t, err, "a second row for the same item and group")
}

func TestTheSameSourceOnASecondItemNamesTheOwner(t *testing.T) {
	store := newTestDocumentStore(t)
	if _, err := store.CreateEquipment(equipmentItem{Name: "Port engine", Sources: oneSource("propulsion.port")}); err != nil {
		t.Fatal(err)
	}
	_, err := store.CreateEquipment(equipmentItem{Name: "Other", Sources: oneSource("propulsion.port")})
	var taken *equipmentSourceTakenError
	if !errors.As(err, &taken) || taken.ItemName != "Port engine" {
		t.Fatalf("want a taken error naming Port engine, got %v", err)
	}
	// The table itself refuses it too.
	other, err := store.CreateEquipment(equipmentItem{Name: "Third"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, 'engine', 'propulsion.port')`, other.ID)
	mustBeConstraint(t, err, "the same source on a second item")
}

func TestTheVesselOwnsNoSourceRow(t *testing.T) {
	store := newTestDocumentStore(t)
	vessel, err := store.GetEquipment(alarmVesselItemID)
	if err != nil {
		t.Fatal(err)
	}
	vessel.Sources = oneSource("tanks.fuel.2")
	if _, err := store.UpdateEquipment(alarmVesselItemID, vessel); !errors.Is(err, errVesselNoSource) {
		t.Fatalf("want errVesselNoSource, got %v", err)
	}
	_, err = store.db.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES ('vessel', 'tank', 'tanks.fuel.2')`)
	mustBeConstraint(t, err, "a source row for the vessel")
}

func TestDeletingAnItemRemovesItsSourceRow(t *testing.T) {
	holdersTest(t)
	rule := vesselRuleOn(t, "tanks.fuel.2.currentLevel")
	tank := newTankItem(t, "Fuel starboard", "tanks.fuel.2", 0, 0, false)
	store := vesselFixtureStore(t)
	if got := mustGetRule(t, rule.ID); got.ItemID != tank {
		t.Fatalf("the tank should hold the rule: %+v", got)
	}
	if n := sourceRowCount(t, store, `WHERE item_id = ?`, tank); n != 1 {
		t.Fatalf("want one source row, got %d", n)
	}
	if _, err := store.DeleteEquipment(tank, false); err != nil {
		t.Fatal(err)
	}
	if n := sourceRowCount(t, store, `WHERE item_id = ?`, tank); n != 0 {
		t.Fatalf("the source row should go with the item, got %d", n)
	}
	if got := mustGetRule(t, rule.ID); got.ItemID != alarmVesselItemID {
		t.Fatalf("the rule should be back on the Vessel: %+v", got)
	}
}

// oldShapeStore opens a store, then puts its database back into the shape
// before the table: sources in equipment.signalk_source, no table.
func oldShapeStore(t *testing.T, sources map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "documents.sqlite")
	store, err := newDocumentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DROP TABLE equipment_sources`); err != nil {
		t.Fatal(err)
	}
	for name, source := range sources {
		if _, err := store.db.Exec(`INSERT INTO equipment (id, name, signalk_source, category, system, status, created_at, updated_at) VALUES (?, ?, ?, 'general', 'other', 'deployed', 1, 1)`,
			"id-"+name, name, source); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheOneOffCopyMovesEachSourceIntoTheTable(t *testing.T) {
	path := oldShapeStore(t, map[string]string{"Port engine": "propulsion.port", "Fuel": "tanks.fuel.2", "Unmapped": "", "Heater": "electrical.switches.gx.gxInternalRelay2", "Bank": "electrical.batteries.512"})
	store, err := newDocumentStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer store.Close()
	if n := sourceRowCount(t, store, ``); n != 4 {
		t.Fatalf("want 4 rows, got %d", n)
	}
	for item, want := range map[string]string{"id-Heater": "switch", "id-Bank": "battery"} {
		var g string
		if err := store.db.QueryRow(`SELECT source_group FROM equipment_sources WHERE item_id = ?`, item).Scan(&g); err != nil || g != want {
			t.Fatalf("%s group: %q, %v (want %s)", item, g, err, want)
		}
	}
	var group string
	if err := store.db.QueryRow(`SELECT source_group FROM equipment_sources WHERE item_id = 'id-Fuel'`).Scan(&group); err != nil || group != "tank" {
		t.Fatalf("group of the fuel tank: %q, %v", group, err)
	}
	// The old column keeps its upgrade-time values so a rolled-back build still finds them.
	var kept int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM equipment WHERE signalk_source <> ''`).Scan(&kept); err != nil || kept != 4 {
		t.Fatalf("the old column should be left as it was, %d kept (%v)", kept, err)
	}
	item, err := store.GetEquipment("id-Port engine")
	if err != nil || tileSource(item) != "propulsion.port" {
		t.Fatalf("the item should read its copied source: %+v %v", item, err)
	}
}

func TestAClearedSourceStaysClearAfterReopening(t *testing.T) {
	path := oldShapeStore(t, map[string]string{"Port engine": "propulsion.port"})
	store, err := newDocumentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	item, err := store.GetEquipment("id-Port engine")
	if err != nil {
		t.Fatal(err)
	}
	item.Sources = oneSource("")
	if _, err := store.UpdateEquipment(item.ID, item); err != nil {
		t.Fatal(err)
	}
	store.Close()
	for i := 0; i < 2; i++ {
		store, err = newDocumentStore(path)
		if err != nil {
			t.Fatalf("reopen %d: %v", i, err)
		}
		got, err := store.GetEquipment("id-Port engine")
		if err != nil || tileSource(got) != "" {
			t.Fatalf("reopen %d: the source came back: %+v %v", i, got, err)
		}
		if n := sourceRowCount(t, store, ``); n != 0 {
			t.Fatalf("reopen %d: %d rows", i, n)
		}
		store.Close()
	}
}

func TestTheOneOffCopyStopsOnAValueThatDoesNotParse(t *testing.T) {
	path := oldShapeStore(t, map[string]string{"Mystery": "navigation.speedOverGround"})
	store, err := newDocumentStore(path)
	if err == nil {
		store.Close()
		t.Fatal("startup should stop")
	}
	if !strings.Contains(err.Error(), "Mystery") {
		t.Fatalf("the error should name the item: %v", err)
	}
}

func TestTheOneOffCopyStopsWhenTwoItemsShareASource(t *testing.T) {
	path := oldShapeStore(t, map[string]string{"Port engine": "propulsion.port", "Spare engine": "propulsion.port"})
	store, err := newDocumentStore(path)
	if err == nil {
		store.Close()
		t.Fatal("startup should stop")
	}
	if !strings.Contains(err.Error(), "Port engine") || !strings.Contains(err.Error(), "Spare engine") {
		t.Fatalf("the error should name both items: %v", err)
	}
}

func TestReopeningTwiceKeepsTheCopiedRows(t *testing.T) {
	path := oldShapeStore(t, map[string]string{"Port engine": "propulsion.port"})
	for i := 0; i < 3; i++ {
		store, err := newDocumentStore(path)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		if n := sourceRowCount(t, store, ``); n != 1 {
			t.Fatalf("open %d: %d rows", i, n)
		}
		store.Close()
	}
}

func TestASwapAndAMoveNeverTripUniqueSource(t *testing.T) {
	store := newTestDocumentStore(t)
	a, err := store.CreateEquipment(equipmentItem{Name: "Fuel port", Sources: oneSource("tanks.fuel.1")})
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.CreateEquipment(equipmentItem{Name: "Fuel starboard", Sources: oneSource("tanks.fuel.2")})
	if err != nil {
		t.Fatal(err)
	}
	// Swap: a takes b's source, b gets a's.
	a.Sources = oneSource("tanks.fuel.2")
	if _, err := store.UpdateEquipmentTakingSource(a.ID, a, b.ID, "swap"); err != nil {
		t.Fatalf("swap: %v", err)
	}
	gotA, _ := store.GetEquipment(a.ID)
	gotB, _ := store.GetEquipment(b.ID)
	if tileSource(gotA) != "tanks.fuel.2" || tileSource(gotB) != "tanks.fuel.1" {
		t.Fatalf("after swap: %q %q", tileSource(gotA), tileSource(gotB))
	}
	// Move: b takes a's source and a is left with none.
	gotB.Sources = oneSource("tanks.fuel.2")
	if _, err := store.UpdateEquipmentTakingSource(b.ID, gotB, a.ID, "swap"); err != nil {
		t.Fatalf("swap back: %v", err)
	}
	c, err := store.CreateEquipment(equipmentItem{Name: "Spare"})
	if err != nil {
		t.Fatal(err)
	}
	c.Sources = oneSource("tanks.fuel.2")
	if _, err := store.UpdateEquipmentTakingSource(c.ID, c, b.ID, "move"); err != nil {
		t.Fatalf("move: %v", err)
	}
	gotB, _ = store.GetEquipment(b.ID)
	gotC, _ := store.GetEquipment(c.ID)
	if tileSource(gotB) != "" || tileSource(gotC) != "tanks.fuel.2" {
		t.Fatalf("after move: %q %q", tileSource(gotB), tileSource(gotC))
	}
}

func TestHourMeterAndCategoryReadTheTable(t *testing.T) {
	store := newTestDocumentStore(t)
	engine, err := store.CreateEquipment(equipmentItem{Name: "Port engine", Sources: oneSource("propulsion.port")})
	if err != nil {
		t.Fatal(err)
	}
	tank, err := store.CreateEquipment(equipmentItem{Name: "Fuel", Sources: oneSource("tanks.fuel.1")})
	if err != nil {
		t.Fatal(err)
	}
	if engine.Category != "mechanical" || tank.Category != "general" {
		t.Fatalf("categories: %q %q", engine.Category, tank.Category)
	}
	tx, err := store.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if has, err := itemHasHourMeterTx(tx, engine.ID); err != nil || !has {
		t.Fatalf("engine should have an hour meter: %v %v", has, err)
	}
	if has, err := itemHasHourMeterTx(tx, tank.ID); err != nil || has {
		t.Fatalf("tank should have none: %v %v", has, err)
	}
	if _, err := itemHasHourMeterTx(tx, "nope"); !errors.Is(err, errEquipmentNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestTheOneOffCopyStopsOnASourceHeldByTheVessel(t *testing.T) {
	path := oldShapeStore(t, nil)
	db, err := openSQLite("documents", path, sqliteProfileBusiness)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE equipment SET signalk_source = 'tanks.fuel.2' WHERE id = 'vessel'`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	store, err := newDocumentStore(path)
	if err == nil {
		store.Close()
		t.Fatal("startup should stop")
	}
	if !strings.Contains(err.Error(), "Vessel") || strings.Contains(err.Error(), "constraint") {
		t.Fatalf("want a readable error naming the Vessel, got %v", err)
	}
}

func TestTheCopyRunsOnlyWhenTheTableIsNew(t *testing.T) {
	path := oldShapeStore(t, map[string]string{"Port engine": "propulsion.port"})
	store, err := newDocumentStore(path) // copies
	if err != nil {
		t.Fatal(err)
	}
	// A value left in the old column must not be copied on a later start.
	if _, err := store.db.Exec(`DELETE FROM equipment_sources`); err != nil {
		t.Fatal(err)
	}
	store.Close()
	store, err = newDocumentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if n := sourceRowCount(t, store, ``); n != 0 {
		t.Fatalf("the copy ran again: %d rows", n)
	}
}
