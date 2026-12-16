package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

// Equipment kinds (ADR 0314). A kind says what sort of thing an item is. It
// comes from the item's profile, never from its source group, and every kind
// has one built-in generic profile the operator can edit but not delete.

const (
	profileKindHeater       = "heater"
	profileKindTank         = "tank"
	profileKindPump         = "pump"
	profileKindSolarCharger = "solar_charger"
	profileKindCharger      = "charger"
	profileKindInverter     = "inverter"
	profileKindCircuit      = "circuit"
	// profileKindVessel is reserved for the Vessel row (PR 3b): no ordinary
	// item may use it.
	profileKindVessel = "vessel"
	profileKindOther  = "other"

	genericProfilePrefix = "generic."
)

// equipmentKindDef is one row of the kinds table. A kind that is not Pickable
// is reserved: it exists so its generic profile does, but an item cannot be
// given it.
type equipmentKindDef struct {
	ID       string
	Label    string
	Pickable bool
	// RunsWithItem seeds the generic profile with runs_with_item: true, the
	// kinds whose items report only while the item they are part of runs
	// (ADR 0314). Every other kind is seeded with no key, which reads false.
	RunsWithItem bool
}

// equipmentKinds is the ordered kinds table; the order is the order the
// editor offers them in.
var equipmentKinds = []equipmentKindDef{
	{profileKindEngine, "Engine", true, false},
	{profileKindAlternator, "Alternator", true, true},
	{profileKindGenerator, "Generator", true, false},
	{profileKindBattery, "Battery", true, false},
	{profileKindHeater, "Heater", true, false},
	{profileKindTank, "Tank", true, false},
	{profileKindPump, "Pump", true, false},
	{profileKindSolarCharger, "Solar charger", true, false},
	{profileKindCharger, "Charger", true, false},
	{profileKindInverter, "Inverter", true, false},
	{profileKindCircuit, "Circuit", true, false},
	{profileKindVessel, "Vessel", false, false},
	{profileKindOther, "Other", true, false},
}

func equipmentKindDefFor(kind string) (equipmentKindDef, bool) {
	for _, def := range equipmentKinds {
		if def.ID == kind {
			return def, true
		}
	}
	return equipmentKindDef{}, false
}

func validEquipmentKind(kind string) bool {
	_, ok := equipmentKindDefFor(kind)
	return ok
}

func genericProfileID(kind string) string { return genericProfilePrefix + kind }

func isGenericProfileID(id string) bool { return strings.HasPrefix(id, genericProfilePrefix) }

// genericProfileKind is the kind a generic id names; ok is false for an id
// without the prefix or one that names no kind.
func genericProfileKind(id string) (string, bool) {
	if !isGenericProfileID(id) {
		return "", false
	}
	kind := strings.TrimPrefix(id, genericProfilePrefix)
	return kind, validEquipmentKind(kind)
}

// refuseGenericProfileID is the check for a profile being created or copied:
// no new profile may take the generic. prefix, even one of the ids that exist.
func refuseGenericProfileID(id string) error {
	if isGenericProfileID(id) {
		return fmt.Errorf("profile id %q is reserved: the generic. prefix belongs to the built-in profiles", id)
	}
	return nil
}

