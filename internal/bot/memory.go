package bot

import (
	"context"
	"sync"
	"time"
)

// MemoryDeduper is an in-process Deduper. It forgets IDs after ttl.
// It only works for ONE running instance and loses everything on restart;
// the Redis version (later step) fixes both.
type MemoryDeduper struct {
	mu        sync.Mutex
	seen      map[string]time.Time // id -> when it expires
	ttl       time.Duration
	now       func() time.Time // replaceable in tests
	lastPurge time.Time
}

// NewMemoryDeduper creates a deduper that remembers each ID for ttl.
func NewMemoryDeduper(ttl time.Duration) *MemoryDeduper {
	return &MemoryDeduper{seen: make(map[string]time.Time), ttl: ttl, now: time.Now}
}

// FirstTime implements Deduper. Check-and-insert happens under one lock, so two
// concurrent calls with the same ID can never both get true.
func (d *MemoryDeduper) FirstTime(_ context.Context, id string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	now := d.now()
	d.purgeLocked(now)

	if exp, ok := d.seen[id]; ok && now.Before(exp) {
		return false, nil
	}
	d.seen[id] = now.Add(d.ttl)
	return true, nil
}

// purgeLocked removes expired entries, at most once per ttl/10, so memory does
// not grow forever but we do not scan the whole map on every request.
func (d *MemoryDeduper) purgeLocked(now time.Time) {
	if now.Sub(d.lastPurge) < d.ttl/10 {
		return
	}
	d.lastPurge = now
	for id, exp := range d.seen {
		if !now.Before(exp) {
			delete(d.seen, id)
		}
	}
}

const maxMemoryStoreMessages = 200

// MemoryStore is an in-process Store, useful for the demo and for tests.
// It keeps at most maxMemoryStoreMessages in RAM and is lost on restart.
type MemoryStore struct {
	mu   sync.Mutex
	msgs []MessageRecord
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore { return &MemoryStore{} }

// SaveMessage implements Store, capping retained records to avoid unbounded RAM growth.
func (s *MemoryStore) SaveMessage(_ context.Context, rec MessageRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgs = append(s.msgs, rec)
	if len(s.msgs) > maxMemoryStoreMessages {
		trimmed := make([]MessageRecord, maxMemoryStoreMessages)
		copy(trimmed, s.msgs[len(s.msgs)-maxMemoryStoreMessages:])
		s.msgs = trimmed
	}
	return nil
}

// Messages returns a copy of what has been saved (copy so callers cannot race
// with later appends).
func (s *MemoryStore) Messages() []MessageRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]MessageRecord, len(s.msgs))
	copy(out, s.msgs)
	return out
}
