package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/labstack/echo/v4"
)

// This file serves the inventory feature's HTTP API (plan "Inventory: the
// equipment registry and locations", Phase 1): zones, bins and equipment
// under /api/inventory/ - a new API family, deliberately separate from
// /api/equipment-profiles (engine_profiles.go), which stays exactly where
// it is (plan's own decision: "Profiles move, they do not change" - only
// the frontend section that surfaces them moves, in Phase 2). manuals_
// handlers.go and documents_handlers.go are this file's own models: reuse
// writeDocumentError/documentErrorStatus for sentinel-error mapping, call
// the handler directly from tests rather than through a router, and bind
// request bodies with c.Bind the same way every other write handler here
// does.

// ── validation ───────────────────────────────────────────────────────────

// inventoryValidationError names the single request field a POST/PUT
// /api/inventory/equipment body failed on, in the {field, message} shape
// task instructions point at validateSettingsChange (signalk.go) for: one
// struct, one failure reported at a time - a form-per-field UI wants to
// know WHICH input to flag, not a full list of everything currently wrong
// with it. installDatePattern backs the one field whose "valid" shape is a
// literal pattern rather than a fixed enum.
type inventoryValidationError struct {
	Field   string
	Message string
}

func (e *inventoryValidationError) Error() string { return e.Message }

var installDatePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// optionalID is a JSON string that remembers whether the key was in the body:
// null and "" both mean none, and an absent key is a request that did not say.
type optionalID struct {
	Set   bool
	Value *string
}

func (o *optionalID) UnmarshalJSON(b []byte) error {
	o.Set = true
	return json.Unmarshal(b, &o.Value)
}

// equipmentRequest is the JSON body POST/PUT /api/inventory/equipment
// accept - a full replace on PUT, matching CreateEquipment/UpdateEquipment's
// own whole-record contract (inventory_store.go).
type equipmentRequest struct {
	Name         string `json:"name"`
	Category     string `json:"category"`
	System       string `json:"system"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`
	PartNumber   string `json:"part_number"`
	Quantity     *int   `json:"quantity"`
	// RequiredQuantity is how many of a spare the boat should carry; null or
	// absent when nobody has said.
	RequiredQuantity *int    `json:"required_quantity"`
	Status           string  `json:"status"`
	ZoneID           *string `json:"zone_id"`
	BinID            *string `json:"bin_id"`
	LocationDetail   string  `json:"location_detail"`
	InstallDate      string  `json:"install_date"`
	// PartOf is the one larger item this sits inside (ADR 0314), null or "" for
	// none. A create may leave it out; an update must carry it, so a client that
	// does not know the field cannot unlink a part without saying so.
	PartOf optionalID `json:"part_of"`
	// Sources are the SignalK nodes the item owns, keyed by source group; the
	// bank figures apply to a battery item. A nil map is a request that left
	// the field out: a create reads it as none, an update refuses it.
	// validateEquipmentSource (the store) checks them.
	Sources map[string]string `json:"sources"`
	// TakeSourceFrom, on an update only, is the id of the item that owns
	// the source in Sources now and is to give it up: a swap, or a move when this item
	// has no source of the same kind to hand back.
	TakeSourceFrom string `json:"take_source_from"`
	// TakeSourceMode is what the page told the operator would happen, "swap"
	// or "move"; the server refuses the save if it would do the other.
	TakeSourceMode string  `json:"take_source_mode"`
	CapacityAh     float64 `json:"capacity_ah"`
	Cells          int     `json:"cells"`
	WarnVoltage    float64 `json:"warn_voltage"`
	HighVoltage    float64 `json:"high_voltage"`
	// The tank figures apply to a tank item (ADR 0214); zero is blank.
	TankWarnPercent  float64 `json:"tank_warn_percent"`
	TankAlarmPercent float64 `json:"tank_alarm_percent"`
	TankAlarmsOff    bool    `json:"tank_alarms_off"`
	// PumpLimitS applies to a pump item: 0 for the default, else 10 to 600.
	PumpLimitS     int      `json:"pump_limit_s"`
	ProfileID      string   `json:"profile_id"`
	Aliases        []string `json:"aliases"`
	VerifiedAboard bool     `json:"verified_aboard"`
	Notes          string   `json:"notes"`
}

