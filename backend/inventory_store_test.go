package main

import (
	"errors"
	"strings"
	"testing"
)

// This file exercises inventory_store.go: the equipment registry's zones,
// bins and equipment records (plan "Inventory: the equipment registry and
// locations", Phase 0). Written before inventory_store.go itself
// (AGENTS.md's test-first policy) - every function and sentinel these tests
// reference is designed here first, then implemented to make them pass.

// ── zones ────────────────────────────────────────────────────────────────

func TestDocumentStore_CreateZoneRoundTrips(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Engine room (stbd)")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if zone.Name != "Engine room (stbd)" {
		t.Fatalf("expected the given name, got %q", zone.Name)
	}
	if zone.ID == "" {
		t.Fatalf("expected an assigned id")
	}
	if len(zone.Bins) != 0 {
		t.Fatalf("expected a brand new zone to have no bins, got %+v", zone.Bins)
	}

	zones, err := store.ListZones()
	if err != nil {
		t.Fatalf("ListZones: %v", err)
	}
	if len(zones) != 1 || zones[0].ID != zone.ID {
		t.Fatalf("expected the new zone to be listed, got %+v", zones)
	}
}

func TestDocumentStore_CreateZoneTrimsNameAndRejectsBlank(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("  Salon  ")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if zone.Name != "Salon" {
		t.Fatalf("expected the trimmed name, got %q", zone.Name)
	}

	if _, err := store.CreateZone("   "); !errors.Is(err, errZoneNameInvalid) {
		t.Fatalf("expected errZoneNameInvalid for a blank name, got %v", err)
	}
}

// TestDocumentStore_CreateZoneRejectsCaseInsensitiveDuplicateName pins the
// unique index on lower(name) (documents_store.go's schema).
func TestDocumentStore_CreateZoneRejectsCaseInsensitiveDuplicateName(t *testing.T) {
	store := newTestDocumentStore(t)

	if _, err := store.CreateZone("Lazarette"); err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if _, err := store.CreateZone("lazarette"); !errors.Is(err, errZoneNameTaken) {
		t.Fatalf("expected errZoneNameTaken case-insensitively, got %v", err)
	}
}

func TestDocumentStore_UpdateZoneRenames(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Salon")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}

	updated, err := store.UpdateZone(zone.ID, "Saloon")
	if err != nil {
		t.Fatalf("UpdateZone: %v", err)
	}
	if updated.Name != "Saloon" {
		t.Fatalf("expected the renamed value, got %q", updated.Name)
	}

	zones, err := store.ListZones()
	if err != nil {
		t.Fatalf("ListZones: %v", err)
	}
	if len(zones) != 1 || zones[0].Name != "Saloon" {
		t.Fatalf("expected the rename to persist, got %+v", zones)
	}
}

func TestDocumentStore_UpdateZoneUnknownIDReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	if _, err := store.UpdateZone("does-not-exist", "X"); !errors.Is(err, errZoneNotFound) {
		t.Fatalf("expected errZoneNotFound, got %v", err)
	}
}

func TestDocumentStore_DeleteZoneRemovesAnUnusedZone(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Salon")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if err := store.DeleteZone(zone.ID); err != nil {
		t.Fatalf("DeleteZone: %v", err)
	}

	zones, err := store.ListZones()
	if err != nil {
		t.Fatalf("ListZones: %v", err)
	}
	if len(zones) != 0 {
		t.Fatalf("expected no zones left, got %+v", zones)
	}
}

func TestDocumentStore_DeleteZoneUnknownIDReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	if err := store.DeleteZone("does-not-exist"); !errors.Is(err, errZoneNotFound) {
		t.Fatalf("expected errZoneNotFound, got %v", err)
	}
}

// TestDocumentStore_DeleteZoneWithABinIsRefusedWithCount is a required
// Verification case (task item 3): RESTRICT maps to errZoneInUse carrying
// the exact count, computed by a pre-check COUNT(*) rather than parsed out
// of SQLite's own constraint-violation error text.
func TestDocumentStore_DeleteZoneWithABinIsRefusedWithCount(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Lazarette")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if _, err := store.CreateBin(zone.ID, "LAZ-01", "Spares"); err != nil {
		t.Fatalf("CreateBin: %v", err)
	}

	err = store.DeleteZone(zone.ID)
	if !errors.Is(err, errZoneInUse) {
		t.Fatalf("expected errZoneInUse, got %v", err)
	}
	var inUse *inventoryInUseError
	if !errors.As(err, &inUse) {
		t.Fatalf("expected *inventoryInUseError, got %T (%v)", err, err)
	}
	if inUse.Count != 1 {
		t.Fatalf("expected in_use count 1 (the one bin), got %d", inUse.Count)
	}

	zones, err := store.ListZones()
	if err != nil {
		t.Fatalf("ListZones: %v", err)
	}
	if len(zones) != 1 {
		t.Fatalf("expected the zone to survive the refused delete, got %+v", zones)
	}
}

// TestDocumentStore_DeleteZoneWithDirectlyAssignedEquipmentIsRefused covers
// the OTHER thing that can hold a zone in place: an equipment item pointing
// at it with no bin at all.
func TestDocumentStore_DeleteZoneWithDirectlyAssignedEquipmentIsRefused(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Engine room")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if _, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical", ZoneID: &zone.ID}); err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}

	err = store.DeleteZone(zone.ID)
	if !errors.Is(err, errZoneInUse) {
		t.Fatalf("expected errZoneInUse, got %v", err)
	}
}

// ── bins ─────────────────────────────────────────────────────────────────

func TestDocumentStore_CreateBinRoundTrips(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Salon")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	bin, err := store.CreateBin(zone.ID, "SAL-04", "Life jackets")
	if err != nil {
		t.Fatalf("CreateBin: %v", err)
	}
	if bin.Code != "SAL-04" || bin.Name != "Life jackets" || bin.ZoneID != zone.ID {
		t.Fatalf("expected the given fields to round-trip, got %+v", bin)
	}

	zones, err := store.ListZones()
	if err != nil {
		t.Fatalf("ListZones: %v", err)
	}
	if len(zones) != 1 || len(zones[0].Bins) != 1 || zones[0].Bins[0].ID != bin.ID {
		t.Fatalf("expected the bin nested under its zone, got %+v", zones)
	}
}

func TestDocumentStore_CreateBinUnknownZoneReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	if _, err := store.CreateBin("does-not-exist", "X-01", ""); !errors.Is(err, errZoneNotFound) {
		t.Fatalf("expected errZoneNotFound, got %v", err)
	}
}

func TestDocumentStore_CreateBinRejectsBlankCode(t *testing.T) {
	store := newTestDocumentStore(t)
	zone, err := store.CreateZone("Salon")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if _, err := store.CreateBin(zone.ID, "   ", "X"); !errors.Is(err, errBinCodeInvalid) {
		t.Fatalf("expected errBinCodeInvalid, got %v", err)
	}
}

// TestDocumentStore_CreateBinRejectsCaseInsensitiveDuplicateCode pins the
// unique index on lower(code) - a bin's printable code is unique boat-wide,
// not per zone (documents_store.go's schema comment on inventory_bins_code).
func TestDocumentStore_CreateBinRejectsCaseInsensitiveDuplicateCode(t *testing.T) {
	store := newTestDocumentStore(t)

	zoneA, err := store.CreateZone("Salon")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	zoneB, err := store.CreateZone("Lazarette")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if _, err := store.CreateBin(zoneA.ID, "SAL-04", ""); err != nil {
		t.Fatalf("CreateBin: %v", err)
	}
	if _, err := store.CreateBin(zoneB.ID, "sal-04", ""); !errors.Is(err, errBinCodeTaken) {
		t.Fatalf("expected errBinCodeTaken case-insensitively across zones, got %v", err)
	}
}

