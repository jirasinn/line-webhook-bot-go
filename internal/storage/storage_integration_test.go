package storage

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/jirasinn/line-webhook-bot-go/internal/bot"
)

// These are integration tests: they need a real MongoDB / Redis.
// Without MONGO_URI / REDIS_ADDR they are skipped, so plain `go test ./...`
// still passes on a machine without databases.
// Run them with: docker compose --profile test run --rm test

func TestMongoStore_SaveMessage(t *testing.T) {
	uri := os.Getenv("MONGO_URI")
	if uri == "" {
		t.Skip("MONGO_URI not set")
	}
	ctx := context.Background()

	// Unique database per run, dropped afterwards, so tests never touch other data.
	dbName := fmt.Sprintf("linebot_test_%d", time.Now().UnixNano())
	store, err := NewMongoStore(ctx, uri, dbName)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.client.Database(dbName).Drop(ctx)
		_ = store.Close(ctx)
	})

	at := time.Now().UTC().Truncate(time.Millisecond) // Mongo stores milliseconds
	if err := store.SaveMessage(ctx, bot.MessageRecord{UserID: "U1", Text: "สวัสดี", At: at}); err != nil {
		t.Fatal(err)
	}

	var raw bson.M
	if err := store.coll.FindOne(ctx, bson.M{"user_id": "U1"}).Decode(&raw); err != nil {
		t.Fatalf("find saved doc: %v", err)
	}
	if raw["text"] != "สวัสดี" {
		t.Errorf("text = %v", raw["text"])
	}
	if _, ok := raw["created_at"]; !ok {
		t.Error("created_at missing (field names must be snake_case)")
	}
}

func TestMongoStore_UnreachableServerFailsFast(t *testing.T) {
	// Needs no running server: points at a port nobody listens on.
	start := time.Now()
	_, err := NewMongoStore(context.Background(), "mongodb://127.0.0.1:1", "x")
	if err == nil {
		t.Fatal("expected error")
	}
	if time.Since(start) > 15*time.Second {
		t.Errorf("took %v, should fail within the timeouts", time.Since(start))
	}
}

func TestRedisDeduper_FirstTime(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	ctx := context.Background()

	d, err := NewRedisDeduper(ctx, addr, "", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	id := fmt.Sprintf("test-%d", time.Now().UnixNano())
	t.Cleanup(func() { d.rdb.Del(ctx, dedupeKeyPrefix+id) })

	first, err := d.FirstTime(ctx, id)
	if err != nil || !first {
		t.Fatalf("first call = %v, %v; want true, nil", first, err)
	}
	second, err := d.FirstTime(ctx, id)
	if err != nil || second {
		t.Fatalf("second call = %v, %v; want false, nil", second, err)
	}
}

func TestRedisDeduper_ConcurrentSameID(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR not set")
	}
	ctx := context.Background()

	d, err := NewRedisDeduper(ctx, addr, "", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	id := fmt.Sprintf("race-%d", time.Now().UnixNano())
	t.Cleanup(func() { d.rdb.Del(ctx, dedupeKeyPrefix+id) })

	var winners atomic.Int32
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, err := d.FirstTime(ctx, id); err == nil && ok {
				winners.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := winners.Load(); got != 1 {
		t.Fatalf("winners = %d, want exactly 1", got)
	}
}

func TestRedisDeduper_UnreachableServerFailsFast(t *testing.T) {
	_, err := NewRedisDeduper(context.Background(), "127.0.0.1:1", "", time.Minute)
	if err == nil {
		t.Fatal("expected error")
	}
}
