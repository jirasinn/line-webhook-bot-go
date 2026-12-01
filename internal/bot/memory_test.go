package bot

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMemoryDeduper_FirstTime(t *testing.T) {
	d := NewMemoryDeduper(time.Hour)
	if !first(d, "a") {
		t.Fatal("first call should be true")
	}
	if first(d, "a") {
		t.Fatal("second call should be false")
	}
	if !first(d, "b") {
		t.Fatal("different id should be true")
	}
}

func TestMemoryDeduper_ForgetsAfterTTL(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	d := NewMemoryDeduper(time.Minute)
	d.now = func() time.Time { return now }

	if !first(d, "a") {
		t.Fatal("expected true")
	}
	now = now.Add(2 * time.Minute)
	if !first(d, "a") {
		t.Fatal("expected true again after ttl")
	}
}

func TestMemoryDeduper_PurgeRemovesExpired(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	d := NewMemoryDeduper(time.Minute)
	d.now = func() time.Time { return now }

	first(d, "old")
	now = now.Add(2 * time.Minute)
	first(d, "new") // triggers purge

	d.mu.Lock()
	_, stillThere := d.seen["old"]
	d.mu.Unlock()
	if stillThere {
		t.Fatal("expired entry should have been purged")
	}
}

// Many goroutines race on the same id: exactly one may win. Run with -race.
func TestMemoryDeduper_ConcurrentSameID(t *testing.T) {
	d := NewMemoryDeduper(time.Hour)
	var winners atomic.Int32

	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if first(d, "same") {
				winners.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := winners.Load(); got != 1 {
		t.Fatalf("winners = %d, want 1", got)
	}
}

// first calls FirstTime with a background context. MemoryDeduper never returns
// an error, so any error here is a bug and panics the test.
func first(d *MemoryDeduper, id string) bool {
	ok, err := d.FirstTime(context.Background(), id)
	if err != nil {
		panic(err)
	}
	return ok
}
