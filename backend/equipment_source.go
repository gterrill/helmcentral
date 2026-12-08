package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// equipment_source.go is the write-side rule for an item's SignalK source
// (ADR 0187): the source is one of the shapes in vessel_sources.go, no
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

// equipmentSourceExpr is an item's own source, the one outside every extra
// group (extraSourceGroups), as a column of a query that has the equipment
// table aliased e: its equipment_sources row, or ” when it has none. An extra
// group's source is in equipmentExtraSourceExprs.
var equipmentSourceExpr = `COALESCE((SELECT s.source FROM equipment_sources s WHERE s.item_id = e.id AND s.source_group NOT IN (` + extraGroupsSQL() + `)), '')`

// equipmentExtraSourceExprs is one column per extra group, in the order of
// extraSourceGroups, for the same query: the item's AC meter, then its
// temperature sensor, ” where it holds none.
var equipmentExtraSourceExprs = func() string {
	cols := make([]string, len(extraSourceGroups))
	for i, g := range extraSourceGroups {
		cols[i] = equipmentSourceInGroupOf("e.id", g)
	}
	return strings.Join(cols, `, `)
}()

// equipmentSourceOf is equipmentSourceExpr for the item whose id is the SQL
// expression idExpr, as a whole SELECT list with no FROM, such as
// equipmentSourceOf("?").
func equipmentSourceOf(idExpr string) string {
	return `COALESCE((SELECT s.source FROM equipment_sources s WHERE s.item_id = ` + idExpr + ` AND s.source_group NOT IN (` + extraGroupsSQL() + `)), '')`
}

// equipmentSourceInGroupOf is the item's source in one group, "" when none.
func equipmentSourceInGroupOf(idExpr string, group sourceGroup) string {
	return `COALESCE((SELECT s.source FROM equipment_sources s WHERE s.item_id = ` + idExpr + ` AND s.source_group = '` + string(group) + `'), '')`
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

// sourcesMap is the sources map of an item that holds its own source and any
// number of extra sources (an AC meter, a temperature sensor); each may be blank.
func sourcesMap(own string, extras ...string) map[string]string {
	out := oneSource(own)
	for _, extra := range extras {
		for group, source := range oneSource(extra) {
			out[group] = source
		}
	}
	return out
}

// sourceOf is item's source in group, or "" when it holds none there.
func sourceOf(item equipmentItem, group sourceGroup) string {
	return item.Sources[string(group)]
}

// tileSource is the item's own source: the one outside every extra group, for
// the readers that have no group to ask for (tiles, lamps and the like). PR 8
// (ADR 0314) replaces it: a tile then names the reading it shows, and the
// reading names its source.
func tileSource(item equipmentItem) string {
	for group, source := range item.Sources {
		if !isExtraGroup(sourceGroup(group)) {
			return source
		}
	}
	return ""
}

// acSource is the item's AC meter, "" when it holds none.
func acSource(item equipmentItem) string {
	return sourceOf(item, sourceAC)
}

// errEquipmentSourcesMany is the refusal of a source beyond the limit: one
// source of its own plus an AC meter and a temperature sensor, until PR 8 lets
// an item hold more.
const errEquipmentSourcesMany = "an item holds one source plus an AC meter and a temperature sensor for now"

// checkSources checks a sources map and returns it normalised. Each key must be
// the group parseSource gives its value, and an item holds at most one source
// outside the extra groups. One source per group is the map itself, so an extra
// group needs no count of its own.
func checkSources(sources map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(sources))
	own := 0
	for key, raw := range sources {
		source := strings.TrimSpace(raw)
		if source == "" {
			return nil, fmt.Errorf("the %q source is blank; leave the group out to give the item none", key)
		}
		if err := validateSource(source); err != nil {
			return nil, err
		}
		group, _, _ := parseSource(source)
		if strings.TrimSpace(key) != string(group) {
			return nil, fmt.Errorf("%s is a %s source, not %q: key it by its group", source, group, key)
		}
		if !isExtraGroup(group) {
			own++
		}
		out[string(group)] = source
	}
	if own > 1 {
		return nil, errors.New(errEquipmentSourcesMany)
	}
	return out, nil
}

