package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

/*
What the security alarm remembers, in helmcentral.sqlite (ADR 0321): its mode,
its cameras, the alarms nobody has acknowledged and when each camera last saw
someone. The recorder's password and the PIN's hash are in the secrets store.
Every call is made under the controller's lock. Times are Unix milliseconds.
*/

// securityState is the one saved row. Previous is the mode still in force while
// Away waits to start, and empty otherwise.
type securityState struct {
	Mode         string
	Previous     string
	Address      string
	Username     string
	LoginRefused bool
	Cameras      []securityCamera
}

type securityStore struct{ db *sql.DB }

func newSecurityStore(dbPath string) (*securityStore, error) {
	db, err := openSQLite("security", dbPath, sqliteProfileBusiness)
	if err != nil {
		return nil, err
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS security_state (
			id INTEGER PRIMARY KEY CHECK (id = 1), mode TEXT NOT NULL, previous TEXT NOT NULL,
			address TEXT NOT NULL, username TEXT NOT NULL, login_refused INTEGER NOT NULL, cameras TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS security_alarms (
			rule_id TEXT PRIMARY KEY, label TEXT NOT NULL, body TEXT NOT NULL, raised_at INTEGER NOT NULL,
			count INTEGER NOT NULL, last_at INTEGER NOT NULL, acked_at INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS security_seen (channel INTEGER PRIMARY KEY, at INTEGER NOT NULL)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("create security tables: %w", err)
		}
	}
	return &securityStore{db: db}, nil
}

func (s *securityStore) Close() error { return s.db.Close() }

func (s *securityStore) state() (securityState, error) {
	st := securityState{Mode: securityOff}
	var refused int
	var cameras string
	err := s.db.QueryRow(`SELECT mode, previous, address, username, login_refused, cameras FROM security_state WHERE id = 1`).
		Scan(&st.Mode, &st.Previous, &st.Address, &st.Username, &refused, &cameras)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(cameras), &st.Cameras)
	}
	if err != nil {
		return st, fmt.Errorf("read the security alarm's state: %w", err)
	}
	st.LoginRefused = refused != 0
	return st, nil
}

func (s *securityStore) saveState(st securityState) error {
	cameras, err := json.Marshal(st.Cameras)
	if err == nil {
		_, err = s.db.Exec(`INSERT INTO security_state (id, mode, previous, address, username, login_refused, cameras)
			VALUES (1, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET mode=excluded.mode, previous=excluded.previous, address=excluded.address,
				username=excluded.username, login_refused=excluded.login_refused, cameras=excluded.cameras`,
			st.Mode, st.Previous, st.Address, st.Username, b2i(st.LoginRefused), string(cameras))
	}
	if err != nil {
		return fmt.Errorf("save the security alarm's state: %w", err)
	}
	return nil
}

func (s *securityStore) alarms() (map[string]*securityAlarm, error) {
	rows, err := s.db.Query(`SELECT rule_id, label, body, raised_at, count, last_at, acked_at FROM security_alarms`)
	if err != nil {
		return nil, fmt.Errorf("read the security alarms: %w", err)
	}
	defer rows.Close()
	out := map[string]*securityAlarm{}
	for rows.Next() {
		a := &securityAlarm{}
		var raised, last, acked int64
		if err := rows.Scan(&a.RuleID, &a.Label, &a.Body, &raised, &a.Count, &last, &acked); err != nil {
			return nil, fmt.Errorf("read the security alarms: %w", err)
		}
		a.RaisedAt, a.LastAt = time.UnixMilli(raised).UTC(), time.UnixMilli(last).UTC()
		if acked != 0 {
			a.AckedAt = time.UnixMilli(acked).UTC()
		}
		out[a.RuleID] = a
	}
	return out, rows.Err()
}

func (s *securityStore) saveAlarm(a *securityAlarm) error {
	acked := int64(0)
	if !a.AckedAt.IsZero() {
		acked = a.AckedAt.UnixMilli()
	}
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO security_alarms (rule_id, label, body, raised_at, count, last_at, acked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		a.RuleID, a.Label, a.Body, a.RaisedAt.UnixMilli(), a.Count, a.LastAt.UnixMilli(), acked); err != nil {
		return fmt.Errorf("save a security alarm: %w", err)
	}
	return nil
}

func (s *securityStore) deleteAlarm(ruleID string) error {
	if _, err := s.db.Exec(`DELETE FROM security_alarms WHERE rule_id = ?`, ruleID); err != nil {
		return fmt.Errorf("end a security alarm: %w", err)
	}
	return nil
}

// turnOff saves the mode as Off and ends every alarm, both or neither.
func (s *securityStore) turnOff() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("turn the security alarm off: %w", err)
	}
	defer tx.Rollback()
	for _, stmt := range []string{`UPDATE security_state SET mode = '` + securityOff + `', previous = '' WHERE id = 1`, `DELETE FROM security_alarms`} {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("turn the security alarm off: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("turn the security alarm off: %w", err)
	}
	return nil
}

func (s *securityStore) seen() (map[int]time.Time, error) {
	rows, err := s.db.Query(`SELECT channel, at FROM security_seen`)
	if err != nil {
		return nil, fmt.Errorf("read when the cameras last saw someone: %w", err)
	}
	defer rows.Close()
	out := map[int]time.Time{}
	for rows.Next() {
		var channel int
		var at int64
		if err := rows.Scan(&channel, &at); err != nil {
			return nil, fmt.Errorf("read when the cameras last saw someone: %w", err)
		}
		out[channel] = time.UnixMilli(at).UTC()
	}
	return out, rows.Err()
}

func (s *securityStore) saveSeen(channel int, at time.Time) error {
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO security_seen (channel, at) VALUES (?, ?)`, channel, at.UnixMilli()); err != nil {
		return fmt.Errorf("save when a camera last saw someone: %w", err)
	}
	return nil
}