func TestDocumentStore_UpdateBinRenamesAndRecodes(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Salon")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	bin, err := store.CreateBin(zone.ID, "SAL-04", "Life jackets")
	if err != nil {
		t.Fatalf("CreateBin: %v", err)
	}

	updated, err := store.UpdateBin(bin.ID, "SAL-05", "PFDs")
	if err != nil {
		t.Fatalf("UpdateBin: %v", err)
	}
	if updated.Code != "SAL-05" || updated.Name != "PFDs" || updated.ZoneID != zone.ID {
		t.Fatalf("expected the updated fields with the zone unchanged, got %+v", updated)
	}
}

func TestDocumentStore_UpdateBinUnknownIDReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	if _, err := store.UpdateBin("does-not-exist", "X-01", ""); !errors.Is(err, errBinNotFound) {
		t.Fatalf("expected errBinNotFound, got %v", err)
	}
}

func TestDocumentStore_DeleteBinRemovesAnUnusedBin(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Salon")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	bin, err := store.CreateBin(zone.ID, "SAL-04", "")
	if err != nil {
		t.Fatalf("CreateBin: %v", err)
	}
	if err := store.DeleteBin(bin.ID); err != nil {
		t.Fatalf("DeleteBin: %v", err)
	}

	zones, err := store.ListZones()
	if err != nil {
		t.Fatalf("ListZones: %v", err)
	}
	if len(zones[0].Bins) != 0 {
		t.Fatalf("expected the bin gone, got %+v", zones[0].Bins)
	}
}

// TestDocumentStore_DeleteBinWithEquipmentIsRefusedWithCount is the bin half
// of task item 3's required RESTRICT/count coverage.
func TestDocumentStore_DeleteBinWithEquipmentIsRefusedWithCount(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Lazarette")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	bin, err := store.CreateBin(zone.ID, "LAZ-01", "")
	if err != nil {
		t.Fatalf("CreateBin: %v", err)
	}
	if _, err := store.CreateEquipment(equipmentItem{Name: "Spare impeller", Category: "general", BinID: &bin.ID}); err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}

	err = store.DeleteBin(bin.ID)
	if !errors.Is(err, errBinInUse) {
		t.Fatalf("expected errBinInUse, got %v", err)
	}
	var inUse *inventoryInUseError
	if !errors.As(err, &inUse) {
		t.Fatalf("expected *inventoryInUseError, got %T (%v)", err, err)
	}
	if inUse.Count != 1 {
		t.Fatalf("expected in_use count 1, got %d", inUse.Count)
	}
}

// ── equipment ────────────────────────────────────────────────────────────

func TestDocumentStore_CreateEquipmentRoundTripsAliasesZoneAndBin(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Engine room (stbd)")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	bin, err := store.CreateBin(zone.ID, "ER-01", "Filters")
	if err != nil {
		t.Fatalf("CreateBin: %v", err)
	}

	item, err := store.CreateEquipment(equipmentItem{
		Name:         "Generator",
		Category:     "mechanical",
		System:       "electrical",
		Manufacturer: "Onan",
		Model:        "13.5kW",
		ZoneID:       &zone.ID,
		BinID:        &bin.ID,
		// A padded duplicate ("genset" again after trimming) must collapse,
		// and so must "Genset", which differs only in case: alias matching is
		// case-insensitive, so that is one alias spelled twice. The dedupe key
		// is folded but the stored spelling is whichever the operator typed
		// first, so the surviving pair is the original "genset" plus "donk".
		Aliases: []string{" genset ", "genset", "Genset", "donk"},
	})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	if len(item.Aliases) != 2 || item.Aliases[0] != "genset" || item.Aliases[1] != "donk" {
		t.Fatalf("expected aliases trimmed, deduped and order-preserved, got %+v", item.Aliases)
	}
	if item.ZoneID == nil || *item.ZoneID != zone.ID {
		t.Fatalf("expected the given zone_id, got %+v", item.ZoneID)
	}
	if item.BinID == nil || *item.BinID != bin.ID {
		t.Fatalf("expected the given bin_id, got %+v", item.BinID)
	}
	if item.ZoneName != "Engine room (stbd)" || item.BinCode != "ER-01" {
		t.Fatalf("expected the joined zone name and bin code, got zone=%q bin=%q", item.ZoneName, item.BinCode)
	}
	if item.Status != "deployed" {
		t.Fatalf("expected status to default to deployed, got %q", item.Status)
	}
	// The store keeps the quantity it is given (zero is a spare that has run
	// out); the default of one for an omitted quantity is the handler's.
	if item.Quantity != 0 {
		t.Fatalf("expected the store to keep an unset quantity as given, got %d", item.Quantity)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if got.Name != "Generator" || got.Manufacturer != "Onan" || len(got.Aliases) != 2 {
		t.Fatalf("expected GetEquipment to round-trip the created row, got %+v", got)
	}
}

func TestDocumentStore_CreateEquipmentDerivesZoneFromBinWhenZoneOmitted(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Lazarette")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	bin, err := store.CreateBin(zone.ID, "LAZ-01", "")
	if err != nil {
		t.Fatalf("CreateBin: %v", err)
	}

	item, err := store.CreateEquipment(equipmentItem{Name: "Spare impeller", Category: "general", BinID: &bin.ID})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	if item.ZoneID == nil || *item.ZoneID != zone.ID {
		t.Fatalf("expected zone_id derived from the bin's own zone, got %+v", item.ZoneID)
	}
}

// TestDocumentStore_CreateEquipmentRejectsBinFromAnotherZone is a required
// Verification case: a bin implies its zone, and a caller supplying BOTH
// that disagree gets a validation error, not a silent fix (plan's own
// decision text).
func TestDocumentStore_CreateEquipmentRejectsBinFromAnotherZone(t *testing.T) {
	store := newTestDocumentStore(t)

	zoneA, err := store.CreateZone("Salon")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	zoneB, err := store.CreateZone("Lazarette")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	bin, err := store.CreateBin(zoneB.ID, "LAZ-01", "")
	if err != nil {
		t.Fatalf("CreateBin: %v", err)
	}

	_, err = store.CreateEquipment(equipmentItem{Name: "X", Category: "general", ZoneID: &zoneA.ID, BinID: &bin.ID})
	if !errors.Is(err, errEquipmentLocationMismatch) {
		t.Fatalf("expected errEquipmentLocationMismatch, got %v", err)
	}
}

func TestDocumentStore_CreateEquipmentUnknownZoneReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	badZone := "does-not-exist"
	if _, err := store.CreateEquipment(equipmentItem{Name: "X", Category: "general", ZoneID: &badZone}); !errors.Is(err, errZoneNotFound) {
		t.Fatalf("expected errZoneNotFound, got %v", err)
	}
}

func TestDocumentStore_CreateEquipmentUnknownBinReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	badBin := "does-not-exist"
	if _, err := store.CreateEquipment(equipmentItem{Name: "X", Category: "general", BinID: &badBin}); !errors.Is(err, errBinNotFound) {
		t.Fatalf("expected errBinNotFound, got %v", err)
	}
}

func TestDocumentStore_CreateEquipmentRequiresName(t *testing.T) {
	store := newTestDocumentStore(t)
	if _, err := store.CreateEquipment(equipmentItem{Category: "general"}); !errors.Is(err, errEquipmentNameRequired) {
		t.Fatalf("expected errEquipmentNameRequired, got %v", err)
	}
}

