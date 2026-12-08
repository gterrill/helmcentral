package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// equipment_source.go is the write-side rule for an item's SignalK source
// (ADR 0187): the source is one of the eight shapes in vessel_sources.go, no
// two items own the same one, and the bank figures sit only on a battery.

var (
	// errEquipmentSourceInvalid wraps the reason a source or a bank figure is
	// refused.
	errEquipmentSourceInvalid = errors.New("invalid SignalK source")
	// errEquipmentSourceMoved is a swap or move asked for against an owner
	// that no longer holds the source, because someone changed it first.
	errEquipmentSourceMoved = errors.New("that source has moved to another item since this page loaded; reload and pick it again")
	// errEquipmentSourceChanged is a swap or move whose result is not the one
	// the page described, because the item's own source changed.
	errEquipmentSourceChanged = errors.New("this item's source changed since the page loaded; reload and pick it again")
)

// equipmentSourceTakenError says which item already owns a source, so the
// operator can go and free it rather than guess.
type equipmentSourceTakenError struct {
	Source   string
	ItemID   string
	ItemName string
}

func (e *equipmentSourceTakenError) Error() string {
	return fmt.Sprintf("%s is already on %q. To give it to another item, pick it on that item's Source list.", e.Source, e.ItemName)
}

// equipmentSourceExpr is an item's source as a column of a query that has the
// equipment table aliased e: its equipment_sources row, or ” when it has none.
// One source per item until PR 4b (ADR 0314).
const equipmentSourceExpr = `COALESCE((SELECT s.source FROM equipment_sources s WHERE s.item_id = e.id), '')`

// equipmentSourceOf is the same for the item whose id is the SQL expression
// idExpr, as a whole SELECT list with no FROM, such as equipmentSourceOf("?").
func equipmentSourceOf(idExpr string) string {
	return `COALESCE((SELECT s.source FROM equipment_sources s WHERE s.item_id = ` + idExpr + `), '')`
}

// oneSource is the sources map of an item that holds source: {} for none,
// otherwise one entry keyed by the source's group. A source that does not
// parse is keyed "", which validateEquipmentSource refuses, so a bad value
// reaches the operator as the refusal it is.
func oneSource(source string) map[string]string {
	source = strings.TrimSpace(source)
	if source == "" {
		return map[string]string{}
	}
	group, _, ok := parseSource(source)
	if !ok {
		return map[string]string{"": source}
	}
	return map[string]string{string(group): source}
}

// sourceOf is item's source in group, or "" when it holds none there.
func sourceOf(item equipmentItem, group sourceGroup) string {
	return item.Sources[string(group)]
}

// tileSource is the item's one source, for the readers that have no group to
// ask for (tiles, lamps and the like). PR 8 (ADR 0314) replaces it: a tile
// then names the reading it shows, and the reading names its source.
func tileSource(item equipmentItem) string {
	for _, source := range item.Sources {
		return source
	}
	return ""
}

// errEquipmentSourcesMany is the refusal of a second source. PR 4c relaxes it.
const errEquipmentSourcesMany = "an item holds one source until AC meters arrive"

// singleSource checks a sources map and returns the one source it holds, or
// "" for an empty map. Each key must be the group parseSource gives its value.
func singleSource(sources map[string]string) (string, error) {
	switch len(sources) {
	case 0:
		return "", nil
	case 1:
	default:
		return "", errors.New(errEquipmentSourcesMany)
	}
	for key, raw := range sources {
		source := strings.TrimSpace(raw)
		if source == "" {
			return "", fmt.Errorf("the %q source is blank; leave the group out to give the item none", key)
		}
		if err := validateSource(source); err != nil {
			return "", err
		}
		group, _, _ := parseSource(source)
		if strings.TrimSpace(key) != string(group) {
			return "", fmt.Errorf("%s is a %s source, not %q: key it by its group", source, group, key)
		}
		return source, nil
	}
	return "", nil
}