// setEquipmentSourcesTx replaces id's source rows with sources, which the
// caller has checked; a source that does not parse is a bug, not input.
func setEquipmentSourcesTx(tx *sql.Tx, id string, sources map[string]string) error {
	if _, err := tx.Exec(`DELETE FROM equipment_sources WHERE item_id = ?`, id); err != nil {
		return fmt.Errorf("set equipment sources: clear: %w", err)
	}
	for _, source := range sources {
		if err := insertEquipmentSourceTx(tx, id, source); err != nil {
			return err
		}
	}
	return nil
}

func insertEquipmentSourceTx(tx *sql.Tx, id, source string) error {
	group, _, ok := parseSource(source)
	if !ok {
		return fmt.Errorf("set equipment source: %q is not a source an item can own", source)
	}
	if _, err := tx.Exec(`INSERT INTO equipment_sources (item_id, source_group, source) VALUES (?, ?, ?)`, id, string(group), source); err != nil {
		return fmt.Errorf("set equipment source: %w", err)
	}
	return nil
}

// equipmentSourcesTx reads every source id holds, by group.
func equipmentSourcesTx(q sqlQueryer, id string) (map[string]string, error) {
	rows, err := q.Query(`SELECT source_group, source FROM equipment_sources WHERE item_id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("read equipment sources: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var group, source string
		if err := rows.Scan(&group, &source); err != nil {
			return nil, fmt.Errorf("read equipment sources: %w", err)
		}
		out[group] = source
	}
	return out, rows.Err()
}

// validateEquipmentSource normalises item's sources and bank figures in place
// and checks them. selfID is the item being updated ("" on create), so an
// item keeps its own sources across a save.
func validateEquipmentSource(q sqlQueryer, selfID string, item *equipmentItem) error {
	if selfID == alarmVesselItemID && len(item.Sources) > 0 {
		return errVesselNoSource
	}
	sources, err := checkSources(item.Sources)
	if err != nil {
		return fmt.Errorf("%w: %s", errEquipmentSourceInvalid, err.Error())
	}
	item.Sources = sources
	if item.CapacityAh < 0 || item.Cells < 0 || item.WarnVoltage < 0 || item.HighVoltage < 0 {
		return fmt.Errorf("%w: capacity, cell count and voltages cannot be negative", errEquipmentSourceInvalid)
	}
	own := tileSource(*item)
	group, _, _ := parseSource(own)
	if group != sourceBattery && (item.CapacityAh != 0 || item.Cells != 0 || item.WarnVoltage != 0 || item.HighVoltage != 0) {
		return fmt.Errorf("%w: capacity, cell count and voltages belong to a battery item, and this one is not mapped to a battery", errEquipmentSourceInvalid)
	}
	if err := validateTankOverrides(item, group); err != nil {
		return fmt.Errorf("%w: %s", errEquipmentSourceInvalid, err.Error())
	}
	if group == sourceSwitch {
		if err := checkSwitchOverlap(q, selfID, own); err != nil {
			return err
		}
	}
	for _, source := range sources {
		var otherID, otherName string
		err = q.QueryRow(`SELECT e.id, e.name FROM equipment_sources s JOIN equipment e ON e.id = s.item_id WHERE s.source = ? AND s.item_id <> ?`, source, selfID).Scan(&otherID, &otherName)
		switch {
		case err == nil:
			return &equipmentSourceTakenError{Source: source, ItemID: otherID, ItemName: otherName}
		case errors.Is(err, sql.ErrNoRows):
		default:
			return fmt.Errorf("check source owner: %w", err)
		}
	}
	return nil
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

// UpdateEquipmentTakingSource is UpdateEquipment where one of item's sources is
// one that fromID owns now, and the operator has said to take it. mode is what
// the page told the operator would happen, "swap" or "move"; the server works
// out which it is and refuses when they differ, so the operator never gets the
// other result than the one they read.
//
// The taken source's group decides which of the two items' slots change. A
// take into a group the taker already holds is a swap, into an empty slot a
// move. In one transaction fromID gives the source up, id gets it, and in a swap
// fromID gets id's old source in that group. A move leaves fromID with no source
// in the group; a battery or tank moved away takes the bank or tank figures with
// it, as the server refuses figures on an item with no such source. In a swap
// each item keeps its own figures: they describe the physical item, not the
// source. One take per save.
func (s *documentStore) UpdateEquipmentTakingSource(id string, item equipmentItem, fromID, mode string) (updated equipmentItem, err error) {
	err = s.RunTx(lockDocumentsSwapEquipmentSource, func(tx *sql.Tx, now time.Time) error {
		updated, err = takeEquipmentSourceTx(tx, now, id, item, fromID, mode)
		return err
	})
	return updated, s.reloadRulesAfterEquipmentWrite(err)
}

// takenSource finds the one source in sources that another item owns, and who
// owns it. Two such sources are two takes, which one save does not do.
func takenSource(tx *sql.Tx, id string, sources map[string]string) (source, ownerID string, err error) {
	for _, candidate := range sources {
		var owner string
		err := tx.QueryRow(`SELECT item_id FROM equipment_sources WHERE source = ?`, candidate).Scan(&owner)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && owner == id) {
			continue
		}
		if err != nil {
			return "", "", fmt.Errorf("swap equipment source: read owner: %w", err)
		}
		if source != "" {
			return "", "", fmt.Errorf("%w: swap or move one source at a time", errEquipmentSourceInvalid)
		}
		source, ownerID = candidate, owner
	}
	return source, ownerID, nil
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
	sources, err := checkSources(item.Sources)
	if err != nil {
		return equipmentItem{}, fmt.Errorf("%w: %s", errEquipmentSourceInvalid, err.Error())
	}
	if len(sources) == 0 {
		return equipmentItem{}, fmt.Errorf("%w: choose the source to take", errEquipmentSourceInvalid)
	}
	if ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, id); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: read item: %w", err)
	} else if !ok {
		return equipmentItem{}, errEquipmentNotFound
	}
	if ok, err := rowExists(tx, `SELECT 1 FROM equipment WHERE id = ?`, fromID); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: read owner: %w", err)
	} else if !ok {
		return equipmentItem{}, errEquipmentSourceMoved
	}
	taken, owner, err := takenSource(tx, id, sources)
	if err != nil {
		return equipmentItem{}, err
	}
	if taken == "" || owner != fromID {
		return equipmentItem{}, errEquipmentSourceMoved
	}
	group, _, _ := parseSource(taken)
	var oldSource string
	if err := tx.QueryRow(`SELECT `+equipmentSourceInGroupOf("?", group), id).Scan(&oldSource); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: read item: %w", err)
	}
	swap := oldSource != ""
	if (mode == "swap") != swap {
		return equipmentItem{}, errEquipmentSourceChanged
	}

	// The owner lets go first: UNIQUE(source) allows one holder at a time, so
	// its row goes before the taker's is written.
	if _, err := tx.Exec(`DELETE FROM equipment_sources WHERE item_id = ? AND source_group = ?`, fromID, string(group)); err != nil {
		return equipmentItem{}, fmt.Errorf("swap equipment source: release: %w", err)
	}
	if err := refreshEquipmentCategoryTx(tx, now, fromID, !swap && (group == sourceBattery || group == sourceTank)); err != nil {
		return equipmentItem{}, err
	}
	updated, err := updateEquipmentTx(tx, now, id, item)
	if err != nil {
		return equipmentItem{}, err
	}
	if swap {
		if err := insertEquipmentSourceTx(tx, fromID, oldSource); err != nil {
			return equipmentItem{}, err
		}
		if err := refreshEquipmentCategoryTx(tx, now, fromID, false); err != nil {
			return equipmentItem{}, err
		}
	}
	return updated, nil
}

// refreshEquipmentCategoryTx re-derives id's category from the source it holds
// now, and clears its bank and tank figures when they have lost their source.
func refreshEquipmentCategoryTx(tx *sql.Tx, now time.Time, id string, clearFigures bool) error {
	var own string
	if err := tx.QueryRow(`SELECT `+equipmentSourceOf("?"), id).Scan(&own); err != nil {
		return fmt.Errorf("swap equipment source: read source: %w", err)
	}
	query := `UPDATE equipment SET category = ?, updated_at = ? WHERE id = ?`
	if clearFigures {
		query = `UPDATE equipment SET category = ?, updated_at = ?, capacity_ah = 0, cells = 0, warn_voltage = 0, high_voltage = 0,
			tank_warn_percent = 0, tank_alarm_percent = 0, tank_alarms_off = 0 WHERE id = ?`
	}
	if _, err := tx.Exec(query, deriveEquipmentCategory(own), now.Unix(), id); err != nil {
		return fmt.Errorf("swap equipment source: release: %w", err)
	}
	return nil
}
