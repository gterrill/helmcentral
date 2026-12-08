package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

/*
Operator alarm rules in helmcentral.sqlite (ADR 0224).

Two tables, both in the record store beside equipment and maintenance:

  - alarm_rules: one row per stored rule. Structured fields (methods, notify)
    are JSON text; the threshold fields are plain columns. seeded_by holds the
    marker of the built-in set that created the rule, NULL for a rule the
    operator made. updated_at is the rule's version for changesets.
  - alarm_rule_seeded_sets: the markers of built-in sets already offered, so a
    set the operator deleted on purpose never comes back.

The engine reads alarmRulesState, an in-memory copy, once a second. Every
write goes through documentStore.writeAlarmRules, which runs the SQL in one
transaction and reloads the copy from the database before it lets go of the
store lock, so the copy is only ever a committed state. The *Tx functions
below take the transaction, so a changeset can call them inside RunTx; it then
calls refreshAlarmRules once the commit lands.

Derived rules (zone:, tank:) are never stored.
*/

var errAlarmRuleNotFound = errors.New("no such alarm rule")

// errAlarmRulesNotReloaded is a write that committed but whose reload of the
// engine's copy failed. The change is in the database; repeating it would
// duplicate it.
var errAlarmRulesNotReloaded = errors.New("the change was saved, but the alarm engine could not reload the rules; restart Helmcentral to pick it up, and do not repeat the change")

// alarmRuleWriteStatus is the HTTP status for an error from a rule write:
// fallback for a refused change, 500 for a saved change the engine has not seen.
func alarmRuleWriteStatus(err error, fallback int) int {
	if errors.Is(err, errAlarmRulesNotReloaded) {
		return http.StatusInternalServerError
	}
	return fallback
}

// alarmSQLExecer is the part of *sql.Tx and *sql.DB the rule functions use.
type alarmSQLExecer interface {
	sqlQueryer
	Exec(query string, args ...any) (sql.Result, error)
}

func createAlarmRulesSchema(db *sql.DB) error {
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS alarm_rules (
			id                     TEXT PRIMARY KEY,
			enabled                INTEGER NOT NULL,
			path                   TEXT NOT NULL,
			label                  TEXT NOT NULL,
			op                     TEXT NOT NULL,
			value                  REAL NOT NULL,
			hysteresis             REAL NOT NULL DEFAULT 0,
			dwell_seconds          INTEGER NOT NULL DEFAULT 0,
			stale_after_seconds    INTEGER NOT NULL DEFAULT 0,
			alarm_level_value      REAL,
			capacity_path          TEXT NOT NULL DEFAULT '',
			state                  TEXT NOT NULL,
			methods_json           TEXT,
			notify_json            TEXT,
			escalate_after_seconds INTEGER NOT NULL DEFAULT 0,
			mate_reviews           INTEGER NOT NULL DEFAULT 0,
			seeded_by              TEXT,
			created_at             INTEGER NOT NULL,
			updated_at             INTEGER NOT NULL
		)`); err != nil {
		return fmt.Errorf("create alarm_rules table: %w", err)
	}
	if err := addColumnIfMissing(db, "alarm_rules", "mate_reviews", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	// A rule watches an item, a role or the Vessel (ADR 0314). Rows from before
	// carry a literal path in the path column, which now holds the reading, so
	// the defaults read them as Vessel rules on that path. The old path_role
	// column stays in an old database, unread.
	for _, col := range []struct{ name, def string }{
		{"item_id", "TEXT NOT NULL DEFAULT 'vessel'"},
		{"source_group", "TEXT NOT NULL DEFAULT ''"},
		{"role", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := addColumnIfMissing(db, "alarm_rules", col.name, col.def); err != nil {
			return err
		}
	}
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS alarm_rule_seeded_sets (
			marker    TEXT PRIMARY KEY,
			seeded_at INTEGER NOT NULL
		)`); err != nil {
		return fmt.Errorf("create alarm_rule_seeded_sets table: %w", err)
	}
	return nil
}

const alarmRuleColumns = `id, enabled, path, label, item_id, source_group, role, op, value, hysteresis,
	dwell_seconds, stale_after_seconds, alarm_level_value, capacity_path, state,
	methods_json, notify_json, escalate_after_seconds, mate_reviews, seeded_by, created_at, updated_at`

