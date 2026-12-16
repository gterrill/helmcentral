package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// This file is the inventory-scoped half of documentStore
// (documents_store.go): zones, bins and equipment records (plan "Inventory:
// the equipment registry and locations", Phase 0), following the same
// per-topic file split as notes_store.go and manuals_store.go. Unlike a
// manual (a document_folders row wearing a flag) or a note (a documents row
// wearing a kind), a zone/bin/equipment record is genuinely its own table -
// there is no existing row shape to reuse - so this file carries full CRUD
// rather than a thin scoped extension.
//
// Sentinel errors below follow manuals_store.go's own idiom exactly: a
// plain error value, checked with errors.Is by documentErrorStatus
// (documents_handlers.go) and by this file's own tests, one sentinel per
// distinct condition a caller might need to branch on. The one exception is
// inventoryInUseError (the RESTRICT-in-use case): a bare sentinel can say
// THAT a zone or bin is in use, but the 409 body's "in_use" count
// (inventory_handlers.go's delete handlers) needs the actual number, so
// that case is a small struct which still answers errors.Is(err,
// errZoneInUse) / errors.Is(err, errBinInUse) via its own Is method - the
// classification and the detail travel together without the handler having
// to parse either the struct's Error() string or SQLite's.

var (
	// errZoneNotFound is returned by any method that reads or writes a
	// specific zone id that does not exist - as the target itself, or as a
	// zone_id referenced by CreateBin/CreateEquipment/UpdateEquipment.
	errZoneNotFound = errors.New("zone not found")

	// errZoneNameInvalid is returned when a zone name, after trimming, is
	// empty. There is no length/character restriction beyond that (unlike
	// validateFolderName's 120-char/no-"/" rule) - a zone name is a short
	// free-text label ("Engine room (stbd)"), not a path segment.
	errZoneNameInvalid = errors.New("zone name is required")

	// errZoneNameTaken is returned by CreateZone/UpdateZone when another
	// zone already has the same name case-insensitively - the unique index
	// on lower(name) (documents_store.go's schema) is what actually
	// enforces this; this sentinel is what a clean pre-check maps it to.
	errZoneNameTaken = errors.New("a zone with this name already exists")

	// errZoneInUse is returned by DeleteZone when a bin still lives in the
	// zone, or an equipment item still references it directly - the
	// classification half of inventoryInUseError below, which carries the
	// exact count.
	errZoneInUse = errors.New("zone is in use")

	// errBinNotFound is returned by any method that reads or writes a
	// specific bin id that does not exist - as the target itself, or as a
	// bin_id referenced by CreateEquipment/UpdateEquipment.
	errBinNotFound = errors.New("bin not found")

	// errBinCodeInvalid is returned when a bin code, after trimming, is
	// empty - a bin without a printable code is not a location an operator
	// can label anything with.
	errBinCodeInvalid = errors.New("bin code is required")

	// errBinCodeTaken is returned by CreateBin/UpdateBin when another bin
	// already has the same code case-insensitively - boat-wide, not scoped
	// to one zone (inventory_bins_code's own schema comment: a code is read
	// off a printed label without knowing which zone it names).
	errBinCodeTaken = errors.New("a bin with this code already exists")

	// errBinInUse is returned by DeleteBin when an equipment item still
	// references it - the classification half of inventoryInUseError.
	errBinInUse = errors.New("bin is in use")

	// errEquipmentNotFound is returned by any method that operates on a
	// specific equipment id that does not exist.
	errEquipmentNotFound = errors.New("equipment not found")

	// errEquipmentNameRequired is returned when an equipment name, after
	// trimming, is empty.
	errEquipmentNameRequired = errors.New("equipment name is required")

	// errEquipmentInvalidSystem/Status are returned when a caller supplies a
	// value outside the schema's own CHECK-constrained enum. (category is not
	// validated: it is derived from the SignalK source, see
	// deriveEquipmentCategory.) system and status have a default (applied by
	// CreateEquipment/UpdateEquipment before this check ever runs), so only a
	// genuinely bogus non-blank value reaches these sentinels. The schema's own CHECK constraints are the
	// last line of defense if a caller somehow reaches the INSERT/UPDATE
	// with something these checks missed - a real, loud failure rather than
	// silently written bad data, never expected to actually fire.
	errEquipmentInvalidSystem = errors.New("unknown equipment system")

	// errEquipmentQuantityInvalid is returned when quantity or
	// required_quantity is negative. Zero is valid for both: a spare that has
	// run out is still a spare, and "out of stock" is derived from on hand
	// below required, never stored.
	errEquipmentQuantityInvalid = errors.New("quantity cannot be negative")
	errEquipmentInvalidStatus   = errors.New("status must be deployed or stored")

	// errEquipmentLocationMismatch is returned by validateEquipmentLocation
	// when a caller supplies BOTH zone_id and bin_id and they disagree - the
	// bin belongs to a different zone than the one named. Plan's own
	// decision: "If both are supplied and disagree, that is a validation
	// error, not a silent fix" - CreateEquipment/UpdateEquipment never
	// quietly repoint the request to the bin's real zone.
	errEquipmentLocationMismatch = errors.New("bin does not belong to the given zone")
)

// inventoryInUseError is DeleteZone/DeleteBin's return value whenever other
// rows still reference the zone or bin being deleted. RESTRICT is what the
// schema actually enforces (inventory_bins.zone_id and equipment.zone_id/
// bin_id all reference their target ON DELETE RESTRICT), but SQLite's own
// constraint-violation error carries no usable count for the operator to
// act on - "FOREIGN KEY constraint failed" says nothing about how many
// items are in the way. Task instructions are explicit on this point:
// DeleteZone/DeleteBin pre-check with COUNT(*) inside the SAME transaction
// as the eventual DELETE, rather than attempting the delete first and
// trying to parse the driver's error string - a COUNT the caller already
// has full control over is a number that can be trusted; a parsed error
// string is coupled to whatever text this exact SQLite build happens to
// produce today.
//
// Is satisfies errors.Is against whichever sentinel (errZoneInUse or
// errBinInUse) this particular error wraps, so a caller that only cares
// about "is this a such-and-such-in-use error" can keep using errors.Is
// exactly like every other sentinel in this file; a caller that ALSO wants
// the count (inventory_handlers.go's delete handlers, for the 409 body's
// "in_use" field) uses errors.As instead.
type inventoryInUseError struct {
	sentinel error
	Count    int
	Detail   string
}

func (e *inventoryInUseError) Error() string {
	return fmt.Sprintf("%s: %s", e.sentinel.Error(), e.Detail)
}

func (e *inventoryInUseError) Is(target error) bool { return target == e.sentinel }

// ── types ────────────────────────────────────────────────────────────────

// inventoryZone is one row of inventory_zones, an area aboard (salon,
// engine room, lazarette) - ADR 0065 §4's design, carried over unchanged.
// Bins is populated by ListZones and by the single-zone helpers below
// (CreateZone/UpdateZone), always as the zone's full, currently-ordered bin
// list, never lazily - a zone is small enough aboard a single boat that
// there is no listing of zones that doesn't also want to show what's in
// each one.
type inventoryZone struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	SortIndex int            `json:"sort_index"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	Bins      []inventoryBin `json:"bins"`
	// DeckID and Polygon (ADR 0156) are both set or both null: a zone is on a
	// deck plan with an outline, or it is not on a plan.
	DeckID  *string      `json:"deck_id"`
	Polygon [][2]float64 `json:"polygon"`
}

// inventoryBin is one row of inventory_bins: a numbered, printable-coded
// container filed inside exactly one zone.
type inventoryBin struct {
	ID        string    `json:"id"`
	ZoneID    string    `json:"zone_id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	SortIndex int       `json:"sort_index"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Pin (ADR 0156) is where the bin sits on its zone's deck plan, as
	// fractions of the plan image; null when it has not been placed.
	Pin *binPin `json:"pin"`
}

// binPin is a bin's position on a deck plan, x across and y down, each 0..1.
type binPin struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// equipmentItem is one row of equipment, the registry's own record, plus
// three read-only joined fields (ZoneName, BinCode, LinkCount) that only
// ever come back from a read (GetEquipment/ListEquipment) and are ignored
// on a write (CreateEquipment/UpdateEquipment read the request's ZoneID/
// BinID, never ZoneName/BinCode, to resolve where something lives).
// Aliases is always a non-nil, normalised (trimmed, deduped) slice - see
// normalizeAliases - so it serialises as "[]" rather than "null" on a
// record with none.
type equipmentItem struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	System       string `json:"system"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Serial       string `json:"serial"`
	PartNumber   string `json:"part_number"`
	Quantity     int    `json:"quantity"`
	// RequiredQuantity is how many of a spare the boat should carry; nil when
	// nobody has said. On hand below it is "out of stock" for a spare.
	RequiredQuantity *int    `json:"required_quantity"`
	Status           string  `json:"status"`
	ZoneID           *string `json:"zone_id"`
	BinID            *string `json:"bin_id"`
	LocationDetail   string  `json:"location_detail"`
	InstallDate      string  `json:"install_date"`
	ProfileID        string  `json:"profile_id"`
	// PartOf is the id of the one larger item this sits inside (ADR 0314), null
	// when none. Never omitted: the browser binds it through a TypeScript field.
	PartOf *string `json:"part_of"`
	// Kind is derived from the profile on every read and ignored on a write:
	// "other" for an item with no profile, "" when its profile is missing or
	// does not load.
	Kind           string    `json:"kind"`
	Aliases        []string  `json:"aliases"`
	VerifiedAboard bool      `json:"verified_aboard"`
	Notes          string    `json:"notes"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	// Sources are the SignalK nodes this item owns (ADR 0187, 0314), keyed by
	// source group: {"engine": "propulsion.port"}, or {} when it owns none,
	// never null. For now an item holds one source (PR 4c lifts that), and at
	// most one item owns a given source. CapacityAh, Cells, WarnVoltage and
	// HighVoltage describe a battery bank and are meaningful only on an item
	// whose source is a battery: capacity and cell count are not something
	// SignalK reliably publishes, and the two voltages override the linked
	// profile's per-cell thresholds (zero means "use the profile's numbers").
	Sources     map[string]string `json:"sources"`
	CapacityAh  float64           `json:"capacity_ah"`
	Cells       int               `json:"cells"`
	WarnVoltage float64           `json:"warn_voltage"`
	HighVoltage float64           `json:"high_voltage"`

	// TankWarnPercent and TankAlarmPercent are a tank's own alarm levels as a
	// percentage of full, and TankAlarmsOff silences its alarms while the Tanks
	// tile keeps its colours (ADR 0214). They are meaningful only on an item
	// whose source is a tank. Zero is blank: the kind's default applies.
	TankWarnPercent  float64 `json:"tank_warn_percent"`
	TankAlarmPercent float64 `json:"tank_alarm_percent"`
	TankAlarmsOff    bool    `json:"tank_alarms_off"`

	// PumpLimitS is how long a pump may run once Helmcentral starts it, in
	// seconds: 0 for the default of 120, otherwise 10 to 600. Only an item of
	// kind pump may hold one. Mate cannot change it.
	PumpLimitS int `json:"pump_limit_s"`

	// HourMeterSource is derived from the item's source on every read and
	// ignored on a write: the source's own runtime counter.
	HourMeterSource string `json:"hour_meter_source"`

	// Joined, read-only. Always the zero value on a value CreateEquipment/
	// UpdateEquipment haven't yet re-read after their own write.
	//
	// No omitempty anywhere in this struct, ADR 0115 §7: the browser binds
	// these fields through a TypeScript interface that declares every one of
	// them, and a key the server drops for an empty value arrives as
	// `undefined` in code that type-checked clean. An item with no zone and no
	// bin is the commonest shape there is - a record straight out of the New
	// item button - so it is exactly the one that must still carry the keys.
	ZoneName  string `json:"zone_name"`
	BinCode   string `json:"bin_code"`
	LinkCount int    `json:"link_count"`

	// PhotoIDs (ADR 0127, amended 2026-09-25) is a VIEW over the item's own
	// linked documents: whichever ones are image/jpeg or image/png, ordered
	// by sort_index then document_id, cover first - never nil (see
	// equipmentByID/ListEquipment, the same "always the keys" reasoning as
	// ZoneName/BinCode above). No tag is involved and none is written on
	// upload - a document is a photo because of what it IS (an image MIME
	// type), not because of a flag someone (an operator, Mate) happened to
	// set on it. It is NOT every equipment_documents link (EquipmentDocuments
	// returns that); it is the image-MIME subset, which is what the bin
	// page's photo strip and the editor's photo row both read. A photo also
	// still counts toward LinkCount and still shows in the Documents tab -
	// it is a linked document like any other, just one this view also
	// happens to surface as a picture.
	PhotoIDs []string `json:"photo_ids"`

	// ExclusivePhotoIDs (2026-09-25 amendment) is the subset of PhotoIDs that
	// reference NOTHING else - no other equipment_documents row anywhere
	// still links the same document. It is what the frontend's delete
	// dialogs offer to also delete: an item delete's "Also delete N
	// photo(s) only this item uses" checkbox, and the strip's per-photo
	// "Remove and delete" choice. Computed only by equipmentByID (GetEquipment)
	// - ListEquipment leaves it empty, the one place in this struct that is
	// NOT "always the keys": the Equipment index and the bin page's grid
	// never need it, and computing a per-row exclusivity subquery for every
	// item in a filtered listing would be work nothing reads.
	ExclusivePhotoIDs []string `json:"exclusive_photo_ids"`
}