// category is derived, never chosen: an item with an hour meter is
// 'mechanical', one without is 'general'. A client-sent value is ignored
// (old clients and bin quick-add still send one).
func TestDocumentStore_CreateEquipmentDerivesCategoryFromHourMeter(t *testing.T) {
	store := newTestDocumentStore(t)
	with, err := store.CreateEquipment(equipmentItem{Name: "Genset", Category: "general", Sources: oneSource("electrical.generator.0")})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	if with.Category != "mechanical" {
		t.Fatalf("hour meter set: expected mechanical, got %q", with.Category)
	}
	without, err := store.CreateEquipment(equipmentItem{Name: "Torch", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	if without.Category != "general" {
		t.Fatalf("no hour meter: expected general, got %q", without.Category)
	}
	blank, err := store.CreateEquipment(equipmentItem{Name: "Blank", Category: "mechanical", Sources: oneSource("   ")})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	if blank.Category != "general" {
		t.Fatalf("blank hour meter: expected general, got %q", blank.Category)
	}
}

func TestDocumentStore_CreateEquipmentIgnoresAnUnknownClientCategory(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "X", Category: "bogus"})
	if err != nil {
		t.Fatalf("an unknown client category must be ignored, got %v", err)
	}
	if item.Category != "general" {
		t.Fatalf("expected general, got %q", item.Category)
	}
}

func TestDocumentStore_UpdateEquipmentRederivesCategoryFromHourMeter(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Genset"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	item.Sources = oneSource("electrical.generator.0")
	item.Category = "general" // client says general; the meter wins
	updated, err := store.UpdateEquipment(item.ID, item)
	if err != nil {
		t.Fatalf("UpdateEquipment: %v", err)
	}
	if updated.Category != "mechanical" {
		t.Fatalf("meter added: expected mechanical, got %q", updated.Category)
	}
	updated.Sources = oneSource("")
	updated.Category = "mechanical"
	cleared, err := store.UpdateEquipment(item.ID, updated)
	if err != nil {
		t.Fatalf("UpdateEquipment: %v", err)
	}
	if cleared.Category != "general" {
		t.Fatalf("meter cleared: expected general, got %q", cleared.Category)
	}
}

func TestDocumentStore_UpdateEquipmentReplacesFields(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical", System: "electrical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}

	updated, err := store.UpdateEquipment(item.ID, equipmentItem{
		Name: "Generator (Onan)", Category: "mechanical", System: "electrical",
		Manufacturer: "Onan", Status: "stored", Quantity: 2, Aliases: []string{"genset"},
	})
	if err != nil {
		t.Fatalf("UpdateEquipment: %v", err)
	}
	if updated.Name != "Generator (Onan)" || updated.Manufacturer != "Onan" || updated.Status != "stored" || updated.Quantity != 2 {
		t.Fatalf("expected the replaced fields, got %+v", updated)
	}
	if len(updated.Aliases) != 1 || updated.Aliases[0] != "genset" {
		t.Fatalf("expected the new alias list, got %+v", updated.Aliases)
	}
}

func TestDocumentStore_UpdateEquipmentUnknownIDReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	if _, err := store.UpdateEquipment("does-not-exist", equipmentItem{Name: "X", Category: "general"}); !errors.Is(err, errEquipmentNotFound) {
		t.Fatalf("expected errEquipmentNotFound, got %v", err)
	}
}

func TestDocumentStore_DeleteEquipmentRemovesRow(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Spare impeller", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	if _, err := store.DeleteEquipment(item.ID, false); err != nil {
		t.Fatalf("DeleteEquipment: %v", err)
	}
	if _, err := store.GetEquipment(item.ID); !errors.Is(err, errEquipmentNotFound) {
		t.Fatalf("expected errEquipmentNotFound after delete, got %v", err)
	}
}

func TestDocumentStore_DeleteEquipmentUnknownIDReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	if _, err := store.DeleteEquipment("does-not-exist", false); !errors.Is(err, errEquipmentNotFound) {
		t.Fatalf("expected errEquipmentNotFound, got %v", err)
	}
}

// TestDocumentStore_DeleteEquipmentDefaultKeepsPhotoDocument pins the
// operator's 2026-09-25 decision (superseding "a photo has no life outside
// its item"): an ordinary DeleteEquipment (deletePhotos=false) must never
// destroy a linked photo document - unlink only, the item's own photo
// document surviving as an ordinary document nothing links to any more.
func TestDocumentStore_DeleteEquipmentDefaultKeepsPhotoDocument(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-delete-eq-default", "a.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	deletedSHAs, err := store.DeleteEquipment(item.ID, false)
	if err != nil {
		t.Fatalf("DeleteEquipment: %v", err)
	}
	if len(deletedSHAs) != 0 {
		t.Fatalf("expected nothing deleted without the flag, got %#v", deletedSHAs)
	}
	if _, err := store.Get(photo.ID); err != nil {
		t.Fatalf("expected the photo document to survive an ordinary delete, got %v", err)
	}
}

// TestDocumentStore_DeleteEquipmentWithFlagDeletesUnsharedPhotoDocument pins
// the explicit-choice half: deletePhotos=true removes the document row for
// any of the item's own EXCLUSIVE photos along with the equipment row -
// DeleteEquipment reports the freed document's own sha256 back so the
// caller can remove its file from disk too (deleteEquipmentHandler's own
// job, covered by the handler-level test in inventory_handlers_test.go).
func TestDocumentStore_DeleteEquipmentWithFlagDeletesUnsharedPhotoDocument(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-delete-eq-photo", "a.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	deletedSHAs, err := store.DeleteEquipment(item.ID, true)
	if err != nil {
		t.Fatalf("DeleteEquipment: %v", err)
	}
	if len(deletedSHAs) != 1 || deletedSHAs[0] != "sha-delete-eq-photo" {
		t.Fatalf("expected the unshared photo's own sha256 back, got %#v", deletedSHAs)
	}
	if _, err := store.Get(photo.ID); !errors.Is(err, errDocumentNotFound) {
		t.Fatalf("expected the photo document itself deleted, got %v", err)
	}
}

