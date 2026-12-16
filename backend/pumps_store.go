package main

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
)

/*
What the tank pumps remember, in helmcentral.sqlite: the run each pump has
open (written before its start command goes out, so a restart still stops it
on time) and the history of every run that ended. All of it is empty on a new
install and holds no vessel's values. Times are Unix milliseconds.
*/

// pumpOpenRun is the saved part of a run that has not ended. StopAt is zero for
// a run Helmcentral does not limit (one begun at the switch that the operator
// then asked to stop).
type pumpOpenRun struct {
	ItemID      string
	Name        string
	Source      string // the switch: electrical.switches.<id>
	TankItemID  string
	TankSource  string
	Phase       string
	StartedBy   string
	StartedAt   int64
	StartSeen   bool
	Drew        bool
	StopAt      int64
	LimitS      int
	StopReason  string
	FirstStopAt int64
	LevelBefore *int
}

// pumpRunRow is one line of the history.
type pumpRunRow struct {
	ID          int64
	ItemID      string
	StartedAt   time.Time
	DurationS   int
	StartedBy   string
	End         string
	LevelBefore *int
	LevelAfter  *int
}

type pumpStore struct {
	mu sync.Mutex
	db *sql.DB
}

func newPumpStore(dbPath string) (*pumpStore, error) {
	db, err := openSQLite("pumps", dbPath, sqliteProfileBusiness)
	if err != nil {
		return nil, err
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS pump_open_runs (
			item_id TEXT PRIMARY KEY, name TEXT NOT NULL, switch_source TEXT NOT NULL,
			tank_item_id TEXT NOT NULL, tank_source TEXT NOT NULL,
			phase TEXT NOT NULL, started_by TEXT NOT NULL, started_at INTEGER NOT NULL,
			start_seen INTEGER NOT NULL, drew INTEGER NOT NULL,
			stop_at INTEGER NOT NULL, limit_s INTEGER NOT NULL, stop_reason TEXT NOT NULL,
			first_stop_at INTEGER NOT NULL, level_before INTEGER)`,
		`CREATE TABLE IF NOT EXISTS pump_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT, item_id TEXT NOT NULL, started_at INTEGER NOT NULL,
			duration_s INTEGER NOT NULL, started_by TEXT NOT NULL, end_reason TEXT NOT NULL,
			level_before INTEGER, level_after INTEGER)`,
		`CREATE INDEX IF NOT EXISTS pump_runs_item ON pump_runs (item_id, id DESC)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("create pump tables: %w", err)
		}
	}
	return &pumpStore{db: db}, nil
}

func (s *pumpStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func nullableInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullIntPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

// saveOpenRun writes (or replaces) the pump's open run.
func (s *pumpStore) saveOpenRun(r pumpOpenRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`INSERT INTO pump_open_runs (item_id, name, switch_source, tank_item_id, tank_source, phase, started_by,
			started_at, start_seen, drew, stop_at, limit_s, stop_reason, first_stop_at, level_before)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(item_id) DO UPDATE SET name=excluded.name, switch_source=excluded.switch_source,
			tank_item_id=excluded.tank_item_id, tank_source=excluded.tank_source, phase=excluded.phase,
			started_by=excluded.started_by, started_at=excluded.started_at, start_seen=excluded.start_seen, drew=excluded.drew,
			stop_at=excluded.stop_at, limit_s=excluded.limit_s, stop_reason=excluded.stop_reason,
			first_stop_at=excluded.first_stop_at, level_before=excluded.level_before`,
		r.ItemID, r.Name, r.Source, r.TankItemID, r.TankSource, r.Phase, r.StartedBy,
		r.StartedAt, b2i(r.StartSeen), b2i(r.Drew), r.StopAt, r.LimitS, r.StopReason, r.FirstStopAt, nullableInt(r.LevelBefore))
	if err != nil {
		return fmt.Errorf("save the pump's run: %w", err)
	}
	return nil
}