// equipmentDocument is one row of EquipmentDocuments' output: an
// equipment_documents link joined against documents for the fields a
// document-picker list actually wants to show (title, filename, kind,
// note_type) - never the document's full body/markdown, which nothing about
// an equipment record's Documents tab needs. SortIndex (ADR 0127) is
// carried through unconditionally - EquipmentDocuments returns every link,
// photo or not, and the photo strip is what actually orders by it; this
// struct just stops hiding the column from a caller that wants it.
type equipmentDocument struct {
	DocumentID string `json:"document_id"`
	Title      string `json:"title"`
	Filename   string `json:"filename"`
	Kind       string `json:"kind"`
	NoteType   string `json:"note_type"`
	Source     string `json:"source"`
	SortIndex  int    `json:"sort_index"`
	// MIME and CreatedAt let the Documents list show a type badge, decide
	// on an image thumbnail and print the upload date without a fetch per
	// document.
	MIME      string    `json:"mime"`
	CreatedAt time.Time `json:"created_at"`
}

// equipmentFilter is ListEquipment's input: every field blank means no
// filter at all (every equipment record, matching queryDocuments' own
// nil-means-unfiltered convention). See ListEquipment's own doc comment for
// why Query matches name/manufacturer/model AND aliases entirely in Go
// rather than splitting the two into a SQL LIKE plus a Go-side pass. BinID
// (ADR 0127) is the bin page's own filter - `?bin=` on GET
// /api/inventory/equipment - and mirrors ZoneID exactly: an exact match
// against a foreign-key column, no substring matching involved.
type equipmentFilter struct {
	Category string
	System   string
	Status   string
	ZoneID   string
	BinID    string
	Query    string
}

// Valid* sets back every CHECK-constrained enum column equipment carries -
// used by CreateEquipment/UpdateEquipment (this file) and by
// validateEquipmentInput (inventory_handlers.go) so the two never drift
// apart on what counts as a legal value.
var (
	validEquipmentSystems = map[string]bool{
		"propulsion": true, "electrical": true, "water": true, "fuel": true,
		"bilge": true, "anchoring": true, "safety": true, "hvac": true,
		"navigation": true, "appliances": true, "structure": true, "other": true,
	}
	validEquipmentStatuses = map[string]bool{"deployed": true, "stored": true}
)

// ── zones ────────────────────────────────────────────────────────────────

// CreateZone validates and trims name, checks no zone already carries it
// case-insensitively, then inserts. sort_index starts at 0 - this cycle has
// no zone-reorder endpoint (plain CRUD, per plan), so every zone is born at
// the same sort_index and ListZones' own ORDER BY falls back to
// lower(name).
func (s *documentStore) CreateZone(name string) (zone inventoryZone, err error) {
	err = s.RunTx(lockDocumentsCreateZone, func(tx *sql.Tx, now time.Time) error {
		zone, err = createZoneTx(tx, now, name)
		return err
	})
	return zone, err
}

// createZoneTx is CreateZone inside an open transaction, so a changeset
// (ADR 0158) and the REST handler run the same command.
func createZoneTx(tx *sql.Tx, now time.Time, name string) (inventoryZone, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return inventoryZone{}, errZoneNameInvalid
	}
	taken, err := rowExists(tx, `SELECT 1 FROM inventory_zones WHERE lower(name) = lower(?)`, trimmed)
	if err != nil {
		return inventoryZone{}, fmt.Errorf("create zone: check name: %w", err)
	}
	if taken {
		return inventoryZone{}, errZoneNameTaken
	}

	id := uuid.NewString()
	if _, err := tx.Exec(
		`INSERT INTO inventory_zones (id, name, sort_index, created_at, updated_at) VALUES (?, ?, 0, ?, ?)`,
		id, trimmed, now.Unix(), now.Unix(),
	); err != nil {
		return inventoryZone{}, fmt.Errorf("create zone: %w", err)
	}
	return inventoryZone{ID: id, Name: trimmed, CreatedAt: now, UpdatedAt: now, Bins: []inventoryBin{}}, nil
}

// UpdateZone renames an existing zone - the only field this cycle's plain
// CRUD ever changes on a zone (sort_index has no editor this cycle; see
// CreateZone's own comment).
func (s *documentStore) UpdateZone(id, name string) (zone inventoryZone, err error) {
	err = s.RunTx(lockDocumentsUpdateZone, func(tx *sql.Tx, now time.Time) error {
		zone, err = updateZoneTx(tx, now, id, name)
		return err
	})
	return zone, err
}

func updateZoneTx(tx *sql.Tx, now time.Time, id, name string) (inventoryZone, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return inventoryZone{}, errZoneNameInvalid
	}
	ok, err := rowExists(tx, `SELECT 1 FROM inventory_zones WHERE id = ?`, id)
	if err != nil {
		return inventoryZone{}, fmt.Errorf("update zone: check exists: %w", err)
	}
	if !ok {
		return inventoryZone{}, errZoneNotFound
	}
	taken, err := rowExists(tx, `SELECT 1 FROM inventory_zones WHERE lower(name) = lower(?) AND id != ?`, trimmed, id)
	if err != nil {
		return inventoryZone{}, fmt.Errorf("update zone: check name: %w", err)
	}
	if taken {
		return inventoryZone{}, errZoneNameTaken
	}
	if _, err := tx.Exec(`UPDATE inventory_zones SET name = ?, updated_at = ? WHERE id = ?`, trimmed, now.Unix(), id); err != nil {
		return inventoryZone{}, fmt.Errorf("update zone: %w", err)
	}
	return zoneByID(tx, id)
}

// DeleteZone refuses to remove a zone that is still in use - a bin filed
// under it, or an equipment item referencing it directly. That second case
// covers a bin-placed item too: bin-implies-zone (validateEquipmentLocation
// below) means equipment.zone_id is ALWAYS set whenever bin_id is, so
// counting equipment by zone_id alone already reaches every item sitting in
// one of this zone's bins as well as every item assigned to the zone with
// no bin - there is no separate "equipment in a bin under this zone" count
// to also take, it would double-count. See inventoryInUseError's own doc
// comment for why this pre-checks with COUNT(*) rather than attempting the
// DELETE and inspecting what SQLite's RESTRICT violation says.
func (s *documentStore) DeleteZone(id string) error {
	return s.RunTx(lockDocumentsDeleteZone, func(tx *sql.Tx, now time.Time) error { return deleteZoneTx(tx, id) })
}

func deleteZoneTx(tx *sql.Tx, id string) error {
	ok, err := rowExists(tx, `SELECT 1 FROM inventory_zones WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete zone: check exists: %w", err)
	}
	if !ok {
		return errZoneNotFound
	}

	binCount, equipmentCount, err := zoneUseCounts(tx, id)
	if err != nil {
		return err
	}
	if total := binCount + equipmentCount; total > 0 {
		return &inventoryInUseError{
			sentinel: errZoneInUse,
			Count:    total,
			Detail:   fmt.Sprintf("%d bin(s) and %d equipment item(s) still reference it", binCount, equipmentCount),
		}
	}

	if _, err := tx.Exec(`DELETE FROM inventory_zones WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete zone: %w", err)
	}
	return nil
}

// zoneUseCounts is how many bins and equipment items reference a zone.
func zoneUseCounts(q sqlQueryer, id string) (bins, equipment int, err error) {
	if err := q.QueryRow(`SELECT COUNT(*) FROM inventory_bins WHERE zone_id = ?`, id).Scan(&bins); err != nil {
		return 0, 0, fmt.Errorf("delete zone: count bins: %w", err)
	}
	if err := q.QueryRow(`SELECT COUNT(*) FROM equipment WHERE zone_id = ?`, id).Scan(&equipment); err != nil {
		return 0, 0, fmt.Errorf("delete zone: count equipment: %w", err)
	}
	return bins, equipment, nil
}