// TestDocumentStore_DeleteEquipmentWithFlagKeepsPhotoSharedWithAnotherItem
// pins the same sha256-dedupe sharing rule RemoveEquipmentPhoto already
// honours: deleting item A with the flag set must not take item B's
// still-linked copy of the same photo document down with it - it is not
// EXCLUSIVE to A, so exclusivePhotoIDsForEquipmentID never names it.
func TestDocumentStore_DeleteEquipmentWithFlagKeepsPhotoSharedWithAnotherItem(t *testing.T) {
	store := newTestDocumentStore(t)
	itemA, err := store.CreateEquipment(equipmentItem{Name: "Bin A item", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment(A): %v", err)
	}
	itemB, err := store.CreateEquipment(equipmentItem{Name: "Bin B item", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment(B): %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-delete-eq-shared", "a.jpg")
	if err := store.AddEquipmentPhoto(itemA.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(A): %v", err)
	}
	if err := store.AddEquipmentPhoto(itemB.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(B): %v", err)
	}

	deletedSHAs, err := store.DeleteEquipment(itemA.ID, true)
	if err != nil {
		t.Fatalf("DeleteEquipment: %v", err)
	}
	if len(deletedSHAs) != 0 {
		t.Fatalf("expected nothing deleted while item B still links the photo, got %#v", deletedSHAs)
	}
	if _, err := store.Get(photo.ID); err != nil {
		t.Fatalf("expected the shared photo document to survive, got %v", err)
	}
	gotB, err := store.GetEquipment(itemB.ID)
	if err != nil {
		t.Fatalf("GetEquipment(B): %v", err)
	}
	if len(gotB.PhotoIDs) != 1 || gotB.PhotoIDs[0] != photo.ID {
		t.Fatalf("expected item B's own photo link untouched, got %#v", gotB.PhotoIDs)
	}
}

// TestDocumentStore_DeleteEquipmentKeepsOrdinaryLinkedDocument pins the
// other half of item 1: an ordinary (non-image) linked document, like a
// manual filed against the item, is NOT a photo and must survive the
// item's deletion untouched even with the flag set - only its
// equipment_documents link cascades away, the same as it always has.
func TestDocumentStore_DeleteEquipmentKeepsOrdinaryLinkedDocument(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	manual := mustInsertDocument(t, store, "sha-delete-eq-manual", "manual.pdf", nil)
	if err := store.PatchEquipmentDocuments(item.ID, []string{manual.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments: %v", err)
	}

	deletedSHAs, err := store.DeleteEquipment(item.ID, true)
	if err != nil {
		t.Fatalf("DeleteEquipment: %v", err)
	}
	if len(deletedSHAs) != 0 {
		t.Fatalf("expected no photo shas for an ordinary linked document, got %#v", deletedSHAs)
	}
	if _, err := store.Get(manual.ID); err != nil {
		t.Fatalf("expected the ordinary linked document to survive, got %v", err)
	}
}

// TestDocumentStore_ListEquipmentFiltersByCategorySystemStatusZoneAndQuery
// is a required Verification case covering every ListEquipment filter,
// including a query hit that only matches through an alias (task/plan:
// "aliases in Go").
func TestDocumentStore_ListEquipmentFiltersByCategorySystemStatusZoneAndQuery(t *testing.T) {
	store := newTestDocumentStore(t)

	zone, err := store.CreateZone("Engine room")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	generator, err := store.CreateEquipment(equipmentItem{
		Name: "Generator", System: "electrical", Status: "deployed",
		ZoneID: &zone.ID, Aliases: []string{"genset"}, Sources: oneSource("electrical.generator.0"),
	})
	if err != nil {
		t.Fatalf("CreateEquipment (generator): %v", err)
	}
	impeller, err := store.CreateEquipment(equipmentItem{
		Name: "Spare impeller", Category: "general", System: "propulsion", Status: "stored",
	})
	if err != nil {
		t.Fatalf("CreateEquipment (impeller): %v", err)
	}

	byCategory, err := store.ListEquipment(equipmentFilter{Category: "general"})
	if err != nil {
		t.Fatalf("ListEquipment (category): %v", err)
	}
	byCategory = itemsWithoutVessel(byCategory)
	if len(byCategory) != 1 || byCategory[0].ID != impeller.ID {
		t.Fatalf("expected only the impeller by category, got %+v", byCategory)
	}

	bySystem, err := store.ListEquipment(equipmentFilter{System: "electrical"})
	if err != nil {
		t.Fatalf("ListEquipment (system): %v", err)
	}
	if len(bySystem) != 1 || bySystem[0].ID != generator.ID {
		t.Fatalf("expected only the generator by system, got %+v", bySystem)
	}

	byStatus, err := store.ListEquipment(equipmentFilter{Status: "stored"})
	if err != nil {
		t.Fatalf("ListEquipment (status): %v", err)
	}
	if len(byStatus) != 1 || byStatus[0].ID != impeller.ID {
		t.Fatalf("expected only the impeller by status, got %+v", byStatus)
	}

	byZone, err := store.ListEquipment(equipmentFilter{ZoneID: zone.ID})
	if err != nil {
		t.Fatalf("ListEquipment (zone): %v", err)
	}
	if len(byZone) != 1 || byZone[0].ID != generator.ID {
		t.Fatalf("expected only the generator by zone, got %+v", byZone)
	}

	byQueryName, err := store.ListEquipment(equipmentFilter{Query: "impeller"})
	if err != nil {
		t.Fatalf("ListEquipment (query name): %v", err)
	}
	if len(byQueryName) != 1 || byQueryName[0].ID != impeller.ID {
		t.Fatalf("expected the impeller matched by name, got %+v", byQueryName)
	}

	byQueryAlias, err := store.ListEquipment(equipmentFilter{Query: "genset"})
	if err != nil {
		t.Fatalf("ListEquipment (query alias): %v", err)
	}
	if len(byQueryAlias) != 1 || byQueryAlias[0].ID != generator.ID {
		t.Fatalf("expected the generator matched only through its alias, got %+v", byQueryAlias)
	}
}

// TestEquipmentMatchesQuery_EveryWordMustHitSomeField pins the rule the
// Equipment screen and the Inbox picker share: the query is split into
// words, and each word must appear (case-insensitively) in the name,
// manufacturer, model, an alias or the zone name - so typing what a row
// shows finds that row.
func TestEquipmentMatchesQuery_EveryWordMustHitSomeField(t *testing.T) {
	engine := equipmentItem{
		Name: "Port engine", Manufacturer: "Volvo Penta", Model: "D2-40",
		Aliases: []string{"genset"}, ZoneName: "Engine room",
	}
	cases := []struct {
		q    string
		want bool
	}{
		{"volvo penta d2-40", true}, // make and model, spread over two fields
		{"VOLVO d2-40", true},       // case-insensitive
		{"engine room", true},       // the zone name
		{"penta room", true},        // words from different fields
		{"d2-40 volvo", true},       // word order differs from the row
		{"room port", true},         // zone word before name word
		{"genset volvo", true},      // alias plus make
		{"volvo yanmar", false},     // one word hits nothing
		{"volvo  penta", true},      // runs of spaces do not matter
	}
	for _, c := range cases {
		q := strings.ToLower(strings.TrimSpace(c.q))
		if got := equipmentMatchesQuery(engine, q); got != c.want {
			t.Errorf("equipmentMatchesQuery(%q) = %v, want %v", c.q, got, c.want)
		}
	}
}

// TestDocumentStore_ListEquipmentQueryFindsByZoneName covers the zone side
// through the store, where ZoneName comes from the join.
func TestDocumentStore_ListEquipmentQueryFindsByZoneName(t *testing.T) {
	store := newTestDocumentStore(t)
	zone, err := store.CreateZone("Engine room")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	pump, err := store.CreateEquipment(equipmentItem{Name: "Bilge pump", Manufacturer: "Rule", Model: "2000", ZoneID: &zone.ID})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	if _, err := store.CreateEquipment(equipmentItem{Name: "Anchor windlass"}); err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	for _, q := range []string{"engine room", "room bilge", "rule 2000 pump"} {
		items, err := store.ListEquipment(equipmentFilter{Query: q})
		if err != nil {
			t.Fatalf("ListEquipment(%q): %v", q, err)
		}
		if len(items) != 1 || items[0].ID != pump.ID {
			t.Errorf("query %q: expected only the bilge pump, got %+v", q, items)
		}
	}
}

// ── equipment documents ──────────────────────────────────────────────────

// TestDocumentStore_PatchEquipmentDocumentsAddsAndRemovesTogether is the
// core diff-based-PATCH case: a single call names both an id to add and an
// id to remove, and both take effect in the same transaction.
func TestDocumentStore_PatchEquipmentDocumentsAddsAndRemovesTogether(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	docA := mustInsertDocument(t, store, "sha-inv-a", "a.pdf", nil)
	docB := mustInsertDocument(t, store, "sha-inv-b", "b.pdf", nil)

	if err := store.PatchEquipmentDocuments(item.ID, []string{docA.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments (seed docA): %v", err)
	}

	if err := store.PatchEquipmentDocuments(item.ID, []string{docB.ID}, []string{docA.ID}); err != nil {
		t.Fatalf("PatchEquipmentDocuments (add B, remove A): %v", err)
	}

	docs, err := store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 1 || docs[0].DocumentID != docB.ID || docs[0].Source != "operator" || docs[0].Filename != "b.pdf" {
		t.Fatalf("expected exactly docB linked (docA removed, docB added), got %+v", docs)
	}
}

// TestDocumentStore_PatchEquipmentDocumentsAddAlreadyLinkedIsNoOp: adding an
// id that is already linked must not duplicate the row or move its
// sort_index.
func TestDocumentStore_PatchEquipmentDocumentsAddAlreadyLinkedIsNoOp(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photoA := mustInsertPhotoDocument(t, store, "sha-noop-a", "a.jpg")
	photoB := mustInsertPhotoDocument(t, store, "sha-noop-b", "b.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photoA.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(a): %v", err)
	}
	if err := store.AddEquipmentPhoto(item.ID, photoB.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(b): %v", err)
	}

	if err := store.PatchEquipmentDocuments(item.ID, []string{photoA.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments (re-add already-linked a): %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.PhotoIDs) != 2 || got.PhotoIDs[0] != photoA.ID || got.PhotoIDs[1] != photoB.ID {
		t.Fatalf("expected the original order [a,b] untouched, got %#v", got.PhotoIDs)
	}
}

// TestDocumentStore_PatchEquipmentDocumentsRemoveUnlinkedIsNoOp: removing an
// id that isn't currently linked does nothing and returns no error.
func TestDocumentStore_PatchEquipmentDocumentsRemoveUnlinkedIsNoOp(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	doc := mustInsertDocument(t, store, "sha-remove-noop", "a.pdf", nil)

	if err := store.PatchEquipmentDocuments(item.ID, nil, []string{doc.ID}); err != nil {
		t.Fatalf("PatchEquipmentDocuments (remove never-linked id): %v", err)
	}

	docs, err := store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 0 {
		t.Fatalf("expected nothing linked, got %+v", docs)
	}
}

// TestDocumentStore_PatchEquipmentDocumentsLeavesUnnamedLinksAlone is the
// whole point of the diff-based PATCH versus the old whole-set replace: a
// photo linked via AddEquipmentPhoto, never named in add or remove, must
// survive a PATCH untouched - including its sort_index.
func TestDocumentStore_PatchEquipmentDocumentsLeavesUnnamedLinksAlone(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-untouched-photo", "a.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}
	manual := mustInsertDocument(t, store, "sha-untouched-manual", "manual.pdf", nil)

	if err := store.PatchEquipmentDocuments(item.ID, []string{manual.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments: %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.PhotoIDs) != 1 || got.PhotoIDs[0] != photo.ID {
		t.Fatalf("expected the photo, never named in add or remove, still linked as the only photo, got %#v", got.PhotoIDs)
	}

	docs, err := store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected the photo link plus the new manual link = 2, got %d: %+v", len(docs), docs)
	}
}

// TestDocumentStore_PatchEquipmentDocumentsNewLinksGoLast pins the same
// "never take the cover" rule SetEquipmentDocuments used to enforce for its
// own new links: an id in add gets max(sort_index)+1 among the item's own
// existing links, so it never ties with or lands ahead of the cover.
func TestDocumentStore_PatchEquipmentDocumentsNewLinksGoLast(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	cover := mustInsertPhotoDocument(t, store, "sha-newlink-cover", "cover.jpg")
	if err := store.AddEquipmentPhoto(item.ID, cover.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(cover): %v", err)
	}
	newPhoto := mustInsertPhotoDocument(t, store, "sha-newlink-new", "new.jpg")

	if err := store.PatchEquipmentDocuments(item.ID, []string{newPhoto.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments: %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.PhotoIDs) != 2 || got.PhotoIDs[0] != cover.ID || got.PhotoIDs[1] != newPhoto.ID {
		t.Fatalf("expected the cover unchanged and the new photo last, got %#v", got.PhotoIDs)
	}
}

func TestDocumentStore_PatchEquipmentDocumentsUnknownEquipmentIDReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	doc := mustInsertDocument(t, store, "sha-inv-missing-eq", "a.pdf", nil)
	if err := store.PatchEquipmentDocuments("does-not-exist", []string{doc.ID}, nil); !errors.Is(err, errEquipmentNotFound) {
		t.Fatalf("expected errEquipmentNotFound, got %v", err)
	}
}

// TestDocumentStore_PatchEquipmentDocumentsUnknownDocumentIDFailsForeignKey
// is the PATCH-form port of the old whole-set test: an id in add that does
// not name a real documents row fails the equipment_documents.document_id
// foreign key - deliberately left to the real constraint rather than
// pre-checked here, same as SetEquipmentDocuments always was (see
// PatchEquipmentDocuments' own doc comment for why).
func TestDocumentStore_PatchEquipmentDocumentsUnknownDocumentIDFailsForeignKey(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}

	if err := store.PatchEquipmentDocuments(item.ID, []string{"does-not-exist"}, nil); err == nil {
		t.Fatalf("expected the unknown document id to fail the foreign key")
	}

	docs, err := store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 0 {
		t.Fatalf("expected the whole PATCH to roll back on the FK failure, got %+v", docs)
	}
}

// TestDocumentStore_PatchEquipmentDocumentsDedupesDuplicateIDs pins the same
// fix SetEquipmentDocuments used to pin, now on both add and remove: an id
// named twice in the same list means the same thing as once.
func TestDocumentStore_PatchEquipmentDocumentsDedupesDuplicateIDs(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	doc := mustInsertDocument(t, store, "sha-inv-dup", "a.pdf", nil)

	if err := store.PatchEquipmentDocuments(item.ID, []string{doc.ID, doc.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments with a duplicate add id: %v", err)
	}

	docs, err := store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 1 || docs[0].DocumentID != doc.ID {
		t.Fatalf("expected the duplicate add id collapsed to a single link, got %+v", docs)
	}

	if err := store.PatchEquipmentDocuments(item.ID, nil, []string{doc.ID, doc.ID}); err != nil {
		t.Fatalf("PatchEquipmentDocuments with a duplicate remove id: %v", err)
	}
	docs, err = store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 0 {
		t.Fatalf("expected the duplicate remove id to unlink cleanly, got %+v", docs)
	}
}

// TestDocumentStore_PatchEquipmentDocumentsSameIDInBothRemoveWins documents
// the resolution this method picks for an id named in both add and remove:
// remove wins, matching the "removing something is the stronger, more
// destructive intent" reasoning PatchEquipmentDocuments' own doc comment
// gives.
func TestDocumentStore_PatchEquipmentDocumentsSameIDInBothRemoveWins(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	doc := mustInsertDocument(t, store, "sha-both", "a.pdf", nil)

	if err := store.PatchEquipmentDocuments(item.ID, []string{doc.ID}, []string{doc.ID}); err != nil {
		t.Fatalf("PatchEquipmentDocuments (add and remove the same id): %v", err)
	}

	docs, err := store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 0 {
		t.Fatalf("expected remove to win, leaving nothing linked, got %+v", docs)
	}
}

// TestDocumentStore_DeleteEquipmentCascadesLinks proves the foreign_keys
// pragma (already enabled by newDocumentStore's DSN, verified by
// TestNewDocumentStore_ForeignKeysPragmaEnabled in documents_store_test.go)
// actually makes equipment_documents' ON DELETE CASCADE fire - task item 1's
// "write a test that proves a cascade actually fires", not merely assumed
// from the schema text.
func TestDocumentStore_DeleteEquipmentCascadesLinks(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	doc := mustInsertDocument(t, store, "sha-cascade-eq", "a.pdf", nil)
	if err := store.PatchEquipmentDocuments(item.ID, []string{doc.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments: %v", err)
	}

	if _, err := store.DeleteEquipment(item.ID, false); err != nil {
		t.Fatalf("DeleteEquipment: %v", err)
	}

	var count int
	if err := store.db.QueryRow(`SELECT COUNT(*) FROM equipment_documents WHERE equipment_id = ?`, item.ID).Scan(&count); err != nil {
		t.Fatalf("count equipment_documents: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected ON DELETE CASCADE to remove the link row, found %d still there", count)
	}
}

// TestDocumentStore_DeletingDocumentRemovesEquipmentLinks is task item 2's
// required test: equipment_documents.document_id ON DELETE CASCADE gives
// "delete a document, its links vanish" behaviour for free - proved here,
// not just assumed from the schema.
func TestDocumentStore_DeletingDocumentRemovesEquipmentLinks(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	doc := mustInsertDocument(t, store, "sha-cascade-doc", "a.pdf", nil)
	if err := store.PatchEquipmentDocuments(item.ID, []string{doc.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments: %v", err)
	}

	if _, err := store.Delete(doc.ID); err != nil {
		t.Fatalf("Delete(document): %v", err)
	}

	docs, err := store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 0 {
		t.Fatalf("expected the link to vanish once its document was deleted, got %+v", docs)
	}
}

func TestDocumentStore_EquipmentDocumentsUnknownEquipmentIDReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	if _, err := store.EquipmentDocuments("does-not-exist"); !errors.Is(err, errEquipmentNotFound) {
		t.Fatalf("expected errEquipmentNotFound, got %v", err)
	}
}

// An alias exists for one purpose: matching what the crew actually says out
// loud ("have we got a spare for the genset?"). That matching is
// case-insensitive, so "genset" and "Genset" are not two aliases, they are
// one alias spelled two ways, and keeping both would show the operator two
// identical-looking chips and give a future resolver two rows to score
// against for the same word. Dedupe therefore folds case, keeping the first
// spelling the operator typed - the same rule inventory_zones and
// inventory_bins already enforce in SQL with their lower(name)/lower(code)
// unique indexes.
func TestDocumentStore_CreateEquipmentDedupesAliasesCaseInsensitively(t *testing.T) {
	store := newTestDocumentStore(t)

	item, err := store.CreateEquipment(equipmentItem{
		Name:     "Generator",
		Category: "mechanical",
		Aliases:  []string{"genset", " Genset ", "GENSET", "donk"},
	})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	if len(item.Aliases) != 2 || item.Aliases[0] != "genset" || item.Aliases[1] != "donk" {
		t.Fatalf("expected case-insensitive dedupe keeping the first spelling, got %#v", item.Aliases)
	}
}

// ── equipment photos (ADR 0127) ─────────────────────────────────────────
// Written before the store methods themselves (AGENTS.md's test-first
// policy), the same convention every other section of this file follows.

// mustInsertPhotoDocument inserts a document whose MIME type alone makes it
// a photo (2026-09-25 amendment: no tag involved any more) -
// mustInsertDocument's own shape, with image/jpeg fixed as the MIME every
// photo fixture below needs.
func mustInsertPhotoDocument(t *testing.T, store *documentStore, sha, filename string) document {
	t.Helper()
	doc, err := store.Insert(document{SHA256: sha, Filename: filename, MIME: "image/jpeg"})
	if err != nil {
		t.Fatalf("Insert(%q): %v", filename, err)
	}
	return doc
}

func TestDocumentStore_AddEquipmentPhotoAssignsIncrementingSortIndexCoverFirst(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photoA := mustInsertPhotoDocument(t, store, "sha-photo-a", "a.jpg")
	photoB := mustInsertPhotoDocument(t, store, "sha-photo-b", "b.jpg")

	if err := store.AddEquipmentPhoto(item.ID, photoA.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(a): %v", err)
	}
	if err := store.AddEquipmentPhoto(item.ID, photoB.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(b): %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.PhotoIDs) != 2 || got.PhotoIDs[0] != photoA.ID || got.PhotoIDs[1] != photoB.ID {
		t.Fatalf("expected photo_ids in upload order [a,b], got %#v", got.PhotoIDs)
	}
}

func TestDocumentStore_AddEquipmentPhotoUnknownEquipmentReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	photo := mustInsertPhotoDocument(t, store, "sha-photo-orphan", "a.jpg")
	if err := store.AddEquipmentPhoto("does-not-exist", photo.ID); !errors.Is(err, errEquipmentNotFound) {
		t.Fatalf("expected errEquipmentNotFound, got %v", err)
	}
}

func TestDocumentStore_AddEquipmentPhotoTwiceIsANoOpNotAnError(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-photo-twice", "a.jpg")

	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto (first): %v", err)
	}
	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto (second, same pair): %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.PhotoIDs) != 1 {
		t.Fatalf("expected re-adding the same link to stay a single entry, got %#v", got.PhotoIDs)
	}
}

// TestDocumentStore_SetEquipmentPhotoOrderMakesCoverByReordering pins ADR
// 0124's "Make cover is this call with the chosen id moved to the front".
func TestDocumentStore_SetEquipmentPhotoOrderMakesCoverByReordering(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photoA := mustInsertPhotoDocument(t, store, "sha-order-a", "a.jpg")
	photoB := mustInsertPhotoDocument(t, store, "sha-order-b", "b.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photoA.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(a): %v", err)
	}
	if err := store.AddEquipmentPhoto(item.ID, photoB.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(b): %v", err)
	}

	if err := store.SetEquipmentPhotoOrder(item.ID, []string{photoB.ID, photoA.ID}); err != nil {
		t.Fatalf("SetEquipmentPhotoOrder: %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.PhotoIDs) != 2 || got.PhotoIDs[0] != photoB.ID || got.PhotoIDs[1] != photoA.ID {
		t.Fatalf("expected the new cover (b) first, got %#v", got.PhotoIDs)
	}
}

func TestDocumentStore_SetEquipmentPhotoOrderRejectsMismatchedSet(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photoA := mustInsertPhotoDocument(t, store, "sha-mismatch-a", "a.jpg")
	photoB := mustInsertPhotoDocument(t, store, "sha-mismatch-b", "b.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photoA.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(a): %v", err)
	}

	// Missing id (empty order against one existing photo).
	if err := store.SetEquipmentPhotoOrder(item.ID, []string{}); !errors.Is(err, errEquipmentPhotoSetMismatch) {
		t.Fatalf("expected errEquipmentPhotoSetMismatch for a missing id, got %v", err)
	}
	// Extra id (b was never added to this item).
	if err := store.SetEquipmentPhotoOrder(item.ID, []string{photoA.ID, photoB.ID}); !errors.Is(err, errEquipmentPhotoSetMismatch) {
		t.Fatalf("expected errEquipmentPhotoSetMismatch for an extra id, got %v", err)
	}
}

// TestDocumentStore_SetEquipmentPhotoOrderRejectsUnknownEquipmentID pins an
// ADR 0127 review finding: an unknown equipment id must be rejected
// explicitly (errEquipmentNotFound), not fall through to the photo-set
// comparison below it (which would see an empty current set and, for an
// empty `order`, wrongly report success instead of "no such item").
func TestDocumentStore_SetEquipmentPhotoOrderRejectsUnknownEquipmentID(t *testing.T) {
	store := newTestDocumentStore(t)
	if err := store.SetEquipmentPhotoOrder("does-not-exist", []string{}); !errors.Is(err, errEquipmentNotFound) {
		t.Fatalf("expected errEquipmentNotFound, got %v", err)
	}
}

func TestDocumentStore_RemoveEquipmentPhotoUnlinksOnlyDocumentSurvives(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-remove", "a.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	if err := store.RemoveEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("RemoveEquipmentPhoto: %v", err)
	}

	// 2026-09-25 amendment: unlink only - the document itself survives,
	// exactly like DeleteEquipment's own default (deletePhotos=false).
	if _, err := store.Get(photo.ID); err != nil {
		t.Fatalf("expected the document itself to survive an ordinary remove, got %v", err)
	}
	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.PhotoIDs) != 0 {
		t.Fatalf("expected no photos left, got %#v", got.PhotoIDs)
	}
}