// openRuns is every run left open, as a restart finds them.
func (s *pumpStore) openRuns() ([]pumpOpenRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`SELECT item_id, name, switch_source, tank_item_id, tank_source, phase, started_by,
		started_at, start_seen, drew, stop_at, limit_s, stop_reason, first_stop_at, level_before
		FROM pump_open_runs ORDER BY item_id`)
	if err != nil {
		return nil, fmt.Errorf("read the pumps' open runs: %w", err)
	}
	defer rows.Close()
	var out []pumpOpenRun
	for rows.Next() {
		var r pumpOpenRun
		var seen, drew int
		var level sql.NullInt64
		if err := rows.Scan(&r.ItemID, &r.Name, &r.Source, &r.TankItemID, &r.TankSource, &r.Phase, &r.StartedBy,
			&r.StartedAt, &seen, &drew, &r.StopAt, &r.LimitS, &r.StopReason, &r.FirstStopAt, &level); err != nil {
			return nil, fmt.Errorf("read the pumps' open runs: %w", err)
		}
		r.StartSeen, r.Drew, r.LevelBefore = seen != 0, drew != 0, nullIntPtr(level)
		out = append(out, r)
	}
	return out, rows.Err()
}

// deleteOpenRun drops a pump's open run without a history line (a start that
// was refused, so nothing ran).
func (s *pumpStore) deleteOpenRun(itemID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`DELETE FROM pump_open_runs WHERE item_id = ?`, itemID); err != nil {
		return fmt.Errorf("delete the pump's run: %w", err)
	}
	return nil
}

// closeRun ends a pump's open run: the open row goes and, when row is not nil,
// the history line arrives, in one transaction. It returns the history id.
func (s *pumpStore) closeRun(itemID string, row *pumpRunRow) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("close the pump's run: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM pump_open_runs WHERE item_id = ?`, itemID); err != nil {
		return 0, fmt.Errorf("close the pump's run: %w", err)
	}
	var id int64
	if row != nil {
		id, err = insertPumpRun(tx, *row)
		if err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("close the pump's run: %w", err)
	}
	return id, nil
}

type pumpExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

func insertPumpRun(q pumpExecer, row pumpRunRow) (int64, error) {
	res, err := q.Exec(`INSERT INTO pump_runs (item_id, started_at, duration_s, started_by, end_reason, level_before, level_after)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		row.ItemID, row.StartedAt.UnixMilli(), row.DurationS, row.StartedBy, row.End, nullableInt(row.LevelBefore), nullableInt(row.LevelAfter))
	if err != nil {
		return 0, fmt.Errorf("record the pump's run: %w", err)
	}
	return res.LastInsertId()
}

// setLevelAfter fills in the tank level read after the pump went off.
func (s *pumpStore) setLevelAfter(id int64, level int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`UPDATE pump_runs SET level_after = ? WHERE id = ?`, level, id); err != nil {
		return fmt.Errorf("record the tank level after the run: %w", err)
	}
	return nil
}

// recentRuns is the newest limit runs of one pump, newest first. All runs are
// kept; the list is only ever read in part.
func (s *pumpStore) recentRuns(itemID string, limit int) ([]pumpRunRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`SELECT id, item_id, started_at, duration_s, started_by, end_reason, level_before, level_after
		FROM pump_runs WHERE item_id = ? ORDER BY id DESC LIMIT ?`, itemID, limit)
	if err != nil {
		return nil, fmt.Errorf("read the pump's runs: %w", err)
	}
	defer rows.Close()
	out := []pumpRunRow{}
	for rows.Next() {
		var r pumpRunRow
		var at int64
		var before, after sql.NullInt64
		if err := rows.Scan(&r.ID, &r.ItemID, &at, &r.DurationS, &r.StartedBy, &r.End, &before, &after); err != nil {
			return nil, fmt.Errorf("read the pump's runs: %w", err)
		}
		r.StartedAt = time.UnixMilli(at).UTC()
		r.LevelBefore, r.LevelAfter = nullIntPtr(before), nullIntPtr(after)
		out = append(out, r)
	}
	return out, rows.Err()
}

// countRuns is how many runs one pump has in its history.
func (s *pumpStore) countRuns(itemID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM pump_runs WHERE item_id = ?`, itemID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}