// ListZones returns every zone, each with its own bins nested, both
// ordered sort_index then lower-name/code. Drains the zone listing query
// fully (rows.Close, before the per-zone bin lookups below ever run) for
// the same single-connection-pool reason ListManuals' own doc comment
// gives (manuals_store.go): a second query issued while the first's rows
// are still open would block forever on a pool that is exactly one
// connection wide.
func (s *documentStore) ListZones() ([]inventoryZone, error) {
	defer lockDocumentsListZones.held(&s.mu).release()

	rows, err := s.db.Query(`SELECT id, name, sort_index, created_at, updated_at, deck_id, polygon FROM inventory_zones ORDER BY sort_index, lower(name)`)
	if err != nil {
		return nil, fmt.Errorf("list zones: %w", err)
	}
	type zoneRow struct {
		id, name             string
		sortIndex            int
		createdAt, updatedAt int64
		deckID, polygon      sql.NullString
	}
	var raw []zoneRow
	for rows.Next() {
		var r zoneRow
		if err := rows.Scan(&r.id, &r.name, &r.sortIndex, &r.createdAt, &r.updatedAt, &r.deckID, &r.polygon); err != nil {
			rows.Close()
			return nil, fmt.Errorf("list zones: scan: %w", err)
		}
		raw = append(raw, r)
	}
	scanErr := rows.Err()
	rows.Close()
	if scanErr != nil {
		return nil, fmt.Errorf("list zones: %w", scanErr)
	}

	out := make([]inventoryZone, 0, len(raw))
	for _, r := range raw {
		bins, err := binsForZone(s.db, r.id)
		if err != nil {
			return nil, err
		}
		deckID, polygon, err := zoneLayoutFromColumns(r.deckID, r.polygon)
		if err != nil {
			return nil, err
		}
		out = append(out, inventoryZone{
			ID: r.id, Name: r.name, SortIndex: r.sortIndex,
			CreatedAt: time.Unix(r.createdAt, 0).UTC(), UpdatedAt: time.Unix(r.updatedAt, 0).UTC(),
			Bins: bins, DeckID: deckID, Polygon: polygon,
		})
	}
	return out, nil
}

// zoneByID reads a single zone plus its nested bins - the unlocked half of
// UpdateZone's return value, callable from inside a tx that already holds
// s.mu (documentStore's mutex is not reentrant, so ListZones/UpdateZone's
// own exported, locking methods can't call each other directly).
func zoneByID(q sqlQueryer, id string) (inventoryZone, error) {
	var z inventoryZone
	var createdAt, updatedAt int64
	var deckID, polygon sql.NullString
	err := q.QueryRow(`SELECT id, name, sort_index, created_at, updated_at, deck_id, polygon FROM inventory_zones WHERE id = ?`, id).
		Scan(&z.ID, &z.Name, &z.SortIndex, &createdAt, &updatedAt, &deckID, &polygon)
	if errors.Is(err, sql.ErrNoRows) {
		return inventoryZone{}, errZoneNotFound
	}
	if err != nil {
		return inventoryZone{}, fmt.Errorf("zone by id: %w", err)
	}
	z.CreatedAt = time.Unix(createdAt, 0).UTC()
	z.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	if z.DeckID, z.Polygon, err = zoneLayoutFromColumns(deckID, polygon); err != nil {
		return inventoryZone{}, err
	}

	bins, err := binsForZone(q, id)
	if err != nil {
		return inventoryZone{}, err
	}
	z.Bins = bins
	return z, nil
}

// binsForZone returns zoneID's own bins, ordered sort_index then
// lower(code) - shared by ListZones, zoneByID and UpdateZone's return value
// so there is exactly one query that decides bin order.
func binsForZone(q sqlQueryer, zoneID string) ([]inventoryBin, error) {
	rows, err := q.Query(
		`SELECT id, zone_id, code, name, sort_index, created_at, updated_at, pin_x, pin_y FROM inventory_bins WHERE zone_id = ? ORDER BY sort_index, lower(code)`,
		zoneID,
	)
	if err != nil {
		return nil, fmt.Errorf("bins for zone: %w", err)
	}
	defer rows.Close()

	out := []inventoryBin{}
	for rows.Next() {
		var b inventoryBin
		var createdAt, updatedAt int64
		var pinX, pinY sql.NullFloat64
		if err := rows.Scan(&b.ID, &b.ZoneID, &b.Code, &b.Name, &b.SortIndex, &createdAt, &updatedAt, &pinX, &pinY); err != nil {
			return nil, fmt.Errorf("bins for zone: scan: %w", err)
		}
		b.Pin = pinFromColumns(pinX, pinY)
		b.CreatedAt = time.Unix(createdAt, 0).UTC()
		b.UpdatedAt = time.Unix(updatedAt, 0).UTC()
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("bins for zone: %w", err)
	}
	return out, nil
}

// ── bins ─────────────────────────────────────────────────────────────────

// CreateBin validates zoneID exists and code is non-blank and unique
// (case-insensitively, boat-wide - inventory_bins_code's own schema
// comment), then inserts.
func (s *documentStore) CreateBin(zoneID, code, name string) (bin inventoryBin, err error) {
	err = s.RunTx(lockDocumentsCreateBin, func(tx *sql.Tx, now time.Time) error {
		bin, err = createBinTx(tx, now, zoneID, code, name)
		return err
	})
	return bin, err
}

func createBinTx(tx *sql.Tx, now time.Time, zoneID, code, name string) (inventoryBin, error) {
	trimmedCode := strings.TrimSpace(code)
	if trimmedCode == "" {
		return inventoryBin{}, errBinCodeInvalid
	}
	trimmedName := strings.TrimSpace(name)

	ok, err := rowExists(tx, `SELECT 1 FROM inventory_zones WHERE id = ?`, zoneID)
	if err != nil {
		return inventoryBin{}, fmt.Errorf("create bin: check zone: %w", err)
	}
	if !ok {
		return inventoryBin{}, errZoneNotFound
	}

	taken, err := rowExists(tx, `SELECT 1 FROM inventory_bins WHERE lower(code) = lower(?)`, trimmedCode)
	if err != nil {
		return inventoryBin{}, fmt.Errorf("create bin: check code: %w", err)
	}
	if taken {
		return inventoryBin{}, errBinCodeTaken
	}

	id := uuid.NewString()
	if _, err := tx.Exec(
		`INSERT INTO inventory_bins (id, zone_id, code, name, sort_index, created_at, updated_at) VALUES (?, ?, ?, ?, 0, ?, ?)`,
		id, zoneID, trimmedCode, trimmedName, now.Unix(), now.Unix(),
	); err != nil {
		return inventoryBin{}, fmt.Errorf("create bin: %w", err)
	}
	return inventoryBin{ID: id, ZoneID: zoneID, Code: trimmedCode, Name: trimmedName, CreatedAt: now, UpdatedAt: now}, nil
}

// UpdateBin renames/recodes an existing bin. It never re-zones one - plain
// CRUD, per plan, has no "move this bin to a different zone" action this
// cycle, so zone_id is fixed at creation and every equipment record already
// pointing at this bin keeps a location that still makes sense.
func (s *documentStore) UpdateBin(id, code, name string) (bin inventoryBin, err error) {
	err = s.RunTx(lockDocumentsUpdateBin, func(tx *sql.Tx, now time.Time) error {
		bin, err = updateBinTx(tx, now, id, code, name)
		return err
	})
	return bin, err
}

func updateBinTx(tx *sql.Tx, now time.Time, id, code, name string) (inventoryBin, error) {
	trimmedCode := strings.TrimSpace(code)
	if trimmedCode == "" {
		return inventoryBin{}, errBinCodeInvalid
	}
	trimmedName := strings.TrimSpace(name)

	ok, err := rowExists(tx, `SELECT 1 FROM inventory_bins WHERE id = ?`, id)
	if err != nil {
		return inventoryBin{}, fmt.Errorf("update bin: check exists: %w", err)
	}
	if !ok {
		return inventoryBin{}, errBinNotFound
	}

	taken, err := rowExists(tx, `SELECT 1 FROM inventory_bins WHERE lower(code) = lower(?) AND id != ?`, trimmedCode, id)
	if err != nil {
		return inventoryBin{}, fmt.Errorf("update bin: check code: %w", err)
	}
	if taken {
		return inventoryBin{}, errBinCodeTaken
	}

	if _, err := tx.Exec(`UPDATE inventory_bins SET code = ?, name = ?, updated_at = ? WHERE id = ?`, trimmedCode, trimmedName, now.Unix(), id); err != nil {
		return inventoryBin{}, fmt.Errorf("update bin: %w", err)
	}
	return binByID(tx, id)
}

// DeleteBin refuses to remove a bin that still has an equipment item
// pointing at it - see inventoryInUseError's own doc comment for why this
// pre-checks with COUNT(*) rather than attempting the DELETE.
func (s *documentStore) DeleteBin(id string) error {
	return s.RunTx(lockDocumentsDeleteBin, func(tx *sql.Tx, now time.Time) error { return deleteBinTx(tx, id) })
}

