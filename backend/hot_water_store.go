package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"
)

/*
What the hot water heater remembers, in helmcentral.sqlite: one state row
(the mode and its expiry, the rest that follows an automatic off, the morning
run's date and end, the last write and its backoff), the operator's settings as
one JSON row, and the log of what the heater did and why. The five- and
ten-minute timers are not stored: a restart starts them again. All three
tables are empty on a new install and hold no vessel's values.
*/

const hotWaterEventsKept = 500

// hwWriteRecord is the controller's memory of its last write.
type hwWriteRecord struct {
	Want         bool
	At           time.Time
	BackoffUntil time.Time
	BackoffDelay time.Duration
}

// hwSaved is the part of the controller's memory that survives a restart. It
// is comparable so the controller can tell when it has changed.
type hwSaved struct {
	Mode            string
	ModeSource      string
	OverrideUntil   int64
	OverrideMinutes int64
	OffSawLow       bool
	OffOnShore      bool
	LastAutoOff     int64
	MorningDate     string
	MorningEnd      int64
	WriteWant       bool
	WriteAt         int64
	BackoffUntil    int64
	BackoffDelay    int64
	// RelayPath is the switch the rules last ran, so a restart can tell the
	// wiring changed while the program was stopped.
	RelayPath string
	// RelayCircuit says that switch was a circuit's or a pump's, which is never sent an Off
	// when the heater leaves it, even after a restart.
	RelayCircuit bool
}

func savedOf(st hwState, w hwWriteRecord) hwSaved {
	mode := st.Mode
	if mode == "" {
		mode = hwModeAuto
	}
	return hwSaved{
		Mode: mode, ModeSource: st.ModeSource, OverrideUntil: unixOrZero(st.OverrideUntil), OverrideMinutes: int64(st.OverrideMinutes),
		OffSawLow: st.OffSawLow, OffOnShore: st.OffOnShore, LastAutoOff: unixOrZero(st.LastAutoOff),
		MorningDate: st.MorningDate, MorningEnd: unixOrZero(st.MorningEnd),
		WriteWant: w.Want, WriteAt: unixOrZero(w.At),
		BackoffUntil: unixOrZero(w.BackoffUntil), BackoffDelay: int64(w.BackoffDelay / time.Second),
		RelayPath: st.RelayPath, RelayCircuit: st.RelayNoOff,
	}
}

func (v hwSaved) state() (hwState, hwWriteRecord) {
	st := hwState{
		Mode: v.Mode, ModeSource: v.ModeSource, OverrideUntil: timeOrZero(v.OverrideUntil), OverrideMinutes: int(v.OverrideMinutes),
		OffSawLow: v.OffSawLow, OffOnShore: v.OffOnShore, LastAutoOff: timeOrZero(v.LastAutoOff),
		MorningDate: v.MorningDate, MorningEnd: timeOrZero(v.MorningEnd), RelayPath: v.RelayPath, RelayNoOff: v.RelayCircuit,
	}
	wr := hwWriteRecord{
		Want: v.WriteWant, At: timeOrZero(v.WriteAt),
		BackoffUntil: timeOrZero(v.BackoffUntil), BackoffDelay: time.Duration(v.BackoffDelay) * time.Second,
	}
	return st, wr
}

// hotWaterEvent is one line of the log.
type hotWaterEvent struct {
	ID   int64     `json:"id"`
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
	Text string    `json:"text"`
}

type hotWaterStore struct {
	mu sync.Mutex
	db *sql.DB
}

