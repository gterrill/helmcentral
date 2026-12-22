package main

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// The local tide calibration (ADR 0274) runs at a berth as well as under an
// anchor watch. With no watch set, a boat that is anchored or moored records into
// a docked stay. A stay is kept while the boat stays where it is, and a new one
// starts when it does not.

const (
	// A docked stay resumes only if its last stored minute is no more than this
	// long ago and the boat is no farther than tideCalDockedResumeM from the
	// position of that last stored minute. Beyond either, the boat is on another
	// tide's ground or the stay's readings are too old to belong to the same
	// tide fit, so the next stored minute starts a new stay. The distance is
	// measured from the last minute and not from the origin, because a boat
	// swinging on its chain can lie 100 m from its first minute on the far side
	// of the swing and still be at the same berth.
	tideCalDockedResumeAge = time.Hour
	tideCalDockedResumeM   = 100.0

	// A docked stay is fitted over the last tideCalDockedFitWindow of its readings,
	// counted back from its latest stored minute (not from the clock, so the window
	// holds still between fits). A berth stay never ends, and the refit on every
	// stored minute grows with the readings it fits, so a stay of weeks would fit
	// more slowly each day for no gain: a week of tide is plenty to learn from, and
	// the berth's seabed and the way the water runs there can change. A watch's
	// stay is fitted whole, since it ends when the anchor is raised.
	tideCalDockedFitWindow = 7 * 24 * time.Hour

	// The stay in memory lets its readings run this far past the window before it
	// drops the oldest, so it copies them once an hour and not once a minute.
	tideCalDockedTrimSlack = time.Hour

	// A load of the latest stay that failed is tried again after this long.
	tideCalDockedRetry = time.Minute
)

// errTideCalDockedWaiting says the latest stay could not be read a moment ago
// and the retry is not due, so this tick records nothing.
var errTideCalDockedWaiting = errors.New("the docked stay could not be read; waiting to retry")

var tideCalDockedFailing atomic.Bool

// tideCalDockedReport logs a failure of the docked path once, and its recovery
// once, so a failure that lasts does not fill the log at every tick.
func tideCalDockedReport(err error) {
	if err != nil {
		if tideCalDockedFailing.CompareAndSwap(false, true) {
			log.Printf("tide calibration: docked stay waits: %v", err)
		}
	} else if tideCalDockedFailing.CompareAndSwap(true, false) {
		log.Printf("tide calibration: docked stay recording again")
	}
}

// tideCalDockedStream names the docked stream to the minute recorder. A watch is
// named by its set_at, and no watch is set at this instant.
var tideCalDockedStream = time.Unix(0, 1).UTC()

// tideCalSubject is what the calibration is for: the stay's key, which is
// the key its readings and extremes are stored under, and the origin its cells
// are measured from. A watch gives its set_at and its anchor; a docked stay its
// first stored minute and the boat's position then.
type tideCalSubject struct {
	SetAt    time.Time
	Lat, Lon float64
	// Docked is set for a docked stay, which is fitted over its last week only.
	Docked bool
}

// windowed is the readings the fit uses: all of them for a watch's stay, and for
// a docked stay those within tideCalDockedFitWindow of the latest. The readings
// are in time order.
func (s tideCalSubject) windowed(readings []tideCalReading) []tideCalReading {
	if !s.Docked || len(readings) == 0 {
		return readings
	}
	cutoff := readings[len(readings)-1].At.Add(-tideCalDockedFitWindow)
	i := sort.Search(len(readings), func(i int) bool { return !readings[i].At.Before(cutoff) })
	return readings[i:]
}

func watchSubject(w anchorWatchData) tideCalSubject {
	return tideCalSubject{SetAt: w.SetAt, Lat: w.Lat, Lon: w.Lon}
}

// tideCalDockedStay is the stay held in memory. lat and lon are its origin, the
// frame its cells are measured from. lastAt and lastLat, lastLon are the time and
// the median position of its last stored minute, which the resume test uses.
type tideCalDockedStay struct {
	key              time.Time
	lat, lon         float64
	lastAt           time.Time
	lastLat, lastLon float64
}