func deleteBinTx(tx *sql.Tx, id string) error {
	ok, err := rowExists(tx, `SELECT 1 FROM inventory_bins WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete bin: check exists: %w", err)
	}
	if !ok {
		return errBinNotFound
	}

	var equipmentCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM equipment WHERE bin_id = ?`, id).Scan(&equipmentCount); err != nil {
		return fmt.Errorf("delete bin: count equipment: %w", err)
	}
	if equipmentCount > 0 {
		return &inventoryInUseError{
			sentinel: errBinInUse,
			Count:    equipmentCount,
			Detail:   fmt.Sprintf("%d equipment item(s) still reference it", equipmentCount),
		}
	}

	if _, err := tx.Exec(`DELETE FROM inventory_bins WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete bin: %w", err)
	}
	return nil
}

// binByID reads a single bin - the unlocked helper UpdateBin's own return
// value calls from inside its own transaction.
func binByID(q sqlQueryer, id string) (inventoryBin, error) {
	var b inventoryBin
	var createdAt, updatedAt int64
	var pinX, pinY sql.NullFloat64
	err := q.QueryRow(`SELECT id, zone_id, code, name, sort_index, created_at, updated_at, pin_x, pin_y FROM inventory_bins WHERE id = ?`, id).
		Scan(&b.ID, &b.ZoneID, &b.Code, &b.Name, &b.SortIndex, &createdAt, &updatedAt, &pinX, &pinY)
	if errors.Is(err, sql.ErrNoRows) {
		return inventoryBin{}, errBinNotFound
	}
	if err != nil {
		return inventoryBin{}, fmt.Errorf("bin by id: %w", err)
	}
	b.CreatedAt = time.Unix(createdAt, 0).UTC()
	b.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	b.Pin = pinFromColumns(pinX, pinY)
	return b, nil
}

// ── equipment ────────────────────────────────────────────────────────────

// validateEquipmentLocation resolves and checks an equipment record's
// zone/bin pair before CreateEquipment/UpdateEquipment ever try to write
// it. A bin implies its own zone (plan's own decision): a caller supplying
// bin_id alone gets zone_id derived from the bin's own row; a caller
// supplying both gets a hard error if they disagree
// (errEquipmentLocationMismatch) rather than a silent correction to the
// bin's real zone, which would write something different from what was
// asked for without saying so. Returns the resolved zone_id (nil if
// neither was given, the caller's own zoneID if only that was given and it
// exists, or the bin's zone_id if binID was given).
func validateEquipmentLocation(q sqlQueryer, zoneID, binID *string) (*string, error) {
	if binID == nil {
		if zoneID == nil {
			return nil, nil
		}
		ok, err := rowExists(q, `SELECT 1 FROM inventory_zones WHERE id = ?`, *zoneID)
		if err != nil {
			return nil, fmt.Errorf("validate equipment location: check zone: %w", err)
		}
		if !ok {
			return nil, errZoneNotFound
		}
		return zoneID, nil
	}

	var binZoneID string
	err := q.QueryRow(`SELECT zone_id FROM inventory_bins WHERE id = ?`, *binID).Scan(&binZoneID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errBinNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("validate equipment location: read bin: %w", err)
	}

	if zoneID != nil && *zoneID != binZoneID {
		return nil, errEquipmentLocationMismatch
	}
	return &binZoneID, nil
}

// normalizeAliases trims every alias, drops blanks, and removes duplicates
// case-sensitively - "AIS" and "ais" are kept as distinct alt names, since
// an operator typing an acronym's exact casing is a deliberate choice, not
// noise to fold away - preserving first-seen order. Both CreateEquipment
// and UpdateEquipment run every alias list through this before it is ever
// marshalled to aliases_json, so the stored JSON is always the canonical
// form regardless of what a caller (a handler that already did its own
// pass, or a store test calling CreateEquipment directly) passed in - there
// is exactly one place a bare, un-normalised alias list could end up
// written to disk, and this is it.
func normalizeAliases(in []string) []string {
	// Keyed by the folded form, but the operator's own first spelling is what
	// gets stored: matching an alias against something the crew said is
	// case-insensitive, so "genset" and "Genset" are one alias spelled twice,
	// not two aliases. Folding only the KEY keeps the dedupe honest without
	// flattening the capitalisation the operator chose to look at.
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, a := range in {
		trimmed := strings.TrimSpace(a)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, trimmed)
	}
	return out
}

// equipmentColumns is every equipment column plus the two joined location
// fields and the link count, in the exact order scanEquipmentRow expects -
// the same documentColumns/scanDocument split documents_store.go itself
// uses, so a query built with this constant and scanEquipmentRow can never
// drift apart from each other.
var equipmentColumns = `e.id, e.name, e.category, e.system, e.manufacturer, e.model, e.serial, e.part_number, e.quantity, e.required_quantity, e.status,
	e.zone_id, e.bin_id, e.location_detail, e.install_date, e.profile_id, e.aliases_json,
	e.part_of,
	e.verified_aboard, e.notes, e.created_at, e.updated_at,
	` + equipmentSourcesExpr + `, e.capacity_ah, e.cells, e.warn_voltage, e.high_voltage,
	e.tank_warn_percent, e.tank_alarm_percent, e.tank_alarms_off, e.pump_limit_s,
	z.name, b.code,
	(SELECT COUNT(*) FROM equipment_documents ed WHERE ed.equipment_id = e.id)`

// equipmentFromClause is shared by every read of the equipment table that
// wants the joined zone name and bin code alongside it - equipmentByID and
// ListEquipment both start from exactly this, so the two can never
// disagree about which zone/bin a row's joined fields come from.
const equipmentFromClause = `equipment e
	LEFT JOIN inventory_zones z ON z.id = e.zone_id
	LEFT JOIN inventory_bins b ON b.id = e.bin_id`

func scanEquipmentRow(row rowScanner) (equipmentItem, error) {
	var it equipmentItem
	var zoneID, binID, zoneName, binCode, partOf sql.NullString
	var required sql.NullInt64
	var aliasesJSON, sources string
	var verified, tankAlarmsOff int
	var createdAt, updatedAt int64

	dest := []any{
		&it.ID, &it.Name, &it.Category, &it.System, &it.Manufacturer, &it.Model, &it.Serial, &it.PartNumber, &it.Quantity, &required, &it.Status,
		&zoneID, &binID, &it.LocationDetail, &it.InstallDate, &it.ProfileID, &aliasesJSON,
		&partOf,
		&verified, &it.Notes, &createdAt, &updatedAt,
		&sources,
	}
	dest = append(dest,
		&it.CapacityAh, &it.Cells, &it.WarnVoltage, &it.HighVoltage,
		&it.TankWarnPercent, &it.TankAlarmPercent, &tankAlarmsOff, &it.PumpLimitS,
		&zoneName, &binCode, &it.LinkCount,
	)
	if err := row.Scan(dest...); err != nil {
		return equipmentItem{}, err
	}

	if zoneID.Valid {
		v := zoneID.String
		it.ZoneID = &v
	}
	if binID.Valid {
		v := binID.String
		it.BinID = &v
	}
	if required.Valid {
		v := int(required.Int64)
		it.RequiredQuantity = &v
	}
	if partOf.Valid {
		v := partOf.String
		it.PartOf = &v
	}
	it.ZoneName = zoneName.String
	it.BinCode = binCode.String
	it.VerifiedAboard = verified != 0
	it.TankAlarmsOff = tankAlarmsOff != 0
	it.CreatedAt = time.Unix(createdAt, 0).UTC()
	it.UpdatedAt = time.Unix(updatedAt, 0).UTC()

	var aliases []string
	if err := json.Unmarshal([]byte(aliasesJSON), &aliases); err != nil {
		return equipmentItem{}, fmt.Errorf("scan equipment: aliases: %w", err)
	}
	if aliases == nil {
		aliases = []string{}
	}
	it.Aliases = aliases
	it.Sources = sourcesFromList(sources)
	it.HourMeterSource = sourceHourMeterPath(hourMeterSourceOf(it))

	return it, nil
}

// photoMIMEs is the exact set of MIME types photoIDsForEquipmentIDs treats
// as "this linked document is a photo" - image/jpeg or image/png, the same
// pair uploadEquipmentPhotoHandler accepts (inventory_handlers.go). No tag
// involved (2026-09-25 amendment): a document is a photo because of what it
// IS, not a flag written on upload.
var photoMIMEsClause = `d.mime IN ('` + strings.Join(photoMIMEs, `', '`) + `')`

// documentDeletableAsOrphanPhotoClause is the shared predicate for "this
// document may be deleted as a photo nothing else needs any more" (finding
// 3, 2026-09-25 amendment): it has no folder_id (not filed in Documents or
// a manual) and is kind='file' (an ordinary document, not a note). This is
// TWO of the three conditions - the third, "no other equipment_documents
// link", differs by caller (exclusivePhotoIDsForEquipmentID excludes only
// links other than the one being asked about; the post-unlink handler
// re-check wants NO link at all) and is expressed in each query's own WHERE
// clause rather than folded in here. Referenced against the `documents`
// table aliased `d` - every caller below joins or selects from it that way.
const documentDeletableAsOrphanPhotoClause = `d.folder_id IS NULL AND d.kind = 'file'`

// documentHasNoMaintenanceLogPhotoLinkClause is ADR 0138's own addition to
// "is this photo safe to delete": a document can be shared, by sha256
// dedupe, between an equipment item's own photo strip and a maintenance log
// entry's photos (on this item, a different item, or a calendar-only rule's
// log entry with no item at all) - so a check that only looks at
// equipment_documents can say a photo is exclusive to one item while a log
// entry still shows it. Every caller that decides "may this document be
// deleted" joins this alongside its own equipment_documents check - one
// predicate, shared, rather than three copies of the same subquery
// (exclusivePhotoIDsForEquipmentID and DocumentDeletableAsOrphanPhoto here,
// MaintenanceLogPhotoDeletableAsOrphan's own equipment_documents check in
// maintenance_store.go is this same shape from the other side). An open
// job's photos count here too (ADR 0269): Done shares them with its log line,
// and a document either one shows is not safe to delete.
const documentHasNoMaintenanceLogPhotoLinkClause = `NOT EXISTS (SELECT 1 FROM maintenance_log_photos mlp WHERE mlp.document_id = d.id)
		AND NOT EXISTS (SELECT 1 FROM open_job_photos ojp WHERE ojp.document_id = d.id)`

// documentHasNoEquipmentPhotoLinkClause is documentHasNoMaintenanceLogPhotoLinkClause's
// mirror image, used from the log-entry side (MaintenanceLogPhotoDeletableAsOrphan,
// maintenance_store.go): a document a maintenance log entry wants to delete
// must not still be linked to any equipment item's own photo strip either.
const documentHasNoEquipmentPhotoLinkClause = `NOT EXISTS (SELECT 1 FROM equipment_documents ed WHERE ed.document_id = d.id)`

// photoIDsForEquipmentIDs returns each of ids' own photo document ids
// (image/jpeg or image/png among its linked documents), cover first -
// ordered by sort_index then document_id. One aggregate query over every id
// at once (equipmentColumns' own doc comment gives the identical reasoning
// for the zone/bin join above it: a handful of items aboard one boat, never
// worth N+1 queries to avoid), shared by equipmentByID (one id) and
// ListEquipment (the whole filtered result) so the two can never compute
// this differently. Callers get back only the ids that actually matched -
// an id with no photos simply has no entry in the map, and every call site
// treats a missing key the same as an empty slice.
func photoIDsForEquipmentIDs(q sqlQueryer, ids []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(ids) == 0 {
		return out, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}

	rows, err := q.Query(`
		SELECT ed.equipment_id, ed.document_id
		FROM equipment_documents ed
		JOIN documents d ON d.id = ed.document_id AND `+photoMIMEsClause+`
		WHERE ed.equipment_id IN (`+strings.Join(placeholders, ",")+`)
		ORDER BY ed.equipment_id, ed.sort_index, ed.document_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("photo ids for equipment: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var equipmentID, documentID string
		if err := rows.Scan(&equipmentID, &documentID); err != nil {
			return nil, fmt.Errorf("photo ids for equipment: scan: %w", err)
		}
		out[equipmentID] = append(out[equipmentID], documentID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("photo ids for equipment: %w", err)
	}
	return out, nil
}

// exclusivePhotoIDsForEquipmentID returns the subset of equipmentID's own
// photo ids (photoIDsForEquipmentIDs' same image-MIME view) that are safe to
// delete alongside this item - the delete dialog's "also delete N photo(s)
// only this item uses" checkbox, and the strip's own per-photo "Remove and
// delete" choice. Finding 3 (2026-09-25 amendment): a document counts as
// deletable only when ALL of documentDeletableAsOrphanPhotoClause's own two
// conditions hold AND no other equipment_documents row, on any item, still
// links it - "only this item uses" must never silently delete a document
// still filed in Documents/a manual, still a note, or still linked
// elsewhere.
//
// ADR 0138 fix: also excludes a photo any maintenance log entry still shows
// (documentHasNoMaintenanceLogPhotoLinkClause) - without this, deleting an
// item with "also delete photos only this item uses" checked could destroy
// a photo a service log entry (on this item's own now-cascading log, a
// DIFFERENT item's log, or a calendar-only rule's log with no item at all)
// still needs, since a sha256-deduped upload can be linked from both places
// at once. This is the same check DocumentDeletableAsOrphanPhoto already
// applies to the single-photo "Remove and delete" path; this is the
// item-delete path applying the identical predicate rather than a second,
// divergent copy of it.
func exclusivePhotoIDsForEquipmentID(q sqlQueryer, equipmentID string) ([]string, error) {
	rows, err := q.Query(`
		SELECT ed.document_id
		FROM equipment_documents ed
		JOIN documents d ON d.id = ed.document_id AND `+photoMIMEsClause+`
		WHERE ed.equipment_id = ?
		AND (SELECT COUNT(*) FROM equipment_documents ed2 WHERE ed2.document_id = ed.document_id) = 1
		AND `+documentDeletableAsOrphanPhotoClause+`
		AND `+documentHasNoMaintenanceLogPhotoLinkClause+`
		ORDER BY ed.sort_index, ed.document_id`, equipmentID)
	if err != nil {
		return nil, fmt.Errorf("exclusive photo ids for equipment: %w", err)
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var documentID string
		if err := rows.Scan(&documentID); err != nil {
			return nil, fmt.Errorf("exclusive photo ids for equipment: scan: %w", err)
		}
		out = append(out, documentID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("exclusive photo ids for equipment: %w", err)
	}
	return out, nil
}

// equipmentByID reads a single equipment row, zone name, bin code and photo
// ids joined in. The unlocked helper GetEquipment's own locking method, and
// CreateEquipment/UpdateEquipment from inside their own transaction, all
// call this rather than duplicating the query.
func equipmentByID(q sqlQueryer, id string) (equipmentItem, error) {
	row := q.QueryRow(`SELECT `+equipmentColumns+` FROM `+equipmentFromClause+` WHERE e.id = ?`, id)
	it, err := scanEquipmentRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return equipmentItem{}, errEquipmentNotFound
	}
	if err != nil {
		return equipmentItem{}, fmt.Errorf("get equipment: %w", err)
	}

	photoMap, err := photoIDsForEquipmentIDs(q, []string{id})
	if err != nil {
		return equipmentItem{}, err
	}
	it.PhotoIDs = photoMap[id]
	if it.PhotoIDs == nil {
		it.PhotoIDs = []string{}
	}

	exclusive, err := exclusivePhotoIDsForEquipmentID(q, id)
	if err != nil {
		return equipmentItem{}, err
	}
	it.ExclusivePhotoIDs = exclusive
	if it.Kind, err = itemKind(q, it.ProfileID); err != nil {
		return equipmentItem{}, err
	}
	return it, nil
}

// deriveEquipmentCategory is the only place category is decided: an item
// with an hour meter is 'mechanical', one without is 'general'. Whatever a
// client sends is ignored (old clients and bin quick-add still send one), so
// the stored value can never disagree with the meter.
func deriveEquipmentCategory(signalkSource string) string {
	if sourceHourMeterPath(strings.TrimSpace(signalkSource)) != "" {
		return "mechanical"
	}
	return "general"
}

// validateEquipmentQuantities checks the two stock figures and returns them
// in the shape the INSERT/UPDATE binds: quantity as given (zero is a real
// value, not "unset" - the handler applies the default of one before it gets
// here), required as a nullable integer. A negative in either is refused; the
// schema's CHECKs would refuse it too, this just says so in words first.
func validateEquipmentQuantities(item equipmentItem) (quantity int, required any, err error) {
	if item.Quantity < 0 {
		return 0, nil, errEquipmentQuantityInvalid
	}
	if item.RequiredQuantity != nil {
		if *item.RequiredQuantity < 0 {
			return 0, nil, errEquipmentQuantityInvalid
		}
		required = *item.RequiredQuantity
	}
	return item.Quantity, required, nil
}

// CreateEquipment inserts a new equipment record. category is derived from
// the SignalK source (deriveEquipmentCategory); system and status
// default to 'other'/'deployed' when left blank, then both are checked
// against their own valid* set the same as a non-blank value would be -
// same treatment, just with a default value substituted first. zone_id/
// bin_id go through validateEquipmentLocation before anything is written,
// so a bad or contradictory location never reaches the INSERT at all.
func (s *documentStore) CreateEquipment(item equipmentItem) (created equipmentItem, err error) {
	err = s.RunTx(lockDocumentsCreateEquipment, func(tx *sql.Tx, now time.Time) error {
		created, err = createEquipmentTx(tx, now, item)
		return err
	})
	return created, s.reloadRulesAfterEquipmentWrite(err)
}

// createEquipmentTx is CreateEquipment inside an open transaction, so a
// changeset (ADR 0158) and the REST handler run the same command.
func createEquipmentTx(tx *sql.Tx, now time.Time, item equipmentItem) (equipmentItem, error) {
	name := strings.TrimSpace(item.Name)
	if name == "" {
		return equipmentItem{}, errEquipmentNameRequired
	}
	system := item.System
	if system == "" {
		system = "other"
	}
	if !validEquipmentSystems[system] {
		return equipmentItem{}, errEquipmentInvalidSystem
	}
	status := item.Status
	if status == "" {
		status = "deployed"
	}
	if !validEquipmentStatuses[status] {
		return equipmentItem{}, errEquipmentInvalidStatus
	}
	quantity, required, err := validateEquipmentQuantities(item)
	if err != nil {
		return equipmentItem{}, err
	}
	if err := validateEquipmentSource(tx, "", &item); err != nil {
		return equipmentItem{}, err
	}
	if err := refuseReservedProfileTx(tx, "", item.ProfileID); err != nil {
		return equipmentItem{}, err
	}
	partOf, err := validatePartOfTx(tx, "", item.PartOf)
	if err != nil {
		return equipmentItem{}, err
	}
	item.Category = deriveEquipmentCategory(hourMeterSourceOf(item))

	resolvedZoneID, err := validateEquipmentLocation(tx, item.ZoneID, item.BinID)
	if err != nil {
		return equipmentItem{}, err
	}

	aliasesJSON, err := json.Marshal(normalizeAliases(item.Aliases))
	if err != nil {
		return equipmentItem{}, fmt.Errorf("create equipment: marshal aliases: %w", err)
	}

	id := uuid.NewString()
	if _, err := tx.Exec(`
		INSERT INTO equipment (
			id, name, category, system, manufacturer, model, serial, part_number, quantity, required_quantity, status,
			zone_id, bin_id, location_detail, install_date, profile_id,
			aliases_json, verified_aboard, notes, created_at, updated_at,
			capacity_ah, cells, warn_voltage, high_voltage,
			tank_warn_percent, tank_alarm_percent, tank_alarms_off, part_of, pump_limit_s
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, name, item.Category, system, strings.TrimSpace(item.Manufacturer), strings.TrimSpace(item.Model), strings.TrimSpace(item.Serial), strings.TrimSpace(item.PartNumber), quantity, required, status,
		nullableString(resolvedZoneID), nullableString(item.BinID), item.LocationDetail, item.InstallDate, item.ProfileID,
		string(aliasesJSON), boolToInt(item.VerifiedAboard), item.Notes, now.Unix(), now.Unix(),
		item.CapacityAh, item.Cells, item.WarnVoltage, item.HighVoltage,
		item.TankWarnPercent, item.TankAlarmPercent, boolToInt(item.TankAlarmsOff), nullableString(partOf), item.PumpLimitS,
	); err != nil {
		return equipmentItem{}, fmt.Errorf("create equipment: %w", err)
	}
	if err := setEquipmentSourcesTx(tx, id, item.Sources); err != nil {
		return equipmentItem{}, err
	}
	// A new item claims the Vessel's rules on each source it holds (ADR 0314).
	for _, source := range item.Sources {
		if err := claimVesselRulesTx(tx, now, id, source); err != nil {
			return equipmentItem{}, err
		}
	}

	return equipmentByID(tx, id)
}

// UpdateEquipment replaces id's WHOLE editable field set in one
// transaction - a PUT, not a PATCH (plan's own API shape), the same
// full-replace contract CreateEquipment's own fields follow. zone_id/bin_id
// go through validateEquipmentLocation exactly as they do on create -
// there is no special-cased "location unchanged" path, so a PUT that
// merely echoes the record's current location back still gets it
// re-validated, which is cheap and keeps this method's location handling
// identical to CreateEquipment's rather than a second, subtly different
// copy of it.
func (s *documentStore) UpdateEquipment(id string, item equipmentItem) (updated equipmentItem, err error) {
	err = s.RunTx(lockDocumentsUpdateEquipment, func(tx *sql.Tx, now time.Time) error {
		updated, err = updateEquipmentTx(tx, now, id, item)
		return err
	})
	return updated, s.reloadRulesAfterEquipmentWrite(err)
}

func updateEquipmentTx(tx *sql.Tx, now time.Time, id string, item equipmentItem) (equipmentItem, error) {
	name := strings.TrimSpace(item.Name)
	if name == "" {
		return equipmentItem{}, errEquipmentNameRequired
	}
	system := item.System
	if system == "" {
		system = "other"
	}
	if !validEquipmentSystems[system] {
		return equipmentItem{}, errEquipmentInvalidSystem
	}
	status := item.Status
	if status == "" {
		status = "deployed"
	}
	if !validEquipmentStatuses[status] {
		return equipmentItem{}, errEquipmentInvalidStatus
	}
	quantity, required, err := validateEquipmentQuantities(item)
	if err != nil {
		return equipmentItem{}, err
	}

	ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, id)
	if err != nil {
		return equipmentItem{}, fmt.Errorf("update equipment: check exists: %w", err)
	}
	if !ok {
		return equipmentItem{}, errEquipmentNotFound
	}
	if err := validateEquipmentSource(tx, id, &item); err != nil {
		return equipmentItem{}, err
	}
	if err := refuseReservedProfileTx(tx, id, item.ProfileID); err != nil {
		return equipmentItem{}, err
	}
	if id == alarmVesselItemID {
		if item.ProfileID != genericProfileID(profileKindVessel) {
			return equipmentItem{}, errVesselProfileFixed
		}
		if status != "deployed" {
			return equipmentItem{}, errVesselStatusFixed
		}
		if item.BinID != nil && *item.BinID != "" {
			return equipmentItem{}, errVesselNoBin
		}
	}
	partOf, err := validatePartOfTx(tx, id, item.PartOf)
	if err != nil {
		return equipmentItem{}, err
	}
	item.Category = deriveEquipmentCategory(hourMeterSourceOf(item))
	oldSources, err := equipmentSourcesTx(tx, id)
	if err != nil {
		return equipmentItem{}, err
	}

	resolvedZoneID, err := validateEquipmentLocation(tx, item.ZoneID, item.BinID)
	if err != nil {
		return equipmentItem{}, err
	}

	aliasesJSON, err := json.Marshal(normalizeAliases(item.Aliases))
	if err != nil {
		return equipmentItem{}, fmt.Errorf("update equipment: marshal aliases: %w", err)
	}

	if _, err := tx.Exec(`
		UPDATE equipment SET
			name = ?, category = ?, system = ?, manufacturer = ?, model = ?, serial = ?, part_number = ?, quantity = ?, required_quantity = ?, status = ?,
			zone_id = ?, bin_id = ?, location_detail = ?, install_date = ?, profile_id = ?,
			aliases_json = ?, verified_aboard = ?, notes = ?, updated_at = ?,
			capacity_ah = ?, cells = ?, warn_voltage = ?, high_voltage = ?,
			tank_warn_percent = ?, tank_alarm_percent = ?, tank_alarms_off = ?, part_of = ?, pump_limit_s = ?
		WHERE id = ?`,
		name, item.Category, system, strings.TrimSpace(item.Manufacturer), strings.TrimSpace(item.Model), strings.TrimSpace(item.Serial), strings.TrimSpace(item.PartNumber), quantity, required, status,
		nullableString(resolvedZoneID), nullableString(item.BinID), item.LocationDetail, item.InstallDate, item.ProfileID,
		string(aliasesJSON), boolToInt(item.VerifiedAboard), item.Notes, now.Unix(),
		item.CapacityAh, item.Cells, item.WarnVoltage, item.HighVoltage,
		item.TankWarnPercent, item.TankAlarmPercent, boolToInt(item.TankAlarmsOff), nullableString(partOf), item.PumpLimitS,
		id,
	); err != nil {
		return equipmentItem{}, fmt.Errorf("update equipment: %w", err)
	}
	if err := setEquipmentSourcesTx(tx, id, item.Sources); err != nil {
		return equipmentItem{}, err
	}
	// Rules follow the item to another source in the same group; a group the
	// item no longer holds hands its rules back to the Vessel. Either way the
	// item claims the Vessel's rules on each source it holds now (ADR 0314).
	for group := range oldSources {
		if _, kept := item.Sources[group]; !kept {
			if err := releaseItemRulesTx(tx, now, id, oldSources, sourceGroup(group), false); err != nil {
				return equipmentItem{}, err
			}
		}
	}
	for _, source := range item.Sources {
		if err := claimVesselRulesTx(tx, now, id, source); err != nil {
			return equipmentItem{}, err
		}
	}

	return equipmentByID(tx, id)
}

// validatePartOfTx checks the larger item id is to sit inside and returns it
// trimmed, nil for none. id is "" on a create. It refuses the Vessel as a
// part (it is part of nothing), an item as part of itself, a parent that does
// not exist, and a parent that is already part of id further up its chain.
// An item may be part of the Vessel.
func validatePartOfTx(tx *sql.Tx, id string, parent *string) (*string, error) {
	parent = trimStringPtr(parent)
	if parent == nil {
		return nil, nil
	}
	if id == alarmVesselItemID {
		return nil, errVesselPartOfNothing
	}
	if id != "" && *parent == id {
		return nil, errEquipmentPartOfSelf
	}
	ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, *parent)
	if err != nil {
		return nil, fmt.Errorf("check part of: %w", err)
	}
	if !ok {
		return nil, errEquipmentPartOfMissing
	}
	if id == "" {
		return parent, nil
	}
	// Walk up the parent's chain. The seen set stops a loop that is already
	// stored, which this check would have refused, from running forever.
	seen := map[string]bool{}
	for at := *parent; at != ""; {
		if at == id {
			var name string
			if err := tx.QueryRow(`SELECT name FROM equipment WHERE id = ?`, *parent).Scan(&name); err != nil {
				return nil, fmt.Errorf("check part of: %w", err)
			}
			var self string
			if err := tx.QueryRow(`SELECT name FROM equipment WHERE id = ?`, id).Scan(&self); err != nil {
				return nil, fmt.Errorf("check part of: %w", err)
			}
			return nil, fmt.Errorf("%w: %s is already part of %s", errEquipmentPartOfLoop, name, self)
		}
		if seen[at] {
			break
		}
		seen[at] = true
		var next sql.NullString
		if err := tx.QueryRow(`SELECT part_of FROM equipment WHERE id = ?`, at).Scan(&next); err != nil {
			return nil, fmt.Errorf("check part of: %w", err)
		}
		at = next.String
	}
	return parent, nil
}

// PartsOf lists the items that are part of id, by name; never nil.
func (s *documentStore) PartsOf(id string) ([]dependantPart, error) {
	defer lockDocumentsPartsOf.held(&s.mu).release()
	rows, err := s.db.Query(`SELECT id, name FROM equipment WHERE part_of = ? ORDER BY name COLLATE NOCASE, id`, id)
	if err != nil {
		return nil, fmt.Errorf("list parts: %w", err)
	}
	defer rows.Close()
	parts := []dependantPart{}
	for rows.Next() {
		var p dependantPart
		if err := rows.Scan(&p.ID, &p.Name); err != nil {
			return nil, fmt.Errorf("list parts: %w", err)
		}
		parts = append(parts, p)
	}
	return parts, rows.Err()
}

// DeleteEquipment removes an equipment row. Its equipment_documents links
// need no explicit cleanup here - ON DELETE CASCADE on
// equipment_documents.equipment_id (documents_store.go's schema) removes
// them as part of the same SQLite-internal operation, proved by
// TestDocumentStore_DeleteEquipmentCascadesLinks (inventory_store_test.go)
// rather than merely assumed from the schema text. That cascade removes
// only the LINK - every linked document (photo or not) survives an item
// delete by default (2026-09-25 amendment: unlink only, the operator's own
// decision that a delete must never destroy a document without being asked).
//
// deletePhotos, when true, additionally deletes the document row (and,
// per the caller's own file, its bytes on disk) for each of id's own
// EXCLUSIVE photos - the ones exclusivePhotoIDsForEquipmentID already
// reports nothing else links, re-read fresh inside this same transaction
// rather than trusting a caller-supplied list, so a link added between
// that earlier read and this call can never be deleted out from under
// whoever just added it. A shared photo (still linked to another item) is
// never touched either way. Returns the sha256 of every document this call
// actually deleted, so deleteEquipmentHandler (inventory_handlers.go) can
// remove each one's file from disk too - the same store/handler split
// RemoveEquipmentPhoto/deleteEquipmentPhotoHandler already draw.
//
// This inlines the same single `DELETE FROM documents WHERE id = ?`
// documentStore.Delete (documents_store.go) itself runs, rather than
// calling that exported method directly - Delete manages its own
// transaction, and SQLite/database/sql here has no savepoint support to
// nest one transaction inside another, so the only way to keep "unlink
// this item, then delete its now-orphaned photos" atomic is to run both
// steps' SQL inside the one transaction this method already holds.
func (s *documentStore) DeleteEquipment(id string, deletePhotos bool) (deletedPhotoSHAs []string, err error) {
	err = s.RunTx(lockDocumentsDeleteEquipment, func(tx *sql.Tx, now time.Time) error {
		deletedPhotoSHAs, err = deleteEquipmentTx(tx, id, deletePhotos)
		return err
	})
	return deletedPhotoSHAs, s.reloadRulesAfterEquipmentWrite(err)
}

func deleteEquipmentTx(tx *sql.Tx, id string, deletePhotos bool) (deletedPhotoSHAs []string, err error) {
	if id == alarmVesselItemID {
		return nil, errEquipmentIsVessel
	}
	ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("delete equipment: check equipment: %w", err)
	}
	if !ok {
		return nil, errEquipmentNotFound
	}

	var exclusiveIDs []string
	if deletePhotos {
		exclusiveIDs, err = exclusivePhotoIDsForEquipmentID(tx, id)
		if err != nil {
			return nil, err
		}
	}

	// Its rules go back to the Vessel; those with no source left are deleted
	// (the dependants list named them first).
	sources, err := equipmentSourcesTx(tx, id)
	if err != nil {
		return nil, fmt.Errorf("delete equipment: read sources: %w", err)
	}
	if err := releaseItemRulesTx(tx, time.Now().UTC(), id, sources, "", true); err != nil {
		return nil, err
	}
	// Unlink the parts by hand so their updated_at, and with it the record
	// version a Mate change is built on, moves on. The part_of foreign key (ON
	// DELETE SET NULL) stays as a backstop.
	if _, err := tx.Exec(`UPDATE equipment SET part_of = NULL, updated_at = ? WHERE part_of = ?`, time.Now().UTC().Unix(), id); err != nil {
		return nil, fmt.Errorf("delete equipment: unlink parts: %w", err)
	}
	// Foreign keys are enforced on this connection (openSQLite verifies it), so
	// the delete takes the item's equipment_sources row with it, and its parts
	// stay as items of their own.
	if _, err := tx.Exec(`DELETE FROM equipment WHERE id = ?`, id); err != nil {
		return nil, fmt.Errorf("delete equipment: %w", err)
	}

	for _, docID := range exclusiveIDs {
		// The equipment row (and its cascade) is already gone by this point
		// - a fresh recheck here would only ever confirm what
		// exclusivePhotoIDsForEquipmentID already established inside this
		// SAME transaction, so there is nothing new for it to catch that a
		// concurrent writer couldn't just as easily have raced regardless.
		var sha string
		if err := tx.QueryRow(`SELECT sha256 FROM documents WHERE id = ?`, docID).Scan(&sha); err != nil {
			return nil, fmt.Errorf("delete equipment: read photo sha: %w", err)
		}
		if _, err := tx.Exec(`DELETE FROM documents WHERE id = ?`, docID); err != nil {
			return nil, fmt.Errorf("delete equipment: delete photo document: %w", err)
		}
		deletedPhotoSHAs = append(deletedPhotoSHAs, sha)
	}

	return deletedPhotoSHAs, nil
}

// GetEquipment reads a single equipment record, zone name and bin code
// joined in. It does NOT include the record's linked documents - that is
// EquipmentDocuments' own job (plan's method list keeps the two separate);
// the HTTP handler for GET /api/inventory/equipment/:id
// (inventory_handlers.go) calls both and composes {item, documents} itself.
func (s *documentStore) GetEquipment(id string) (equipmentItem, error) {
	defer lockDocumentsGetEquipment.held(&s.mu).release()
	return equipmentByID(s.db, id)
}

// EquipmentExists says whether an equipment item with this id is there, without
// reading the item.
func (s *documentStore) EquipmentExists(id string) (bool, error) {
	defer lockDocumentsEquipmentExists.held(&s.mu).release()
	return rowExists(s.db, `SELECT 1 FROM equipment WHERE id = ?`, id)
}

// equipmentMatchesQuery reports whether every whitespace-separated word of q
// (already trimmed and lowercased by the caller) is a case-insensitive
// substring of at least one of the item's name, manufacturer, model, aliases
// or zone name. Words may hit different fields and come in any order, so
// typing what a row shows ("Volvo Penta D2-40", "engine room") finds that
// row; it is the single match rule ListEquipment applies regardless of which
// field actually hits.
func equipmentMatchesQuery(it equipmentItem, q string) bool {
	fields := make([]string, 0, 4+len(it.Aliases))
	fields = append(fields, it.Name, it.Manufacturer, it.Model, it.ZoneName)
	fields = append(fields, it.Aliases...)
	for i := range fields {
		fields[i] = strings.ToLower(fields[i])
	}
	for _, word := range strings.Fields(q) {
		hit := false
		for _, f := range fields {
			if strings.Contains(f, word) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

// ListEquipment returns every equipment record matching filter, grouped by
// system then ordered by name - the Equipment index's own "grouped by
// system in enum order" wants a stable per-system, per-name order to
// display, and system's CHECK-constrained value set already sorts
// alphabetically close enough to plan's declared enum order for this
// cycle's plain listing (Phase 2's own grouping, if it wants a different
// order, re-sorts client-side rather than this method taking an explicit
// order parameter no other caller needs).
//
// Category/System/Status/ZoneID are applied as SQL WHERE clauses - each is
// an exact match against a CHECK-constrained column, so there is nothing
// approximate about them. Query is different: aliases_json is a JSON blob
// (this file's own top comment), not a column SQL can search a single
// alias out of without json_each, and running the SAME substring rule
// against name/manufacturer/model that aliases needs anyway (rather than a
// SQL LIKE for the structured columns and a DIFFERENT Go rule for aliases)
// keeps "does q match this record" one predicate, not two that could
// silently disagree about case-folding or partial-word matching. Equipment
// aboard one boat is a few dozen rows at most, so fetching every row that
// passes the structural filters and running equipmentMatchesQuery in Go
// over all of them costs nothing worth optimising away.
func (s *documentStore) ListEquipment(filter equipmentFilter) ([]equipmentItem, error) {
	defer lockDocumentsListEquipment.held(&s.mu).release()

	query := `SELECT ` + equipmentColumns + ` FROM ` + equipmentFromClause + ` WHERE 1=1`
	var args []any

	if filter.Category != "" {
		query += ` AND e.category = ?`
		args = append(args, filter.Category)
	}
	if filter.System != "" {
		query += ` AND e.system = ?`
		args = append(args, filter.System)
	}
	if filter.Status != "" {
		query += ` AND e.status = ?`
		args = append(args, filter.Status)
	}
	if filter.ZoneID != "" {
		query += ` AND e.zone_id = ?`
		args = append(args, filter.ZoneID)
	}
	if filter.BinID != "" {
		query += ` AND e.bin_id = ?`
		args = append(args, filter.BinID)
	}
	query += ` ORDER BY e.system, lower(e.name)`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list equipment: %w", err)
	}
	defer rows.Close()

	var out []equipmentItem
	for rows.Next() {
		it, err := scanEquipmentRow(rows)
		if err != nil {
			return nil, fmt.Errorf("list equipment: scan: %w", err)
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list equipment: %w", err)
	}

	// The Go-side `q` text filter runs BEFORE photoIDsForEquipmentIDs below -
	// review finding: this used to fetch photo ids for every structurally-
	// matching row first and only then filter by q, doing that lookup's own
	// work for rows the filter was about to discard. Filtering first means
	// the aggregate photo query below only ever runs over the rows this call
	// actually returns.
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	if q != "" {
		filtered := make([]equipmentItem, 0, len(out))
		for _, it := range out {
			if equipmentMatchesQuery(it, q) {
				filtered = append(filtered, it)
			}
		}
		out = filtered
	}

	// One aggregate photoIDsForEquipmentIDs call over the surviving result,
	// not one per item (that function's own doc comment) - the bin page and
	// the equipment index both need photo_ids on every row they show.
	ids := make([]string, len(out))
	for i, it := range out {
		ids[i] = it.ID
	}
	photoMap, err := photoIDsForEquipmentIDs(s.db, ids)
	if err != nil {
		return nil, err
	}
	if err := fillItemKinds(s.db, out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].PhotoIDs = photoMap[out[i].ID]
		if out[i].PhotoIDs == nil {
			out[i].PhotoIDs = []string{}
		}
		// ExclusivePhotoIDs' own doc comment: a listing never needs it, so
		// it is left an (always non-nil, per this struct's own "no
		// omitempty" convention) empty slice rather than run through
		// exclusivePhotoIDsForEquipmentID once per row.
		out[i].ExclusivePhotoIDs = []string{}
	}

	return out, nil
}

// ── equipment documents ──────────────────────────────────────────────────

// EquipmentDocuments returns id's linked documents, joined against
// documents for title/filename/kind/note_type, newest-linked-document-first.
// errEquipmentNotFound if id doesn't exist - an empty result must not be
// ambiguous between "this equipment has no linked documents" and "this
// equipment doesn't exist" (AGENTS.md's fail-fast policy). A link whose
// document row is gone cannot exist in the first place - ON DELETE CASCADE
// on equipment_documents.document_id removes the link the instant its
// document does (TestDocumentStore_DeletingDocumentRemovesEquipmentLinks) -
// so the JOIN below never needs an "or the document might not be there"
// tolerance; every row this query returns has a real document behind it by
// construction.
func (s *documentStore) EquipmentDocuments(id string) ([]equipmentDocument, error) {
	defer lockDocumentsEquipmentDocuments.held(&s.mu).release()

	ok, err := rowExists(s.db, `SELECT 1 FROM equipment WHERE id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("equipment documents: check equipment: %w", err)
	}
	if !ok {
		return nil, errEquipmentNotFound
	}

	rows, err := s.db.Query(`
		SELECT ed.document_id, d.title, d.filename, d.kind, d.note_type, ed.source, ed.sort_index, d.mime, d.created_at
		FROM equipment_documents ed
		JOIN documents d ON d.id = ed.document_id
		WHERE ed.equipment_id = ?
		ORDER BY d.created_at DESC, d.id DESC`, id)
	if err != nil {
		return nil, fmt.Errorf("equipment documents: %w", err)
	}
	defer rows.Close()

	out := []equipmentDocument{}
	for rows.Next() {
		var ed equipmentDocument
		var createdAt int64
		if err := rows.Scan(&ed.DocumentID, &ed.Title, &ed.Filename, &ed.Kind, &ed.NoteType, &ed.Source, &ed.SortIndex, &ed.MIME, &createdAt); err != nil {
			return nil, fmt.Errorf("equipment documents: scan: %w", err)
		}
		ed.CreatedAt = time.Unix(createdAt, 0).UTC()
		out = append(out, ed)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("equipment documents: %w", err)
	}
	return out, nil
}

// EquipmentLinkedToDocument is the set of equipment ids a document is linked
// to, so an update can show which suggested links already exist.
func (s *documentStore) EquipmentLinkedToDocument(docID string) (map[string]bool, error) {
	defer lockDocumentsEquipmentLinkedToDocument.held(&s.mu).release()
	rows, err := s.db.Query(`SELECT equipment_id FROM equipment_documents WHERE document_id = ?`, docID)
	if err != nil {
		return nil, fmt.Errorf("list equipment links: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// PatchEquipmentDocuments applies a DIFF to id's linked-document set in one
// transaction, PHOTOS INCLUDED (same "no tagged carve-out" rule
// SetEquipmentDocuments used to state, now on this method instead - a photo
// is an ordinary link, added/removed exactly like any other document id).
// This supersedes SetEquipmentDocuments' whole-set replace (2026-09-25
// amendment, again): the Documents tab used to have to resend every id it
// wanted linked, including ones it knew nothing about (a just-uploaded
// photo's own docEntries mirror had to be kept in exact lockstep or a save
// would silently unlink it); PATCH instead only ever says what changed.
//
// add: links every id not already linked, at max(sort_index)+1 among id's
// OWN existing links, assigned in add's own order - the same "never take
// the cover" rule SetEquipmentDocuments enforced for its own new links (see
// its superseded doc comment's "review finding" this method inherits
// verbatim). Linking something already linked is a no-op - its sort_index
// is left exactly where it was, never re-examined.
//
// remove: unlinks every id given. Unlinking something not currently linked
// is a no-op. This only ever deletes the equipment_documents row, never the
// document itself - the same unlink-only rule RemoveEquipmentPhoto already
// follows for the photo strip.
//
// Any equipment_documents row not named in EITHER add or remove is never
// touched, not even read - this is the entire point of the diff versus
// SetEquipmentDocuments' old "everything not in the set gets deleted"
// behaviour.
//
// An id in add that doesn't name a real documents row fails the
// equipment_documents.document_id foreign key and rolls back the WHOLE
// patch (both the add and the remove side) - deliberately NOT pre-checked
// here, for the same reason SetEquipmentDocuments never pre-checked it:
// inventory_handlers.go's own PATCH handler pre-checks every add id itself
// (via globalDocumentStore.Get) so it can name the specific offending id in
// a clean 404 before ever reaching this method; duplicating that same
// lookup here, only to throw its result away and let the FK re-derive the
// same answer, would be two places deciding the identical question. This
// method's job is only to make the write atomic and correct - AGENTS.md's
// fail-fast policy: the real constraint failure surfaces as-is.
//
// add and remove are EACH deduped here, first-occurrence order kept within
// each list, for the same reason SetEquipmentDocuments deduped docIDs: an
// id named twice in the same list means the same thing as once, and left
// undeduped a repeated add id would collide with equipment_documents' own
// (equipment_id, document_id) primary key on the second INSERT attempt.
//
// An id named in BOTH add and remove is resolved by letting remove win -
// unlinking is the more destructive, more explicit of the two operations a
// single PATCH can request for the same id, and "the operator just asked to
// remove this" reads as the stronger intent than an add sitting alongside
// it in the same call. No caller in this codebase actually sends the same
// id in both lists; this is a documented tie-break for a case the spec
// leaves open, not a behaviour anything currently exercises.
func (s *documentStore) PatchEquipmentDocuments(id string, add, remove []string) error {
	return s.RunTx(lockDocumentsPatchEquipmentDocuments, func(tx *sql.Tx, now time.Time) error {
		ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, id)
		if err != nil {
			return fmt.Errorf("patch equipment documents: check equipment: %w", err)
		}
		if !ok {
			return errEquipmentNotFound
		}

		removeSet := map[string]bool{}
		removeOrdered := make([]string, 0, len(remove))
		for _, docID := range remove {
			if removeSet[docID] {
				continue
			}
			removeSet[docID] = true
			removeOrdered = append(removeOrdered, docID)
		}

		addSeen := map[string]bool{}
		addOrdered := make([]string, 0, len(add))
		for _, docID := range add {
			if addSeen[docID] || removeSet[docID] {
				// Deduped, and remove wins when an id names both - see this
				// method's own doc comment for why.
				continue
			}
			addSeen[docID] = true
			addOrdered = append(addOrdered, docID)
		}

		for _, docID := range removeOrdered {
			if _, err := tx.Exec(
				`DELETE FROM equipment_documents WHERE equipment_id = ? AND document_id = ?`,
				id, docID,
			); err != nil {
				return fmt.Errorf("patch equipment documents: unlink %s: %w", docID, err)
			}
		}

		if len(addOrdered) == 0 {
			return nil
		}

		existing := map[string]bool{}
		rows, err := tx.Query(`SELECT document_id FROM equipment_documents WHERE equipment_id = ?`, id)
		if err != nil {
			return fmt.Errorf("patch equipment documents: read existing links: %w", err)
		}
		for rows.Next() {
			var docID string
			if err := rows.Scan(&docID); err != nil {
				rows.Close()
				return fmt.Errorf("patch equipment documents: scan existing link: %w", err)
			}
			existing[docID] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("patch equipment documents: read existing links: %w", err)
		}
		rows.Close()

		// Same "never take the cover" rule SetEquipmentDocuments enforced: every
		// id this call actually links gets max(sort_index)+1 among id's OWN
		// existing links (computed AFTER remove above has already run, so a
		// remove+add pair for the same slot lands after whatever remains), in
		// add's own order.
		var maxSort sql.NullInt64
		if err := tx.QueryRow(`SELECT MAX(sort_index) FROM equipment_documents WHERE equipment_id = ?`, id).Scan(&maxSort); err != nil {
			return fmt.Errorf("patch equipment documents: max sort: %w", err)
		}
		nextSort := 0
		if maxSort.Valid {
			nextSort = int(maxSort.Int64) + 1
		}

		for _, docID := range addOrdered {
			if existing[docID] {
				continue
			}
			if _, err := tx.Exec(
				`INSERT INTO equipment_documents (equipment_id, document_id, source, sort_index, created_at) VALUES (?, ?, 'operator', ?, ?)`,
				id, docID, nextSort, now.Unix(),
			); err != nil {
				return fmt.Errorf("patch equipment documents: link %s: %w", docID, err)
			}
			nextSort++
		}

		return nil
	})
}

// ── equipment photos ─────────────────────────────────────────────────────
// 2026-09-25 amendment: a photo is no longer a tagged document - it is
// whichever of an item's ordinary linked documents happens to be image/jpeg
// or image/png (photoIDsForEquipmentIDs' own doc comment). AddEquipmentPhoto/
// SetEquipmentPhotoOrder/RemoveEquipmentPhoto below still exist as their own
// methods (the photo strip still wants "link at the end", "reorder", "unlink
// this one" as distinct operations from PatchEquipmentDocuments' add/remove
// diff), but none of them write or read a tag any more - they read and
// write equipment_documents links exactly like PatchEquipmentDocuments does,
// just scoped to one document at a time or ordered by photoIDsForEquipmentIDs'
// own image-MIME view.

// errEquipmentPhotoSetMismatch is returned by SetEquipmentPhotoOrder when
// order doesn't name EXACTLY the item's current photo id set - ADR 0127:
// "must name exactly the item's current photo set, or it returns 400",
// deliberately not a partial/diff-based API the way PatchEquipmentDocuments'
// add/remove is for ordinary links, so a stale client's PUT can never
// silently add or drop a photo.
var errEquipmentPhotoSetMismatch = errors.New("photo set does not match the item's current photos")

// errEquipmentPhotoNotFound is returned by RemoveEquipmentPhoto when
// documentID is not currently one of equipmentID's own photos (linked AND
// image/jpeg or image/png) - a stale UI, an id belonging to a different
// item's photo, or a linked document that isn't an image. Distinct from
// errEquipmentNotFound, which means the equipment record itself doesn't
// exist.
var errEquipmentPhotoNotFound = errors.New("photo not found on this item")

// sameIDSet reports whether a and b hold the same ids, in any order -
// SetEquipmentPhotoOrder's own "exactly the current set" check.
func sameIDSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[string]int, len(a))
	for _, v := range a {
		counts[v]++
	}
	for _, v := range b {
		counts[v]--
	}
	for _, c := range counts {
		if c != 0 {
			return false
		}
	}
	return true
}

// EquipmentPhotoIDBySHA returns the id of the document with these bytes if it
// is linked to equipmentID, or "" if the item has no such document.
func (s *documentStore) EquipmentPhotoIDBySHA(equipmentID, sha string) (string, error) {
	defer lockDocumentsEquipmentPhotoIDBySHA.held(&s.mu).release()
	var id string
	err := s.db.QueryRow(`
		SELECT d.id FROM equipment_documents ed
		JOIN documents d ON d.id = ed.document_id
		WHERE ed.equipment_id = ? AND d.sha256 = ?`, equipmentID, sha).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("equipment photo by sha256: %w", err)
	}
	return id, nil
}

// AddEquipmentPhoto links documentID to equipmentID, at the end of the
// item's current photo order - max(sort_index)+1 among its OWN photo
// (image-MIME) links (ADR 0127: "the first one is the cover"), so a freshly
// uploaded or shared photo always lands after every photo already on the
// strip. A no-op if the link already exists (equipment_documents' PRIMARY
// KEY is (equipment_id, document_id) - re-adding an existing pair, e.g.
// identical photo bytes uploaded twice for the same item, leaves its
// position exactly where it already was rather than erroring). This is also
// the ONLY place a byte-identical upload's dedupe match gets linked
// (inventory_handlers.go's uploadEquipmentPhotoHandler) - 2026-09-25
// amendment: there is no longer a 409 refusal for a sha match that names a
// document the operator filed for some other reason; it is simply linked,
// the same as any other existing document would be.
func (s *documentStore) AddEquipmentPhoto(equipmentID, documentID string) error {
	return s.RunTx(lockDocumentsAddEquipmentPhoto, func(tx *sql.Tx, now time.Time) error {
		ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, equipmentID)
		if err != nil {
			return fmt.Errorf("add equipment photo: check equipment: %w", err)
		}
		if !ok {
			return errEquipmentNotFound
		}

		already, err := rowExists(tx, `SELECT 1 FROM equipment_documents WHERE equipment_id = ? AND document_id = ?`, equipmentID, documentID)
		if err != nil {
			return fmt.Errorf("add equipment photo: check existing link: %w", err)
		}
		if already {
			return nil
		}

		var maxSort sql.NullInt64
		if err := tx.QueryRow(`
			SELECT MAX(ed.sort_index) FROM equipment_documents ed
			JOIN documents d ON d.id = ed.document_id AND `+photoMIMEsClause+`
			WHERE ed.equipment_id = ?`, equipmentID).Scan(&maxSort); err != nil {
			return fmt.Errorf("add equipment photo: max sort: %w", err)
		}
		next := 0
		if maxSort.Valid {
			next = int(maxSort.Int64) + 1
		}

		if _, err := tx.Exec(
			`INSERT INTO equipment_documents (equipment_id, document_id, source, sort_index, created_at) VALUES (?, ?, 'operator', ?, ?)`,
			equipmentID, documentID, next, now.Unix(),
		); err != nil {
			return fmt.Errorf("add equipment photo: link: %w", err)
		}

		return nil
	})
}