func alarmRuleStoreTime(t time.Time) int64 { return t.UTC().UnixNano() }

func alarmRuleFromStoreTime(n int64) time.Time { return time.Unix(0, n).UTC() }

// alarmJSONList is NULL for a nil list, so a rule read back has the same
// shape (null or []) as the one written.
func alarmJSONList(list []string) (any, error) {
	if list == nil {
		return nil, nil
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func parseAlarmJSONList(id, field string, raw sql.NullString) ([]string, error) {
	if !raw.Valid {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw.String), &out); err != nil {
		return nil, fmt.Errorf("alarm rule %s: %s: %w", id, field, err)
	}
	return out, nil
}

func scanAlarmRule(row interface{ Scan(...any) error }) (alarmRule, error) {
	var (
		r                          alarmRule
		enabled, mateReviews       int
		level                      sql.NullFloat64
		seeded                     sql.NullString
		methods, notify            sql.NullString
		createdNanos, updatedNanos int64
	)
	if err := row.Scan(&r.ID, &enabled, &r.Reading, &r.Label, &r.ItemID, &r.SourceGroup, &r.Role, &r.Op, &r.Value, &r.Hysteresis,
		&r.DwellSeconds, &r.StaleAfterSeconds, &level, &r.CapacityPath, &r.State,
		&methods, &notify, &r.EscalateAfterSeconds, &mateReviews, &seeded, &createdNanos, &updatedNanos); err != nil {
		return alarmRule{}, err
	}
	r.Enabled = enabled != 0
	r.MateReviews = mateReviews != 0
	if level.Valid {
		v := level.Float64
		r.AlarmLevelValue = &v
	}
	r.SeededBy = seeded.String
	var err error
	if r.Methods, err = parseAlarmJSONList(r.ID, "methods", methods); err != nil {
		return alarmRule{}, err
	}
	if r.Notify, err = parseAlarmJSONList(r.ID, "notify", notify); err != nil {
		return alarmRule{}, err
	}
	r.CreatedAt = alarmRuleFromStoreTime(createdNanos)
	r.UpdatedAt = alarmRuleFromStoreTime(updatedNanos)
	return r, nil
}

// alarmRuleArgs is the column values for r, in alarmRuleColumns order.
func alarmRuleArgs(r alarmRule) ([]any, error) {
	methods, err := alarmJSONList(r.Methods)
	if err != nil {
		return nil, fmt.Errorf("alarm rule %s: methods: %w", r.ID, err)
	}
	notify, err := alarmJSONList(r.Notify)
	if err != nil {
		return nil, fmt.Errorf("alarm rule %s: notify: %w", r.ID, err)
	}
	var level any
	if r.AlarmLevelValue != nil {
		level = *r.AlarmLevelValue
	}
	var seeded any
	if strings.TrimSpace(r.SeededBy) != "" {
		seeded = r.SeededBy
	}
	return []any{r.ID, boolToInt(r.Enabled), r.Reading, r.Label, r.ItemID, r.SourceGroup, r.Role, r.Op, r.Value, r.Hysteresis,
		r.DwellSeconds, r.StaleAfterSeconds, level, r.CapacityPath, r.State,
		methods, notify, r.EscalateAfterSeconds, boolToInt(r.MateReviews), seeded,
		alarmRuleStoreTime(r.CreatedAt), alarmRuleStoreTime(r.UpdatedAt)}, nil
}

// insertAlarmRuleTx adds r as it stands: the caller has validated it and set
// its ID and timestamps. An id already in use is an error, never a replace.
func insertAlarmRuleTx(x alarmSQLExecer, r alarmRule) error {
	args, err := alarmRuleArgs(r)
	if err != nil {
		return err
	}
	if _, err := x.Exec(`INSERT INTO alarm_rules (`+alarmRuleColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, args...); err != nil {
		return fmt.Errorf("insert alarm rule %q: %w", r.Label, err)
	}
	return nil
}

// updateAlarmRuleTx overwrites the row under r.ID. The caller keeps the
// identity fields (id, created_at, seeded_by) from the stored rule.
func updateAlarmRuleTx(x alarmSQLExecer, r alarmRule) error {
	args, err := alarmRuleArgs(r)
	if err != nil {
		return err
	}
	// Everything after the id, then the id again for the WHERE.
	res, err := x.Exec(`UPDATE alarm_rules SET enabled = ?, path = ?, label = ?, item_id = ?, source_group = ?, role = ?, op = ?,
		value = ?, hysteresis = ?, dwell_seconds = ?, stale_after_seconds = ?, alarm_level_value = ?,
		capacity_path = ?, state = ?, methods_json = ?, notify_json = ?, escalate_after_seconds = ?,
		mate_reviews = ?, seeded_by = ?, created_at = ?, updated_at = ? WHERE id = ?`, append(args[1:], r.ID)...)
	if err != nil {
		return fmt.Errorf("update alarm rule %q: %w", r.Label, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errAlarmRuleNotFound
	}
	return nil
}

func deleteAlarmRuleTx(x alarmSQLExecer, id string) error {
	res, err := x.Exec(`DELETE FROM alarm_rules WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete alarm rule: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errAlarmRuleNotFound
	}
	return nil
}

func alarmRuleByIDQ(q sqlQueryer, id string) (alarmRule, error) {
	r, err := scanAlarmRule(q.QueryRow(`SELECT `+alarmRuleColumns+` FROM alarm_rules WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return alarmRule{}, errAlarmRuleNotFound
	}
	return r, err
}

// listAlarmRulesQ returns every stored rule in the API's order.
func listAlarmRulesQ(q sqlQueryer) ([]alarmRule, error) {
	rows, err := q.Query(`SELECT ` + alarmRuleColumns + ` FROM alarm_rules`)
	if err != nil {
		return nil, fmt.Errorf("read alarm rules: %w", err)
	}
	defer rows.Close()
	var out []alarmRule
	for rows.Next() {
		r, err := scanAlarmRule(rows)
		if err != nil {
			return nil, fmt.Errorf("read alarm rules: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read alarm rules: %w", err)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func alarmSeededSetsQ(q sqlQueryer) ([]string, error) {
	rows, err := q.Query(`SELECT marker FROM alarm_rule_seeded_sets ORDER BY rowid`)
	if err != nil {
		return nil, fmt.Errorf("read alarm seeded sets: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, fmt.Errorf("read alarm seeded sets: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// recordAlarmSeededSetTx notes that a built-in set has been offered. Recording
// a marker twice is not an error.
func recordAlarmSeededSetTx(x alarmSQLExecer, marker string, now time.Time) error {
	if _, err := x.Exec(`INSERT OR IGNORE INTO alarm_rule_seeded_sets (marker, seeded_at) VALUES (?, ?)`,
		marker, alarmRuleStoreTime(now)); err != nil {
		return fmt.Errorf("record alarm seed marker %q: %w", marker, err)
	}
	return nil
}

// reloadAlarmRulesCache replaces the in-memory copy with what q holds.
func reloadAlarmRulesCache(q sqlQueryer) error {
	rules, err := listAlarmRulesQ(q)
	if err != nil {
		return err
	}
	sets, err := alarmSeededSetsQ(q)
	if err != nil {
		return err
	}
	// A rule on an item that is not there is a store gone wrong. It is named in
	// the log and loads as a rule that watches nothing, so the other rules still
	// load; it is never re-pointed at the Vessel.
	refs, err := equipmentRefsQ(q)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, ref := range refs {
		known[ref.ID] = true
	}
	for _, r := range rules {
		if r.target() == alarmTargetItem && !known[r.ItemID] {
			log.Printf("alarm rules: ERROR rule %q (%s) watches equipment item %q, which does not exist; it watches nothing until it is edited or deleted", r.Label, r.ID, r.ItemID)
		}
	}
	next := make(map[string]*alarmRule, len(rules))
	for i := range rules {
		next[rules[i].ID] = &rules[i]
	}
	alarmRulesMu.Lock()
	alarmRulesState = next
	alarmRulesSeededSets = sets
	alarmRulesMu.Unlock()
	return nil
}

// writeAlarmRules runs fn in one transaction and, once it has committed,
// reloads the in-memory copy before the store lock is released, so two
// writers cannot leave the copy older than the database.
func (s *documentStore) writeAlarmRules(op *lockOp, fn func(tx *sql.Tx, now time.Time) error) error {
	return s.writeAlarmRulesAs(op, op.label, fn)
}

// writeAlarmRulesAs is writeAlarmRules with the words an error reads with
// passed in: the seed names its rule set there.
func (s *documentStore) writeAlarmRulesAs(op *lockOp, label string, fn func(tx *sql.Tx, now time.Time) error) error {
	h := s.holdForTx(op)
	defer h.release()
	if err := s.runTxLockedAs(h, label, fn); err != nil {
		return err
	}
	if err := reloadAlarmRulesCache(s.db); err != nil {
		return fmt.Errorf("%s: %w (%v)", label, errAlarmRulesNotReloaded, err)
	}
	return nil
}

// refreshAlarmRules reloads the in-memory copy. A changeset that wrote rules
// through RunTx calls it after the commit.
func refreshAlarmRules(s *documentStore) error {
	return s.Read(lockAlarmRulesRefresh, func(q sqlQueryer) error { return reloadAlarmRulesCache(q) })
}

// alarmRuleStore is the store the rules live in. A missing store is a boot
// ordering bug, so it is reported rather than worked around.
func alarmRuleStore() (*documentStore, error) {
	return requireDocumentStore("alarm rules")
}

// seedAlarmRuleSet offers a built-in set once: it adds every rule, stamped
// with marker in seeded_by, and records the marker, all in one transaction, so
// a failure leaves nothing half seeded. It does nothing when marker is already
// recorded. With fixedIDs the rules keep the ids they carry (the anomaly set);
// without, each gets a fresh one.
//
// A fixed-id rule that already exists with the same path and state is left as
// it is (the operator may have tuned it since, or a build before this one
// created it without a marker); one that exists as something else is an error.
func seedAlarmRuleSet(marker string, rules []alarmRule, fixedIDs bool) error {
	alarmRulesMu.RLock()
	for _, m := range alarmRulesSeededSets {
		if m == marker {
			alarmRulesMu.RUnlock()
			return nil
		}
	}
	alarmRulesMu.RUnlock()

	store, err := alarmRuleStore()
	if err != nil {
		return err
	}
	prepared := make([]alarmRule, len(rules))
	for i, rule := range rules {
		// A built-in rule is written by path and watches the Vessel, unless it
		// names an item (the engine checks).
		if rule.ItemID == "" && rule.Role == "" {
			rule.ItemID, rule.Reading = alarmVesselItemID, rule.Path
		}
		if fixedIDs && strings.TrimSpace(rule.ID) == "" {
			return fmt.Errorf("seeding %s rule %q: no fixed id", marker, rule.Label)
		}
		if err := validateAlarmRule(&rule); err != nil {
			return fmt.Errorf("seeding %s rule %q: %w", marker, rule.Label, err)
		}
		rule.SeededBy = marker
		prepared[i] = rule
	}
	return store.writeAlarmRulesAs(lockAlarmRulesSeed, "seed alarm rules "+marker, func(tx *sql.Tx, now time.Time) error {
		sets, err := alarmSeededSetsQ(tx)
		if err != nil {
			return err
		}
		for _, m := range sets {
			if m == marker {
				return nil
			}
		}
		for _, rule := range prepared {
			if !fixedIDs {
				rule.ID = uuid.NewString()
			} else if existing, err := alarmRuleByIDQ(tx, rule.ID); err == nil {
				if existing.State == rule.State && sameAlarmTarget(tx, existing, rule) {
					continue
				}
				return fmt.Errorf("seeding %s rule %q: id %q is already in use by %q", marker, rule.Label, rule.ID, existing.Label)
			} else if !errors.Is(err, errAlarmRuleNotFound) {
				return err
			}
			rule.CreatedAt = now
			rule.UpdatedAt = now
			if err := insertAlarmRuleTx(tx, rule); err != nil {
				return fmt.Errorf("seeding %s: %w", marker, err)
			}
		}
		return recordAlarmSeededSetTx(tx, marker, now)
	})
}