// resumes says whether a boat at lat, lon at now is still in this stay.
func (st *tideCalDockedStay) resumes(now time.Time, lat, lon float64) bool {
	return now.Sub(st.lastAt) <= tideCalDockedResumeAge && haversineMeters(lat, lon, st.lastLat, st.lastLon) <= tideCalDockedResumeM
}

// tideCalDockedHeld holds the current docked stay. It guards memory only.
type tideCalDockedHeld struct {
	mu     sync.Mutex
	store  *passageStore
	stay   *tideCalDockedStay
	loaded bool // the store has been asked for the latest stay
	// loadFailedAt is when the last load failed, zero if it did not.
	loadFailedAt time.Time
}

var tideCalDocked tideCalDockedHeld

// reset forgets the held stay, for tests.
func (h *tideCalDockedHeld) reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.store, h.stay, h.loaded, h.loadFailedAt = nil, nil, false, time.Time{}
}

// tick settles which stay the boat at this position is in: it loads the latest
// stay from the store if none has been held yet (after a restart), and lets go
// of the held one if it cannot resume. It says whether it let one go.
func (h *tideCalDockedHeld) tick(store *passageStore, now time.Time, lat, lon float64) (bool, error) {
	h.mu.Lock()
	if h.store != store {
		h.store, h.stay, h.loaded, h.loadFailedAt = store, nil, false, time.Time{}
	}
	need := !h.loaded
	if need && !h.loadFailedAt.IsZero() && now.Sub(h.loadFailedAt) < tideCalDockedRetry {
		h.mu.Unlock()
		return false, errTideCalDockedWaiting
	}
	h.mu.Unlock()
	if need {
		latest, err := store.latestTideCalDockedStay()
		h.mu.Lock()
		if err != nil {
			h.loadFailedAt = now
			h.mu.Unlock()
			return false, err
		}
		if h.store == store && !h.loaded {
			h.loaded, h.stay, h.loadFailedAt = true, latest, time.Time{}
		}
		h.mu.Unlock()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.stay
	if st == nil {
		return false, nil
	}
	if st.resumes(now, lat, lon) {
		return false, nil
	}
	h.stay = nil
	return true, nil
}

// subjectAt is the held stay if a boat at lat, lon at now is still in it. It is
// what the low-water answers calibrate against: a stay held from another place
// or another day is not offered.
func (h *tideCalDockedHeld) subjectAt(store *passageStore, now time.Time, lat, lon float64) (tideCalSubject, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.store != store || h.stay == nil || !h.stay.resumes(now, lat, lon) {
		return tideCalSubject{}, false
	}
	return tideCalSubject{SetAt: h.stay.key, Lat: h.stay.lat, Lon: h.stay.lon, Docked: true}, true
}

// subject is the held stay, if any, for the store the caller records into.
func (h *tideCalDockedHeld) subject(store *passageStore) (tideCalSubject, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.store != store || h.stay == nil {
		return tideCalSubject{}, false
	}
	return tideCalSubject{SetAt: h.stay.key, Lat: h.stay.lat, Lon: h.stay.lon, Docked: true}, true
}

// record writes a finished minute to the held stay, or starts a new stay with it
// when none is held, and returns the stay's key.
func (h *tideCalDockedHeld) record(store *passageStore, r tideCalReading) (time.Time, error) {
	h.mu.Lock()
	st := h.stay
	h.mu.Unlock()
	if st == nil {
		key := r.At.UTC().Truncate(time.Millisecond)
		if err := store.createTideCalDockedStay(key, r); err != nil {
			return time.Time{}, err
		}
		h.mu.Lock()
		h.store, h.loaded = store, true
		h.stay = &tideCalDockedStay{key: key, lat: r.Lat, lon: r.Lon, lastAt: r.At, lastLat: r.Lat, lastLon: r.Lon}
		h.mu.Unlock()
		return key, nil
	}
	if err := store.appendTideCalReading(st.key, r); err != nil {
		return time.Time{}, err
	}
	h.mu.Lock()
	st.lastAt, st.lastLat, st.lastLon = r.At, r.Lat, r.Lon
	h.mu.Unlock()
	return st.key, nil
}

// currentTideCalSubject is what the calibration is for now: the anchor watch if
// one is set, otherwise the docked stay held. It is false when there is neither.
func currentTideCalSubject() (tideCalSubject, bool) {
	if watch, active, _ := currentAnchorWatch(); active {
		return watchSubject(watch), true
	}
	return tideCalDocked.subject(globalPassageStore)
}

// createTideCalDockedStay stores a new stay with its first minute, in one
// transaction, so a stay never exists without a reading.
func (s *passageStore) createTideCalDockedStay(key time.Time, r tideCalReading) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("start docked tide calibration stay: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO tide_calibration_docked_stays (set_at_ms, origin_lat, origin_lon) VALUES (?,?,?)`, key.UnixMilli(), r.Lat, r.Lon); err != nil {
		return fmt.Errorf("start docked tide calibration stay: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO tide_calibration_readings (set_at_ms, t_ms, lat, lon, depth_m) VALUES (?,?,?,?,?)`, key.UnixMilli(), r.At.UnixMilli(), r.Lat, r.Lon, r.DepthM); err != nil {
		return fmt.Errorf("start docked tide calibration stay: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("start docked tide calibration stay: %w", err)
	}
	return nil
}

// latestTideCalDockedStay is the newest docked stay with the time and position
// of its last stored minute, or nil when there has been none.
func (s *passageStore) latestTideCalDockedStay() (*tideCalDockedStay, error) {
	var keyMs, lastMs int64
	var st tideCalDockedStay
	err := s.db.QueryRow(`SELECT d.set_at_ms, d.origin_lat, d.origin_lon,
			COALESCE(r.t_ms, d.set_at_ms), COALESCE(r.lat, d.origin_lat), COALESCE(r.lon, d.origin_lon)
		FROM tide_calibration_docked_stays d
		LEFT JOIN tide_calibration_readings r ON r.set_at_ms = d.set_at_ms
			AND r.t_ms = (SELECT MAX(t_ms) FROM tide_calibration_readings WHERE set_at_ms = d.set_at_ms)
		ORDER BY d.set_at_ms DESC LIMIT 1`).Scan(&keyMs, &st.lat, &st.lon, &lastMs, &st.lastLat, &st.lastLon)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read latest docked tide calibration stay: %w", err)
	}
	st.key, st.lastAt = time.UnixMilli(keyMs).UTC(), time.UnixMilli(lastMs).UTC()
	return &st, nil
}

// tideCalReadingsWithin are the stored minutes of one stay within window of its
// latest, oldest first. The bound is in the query, so a stay of months is not read
// whole.
func (s *passageStore) tideCalReadingsWithin(setAt time.Time, window time.Duration) ([]tideCalReading, error) {
	rows, err := s.db.Query(`SELECT t_ms, lat, lon, depth_m FROM tide_calibration_readings
		WHERE set_at_ms = ? AND t_ms >= (SELECT MAX(t_ms) FROM tide_calibration_readings WHERE set_at_ms = ?) - ?
		ORDER BY t_ms`, setAt.UnixMilli(), setAt.UnixMilli(), window.Milliseconds())
	if err != nil {
		return nil, fmt.Errorf("read tide calibration readings: %w", err)
	}
	defer rows.Close()
	var out []tideCalReading
	for rows.Next() {
		var ms int64
		var r tideCalReading
		if err := rows.Scan(&ms, &r.Lat, &r.Lon, &r.DepthM); err != nil {
			return nil, fmt.Errorf("read tide calibration readings: %w", err)
		}
		r.At = time.UnixMilli(ms).UTC()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read tide calibration readings: %w", err)
	}
	return out, nil
}