// SetEquipmentPhotoOrder rewrites sort_index on equipmentID's existing
// photo links to match order exactly - ADR 0127: "Make cover" is this same
// call with the chosen id moved to the front. order must name EXACTLY the
// item's current photo id set (errEquipmentPhotoSetMismatch otherwise - see
// its own doc comment for why a partial reorder isn't accepted the way
// PatchEquipmentDocuments' add/remove diff is for ordinary links).
func (s *documentStore) SetEquipmentPhotoOrder(equipmentID string, order []string) error {
	return s.RunTx(lockDocumentsSetEquipmentPhotoOrder, func(tx *sql.Tx, now time.Time) error {
		ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, equipmentID)
		if err != nil {
			return fmt.Errorf("set equipment photo order: check equipment: %w", err)
		}
		if !ok {
			return errEquipmentNotFound
		}

		photoMap, err := photoIDsForEquipmentIDs(tx, []string{equipmentID})
		if err != nil {
			return err
		}
		if !sameIDSet(photoMap[equipmentID], order) {
			return errEquipmentPhotoSetMismatch
		}

		for i, docID := range order {
			if _, err := tx.Exec(
				`UPDATE equipment_documents SET sort_index = ? WHERE equipment_id = ? AND document_id = ?`,
				i, equipmentID, docID,
			); err != nil {
				return fmt.Errorf("set equipment photo order: %w", err)
			}
		}

		return nil
	})
}