// setEquipmentSourceTx replaces id's source row: none when source is empty.
// The caller has validated source; one that does not parse is a bug, not input.
func setEquipmentSourceTx(tx *sql.Tx, id, source string) error {
	if _, err := tx.Exec(`DELETE FROM equipment_sources WHERE item_id = ?`, id); err != nil {
		return fmt.Errorf("set equipment source: clear: %w", err)
	}
	if source == "" {
		return nil
	}
	group, _, ok := parseSource(source)
	if !ok {
		return fmt.Errorf("set equipment source: %q is not a source an item can own", source)
	}
	if _, err := tx.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, ?, ?)`, id, string(group), source); err != nil {
		return fmt.Errorf("set equipment source: %w", err)
	}
	return nil
}

// validateEquipmentSource normalises item's source and bank figures in place
// and checks them. selfID is the item being updated ("" on create), so an
// item keeps its own source across a save.
func validateEquipmentSource(q sqlQueryer, selfID string, item *equipmentItem) error {
	if selfID == alarmVesselItemID && len(item.Sources) > 0 {
		return errVesselNoSource
	}
	source, err := singleSource(item.Sources)
	if err != nil {
		return fmt.Errorf("%w: %s", errEquipmentSourceInvalid, err.Error())
	}
	item.Sources = oneSource(source)
	if item.CapacityAh < 0 || item.Cells < 0 || item.WarnVoltage < 0 || item.HighVoltage < 0 {
		return fmt.Errorf("%w: capacity, cell count and voltages cannot be negative", errEquipmentSourceInvalid)
	}
	group, _, _ := parseSource(source)
	if group != sourceBattery && (item.CapacityAh != 0 || item.Cells != 0 || item.WarnVoltage != 0 || item.HighVoltage != 0) {
		return fmt.Errorf("%w: capacity, cell count and voltages belong to a battery item, and this one is not mapped to a battery", errEquipmentSourceInvalid)
	}
	if err := validateTankOverrides(item, group); err != nil {
		return fmt.Errorf("%w: %s", errEquipmentSourceInvalid, err.Error())
	}
	if source == "" {
		return nil
	}
	if group == sourceSwitch {
		if err := checkSwitchOverlap(q, selfID, source); err != nil {
			return err
		}
	}
	var otherID, otherName string
	err = q.QueryRow(`SELECT e.id, e.name FROM equipment_sources s JOIN equipment e ON e.id = s.item_id WHERE s.source = ? AND s.item_id <> ?`, source, selfID).Scan(&otherID, &otherName)
	switch {
	case err == nil:
		return &equipmentSourceTakenError{Source: source, ItemID: otherID, ItemName: otherName}
	case errors.Is(err, sql.ErrNoRows):
		return nil
	default:
		return fmt.Errorf("check source owner: %w", err)
	}
}

// checkSwitchOverlap refuses a switch source that is a dotted prefix of another
// item's switch, or has one as its prefix: a path such as
// electrical.switches.bank.1.3.state could then belong to either. The same
// source on two items is left to the taken-source check.
func checkSwitchOverlap(q sqlQueryer, selfID, source string) error {
	rows, err := q.Query(`SELECT e.name, s.source FROM equipment_sources s JOIN equipment e ON e.id = s.item_id WHERE s.source LIKE 'electrical.switches.%' AND s.item_id <> ?`, selfID)
	if err != nil {
		return fmt.Errorf("check switch overlap: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, other string
		if err := rows.Scan(&name, &other); err != nil {
			return fmt.Errorf("check switch overlap: %w", err)
		}
		if other != source && switchSourcesOverlap(source, other) {
			return fmt.Errorf("%w: %s overlaps %s, which is on %q, so a reading under it could belong to either", errEquipmentSourceInvalid, source, other, name)
		}
	}
	return rows.Err()
}

func isEquipmentSourceTaken(err error) bool {
	var taken *equipmentSourceTakenError
	return errors.As(err, &taken)
}

// UpdateEquipmentTakingSource is UpdateEquipment where item's source is one
// that fromID owns now, and the operator has said to take it. mode is what the
// page told the operator would happen, "swap" or "move"; the server works out
// which it is and refuses when they differ, so the operator never gets the
// other result than the one they read.
//
// In one transaction fromID gives the source up, id gets it, and in a swap
// fromID gets id's old source. A swap needs the old source to be the same kind
// of thing (a tank for a tank). A move leaves fromID with no source and so, as
// the server refuses figures on an item with none, without its bank or tank
// figures. In a swap each item keeps its own figures: they describe the
// physical item, not the source.
func (s *documentStore) UpdateEquipmentTakingSource(id string, item equipmentItem, fromID, mode string) (updated equipmentItem, err error) {
	err = s.RunTx(lockDocumentsSwapEquipmentSource, func(tx *sql.Tx, now time.Time) error {
		updated, err = takeEquipmentSourceTx(tx, now, id, item, fromID, mode)
		return err
	})
	return updated, s.reloadRulesAfterEquipmentWrite(err)
}

func takeEquipmentSourceTx(tx *sql.Tx, now time.Time, id string, item equipmentItem, fromID, mode string) (equipmentItem, error) {
	if mode != "swap" && mode != "move" {
		return equipmentItem{}, fmt.Errorf("%w: say whether to swap or move the source", errEquipmentSourceInvalid)
	}
	if fromID == id {
		return equipmentItem{}, fmt.Errorf("%w: an item cannot take a source from itself", errEquipmentSourceInvalid)
	}
	if id == alarmVesselItemID || fromID == alarmVesselItemID {
		return equipmentItem{}, errVesselNoSource
	}
	source, err := singleSource(item.Sources)
	if err != nil {
		return equipmentItem{}, fmt.Errorf("%w: %s", errEquipmentSourceInvalid, err.Error())
	}
	if source == "" {
		return equipmentItem{}, fmt.Errorf("%w: choose the source to take", errEquipmentSourceInvalid)
	}
	var oldSource string
	if ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, id); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: read item: %w", err)
	} else if !ok {
		return equipmentItem{}, errEquipmentNotFound
	}
	if err := tx.QueryRow(`SELECT `+equipmentSourceOf("?"), id).Scan(&oldSource); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: read item: %w", err)
	}
	var ownerSource string
	if ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, fromID); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: read owner: %w", err)
	} else if !ok {
		return equipmentItem{}, errEquipmentSourceMoved
	}
	if err := tx.QueryRow(`SELECT `+equipmentSourceOf("?"), fromID).Scan(&ownerSource); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: read owner: %w", err)
	}
	if ownerSource != source {
		return equipmentItem{}, errEquipmentSourceMoved
	}

	oldGroup, _, _ := parseSource(oldSource)
	newGroup, _, _ := parseSource(source)
	swap := oldSource != "" && oldGroup == newGroup
	if (mode == "swap") != swap {
		return equipmentItem{}, errEquipmentSourceChanged
	}

	// The owner lets go first: UNIQUE(source) allows one holder at a time, so
	// its row goes before the taker's is written.
	if err := setEquipmentSourceTx(tx, fromID, ""); err != nil {
		return equipmentItem{}, err
	}
	release := `UPDATE equipment SET category = ?, updated_at = ? WHERE id = ?`
	if !swap {
		release = `UPDATE equipment SET category = ?, updated_at = ?, capacity_ah = 0, cells = 0, warn_voltage = 0, high_voltage = 0,
			tank_warn_percent = 0, tank_alarm_percent = 0, tank_alarms_off = 0 WHERE id = ?`
	}
	if _, err := tx.Exec(release, deriveEquipmentCategory(""), now.Unix(), fromID); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: release: %w", err)
	}
	updated, err := updateEquipmentTx(tx, now, id, item)
	if err != nil {
		return equipmentItem{}, err
	}
	if swap {
		if _, err := tx.Exec(`UPDATE equipment SET category = ? WHERE id = ?`,
			deriveEquipmentCategory(oldSource), fromID); err != nil {
			return equipmentItem{}, fmt.Errorf("swap equipment source: hand over: %w", err)
		}
		if err := setEquipmentSourceTx(tx, fromID, oldSource); err != nil {
			return equipmentItem{}, err
		}
	}
	return updated, nil
}