func TestDocumentStore_RemoveEquipmentPhotoNotOwnedByItemReturnsNotFound(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	// A plain (non-image) linked document is not a photo this item can remove
	// through the photo route, even though it IS linked.
	doc := mustInsertDocument(t, store, "sha-not-photo", "manual.pdf", nil)
	if err := store.PatchEquipmentDocuments(item.ID, []string{doc.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments: %v", err)
	}
	if err := store.RemoveEquipmentPhoto(item.ID, doc.ID); !errors.Is(err, errEquipmentPhotoNotFound) {
		t.Fatalf("expected errEquipmentPhotoNotFound, got %v", err)
	}
}

// TestDocumentStore_RemoveEquipmentPhotoSharedWithAnotherItemKeepsIt pins the
// most serious of the ADR 0127 review findings: uploads are deduplicated by
// sha256 (documentStore.Insert), so byte-identical photos added to two
// different items share ONE documents row, linked twice. Removing the photo
// from item A must drop only A's own equipment_documents link.
func TestDocumentStore_RemoveEquipmentPhotoSharedWithAnotherItemKeepsIt(t *testing.T) {
	store := newTestDocumentStore(t)
	itemA, err := store.CreateEquipment(equipmentItem{Name: "Bin A item", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment(A): %v", err)
	}
	itemB, err := store.CreateEquipment(equipmentItem{Name: "Bin B item", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment(B): %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-shared", "a.jpg")
	if err := store.AddEquipmentPhoto(itemA.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(A): %v", err)
	}
	if err := store.AddEquipmentPhoto(itemB.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(B): %v", err)
	}

	if err := store.RemoveEquipmentPhoto(itemA.ID, photo.ID); err != nil {
		t.Fatalf("RemoveEquipmentPhoto: %v", err)
	}

	if _, err := store.Get(photo.ID); err != nil {
		t.Fatalf("expected the shared document to survive, got %v", err)
	}
	gotA, err := store.GetEquipment(itemA.ID)
	if err != nil {
		t.Fatalf("GetEquipment(A): %v", err)
	}
	if len(gotA.PhotoIDs) != 0 {
		t.Fatalf("expected item A's own link removed, got %#v", gotA.PhotoIDs)
	}
	gotB, err := store.GetEquipment(itemB.ID)
	if err != nil {
		t.Fatalf("GetEquipment(B): %v", err)
	}
	if len(gotB.PhotoIDs) != 1 || gotB.PhotoIDs[0] != photo.ID {
		t.Fatalf("expected item B's own link untouched, got %#v", gotB.PhotoIDs)
	}
}

func TestDocumentStore_ListEquipmentFiltersByBinID(t *testing.T) {
	store := newTestDocumentStore(t)
	zone, err := store.CreateZone("Lazarette")
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	binA, err := store.CreateBin(zone.ID, "LAZ-01", "")
	if err != nil {
		t.Fatalf("CreateBin(a): %v", err)
	}
	binB, err := store.CreateBin(zone.ID, "LAZ-02", "")
	if err != nil {
		t.Fatalf("CreateBin(b): %v", err)
	}
	if _, err := store.CreateEquipment(equipmentItem{Name: "Tape", Category: "general", BinID: &binA.ID}); err != nil {
		t.Fatalf("CreateEquipment(a): %v", err)
	}
	if _, err := store.CreateEquipment(equipmentItem{Name: "Caulk", Category: "general", BinID: &binB.ID}); err != nil {
		t.Fatalf("CreateEquipment(b): %v", err)
	}

	items, err := store.ListEquipment(equipmentFilter{BinID: binA.ID})
	if err != nil {
		t.Fatalf("ListEquipment: %v", err)
	}
	if len(items) != 1 || items[0].Name != "Tape" {
		t.Fatalf("expected only the item filed in bin A, got %+v", items)
	}
}

func TestDocumentStore_ListEquipmentCarriesPhotoIDsForEveryItem(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Zip ties", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-list-photo", "a.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	items, err := store.ListEquipment(equipmentFilter{})
	if err != nil {
		t.Fatalf("ListEquipment: %v", err)
	}
	items = itemsWithoutVessel(items)
	if len(items) != 1 || len(items[0].PhotoIDs) != 1 || items[0].PhotoIDs[0] != photo.ID {
		t.Fatalf("expected photo_ids carried through ListEquipment, got %+v", items)
	}
}

// TestDocumentStore_ListEquipmentQueryFilterKeepsPhotoIDsOnSurvivors pins a
// review finding: ListEquipment used to call photoIDsForEquipmentIDs over
// EVERY structurally-matching row before the Go-side `q` text filter ran,
// attaching photo ids to rows the query then discarded. Not wrong by
// itself - the filter step only ever removes entries, it never touches the
// PhotoIDs already set on the ones that survive - but wasted work on a
// filter that, aboard one boat, is applied to every row on every keystroke.
// This test pins the CORRECT behaviour (a survivor's photo_ids are exactly
// its own) so a future change that reorders these two steps again can't
// silently start handing back the wrong item's photos.
func TestDocumentStore_ListEquipmentQueryFilterKeepsPhotoIDsOnSurvivors(t *testing.T) {
	store := newTestDocumentStore(t)

	match, err := store.CreateEquipment(equipmentItem{Name: "Spare impeller", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment (match): %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-query-survivor", "a.jpg")
	if err := store.AddEquipmentPhoto(match.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	excluded, err := store.CreateEquipment(equipmentItem{Name: "Fuel filter", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment (excluded): %v", err)
	}
	excludedPhoto := mustInsertPhotoDocument(t, store, "sha-query-excluded", "b.jpg")
	if err := store.AddEquipmentPhoto(excluded.ID, excludedPhoto.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto (excluded): %v", err)
	}

	items, err := store.ListEquipment(equipmentFilter{Query: "impeller"})
	if err != nil {
		t.Fatalf("ListEquipment: %v", err)
	}
	if len(items) != 1 || items[0].ID != match.ID {
		t.Fatalf("expected only the matching item, got %+v", items)
	}
	if len(items[0].PhotoIDs) != 1 || items[0].PhotoIDs[0] != photo.ID {
		t.Fatalf("expected the survivor's own photo_ids, got %#v", items[0].PhotoIDs)
	}
}

// TestDocumentStore_GetEquipmentExclusivePhotoIDsOnlyExclusive pins the
// 2026-09-25 amendment's own delete-dialog support: ExclusivePhotoIDs (GET
// only, ListEquipment leaves it empty - see its own doc comment) names only
// the item's photos nothing ELSE links, never a shared one.
func TestDocumentStore_GetEquipmentExclusivePhotoIDsOnlyExclusive(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	other, err := store.CreateEquipment(equipmentItem{Name: "Other item", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment(other): %v", err)
	}

	exclusive := mustInsertPhotoDocument(t, store, "sha-exclusive", "a.jpg")
	if err := store.AddEquipmentPhoto(item.ID, exclusive.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(exclusive): %v", err)
	}
	shared := mustInsertPhotoDocument(t, store, "sha-not-exclusive", "b.jpg")
	if err := store.AddEquipmentPhoto(item.ID, shared.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(shared, item): %v", err)
	}
	if err := store.AddEquipmentPhoto(other.ID, shared.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto(shared, other): %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.PhotoIDs) != 2 {
		t.Fatalf("expected both photos in the strip, got %#v", got.PhotoIDs)
	}
	if len(got.ExclusivePhotoIDs) != 1 || got.ExclusivePhotoIDs[0] != exclusive.ID {
		t.Fatalf("expected only the exclusive photo, got %#v", got.ExclusivePhotoIDs)
	}
}

// TestDocumentStore_GetEquipmentExclusivePhotoIDsExcludesFiledImage pins
// finding 3: an image linked to only this item is NOT exclusive-deletable
// when it's also filed in a folder (folder_id IS NULL is one of the three
// conditions) - deleting it here would take it out of that folder/manual
// too, which "only this item uses" must never silently do.
func TestDocumentStore_GetEquipmentExclusivePhotoIDsExcludesFiledImage(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	folder, err := store.CreateFolder("Manuals", nil)
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	filed, err := store.Insert(document{SHA256: "sha-filed-exclusive", Filename: "a.jpg", MIME: "image/jpeg", FolderID: &folder.ID})
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if err := store.AddEquipmentPhoto(item.ID, filed.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.ExclusivePhotoIDs) != 0 {
		t.Fatalf("expected a filed image left out of exclusive_photo_ids, got %#v", got.ExclusivePhotoIDs)
	}
}

// TestDocumentStore_GetEquipmentExclusivePhotoIDsExcludesNotes pins the
// third of finding 3's conditions: kind='file' only, never a note.
func TestDocumentStore_GetEquipmentExclusivePhotoIDsExcludesNotes(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	note, err := store.Insert(document{SHA256: "sha-exclusive-note", Filename: "a.jpg", MIME: "image/jpeg", Kind: "note"})
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if err := store.AddEquipmentPhoto(item.ID, note.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	got, err := store.GetEquipment(item.ID)
	if err != nil {
		t.Fatalf("GetEquipment: %v", err)
	}
	if len(got.ExclusivePhotoIDs) != 0 {
		t.Fatalf("expected a note left out of exclusive_photo_ids, got %#v", got.ExclusivePhotoIDs)
	}
}

// TestDocumentStore_DeleteEquipmentDeletePhotosLeavesFiledImageAlone pins
// finding 3's delete-time re-check on DeleteEquipment (?delete_photos=true):
// an image filed in a folder is not deleted just because it was this item's
// only link.
func TestDocumentStore_DeleteEquipmentDeletePhotosLeavesFiledImageAlone(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	folder, err := store.CreateFolder("Manuals", nil)
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	filed, err := store.Insert(document{SHA256: "sha-delete-filed", Filename: "a.jpg", MIME: "image/jpeg", FolderID: &folder.ID})
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if err := store.AddEquipmentPhoto(item.ID, filed.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	deletedSHAs, err := store.DeleteEquipment(item.ID, true)
	if err != nil {
		t.Fatalf("DeleteEquipment: %v", err)
	}
	if len(deletedSHAs) != 0 {
		t.Fatalf("expected the filed image left undeleted, got %#v", deletedSHAs)
	}
	if _, err := store.Get(filed.ID); err != nil {
		t.Fatalf("expected the filed document to survive, got %v", err)
	}
}

// TestDocumentStore_DocumentDeletableAsOrphanPhoto pins
// deleteEquipmentPhotoHandler's own post-unlink re-check helper (finding 3):
// deletable only once nothing else links it, it has no folder, and it is
// kind='file'.
func TestDocumentStore_DocumentDeletableAsOrphanPhoto(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-deletable-unlinked", "a.jpg")

	deletable, err := store.DocumentDeletableAsOrphanPhoto(photo.ID)
	if err != nil {
		t.Fatalf("DocumentDeletableAsOrphanPhoto (unlinked): %v", err)
	}
	if !deletable {
		t.Fatalf("expected an unlinked, unfiled, non-note document to be deletable")
	}

	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}
	deletable, err = store.DocumentDeletableAsOrphanPhoto(photo.ID)
	if err != nil {
		t.Fatalf("DocumentDeletableAsOrphanPhoto (linked): %v", err)
	}
	if deletable {
		t.Fatalf("expected a linked document to report false")
	}
}

// TestDocumentStore_DocumentDeletableAsOrphanPhotoExcludesFiledAndNotes pins
// the other two conditions on the same helper.
func TestDocumentStore_DocumentDeletableAsOrphanPhotoExcludesFiledAndNotes(t *testing.T) {
	store := newTestDocumentStore(t)
	folder, err := store.CreateFolder("Manuals", nil)
	if err != nil {
		t.Fatalf("CreateFolder: %v", err)
	}
	filed, err := store.Insert(document{SHA256: "sha-orphan-filed", Filename: "a.jpg", MIME: "image/jpeg", FolderID: &folder.ID})
	if err != nil {
		t.Fatalf("Insert(filed): %v", err)
	}
	deletable, err := store.DocumentDeletableAsOrphanPhoto(filed.ID)
	if err != nil {
		t.Fatalf("DocumentDeletableAsOrphanPhoto(filed): %v", err)
	}
	if deletable {
		t.Fatalf("expected a filed document to report false")
	}

	note, err := store.Insert(document{SHA256: "sha-orphan-note", Filename: "b.jpg", MIME: "image/jpeg", Kind: "note"})
	if err != nil {
		t.Fatalf("Insert(note): %v", err)
	}
	deletable, err = store.DocumentDeletableAsOrphanPhoto(note.ID)
	if err != nil {
		t.Fatalf("DocumentDeletableAsOrphanPhoto(note): %v", err)
	}
	if deletable {
		t.Fatalf("expected a note to report false")
	}
}

// TestDocumentStore_ListEquipmentLeavesExclusivePhotoIDsEmpty pins
// ExclusivePhotoIDs' own doc comment: a listing never computes it.
func TestDocumentStore_ListEquipmentLeavesExclusivePhotoIDsEmpty(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Adhesives bin", Category: "general"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	photo := mustInsertPhotoDocument(t, store, "sha-list-exclusive", "a.jpg")
	if err := store.AddEquipmentPhoto(item.ID, photo.ID); err != nil {
		t.Fatalf("AddEquipmentPhoto: %v", err)
	}

	items, err := store.ListEquipment(equipmentFilter{})
	if err != nil {
		t.Fatalf("ListEquipment: %v", err)
	}
	items = itemsWithoutVessel(items)
	if len(items) != 1 || items[0].ExclusivePhotoIDs == nil || len(items[0].ExclusivePhotoIDs) != 0 {
		t.Fatalf("expected exclusive_photo_ids left an empty (non-nil) slice by ListEquipment, got %+v", items)
	}
}

// The old DocumentStillLinkedToEquipment link-only check is now covered by
// TestDocumentStore_DocumentDeletableAsOrphanPhoto and
// TestDocumentStore_DocumentDeletableAsOrphanPhotoExcludesFiledAndNotes
// above (finding 3: the renamed helper also covers folder_id/kind).

// The Equipment editor's Documents list shows a type badge, a thumbnail for
// images and the upload date, so the linked-document payload carries the
// document's MIME type and creation time.
func TestDocumentStore_EquipmentDocumentsCarryMIMEAndCreatedAt(t *testing.T) {
	store := newTestDocumentStore(t)
	item, err := store.CreateEquipment(equipmentItem{Name: "Generator", Category: "mechanical"})
	if err != nil {
		t.Fatalf("CreateEquipment: %v", err)
	}
	doc := mustInsertDocument(t, store, "sha-meta", "manual.pdf", nil)
	if err := store.PatchEquipmentDocuments(item.ID, []string{doc.ID}, nil); err != nil {
		t.Fatalf("PatchEquipmentDocuments: %v", err)
	}
	docs, err := store.EquipmentDocuments(item.ID)
	if err != nil {
		t.Fatalf("EquipmentDocuments: %v", err)
	}
	if len(docs) != 1 || docs[0].MIME != "application/pdf" || docs[0].CreatedAt.IsZero() {
		t.Fatalf("expected mime and created_at on the linked document, got %+v", docs)
	}
}