// trimStringPtr trims *p and collapses it to nil when the result is blank -
// {"zone_id":""} and {"zone_id":null} both mean "no zone" to this API, the
// same way an empty-string form field means "cleared" rather than "set to
// the empty string" everywhere else equipment location is handled.
func trimStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*p)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// validateEquipmentInput checks every field validateSettingsChange-style -
// name required; category/system/status validated against their own valid*
// set (system/status default first, same as CreateEquipment/UpdateEquipment
// themselves do, so a request that omits them never trips this check only
// to have the store apply a DIFFERENT default); profile_id, when given AND
// different from existingProfileID, must be a currently loaded
// engineProfiles() id (a profile is a file on disk, not a foreign key the
// schema can enforce, so this is the only place that ever checks it).
// existingProfileID is the stored record's own profile_id on an update ("" on
// a create, where nothing is stored yet): a profile can be deleted out from
// under a record that already links to it, and re-checking profile_id
// against the live profile list on every PUT would then 400 every future
// edit of that record for a field the request never touched. Leaving
// profile_id exactly as it already was is therefore always accepted without
// a fresh lookup; only a NEW or CHANGED value is re-validated. install_date
// blank or YYYY-MM-DD.
// It does NOT re-validate the zone_id/
// bin_id pairing - that needs a database lookup (does this bin's own zone
// match?) that only the store can cheaply make inside the same transaction
// as the write (validateEquipmentLocation, inventory_store.go); this
// function passes both straight through and lets CreateEquipment/
// UpdateEquipment's own errZoneNotFound/errBinNotFound/
// errEquipmentLocationMismatch surface through the normal
// writeDocumentError path instead of this function re-deriving the same
// check a second time against data it would have to fetch just to ask.
//
// Aliases are normalised (trimmed, deduped) via normalizeAliases
// (inventory_store.go) rather than re-implemented here - CreateEquipment/
// UpdateEquipment apply the identical function again on write, which is a
// harmless no-op on an already-normalised list, so there is exactly one
// place that decides what "normalised" means.
func validateEquipmentInput(req equipmentRequest, existingProfileID string) (equipmentItem, *inventoryValidationError) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return equipmentItem{}, &inventoryValidationError{Field: "name", Message: "name is required"}
	}

	system := req.System
	if system == "" {
		system = "other"
	}
	if !validEquipmentSystems[system] {
		return equipmentItem{}, &inventoryValidationError{Field: "system", Message: fmt.Sprintf("unknown system %q", req.System)}
	}

	status := req.Status
	if status == "" {
		status = "deployed"
	}
	if !validEquipmentStatuses[status] {
		return equipmentItem{}, &inventoryValidationError{Field: "status", Message: "status must be deployed or stored"}
	}

	profileID := strings.TrimSpace(req.ProfileID)
	if profileID != "" && profileID != existingProfileID {
		profiles, _ := engineProfiles()
		found := false
		for _, p := range profiles {
			if p.ID == profileID {
				found = true
				break
			}
		}
		if !found {
			return equipmentItem{}, &inventoryValidationError{Field: "profile_id", Message: fmt.Sprintf("unknown profile %q", profileID)}
		}
	}

	installDate := strings.TrimSpace(req.InstallDate)
	if installDate != "" && !installDatePattern.MatchString(installDate) {
		return equipmentItem{}, &inventoryValidationError{Field: "install_date", Message: "install_date must be blank or YYYY-MM-DD"}
	}

	// Omitted quantity is one (a new item is one of something); an explicit
	// zero is a spare that has run out and is kept as zero. Only a negative
	// is refused.
	quantity := 1
	if req.Quantity != nil {
		quantity = *req.Quantity
	}
	if quantity < 0 {
		return equipmentItem{}, &inventoryValidationError{Field: "quantity", Message: "quantity cannot be negative"}
	}
	if req.RequiredQuantity != nil && *req.RequiredQuantity < 0 {
		return equipmentItem{}, &inventoryValidationError{Field: "required_quantity", Message: "required_quantity cannot be negative"}
	}

	sources, err := checkSources(req.Sources)
	if err != nil {
		return equipmentItem{}, &inventoryValidationError{Field: "sources", Message: err.Error()}
	}

	return equipmentItem{
		Name:             name,
		Category:         req.Category,
		System:           system,
		Manufacturer:     strings.TrimSpace(req.Manufacturer),
		Model:            strings.TrimSpace(req.Model),
		Serial:           strings.TrimSpace(req.Serial),
		PartNumber:       strings.TrimSpace(req.PartNumber),
		Quantity:         quantity,
		RequiredQuantity: req.RequiredQuantity,
		Status:           status,
		ZoneID:           trimStringPtr(req.ZoneID),
		BinID:            trimStringPtr(req.BinID),
		LocationDetail:   strings.TrimSpace(req.LocationDetail),
		InstallDate:      installDate,
		Sources:          sources,
		PartOf:           trimStringPtr(req.PartOf.Value),
		CapacityAh:       req.CapacityAh,
		Cells:            req.Cells,
		WarnVoltage:      req.WarnVoltage,
		HighVoltage:      req.HighVoltage,
		TankWarnPercent:  req.TankWarnPercent,
		TankAlarmPercent: req.TankAlarmPercent,
		TankAlarmsOff:    req.TankAlarmsOff,
		PumpLimitS:       req.PumpLimitS,
		ProfileID:        profileID,
		Aliases:          normalizeAliases(req.Aliases),
		VerifiedAboard:   req.VerifiedAboard,
		Notes:            req.Notes,
	}, nil
}

// writeInventoryValidationError answers c with verr in the {field, message}
// shape validateEquipmentInput's own doc comment explains.
func writeInventoryValidationError(c echo.Context, verr *inventoryValidationError) error {
	return c.JSON(http.StatusBadRequest, map[string]string{"field": verr.Field, "message": verr.Message})
}

// ── zones ────────────────────────────────────────────────────────────────

// listZonesHandler is GET /api/inventory/zones: every zone, each with its
// own bins nested (ListZones' own doc comment, inventory_store.go). Returns
// an empty array, never 404, before the operator has created one -
// listManualsHandler's own "you have not started one is a normal state"
// reasoning applies identically here.
func listZonesHandler(c echo.Context) error {
	zones, err := globalDocumentStore.ListZones()
	if err != nil {
		return writeDocumentError(c, err)
	}
	if zones == nil {
		zones = []inventoryZone{}
	}
	return c.JSON(http.StatusOK, map[string]any{"zones": zones})
}

type zoneRequest struct {
	Name string `json:"name"`
}