// seedGenericProfiles inserts any generic profile that is missing. INSERT OR
// IGNORE leaves an existing row, edits and all, alone, so the operator's
// limits survive a restart and a deleted row comes back empty. The one thing it
// adds to a row that exists is a runs_with_item key the seed carries and the
// stored body lacks (addSeededRunsWithItem).
func seedGenericProfiles(db *sql.DB) error {
	now := time.Now().UTC().Unix()
	for _, def := range equipmentKinds {
		p := engineProfile{SchemaVersion: 1, Kind: def.ID, ID: genericProfileID(def.ID), Name: def.Label}
		if def.RunsWithItem {
			yes := true
			p.RunsWithItem = &yes
		}
		body, err := marshalProfileBody(p)
		if err != nil {
			return err
		}
		if _, err := db.Exec(`INSERT OR IGNORE INTO equipment_profiles
			(id, kind, body, based_on_source, based_on_id, based_on_sha256, created_at, updated_at)
			VALUES (?, ?, ?, '', '', '', ?, ?)`, p.ID, p.Kind, body, now, now); err != nil {
			return fmt.Errorf("seed generic profile %s: %w", p.ID, err)
		}
		if def.RunsWithItem {
			if err := addSeededRunsWithItem(db, p.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// addSeededRunsWithItem adds runs_with_item: true to the stored body of a
// seeded generic row that lacks the key, once. It records that it ran, so a key
// the operator deletes afterwards stays deleted and reads false. A key that is
// present, an explicit false included, is never touched, and a run that changes
// nothing does not bump updated_at.
func addSeededRunsWithItem(db *sql.DB, id string) error {
	name := id + ":runs_with_item"
	var done int
	if err := db.QueryRow(`SELECT COUNT(*) FROM equipment_profile_updates WHERE name = ?`, name).Scan(&done); err != nil {
		return fmt.Errorf("update generic profile %s: %w", id, err)
	}
	if done > 0 {
		return nil
	}
	var body string
	if err := db.QueryRow(`SELECT body FROM equipment_profiles WHERE id = ?`, id).Scan(&body); err != nil {
		return fmt.Errorf("update generic profile %s: %w", id, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		return fmt.Errorf("update generic profile %s: stored body is not JSON: %w", id, err)
	}
	now := time.Now().UTC().Unix()
	if _, present := doc["runs_with_item"]; !present {
		doc["runs_with_item"] = json.RawMessage("true")
		updated, err := json.Marshal(doc)
		if err != nil {
			return fmt.Errorf("update generic profile %s: %w", id, err)
		}
		if _, err := db.Exec(`UPDATE equipment_profiles SET body = ?, updated_at = ? WHERE id = ?`, string(updated), now, id); err != nil {
			return fmt.Errorf("update generic profile %s: %w", id, err)
		}
		log.Printf("equipment-profiles: added runs_with_item: true to %s, which lacked it", id)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO equipment_profile_updates (name, applied_at) VALUES (?, ?)`, name, now); err != nil {
		return fmt.Errorf("update generic profile %s: %w", id, err)
	}
	return nil
}

// itemKind is the kind an item's profile gives it. No profile is Other. A
// profile that is missing or failed to load is unknown ("") and is never
// guessed at. It reads the stored kind column, with no parse, because the
// equipment list is polled; the loader's own list of profiles that failed
// decides the cannot-load case.
func itemKind(q sqlQueryer, profileID string) (string, error) {
	if profileID == "" {
		return profileKindOther, nil
	}
	var kind string
	err := q.QueryRow(`SELECT kind FROM equipment_profiles WHERE id = ?`, profileID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("item kind: read %s: %w", profileID, err)
	}
	_, problems := engineProfiles()
	for _, problem := range problems {
		if problem.ID == profileID || problem.ID == "" {
			return "", nil
		}
	}
	return kind, nil
}

// fillItemKinds sets Kind on every item, reading each distinct profile once.
func fillItemKinds(q sqlQueryer, items []equipmentItem) error {
	seen := map[string]string{}
	for i := range items {
		id := items[i].ProfileID
		kind, ok := seen[id]
		if !ok {
			var err error
			if kind, err = itemKind(q, id); err != nil {
				return err
			}
			seen[id] = kind
		}
		items[i].Kind = kind
	}
	return nil
}

var (
	errEquipmentProfileReserved = errors.New("a vessel profile is reserved for the Vessel and cannot be given to an item")
	// errEquipmentIsVessel is a delete asked of the Vessel, which is never
	// removed.
	errEquipmentIsVessel = errors.New("The Vessel can't be deleted")
	// errVesselStatusFixed is a status other than deployed asked of the Vessel:
	// stored would drop its maintenance out of Jobs.
	errVesselStatusFixed = errors.New("The Vessel stays deployed; it can't be marked stored")
	// errVesselNoBin is a bin asked of the Vessel, which is the boat and fits in none.
	errVesselNoBin = errors.New("The Vessel can't be filed in a bin")
	// errVesselProfileFixed is a profile change asked of the Vessel.
	errVesselProfileFixed = errors.New("The Vessel's profile can't be changed")
	// errVesselNoSource is a source given to, or taken from, the Vessel.
	errVesselNoSource = errors.New("The Vessel owns no SignalK source")
	// The part_of refusals (ADR 0314). Each is a 400 on the part_of field.
	errEquipmentPartOfSelf    = errors.New("An item can't be part of itself")
	errEquipmentPartOfLoop    = errors.New("That would make a loop")
	errEquipmentPartOfMissing = errors.New("The larger item doesn't exist")
	errVesselPartOfNothing    = errors.New("The Vessel is part of nothing")
)

// isPartOfError says whether err is one of the part_of refusals.
func isPartOfError(err error) bool {
	return errors.Is(err, errEquipmentPartOfSelf) || errors.Is(err, errEquipmentPartOfLoop) ||
		errors.Is(err, errEquipmentPartOfMissing) || errors.Is(err, errVesselPartOfNothing)
}

// seedVesselRow inserts the Vessel item if it is missing. It is a seed, not a
// conversion: INSERT OR IGNORE leaves an existing row, rename and all, alone,
// and a row deleted by hand comes back. The profile need not exist yet:
// profile_id is not a foreign key.
func seedVesselRow(db *sql.DB) error {
	now := time.Now().UTC().Unix()
	if _, err := db.Exec(`INSERT OR IGNORE INTO equipment
		(id, name, category, system, status, profile_id, created_at, updated_at)
		VALUES (?, 'Vessel', 'general', 'other', 'deployed', ?, ?, ?)`,
		alarmVesselItemID, genericProfileID(profileKindVessel), now, now); err != nil {
		return fmt.Errorf("seed the Vessel item: %w", err)
	}
	return nil
}

// refuseReservedProfileTx refuses a profile of the reserved vessel kind on an
// item, except generic.vessel on the Vessel itself (itemID "vessel"; "" on
// create). It lives in the store so REST, Mate and import all meet it. A
// profile that does not exist is not this check's business: the handlers
// validate the id, and a stored link to a deleted profile must stay editable.
func refuseReservedProfileTx(tx *sql.Tx, itemID, profileID string) error {
	if profileID == "" {
		return nil
	}
	var kind string
	err := tx.QueryRow(`SELECT kind FROM equipment_profiles WHERE id = ?`, profileID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check profile kind: %w", err)
	}
	if kind == profileKindVessel && !(itemID == alarmVesselItemID && profileID == genericProfileID(profileKindVessel)) {
		return errEquipmentProfileReserved
	}
	return nil
}

type equipmentKindView struct {
	Kind             string `json:"kind"`
	Label            string `json:"label"`
	GenericProfileID string `json:"generic_profile_id"`
	Reserved         bool   `json:"reserved"`
}

// GET /api/equipment-kinds
func equipmentKindsHandler(c echo.Context) error {
	out := make([]equipmentKindView, 0, len(equipmentKinds))
	for _, def := range equipmentKinds {
		out = append(out, equipmentKindView{Kind: def.ID, Label: def.Label, GenericProfileID: genericProfileID(def.ID), Reserved: !def.Pickable})
	}
	return c.JSON(http.StatusOK, out)
}

func equipmentKindRoutes() []apiRoute {
	return []apiRoute{{http.MethodGet, "/api/equipment-kinds", tierRead, equipmentKindsHandler}}
}