func newHotWaterStore(dbPath string) (*hotWaterStore, error) {
	db, err := openSQLite("hot_water", dbPath, sqliteProfileBusiness)
	if err != nil {
		return nil, err
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS hot_water_state (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			mode TEXT NOT NULL, mode_source TEXT NOT NULL,
			override_until INTEGER NOT NULL, off_saw_low INTEGER NOT NULL, off_on_shore INTEGER NOT NULL,
			last_auto_off INTEGER NOT NULL, morning_date TEXT NOT NULL, morning_end INTEGER NOT NULL,
			write_want INTEGER NOT NULL, write_at INTEGER NOT NULL,
			backoff_until INTEGER NOT NULL, backoff_delay_s INTEGER NOT NULL)`,
		// Switches the heater was let go of whose Off isn't confirmed yet (ADR 0311).
		`CREATE TABLE IF NOT EXISTS hot_water_pending_off (path TEXT PRIMARY KEY)`,
		`CREATE TABLE IF NOT EXISTS hot_water_settings (id INTEGER PRIMARY KEY CHECK (id = 1), body TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS hot_water_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, kind TEXT NOT NULL, text TEXT NOT NULL)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("create hot water tables: %w", err)
		}
	}
	// These columns came after the first release of the table.
	for _, col := range []struct{ name, def string }{
		{"override_minutes", "INTEGER NOT NULL DEFAULT 0"},
		{"relay_path", "TEXT NOT NULL DEFAULT ''"},
		{"relay_circuit", "INTEGER NOT NULL DEFAULT 0"},
	} {
		var have int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('hot_water_state') WHERE name = ?`, col.name).Scan(&have); err != nil {
			db.Close()
			return nil, fmt.Errorf("read hot water table: %w", err)
		}
		if have == 0 {
			if _, err := db.Exec(`ALTER TABLE hot_water_state ADD COLUMN ` + col.name + ` ` + col.def); err != nil {
				db.Close()
				return nil, fmt.Errorf("add hot water %s: %w", col.name, err)
			}
		}
	}
	return &hotWaterStore{db: db}, nil
}

func (s *hotWaterStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// loadState reads the saved state, or the zero value (Auto, nothing run) on a
// new install.
func (s *hotWaterStore) loadState() (hwSaved, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v hwSaved
	var saw, onShore, want, circuit int
	err := s.db.QueryRow(`SELECT mode, mode_source, override_until, override_minutes, off_saw_low, off_on_shore, last_auto_off,
		morning_date, morning_end, write_want, write_at, backoff_until, backoff_delay_s, relay_path, relay_circuit FROM hot_water_state WHERE id = 1`).
		Scan(&v.Mode, &v.ModeSource, &v.OverrideUntil, &v.OverrideMinutes, &saw, &onShore, &v.LastAutoOff,
			&v.MorningDate, &v.MorningEnd, &want, &v.WriteAt, &v.BackoffUntil, &v.BackoffDelay, &v.RelayPath, &circuit)
	if errors.Is(err, sql.ErrNoRows) {
		return hwSaved{Mode: hwModeAuto}, nil
	}
	if err != nil {
		return hwSaved{}, fmt.Errorf("read hot water state: %w", err)
	}
	v.OffSawLow, v.OffOnShore, v.WriteWant, v.RelayCircuit = saw != 0, onShore != 0, want != 0, circuit != 0
	return v, nil
}

func (s *hotWaterStore) saveState(v hwSaved) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`INSERT INTO hot_water_state (id, mode, mode_source, override_until, override_minutes, off_saw_low, off_on_shore,
		last_auto_off, morning_date, morning_end, write_want, write_at, backoff_until, backoff_delay_s, relay_path, relay_circuit)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET mode=excluded.mode, mode_source=excluded.mode_source,
		override_until=excluded.override_until, override_minutes=excluded.override_minutes, off_saw_low=excluded.off_saw_low, off_on_shore=excluded.off_on_shore,
		last_auto_off=excluded.last_auto_off, morning_date=excluded.morning_date, morning_end=excluded.morning_end,
		write_want=excluded.write_want, write_at=excluded.write_at,
		backoff_until=excluded.backoff_until, backoff_delay_s=excluded.backoff_delay_s, relay_path=excluded.relay_path, relay_circuit=excluded.relay_circuit`,
		v.Mode, v.ModeSource, v.OverrideUntil, v.OverrideMinutes, b2i(v.OffSawLow), b2i(v.OffOnShore), v.LastAutoOff,
		v.MorningDate, v.MorningEnd, b2i(v.WriteWant), v.WriteAt, v.BackoffUntil, v.BackoffDelay, v.RelayPath, b2i(v.RelayCircuit))
	if err != nil {
		return fmt.Errorf("save hot water state: %w", err)
	}
	return nil
}

// loadPendingOff reads the switches still waiting to be confirmed Off.
func (s *hotWaterStore) loadPendingOff() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`SELECT path FROM hot_water_pending_off ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("read hot water pending off: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("read hot water pending off: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// savePendingOff replaces the set of switches waiting to be confirmed Off.
func (s *hotWaterStore) savePendingOff(paths []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("save hot water pending off: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM hot_water_pending_off`); err != nil {
		return fmt.Errorf("save hot water pending off: %w", err)
	}
	for _, p := range paths {
		if _, err := tx.Exec(`INSERT INTO hot_water_pending_off (path) VALUES (?)`, p); err != nil {
			return fmt.Errorf("save hot water pending off: %w", err)
		}
	}
	return tx.Commit()
}

// addEvent appends to the log and trims it to the newest hotWaterEventsKept.
func (s *hotWaterStore) addEvent(at time.Time, kind, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`INSERT INTO hot_water_events (at, kind, text) VALUES (?, ?, ?)`, at.UTC().Unix(), kind, text)
	if err != nil {
		return fmt.Errorf("log hot water event: %w", err)
	}
	if id, err := res.LastInsertId(); err == nil && id > hotWaterEventsKept {
		if _, err := s.db.Exec(`DELETE FROM hot_water_events WHERE id <= ?`, id-hotWaterEventsKept); err != nil {
			return fmt.Errorf("trim hot water events: %w", err)
		}
	}
	return nil
}

// recentEvents is the newest limit log lines, newest first.
func (s *hotWaterStore) recentEvents(limit int) ([]hotWaterEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`SELECT id, at, kind, text FROM hot_water_events ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("read hot water events: %w", err)
	}
	defer rows.Close()
	out := []hotWaterEvent{}
	for rows.Next() {
		var e hotWaterEvent
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.Kind, &e.Text); err != nil {
			return nil, fmt.Errorf("read hot water events: %w", err)
		}
		e.At = time.Unix(at, 0).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// hotWaterSettings is what the operator edits, in the units the page shows.
type hotWaterSettings struct {
	OnAfterMinutes    int     `json:"on_after_minutes"`
	OffAfterMinutes   int     `json:"off_after_minutes"`
	MinOffMinutes     int     `json:"min_off_minutes"`
	MorningTime       string  `json:"morning_time"`
	MorningRunMinutes int     `json:"morning_run_minutes"`
	FloorPercent      float64 `json:"floor_percent"`
	ManualRunMinutes  int     `json:"manual_run_minutes"`
	ShoreGoneSeconds  int     `json:"shore_gone_seconds"`
	StaleAfterMinutes int     `json:"stale_after_minutes"`
}

var morningTimeRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):([0-5][0-9])$`)

func defaultHotWaterSettings() hotWaterSettings {
	return hotWaterSettings{
		OnAfterMinutes: 5, OffAfterMinutes: 10, MinOffMinutes: 15, MorningTime: "07:00",
		MorningRunMinutes: 60, FloorPercent: 50, ManualRunMinutes: 60, ShoreGoneSeconds: 60, StaleAfterMinutes: 10,
	}
}

// validate says which field is wrong, in a sentence for the operator.
func (h hotWaterSettings) validate() (field, message string) {
	inRange := func(n, lo, hi int) bool { return n >= lo && n <= hi }
	switch {
	case !inRange(h.OnAfterMinutes, 1, 120):
		return "on_after_minutes", "The wait before the heater comes on must be 1 to 120 minutes."
	case !inRange(h.OffAfterMinutes, 1, 240):
		return "off_after_minutes", "The wait before the heater goes off must be 1 to 240 minutes."
	case !inRange(h.MinOffMinutes, 0, 240):
		return "min_off_minutes", "The rest after an automatic off must be 0 to 240 minutes."
	case !morningTimeRe.MatchString(h.MorningTime):
		return "morning_time", "The morning run's time must be a time of day such as 07:00."
	case !inRange(h.MorningRunMinutes, 1, 480):
		return "morning_run_minutes", "The morning run must last 1 to 480 minutes."
	case h.FloorPercent < 0 || h.FloorPercent > 100:
		return "floor_percent", "The house bank floor must be 0 to 100 percent."
	case !inRange(h.ManualRunMinutes, 1, hotWaterManualMaxMinutes):
		return "manual_run_minutes", fmt.Sprintf("A press of On must run 1 to %d minutes.", hotWaterManualMaxMinutes)
	case !inRange(h.ShoreGoneSeconds, 0, 3600):
		return "shore_gone_seconds", "The wait before shore power counts as gone must be 0 to 3600 seconds."
	case !inRange(h.StaleAfterMinutes, 1, 1440):
		return "stale_after_minutes", "A reading counts as missing after 1 to 1440 minutes."
	}
	return "", ""
}

func (h hotWaterSettings) config() hwConfig {
	var hh, mm int
	fmt.Sscanf(h.MorningTime, "%d:%d", &hh, &mm)
	return hwConfig{
		OnAfter:        time.Duration(h.OnAfterMinutes) * time.Minute,
		OffAfter:       time.Duration(h.OffAfterMinutes) * time.Minute,
		MinOff:         time.Duration(h.MinOffMinutes) * time.Minute,
		MorningMinutes: hh*60 + mm,
		MorningRun:     time.Duration(h.MorningRunMinutes) * time.Minute,
		FloorPct:       h.FloorPercent,
		ManualRun:      time.Duration(h.ManualRunMinutes) * time.Minute,
		ShoreGone:      time.Duration(h.ShoreGoneSeconds) * time.Second,
		StaleAfter:     time.Duration(h.StaleAfterMinutes) * time.Minute,
	}
}

// loadSettings reads the operator's settings, the defaults when none are
// saved. A saved row that doesn't parse or fails validation is an error: it
// is not quietly replaced by the defaults.
func (s *hotWaterStore) loadSettings() (hotWaterSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var body string
	err := s.db.QueryRow(`SELECT body FROM hot_water_settings WHERE id = 1`).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultHotWaterSettings(), nil
	}
	if err != nil {
		return hotWaterSettings{}, fmt.Errorf("read hot water settings: %w", err)
	}
	out := defaultHotWaterSettings()
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		return hotWaterSettings{}, fmt.Errorf("hot water settings are unreadable: %w", err)
	}
	if field, msg := out.validate(); field != "" {
		return hotWaterSettings{}, fmt.Errorf("hot water settings are invalid (%s): %s", field, msg)
	}
	return out, nil
}

func (s *hotWaterStore) saveSettings(h hotWaterSettings) error {
	body, err := json.Marshal(h)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(`INSERT INTO hot_water_settings (id, body) VALUES (1, ?) ON CONFLICT(id) DO UPDATE SET body = excluded.body`, string(body)); err != nil {
		return fmt.Errorf("save hot water settings: %w", err)
	}
	return nil
}