// createZoneHandler is POST /api/inventory/zones: {name}. 409 on a
// duplicate name (errZoneNameTaken) and 400 on a blank one
// (errZoneNameInvalid), both mapped through documentErrorStatus.
func createZoneHandler(c echo.Context) error {
	limitNoteRequestBody(c)
	var req zoneRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}
	zone, err := globalDocumentStore.CreateZone(req.Name)
	if err != nil {
		return writeDocumentError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"zone": zone})
}

// updateZoneHandler is PUT /api/inventory/zones/:id: {name}, a rename.
func updateZoneHandler(c echo.Context) error {
	limitNoteRequestBody(c)
	var req zoneRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}
	zone, err := globalDocumentStore.UpdateZone(c.Param("id"), req.Name)
	if err != nil {
		return writeDocumentError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"zone": zone})
}

// deleteZoneHandler is DELETE /api/inventory/zones/:id: 204 on success,
// 409 with {error, in_use} (plan's own shape) when a bin or an equipment
// item still references the zone - errors.As pulls the exact count out of
// inventoryInUseError (inventory_store.go's own doc comment explains why
// that count exists rather than being derived from SQLite's own constraint
// error), and every OTHER error (404 not found, or a real failure) still
// falls through to the ordinary writeDocumentError mapping.
func deleteZoneHandler(c echo.Context) error {
	err := globalDocumentStore.DeleteZone(c.Param("id"))
	if err == nil {
		return c.NoContent(http.StatusNoContent)
	}
	var inUse *inventoryInUseError
	if errors.As(err, &inUse) {
		return c.JSON(http.StatusConflict, map[string]any{"error": inUse.Error(), "in_use": inUse.Count})
	}
	return writeDocumentError(c, err)
}

// ── bins ─────────────────────────────────────────────────────────────────