// RemoveEquipmentPhoto detaches documentID from equipmentID's photo strip -
// UNLINK ONLY (2026-09-25 amendment, superseding the earlier "a photo has no
// life outside its item" rule: the operator's own decision is that removing
// a photo, or deleting the item it belongs to, must never destroy a document
// without being explicitly asked - deleteEquipmentPhotoHandler is what
// offers that choice, via its own `delete` query flag, and does the actual
// document deletion itself, reusing the same DELETE the exported Delete
// method runs; this method never touches the documents table at all any
// more). errEquipmentPhotoNotFound if documentID isn't currently one of
// equipmentID's own photos (linked AND image/jpeg or image/png).
func (s *documentStore) RemoveEquipmentPhoto(equipmentID, documentID string) error {
	return s.RunTx(lockDocumentsRemoveEquipmentPhoto, func(tx *sql.Tx, now time.Time) error {
		ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, equipmentID)
		if err != nil {
			return fmt.Errorf("remove equipment photo: check equipment: %w", err)
		}
		if !ok {
			return errEquipmentNotFound
		}

		isPhoto, err := rowExists(tx, `
			SELECT 1 FROM equipment_documents ed
			JOIN documents d ON d.id = ed.document_id AND `+photoMIMEsClause+`
			WHERE ed.equipment_id = ? AND ed.document_id = ?`, equipmentID, documentID)
		if err != nil {
			return fmt.Errorf("remove equipment photo: check link: %w", err)
		}
		if !isPhoto {
			return errEquipmentPhotoNotFound
		}

		if _, err := tx.Exec(
			`DELETE FROM equipment_documents WHERE equipment_id = ? AND document_id = ?`,
			equipmentID, documentID,
		); err != nil {
			return fmt.Errorf("remove equipment photo: unlink: %w", err)
		}

		return nil
	})
}

