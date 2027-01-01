package main

import (
	"context"
	"log"
	"sync"
	"time"
)

// ── rain radar: holding the map and what has been handed out ───────────────
//
// Drawing the map reads the coastline and fetches town names, either of which
// can be slow, so it happens behind the requests and the rain never waits for
// it for long.

const (
	// rainMapWait is how long a request with no map for its anchor waits for one.
	rainMapWait  = 3 * time.Second
	rainMapRetry = 2 * time.Minute

	rainKeepReplaced = 5 * time.Minute
	rainMaxPublished = 8
)

// rainMapper builds and holds the map under the pictures. One build runs at a
// time.
type rainMapper struct {
	now       func() time.Time
	coastline func() *offlineCoastlineReader
	tile      func(z, x, y int) ([]byte, error)

	mu        sync.Mutex
	held      *rainBase
	failUntil time.Time
	problem   string        // why the last build produced nothing
	flight    chan struct{} // closed when the running build ends; nil when idle
}

// get is the map for an anchor, never another anchor's. With one held it
// answers at once and rebuilds behind if that one is out of date; with none it
// waits a while, then returns nil, with no problem while it is still being
// built.
func (m *rainMapper) get(ctx context.Context, anchor rainAnchor, wait time.Duration) (*rainBase, string) {
	reader := m.coastline()
	key := rainCoastKey(anchor, reader)
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	for {
		m.mu.Lock()
		var held *rainBase
		if m.held != nil && m.held.anchor == anchor {
			held = m.held
		}
		now := m.now()
		due := held == nil || held.coastKey != key ||
			((held.PlacesProblem != "" || held.coast.failed) && now.Sub(held.builtAt) >= rainMapRetry)
		if due && m.flight == nil && !now.Before(m.failUntil) {
			var coast *rainDrawnCoast
			if held != nil && held.coastKey == key && !held.coast.failed {
				coast = held.coast
			}
			done := make(chan struct{})
			m.flight = done
			go m.build(anchor, key, reader, coast, done)
		}
		flight, problem := m.flight, m.problem
		m.mu.Unlock()

		switch {
		case held != nil:
			return held, ""
		case flight == nil:
			return nil, problem
		}
		// The running build may be another anchor's: look again when it ends.
		select {
		case <-flight:
		case <-timeout.C:
			return nil, ""
		case <-ctx.Done():
			return nil, ""
		}
	}
}

func (m *rainMapper) build(anchor rainAnchor, key string, reader *offlineCoastlineReader, coast *rainDrawnCoast, done chan struct{}) {
	defer func() {
		m.mu.Lock()
		if p := recover(); p != nil {
			m.problem = "The map can't be drawn"
			m.failUntil = m.now().Add(rainBackOff)
			log.Printf("rain radar: map build panicked: %v", p)
		}
		m.flight = nil
		m.mu.Unlock()
		close(done)
	}()
	b := buildRainBase(anchor, reader, m.tile, coast)
	b.anchor, b.coastKey, b.builtAt = anchor, key, m.now()

	m.mu.Lock()
	defer m.mu.Unlock()
	m.held, m.problem = b, ""
}

// settle waits for a running build. Tests use it.
func (m *rainMapper) settle() {
	m.mu.Lock()
	flight := m.flight
	m.mu.Unlock()
	if flight != nil {
		<-flight
	}
}

// rainShelf is what has been handed out to be fetched by URL: the newest, and
// for rainKeepReplaced what it replaced, for screens still asking for that.
type rainShelf[T comparable] struct {
	mu    sync.Mutex
	items []rainShelved[T]
}

type rainShelved[T comparable] struct {
	item       T
	replacedAt time.Time // zero while current
}

func (s *rainShelf[T]) put(item T, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := []rainShelved[T]{{item: item}}
	for _, p := range s.items {
		if p.item == item || len(kept) >= rainMaxPublished {
			continue
		}
		if p.replacedAt.IsZero() {
			p.replacedAt = now
		}
		if now.Sub(p.replacedAt) < rainKeepReplaced {
			kept = append(kept, p)
		}
	}
	s.items = kept
}

// find is the first thing pick finds, newest first, or nil. Several items can
// share an id, so pick says no by returning nil.
func (s *rainShelf[T]) find(now time.Time, pick func(T) []byte) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.items {
		if p.replacedAt.IsZero() || now.Sub(p.replacedAt) < rainKeepReplaced {
			if data := pick(p.item); data != nil {
				return data
			}
		}
	}
	return nil
}