type binRequest struct {
	ZoneID string `json:"zone_id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
}

// createBinHandler is POST /api/inventory/bins: {zone_id, code, name}.
func createBinHandler(c echo.Context) error {
	limitNoteRequestBody(c)
	var req binRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}
	bin, err := globalDocumentStore.CreateBin(req.ZoneID, req.Code, req.Name)
	if err != nil {
		return writeDocumentError(c, err)
	}
	return c.JSON(http.StatusCreated, map[string]any{"bin": bin})
}

// updateBinHandler is PUT /api/inventory/bins/:id: {code, name} - never
// zone_id (UpdateBin's own doc comment: no re-zone action this cycle).
func updateBinHandler(c echo.Context) error {
	limitNoteRequestBody(c)
	var req binRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}
	bin, err := globalDocumentStore.UpdateBin(c.Param("id"), req.Code, req.Name)
	if err != nil {
		return writeDocumentError(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"bin": bin})
}

// deleteBinHandler is DELETE /api/inventory/bins/:id: 204 on success, 409
// with {error, in_use} when an equipment item still references the bin -
// the same errors.As pattern deleteZoneHandler uses.
func deleteBinHandler(c echo.Context) error {
	err := globalDocumentStore.DeleteBin(c.Param("id"))
	if err == nil {
		return c.NoContent(http.StatusNoContent)
	}
	var inUse *inventoryInUseError
	if errors.As(err, &inUse) {
		return c.JSON(http.StatusConflict, map[string]any{"error": inUse.Error(), "in_use": inUse.Count})
	}
	return writeDocumentError(c, err)
}

// ── equipment ────────────────────────────────────────────────────────────

// listEquipmentHandler is GET /api/inventory/equipment?category=&system=
// &status=&zone=&bin=&q=: every equipment record matching the given
// filters, each with link_count/zone_name/bin_code/photo_ids already joined
// in (ListEquipment's own doc comment, inventory_store.go). bin (ADR 0127)
// is the bin page's own filter - `useEquipment({ bin: bin.id })` on the
// frontend.
func listEquipmentHandler(c echo.Context) error {
	filter := equipmentFilter{
		Category: c.QueryParam("category"),
		System:   c.QueryParam("system"),
		Status:   c.QueryParam("status"),
		ZoneID:   c.QueryParam("zone"),
		BinID:    c.QueryParam("bin"),
		Query:    c.QueryParam("q"),
	}
	items, err := globalDocumentStore.ListEquipment(filter)
	if err != nil {
		return writeDocumentError(c, err)
	}
	if items == nil {
		items = []equipmentItem{}
	}
	return c.JSON(http.StatusOK, map[string]any{"items": items})
}

// createEquipmentHandler is POST /api/inventory/equipment: validated by
// validateEquipmentInput first (a clean {field, message} 400 for anything
// it catches), then CreateEquipment (a 404/400 for a bad or contradictory
// zone/bin, mapped through writeDocumentError).
func createEquipmentHandler(c echo.Context) error {
	limitNoteRequestBody(c)
	var req equipmentRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}

	if strings.TrimSpace(req.TakeSourceFrom) != "" {
		return writeInventoryValidationError(c, &inventoryValidationError{Field: "take_source_from", Message: "a new item cannot take a source; save it first"})
	}
	item, verr := validateEquipmentInput(req, "")
	if verr != nil {
		return writeInventoryValidationError(c, verr)
	}

	created, err := globalDocumentStore.CreateEquipment(item)
	notReloaded := errors.Is(err, errAlarmRulesNotReloaded)
	if err != nil && !notReloaded {
		return writeDocumentError(c, err)
	}
	// A new engine or house bank needs its anomaly rules and learned normal as
	// much as a saved one does.
	reseedAnomalyRulesAfterItemSave(created.ID)
	if notReloaded {
		return writeEquipmentSavedNotReloaded(c, err, map[string]any{"item": created})
	}
	return c.JSON(http.StatusCreated, map[string]any{"item": created})
}

// getEquipmentHandler is GET /api/inventory/equipment/:id: {item,
// documents} - two separate store calls composed here (GetEquipment,
// EquipmentDocuments), matching plan's method list keeping the two apart
// (inventory_store.go's own doc comments on both).
func getEquipmentHandler(c echo.Context) error {
	id := c.Param("id")

	item, err := globalDocumentStore.GetEquipment(id)
	if err != nil {
		return writeDocumentError(c, err)
	}
	documents, err := globalDocumentStore.EquipmentDocuments(id)
	if err != nil {
		return writeDocumentError(c, err)
	}
	if documents == nil {
		documents = []equipmentDocument{}
	}
	return c.JSON(http.StatusOK, map[string]any{"item": item, "documents": documents})
}

// updateEquipmentHandler is PUT /api/inventory/equipment/:id: the same
// validateEquipmentInput pass as create - except profile_id, where it also
// loads the stored record first so a value the request left unchanged is
// never re-checked against engineProfiles() (validateEquipmentInput's own
// doc comment explains why) - then UpdateEquipment's whole-record replace.
//
// reseedAnomalyRulesAfterItemSave runs afterward because vesselHouseBankReady
// (alarm_seed_anomaly.go) resolves the house bank's linked profile through
// THIS record's own profile_id (equipmentProfile, anomaly_detector.go) -
// changing it here is the other half of that readiness gate besides the
// profile's own full_soc/charge_warn slots, which engine_profiles.go's
// updateProfileHandler already re-seeds for (code review finding 3).
func updateEquipmentHandler(c echo.Context) error {
	limitNoteRequestBody(c)
	var req equipmentRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}

	// An update replaces the whole record, so a body with no sources would
	// clear them without saying so: say which field is missing instead.
	if req.Sources == nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"field": "sources", "message": `sources is required on an update; send {} to give the item none`})
	}

	if !req.PartOf.Set {
		return c.JSON(http.StatusBadRequest, map[string]string{"field": "part_of", "message": `part_of is required on an update; send null for none`})
	}

	existing, err := globalDocumentStore.GetEquipment(c.Param("id"))
	if err != nil {
		return writeDocumentError(c, err)
	}

	item, verr := validateEquipmentInput(req, existing.ProfileID)
	if verr != nil {
		return writeInventoryValidationError(c, verr)
	}

	// The item that is the hot water heater's switch keeps a switch that takes
	// commands, whichever way its source changes (ADR 0311). Only the switch
	// group matters here, whatever else the item holds.
	var owner *equipmentItem
	if from := strings.TrimSpace(req.TakeSourceFrom); from != "" {
		if o, err := globalDocumentStore.GetEquipment(from); err == nil {
			owner = &o
		}
	}
	changes := heaterSwitchChanges(existing, item, owner)
	settingsPath := getEnv("SETTINGS_FILE", "../settings.yaml")
	if refusal := heaterItemSaveCheck(settingsPath, callerIsAdmin(c, settingsPath), changes); refusal != nil {
		return c.JSON(refusal.Status, map[string]string{"field": "sources", "message": refusal.Message})
	}

	newKind, err := itemKind(globalDocumentStore.db, item.ProfileID)
	if err != nil {
		return writeDocumentError(c, err)
	}
	storedKind, err := itemKind(globalDocumentStore.db, existing.ProfileID)
	if err != nil {
		return writeDocumentError(c, err)
	}
	if refusal := heaterKindSaveCheck(settingsPath, existing.ID, item, newKind, storedKind); refusal != nil {
		return c.JSON(refusal.Status, map[string]string{"field": refusal.FieldName(), "message": refusal.Message})
	}

	var updated equipmentItem
	if from := strings.TrimSpace(req.TakeSourceFrom); from != "" {
		updated, err = globalDocumentStore.UpdateEquipmentTakingSource(c.Param("id"), item, from, strings.TrimSpace(req.TakeSourceMode))
	} else {
		updated, err = globalDocumentStore.UpdateEquipment(c.Param("id"), item)
	}
	// A save whose rules could not be reloaded is still a save: the follow-up
	// work runs, and the answer says what happened.
	notReloaded := errors.Is(err, errAlarmRulesNotReloaded)
	if err != nil && !notReloaded {
		return writeDocumentError(c, err)
	}

	// A take changed the other item too, and its source feeds the same views.
	reseedAnomalyRulesAfterItemSave(updated.ID, strings.TrimSpace(req.TakeSourceFrom))

	if notReloaded {
		return writeEquipmentSavedNotReloaded(c, err, map[string]any{"item": updated})
	}
	return c.JSON(http.StatusOK, map[string]any{"item": updated})
}

// reseedAnomalyRulesAfterItemSave re-seeds the anomaly-v1 rule sets when any of equipmentIDs is an engine or the house bank (a swap changes two). Mapping an item to a source,
// or changing the profile a bank follows, is what completes or moves those
// gates (vesselHouseBankReady resolves the profile through the item's own
// profile_id). No other item has any bearing on them. A failure is logged, not
// returned: the equipment save itself already succeeded.
func reseedAnomalyRulesAfterItemSave(equipmentIDs ...string) {
	// The list of items that own a source is reused for a second; a save or a
	// delete has just changed it, so the view below must be built from fresh
	// items, or the rule would be moved onto the source it just left.
	invalidateSourceItems()
	settingsPath := getEnv("SETTINGS_FILE", "../settings.yaml")
	vessel, err := loadVesselView(settingsPath)
	if err != nil {
		log.Printf("could not load vessel view for anomaly rule seeding: %v", err)
		return
	}
	// The learned normal trains on the engines and the house bank with its
	// charging sources. One added, removed, given a new instance or replaced wakes
	// it; any other item changes nothing it learns from.
	wakeNormalIfInputsChanged(vessel)
	// The house bank is found by its role, not by the resolved view: an item
	// that has lost its source (or been deleted) no longer resolves, and the
	// anomaly sets still have to be looked at again.
	roles, err := loadVesselRoles(settingsPath)
	if err != nil {
		log.Printf("could not load the vessel roles after an equipment save: %v", err)
		return
	}
	relevant := false
	for _, equipmentID := range equipmentIDs {
		if equipmentID == "" {
			continue
		}
		if roles.HouseBank != "" && roles.HouseBank == equipmentID {
			relevant = true
		}
		for _, e := range vessel.Engines {
			if e.EquipmentID == equipmentID {
				relevant = true
			}
		}
	}
	if !relevant {
		return
	}
	if err := seedAnomalyRules(vessel); err != nil {
		log.Printf("could not seed the anomaly alarm rules after an equipment save: %v", err)
	}
}

// deleteEquipmentHandler is DELETE /api/inventory/equipment/:id[?delete_photos=true]:
// 204 on success. Its equipment_documents links need no handler-side
// cleanup - ON DELETE CASCADE already removes them (DeleteEquipment's own
// doc comment, inventory_store.go). By default that is ALL this does: every
// linked document (photo or not) survives the item, unlink only (2026-09-25
// amendment, superseding "a photo has no life outside its item" - the
// operator's own decision that a delete must never destroy a document
// without being explicitly asked).
//
// delete_photos=true additionally deletes the document ROW for any of the
// item's own photos that no OTHER item still links (DeleteEquipment's own
// re-check, done fresh inside its transaction rather than trusting
// existing.ExclusivePhotoIDs, which could be stale by the time this call
// actually runs) and hands back each one's sha256 - removing the FILE those
// rows pointed at is this handler's own job, the same store/handler split
// RemoveEquipmentPhoto/deleteEquipmentPhotoHandler already draw.
//
// Final pre-release review: the item's photo SHAs are locked BEFORE the
// rows are deleted and held until their files are gone, the same span
// deleteEquipmentPhotoHandler holds its one lock across. Locking only
// around os.Remove left a gap in which an upload of the same bytes could
// store a new row and file that this delete then removed. SHAs are locked
// in sorted order so two deletes sharing photos cannot deadlock. Every file
// is attempted even after one fails - by then the item is gone and nothing
// would try again - and the failure says plainly that the item was deleted.
func deleteEquipmentHandler(c echo.Context) error {
	id := c.Param("id")
	deletePhotos := c.QueryParam("delete_photos") == "true"
	if refusal := heaterItemRefusalForDelete(c, getEnv("SETTINGS_FILE", "../settings.yaml"), id); refusal != nil {
		return c.JSON(refusal.Status, map[string]string{"error": refusal.Message})
	}

	existing, err := globalDocumentStore.GetEquipment(id)
	if err != nil {
		return writeDocumentError(c, err)
	}
	var shas []string
	if deletePhotos {
		for _, photoID := range existing.ExclusivePhotoIDs {
			doc, err := globalDocumentStore.Get(photoID)
			if err != nil {
				return writeDocumentError(c, err)
			}
			shas = append(shas, doc.SHA256)
		}
	}
	slices.Sort(shas)
	locked := make(map[string]bool, len(shas))
	for _, sha := range shas {
		if locked[sha] {
			continue
		}
		unlock := lockDocumentSHA(sha)
		defer unlock()
		locked[sha] = true
	}

	deletedPhotoSHAs, err := globalDocumentStore.DeleteEquipment(id, deletePhotos)
	// The delete committed even when the rules could not be reloaded, so the
	// roles and photo files are still cleaned up; the answer carries the news.
	notReloaded := errors.Is(err, errAlarmRulesNotReloaded)
	if err != nil && !notReloaded {
		return writeDocumentError(c, err)
	}
	// A deleted house bank leaves the rules that follow it watching nothing.
	// This runs before the roles are cleared: it finds the bank by its role.
	reseedAnomalyRulesAfterItemSave(id)
	// No role keeps pointing at an item that no longer exists; the figure it
	// fed shows Not set. Tiles stay and say Equipment removed.
	_, rolesErr := clearRolesForItem(getEnv("SETTINGS_FILE", "../settings.yaml"), id)
	if rolesErr != nil {
		log.Printf("inventory: delete equipment %s: %v", id, rolesErr)
	}

	failed := 0
	for _, sha := range deletedPhotoSHAs {
		// A photo added between the read above and the delete wasn't locked
		// up front; it gets the old lock-around-remove treatment.
		if !locked[sha] {
			unlock := lockDocumentSHA(sha)
			defer unlock()
		}
		if removeErr := removeDocumentFile(sha); removeErr != nil {
			log.Printf("inventory: delete equipment: failed to remove photo file %s: %v", filepath.Join(documentsDirPath(), sha), removeErr)
			failed++
		}
	}
	// Photo files go whether or not the roles could be cleared; whatever failed
	// is reported, and the message keeps the "the item was deleted" prefix the
	// editor looks for.
	var problems []string
	if rolesErr != nil {
		problems = append(problems, "the roles that named it could not be cleared (check Settings > SignalK > Roles)")
	}
	if failed > 0 {
		problems = append(problems, fmt.Sprintf("%d of its photo files could not be removed from disk", failed))
	}
	if notReloaded {
		problems = append(problems, "the alarm engine could not reload the rules (restart Helmcentral to pick it up)")
	}
	if len(problems) > 0 {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "the item was deleted, but " + strings.Join(problems, " and "),
		})
	}

	return c.NoContent(http.StatusNoContent)
}

// ── equipment documents ──────────────────────────────────────────────────

type patchEquipmentDocumentsRequest struct {
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
}

// patchEquipmentDocumentsHandler is PATCH
// /api/inventory/equipment/:id/documents: {add: [], remove: []}, applying a
// DIFF to the equipment's linked-document set - PHOTOS INCLUDED (a photo is
// an ordinary link, added/removed exactly like any other document id).
// This replaces the old PUT's whole-set replace: the Documents tab no
// longer has to restate every id it isn't touching, only what changed,
// which is the fix for the client-side mirror the whole-set PUT forced on
// every caller (PatchEquipmentDocuments' own doc comment, inventory_store.go).
//
// Every id in add is checked against globalDocumentStore.Get BEFORE
// PatchEquipmentDocuments is ever called, so a bad id can be named in a
// clean 404 ("document %s not found") rather than surfacing as
// PatchEquipmentDocuments' own foreign-key failure, which names no id at
// all - the same pre-check-here/real-constraint-there split the old PUT
// handler used (PatchEquipmentDocuments' own doc comment explains why that
// split is deliberate rather than duplicated logic). remove ids are never
// looked up this way: unlinking an id that doesn't exist, or was never
// linked, is simply a no-op (PatchEquipmentDocuments' own doc comment).
func patchEquipmentDocumentsHandler(c echo.Context) error {
	limitNoteRequestBody(c)
	id := c.Param("id")

	var req patchEquipmentDocumentsRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}

	for _, docID := range req.Add {
		if _, err := globalDocumentStore.Get(docID); err != nil {
			if errors.Is(err, errDocumentNotFound) {
				return c.JSON(http.StatusNotFound, map[string]string{"error": fmt.Sprintf("document %s not found", docID)})
			}
			return writeDocumentError(c, err)
		}
	}

	if err := globalDocumentStore.PatchEquipmentDocuments(id, req.Add, req.Remove); err != nil {
		return writeDocumentError(c, err)
	}

	documents, err := globalDocumentStore.EquipmentDocuments(id)
	if err != nil {
		return writeDocumentError(c, err)
	}
	if documents == nil {
		documents = []equipmentDocument{}
	}
	return c.JSON(http.StatusOK, map[string]any{"documents": documents})
}

// ── equipment photos ─────────────────────────────────────────────────────
// ADR 0127: a photo is an ordinary uploaded document, tagged 'photo' and
// linked through equipment_documents (inventory_store.go's own "equipment
// photos" section). respondWithUpdatedEquipment is shared by all three
// handlers below - every one of them answers with the item as it stands
// right after the write, so the frontend never has to reload separately to
// see its own change reflected.

// respondWithUpdatedEquipment re-reads id and answers c with {item} at
// status - the common tail of every photo write below (and, unlike a write
// that merely echoes back the request body, this is a real re-read, so
// photo_ids always reflects exactly what the write just did).
func respondWithUpdatedEquipment(c echo.Context, id string, status int) error {
	item, err := globalDocumentStore.GetEquipment(id)
	if err != nil {
		return writeDocumentError(c, err)
	}
	return c.JSON(status, map[string]any{"item": item})
}

// linkExistingDocument links doc to equipmentID and answers with the
// updated item - 2026-09-25 amendment: a byte-identical upload always links
// the document that already owns those bytes, whatever it was filed under
// or already linked to. There is no longer a 409 refusal for a match that
// isn't already "a photo" - that distinction no longer exists (no tag is
// written or read any more; PhotoIDs is a MIME-based view, and this route
// only ever reaches here for an image/jpeg or image/png upload in the first
// place). Shared by uploadEquipmentPhotoHandler's two ways of reaching that
// same byte-identical document - GetBySHA finding it up front, and Insert's
// own sha256 race finding it instead.
func linkExistingDocument(c echo.Context, equipmentID string, doc document) error {
	if err := globalDocumentStore.AddEquipmentPhoto(equipmentID, doc.ID); err != nil {
		return writeDocumentError(c, err)
	}
	return respondWithUpdatedEquipment(c, equipmentID, http.StatusOK)
}

// uploadEquipmentPhotoHandler is POST /api/inventory/equipment/:id/photos
// (multipart, one "file" part): stores the file through the same path
// uploadDocumentHandler uses (documents_handlers.go) - same
// documentMaxUploadBytes cap, same content-sniffed MIME detection, same
// sha256 dedupe - and links it at the end of the item's photo order. No tag
// is written (2026-09-25 amendment) - it is simply an ordinary document
// whose MIME type happens to be image/jpeg or image/png, which is all
// PhotoIDs' own view (inventory_store.go) has ever needed to know. Existence
// is checked FIRST, before the multipart body is ever read, so an upload to
// an unknown id never writes a file at all (ADR 0127's own test list: "An
// upload to an unknown id stores no document").
func uploadEquipmentPhotoHandler(c echo.Context) error {
	id := c.Param("id")
	if _, err := globalDocumentStore.GetEquipment(id); err != nil {
		return writeDocumentError(c, err)
	}

	dir := documentsDirPath()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed to prepare document storage"})
	}

	up, err := receiveUploadedFile(c, dir, documentMaxUploadBytes, nil)
	if err != nil || c.Response().Committed { // the intake already answered
		return err
	}

	// ADR 0127: "Accept JPEG or PNG only. Reject HEIC with the enrich
	// stage's existing message." - documentHEICRejectionMessage
	// (documents_enrich.go) is that same shared wording, so an operator
	// sees ONE explanation for "why can't Helmcentral use this" wherever
	// they meet it.
	mimeType := detectDocumentMIME(up.head, up.filename)
	switch {
	case isPhotoMIME(mimeType):
		// accepted
	case mimeType == "image/heic":
		os.Remove(up.tmpPath)
		return c.JSON(http.StatusBadRequest, map[string]string{"error": documentHEICRejectionMessage})
	default:
		os.Remove(up.tmpPath)
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "only JPEG or PNG photos are accepted"})
	}

	// Readiness is checked before the bytes ever move to their final,
	// content-addressed path - uploadDocumentHandler's own reasoning
	// (documents_handlers.go): a failure here removes only this attempt's
	// own temp file, never an existing document's.
	enrich, _, err := documentEnrichFlag("inventory: upload photo")
	if err != nil {
		os.Remove(up.tmpPath)
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}

	doc := document{
		Filename:  up.filename,
		MIME:      mimeType,
		SizeBytes: up.size,
		Enrich:    enrich,
	}

	return storeUploadedFile(dir, up, doc,
		func(existing document) error {
			// Identical bytes already in the library, found either before
			// Insert or by Insert's own sha256 race (uploadDocumentHandler's
			// own comment) - the file on disk belongs to that existing row.
			// No tag check any more (2026-09-25 amendment): it is simply
			// linked, whatever it was filed under.
			return linkExistingDocument(c, id, existing)
		},
		func(inserted document) error {
			if err := globalDocumentStore.AddEquipmentPhoto(id, inserted.ID); err != nil {
				// The document now exists but isn't linked - surfaced as-is
				// (AGENTS.md fail-fast policy) rather than silently leaving
				// an orphaned, unlinked photo document with no cleanup.
				return writeDocumentError(c, err)
			}
			wakeDocumentIndexer()
			return respondWithUpdatedEquipment(c, id, http.StatusCreated)
		},
		func(err error) error {
			return c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		},
	)
}

type setEquipmentPhotoOrderRequest struct {
	DocumentIDs []string `json:"document_ids"`
}

// setEquipmentPhotoOrderHandler is PUT /api/inventory/equipment/:id/photos:
// {document_ids: [...]}, rewriting sort_index to match the given order
// exactly - ADR 0127: "Make cover" is this same call with the chosen id
// moved to the front. document_ids must name EXACTLY the item's current
// photo set (errEquipmentPhotoSetMismatch -> 400, mapped through
// writeDocumentError/documentErrorStatus) - see SetEquipmentPhotoOrder's
// own doc comment (inventory_store.go) for why a partial reorder isn't
// accepted the way PatchEquipmentDocuments' add/remove diff is for
// ordinary links.
func setEquipmentPhotoOrderHandler(c echo.Context) error {
	limitNoteRequestBody(c)
	id := c.Param("id")

	var req setEquipmentPhotoOrderRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid body"})
	}

	if err := globalDocumentStore.SetEquipmentPhotoOrder(id, req.DocumentIDs); err != nil {
		return writeDocumentError(c, err)
	}
	return respondWithUpdatedEquipment(c, id, http.StatusOK)
}

// deleteEquipmentPhotoHandler is DELETE
// /api/inventory/equipment/:id/photos/:documentId[?delete=true]: detaches
// the photo (RemoveEquipmentPhoto - unlink only, 2026-09-25 amendment
// superseding "a photo has no life outside its item"). delete=true
// additionally deletes the document itself, but ONLY when it is still
// deletable AFTER the unlink - nothing else links it (uploads are
// deduplicated by sha256, so byte-identical photos on two items share one
// document row), it isn't filed in Documents or a manual, and it isn't a
// note (finding 3, 2026-09-25 amendment) - DocumentDeletableAsOrphanPhoto
// re-checks this fresh, rather than trusting GetEquipment's own possibly-
// stale exclusive_photo_ids. The document row
// is deleted through globalDocumentStore.Delete - the SAME method
// deleteDocumentHandler (documents_handlers.go) calls - and its file
// through the same removeDocumentFile helper, so a photo deleted this way
// goes through exactly the code path an ordinary Documents delete would.
// The sha lock spans the unlink AND the delete, so an upload racing the
// exact same content can never interleave into a row with no file or a
// file no row points at.
//
// If the unlink succeeds but the document delete fails, that failure says
// so explicitly (AGENTS.md fail-fast policy) - the photo is gone from the
// item either way; only the underlying document/file failed to go with it.
func deleteEquipmentPhotoHandler(c echo.Context) error {
	id := c.Param("id")
	documentID := c.Param("documentId")
	deleteDoc := c.QueryParam("delete") == "true"

	doc, err := globalDocumentStore.Get(documentID)
	if err != nil {
		return writeDocumentError(c, err)
	}

	unlockSHA := lockDocumentSHA(doc.SHA256)
	defer unlockSHA()

	if err := globalDocumentStore.RemoveEquipmentPhoto(id, documentID); err != nil {
		return writeDocumentError(c, err)
	}

	if deleteDoc {
		deletable, err := globalDocumentStore.DocumentDeletableAsOrphanPhoto(documentID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{
				"error": fmt.Sprintf("the photo was removed from the item, but checking whether it was safe to delete failed: %v", err),
			})
		}
		if deletable {
			sha, err := globalDocumentStore.Delete(documentID)
			if err != nil {
				return c.JSON(http.StatusInternalServerError, map[string]string{
					"error": fmt.Sprintf("the photo was removed from the item, but deleting it failed: %v", err),
				})
			}
			if err := removeDocumentFile(sha); err != nil {
				log.Printf("inventory: delete photo: failed to remove file %s: %v", filepath.Join(documentsDirPath(), sha), err)
				return c.JSON(http.StatusInternalServerError, map[string]string{
					"error": "the photo was removed from the item, but its file could not be removed from disk",
				})
			}
		}
	}
	return respondWithUpdatedEquipment(c, id, http.StatusOK)
}

// inventoryRoutes returns the /api routes for the equipment registry, zones, bins and photos.
// Each row carries its own auth tier (docs/adr/0177).
func inventoryRoutes() []apiRoute {
	return []apiRoute{
		// Inventory (plan "Inventory: the equipment registry and locations"):
		// the equipment registry's own API family, under /api/inventory/ -
		// deliberately separate from /api/equipment-profiles (profileRoutes),
		// which stays exactly where it is (plan's own decision: profiles
		// move in the UI only, in a later phase; the backend route never
		// changes). "/api/inventory/equipment/:id" registered after the bare
		// "/api/inventory/equipment" for readability only - Echo's router
		// prioritises static segments over param ones regardless of order (see
		// documentRoutes).
		{http.MethodGet, "/api/inventory/zones", tierRead, listZonesHandler},
		{http.MethodGet, "/api/inventory/equipment", tierRead, listEquipmentHandler},
		{http.MethodGet, "/api/inventory/equipment/:id", tierRead, getEquipmentHandler},
		{http.MethodGet, "/api/inventory/equipment/:id/dependants", tierRead, equipmentDependantsHandler},

		// Inventory writes (plan "Inventory: the equipment registry and
		// locations"). DELETE on a zone/bin still in use answers 409 with
		// {error, in_use} rather than the ordinary writeDocumentError
		// mapping - see deleteZoneHandler/deleteBinHandler's own doc
		// comments.
		{http.MethodPost, "/api/inventory/zones", tierWrite, createZoneHandler},
		{http.MethodPut, "/api/inventory/zones/:id", tierWrite, updateZoneHandler},
		{http.MethodDelete, "/api/inventory/zones/:id", tierWrite, deleteZoneHandler},
		{http.MethodPost, "/api/inventory/bins", tierWrite, createBinHandler},
		{http.MethodPut, "/api/inventory/bins/:id", tierWrite, updateBinHandler},
		{http.MethodDelete, "/api/inventory/bins/:id", tierWrite, deleteBinHandler},
		{http.MethodPost, "/api/inventory/equipment", tierWrite, createEquipmentHandler},
		{http.MethodPut, "/api/inventory/equipment/:id", tierWrite, updateEquipmentHandler},
		{http.MethodDelete, "/api/inventory/equipment/:id", tierWrite, deleteEquipmentHandler},
		{http.MethodPatch, "/api/inventory/equipment/:id/documents", tierWrite, patchEquipmentDocumentsHandler},

		// Photo routes (ADR 0127): a write-tier file intake, same size limit
		// and MIME sniffing as POST /api/documents (documentRoutes) - see
		// uploadEquipmentPhotoHandler's own doc comment.
		{http.MethodPost, "/api/inventory/equipment/:id/photos", tierWrite, uploadEquipmentPhotoHandler},
		{http.MethodPut, "/api/inventory/equipment/:id/photos", tierWrite, setEquipmentPhotoOrderHandler},
		{http.MethodDelete, "/api/inventory/equipment/:id/photos/:documentId", tierWrite, deleteEquipmentPhotoHandler},
	}
}

// writeEquipmentSavedNotReloaded answers an equipment write that committed
// but whose alarm rules could not be reloaded: a server fault, with the saved
// result beside the reason so the form does not offer to repeat it.
func writeEquipmentSavedNotReloaded(c echo.Context, err error, body map[string]any) error {
	log.Printf("inventory: %v", err)
	body["error"] = err.Error()
	return c.JSON(http.StatusInternalServerError, body)
}

// heaterSwitchChanges is how a save changes the switch of each item it touches:
// the item saved, and the owner it takes a source from. The hot water heater is
// a switch item, so only the switch group counts; a take of another group moves
// no switch. A swap hands the owner the saved item's old switch, a move leaves
// it none.
func heaterSwitchChanges(existing, item equipmentItem, owner *equipmentItem) []itemSourceChange {
	oldSwitch, newSwitch := sourceOf(existing, sourceSwitch), sourceOf(item, sourceSwitch)
	changes := []itemSourceChange{{ID: existing.ID, OldSource: oldSwitch, NewSource: newSwitch}}
	if owner == nil {
		return changes
	}
	ownerSwitch := sourceOf(*owner, sourceSwitch)
	handedOver := ownerSwitch
	if newSwitch != "" && newSwitch == ownerSwitch {
		// A swap hands the owner this item's old switch; a move leaves it none.
		handedOver = oldSwitch
	}
	return append(changes, itemSourceChange{ID: owner.ID, OldSource: ownerSwitch, NewSource: handedOver})
}