// DocumentDeletableAsOrphanPhoto reports whether documentID may be deleted
// after being unlinked from an item's photo strip -
// deleteEquipmentPhotoHandler's own "re-check exclusivity server-side at
// delete time" (inventory_handlers.go): called AFTER RemoveEquipmentPhoto's
// own unlink, so a document another item linked in the meantime is never
// mistaken for orphaned just because it was exclusive to THIS item a moment
// ago. Finding 3 (2026-09-25 amendment, renamed from
// DocumentStillLinkedToEquipment): deletable only when NO equipment_documents
// row anywhere still references it AND documentDeletableAsOrphanPhotoClause's
// own two conditions hold - not filed in Documents/a manual, not a note.
//
// ADR 0138 amendment: also checks maintenance_log_photos - a photo can be
// shared (by sha256 dedupe) between an equipment item's own strip and a
// service log entry, so an equipment-side unlink must not delete a document
// a log entry still shows. MaintenanceLogPhotoDeletableAsOrphan
// (maintenance_store.go) is this same check from the log-entry side.
func (s *documentStore) DocumentDeletableAsOrphanPhoto(documentID string) (bool, error) {
	defer lockDocumentsDocumentDeletableAsOrphan.held(&s.mu).release()
	return rowExists(s.db, `
		SELECT 1 FROM documents d
		WHERE d.id = ?
		AND `+documentDeletableAsOrphanPhotoClause+`
		AND `+documentHasNoEquipmentPhotoLinkClause+`
		AND `+documentHasNoMaintenanceLogPhotoLinkClause, documentID)
}

// reloadRulesAfterEquipmentWrite reloads the alarm engine's copy of the rules
// once an equipment write has committed, because the write may have claimed,
// released or deleted rules. A failed write is returned as it is; a committed
// write whose reload failed says so (errAlarmRulesNotReloaded).
func (s *documentStore) reloadRulesAfterEquipmentWrite(writeErr error) error {
	invalidateSourceItems()
	if writeErr != nil {
		return writeErr
	}
	if err := refreshAlarmRules(s); err != nil {
		return fmt.Errorf("%w (%v)", errAlarmRulesNotReloaded, err)
	}
	return nil
}
