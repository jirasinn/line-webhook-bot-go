package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const dedupeKeyPrefix = "linebot:event:"

// RedisDeduper remembers webhook event IDs in Redis so that duplicates are
// detected across several app instances and across restarts.
// It implements bot.Deduper.
type RedisDeduper struct {
	rdb *redis.Client
	ttl time.Duration
}

// NewRedisDeduper connects to Redis and checks the connection with a ping.
func NewRedisDeduper(ctx context.Context, addr, password string, ttl time.Duration) (*RedisDeduper, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:        addr,
		Password:    password,
		DialTimeout: 3 * time.Second,
		ReadTimeout: 2 * time.Second,
	})

	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := rdb.Ping(pingCtx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("redis ping: %w", err)
	}
	return &RedisDeduper{rdb: rdb, ttl: ttl}, nil
}

// FirstTime implements bot.Deduper using SET key value NX EX ttl.
// NX means "only set if it does not exist yet", and Redis does the
// check-and-set as ONE atomic step, so two instances receiving the same event
// at the same moment can never both get true.
func (d *RedisDeduper) FirstTime(ctx context.Context, id string) (bool, error) {
	ok, err := d.rdb.SetNX(ctx, dedupeKeyPrefix+id, 1, d.ttl).Result()
	if err != nil {
		return false, fmt.Errorf("redis setnx: %w", err)
	}
	return ok, nil
}

// Close closes the Redis connection.
func (d *RedisDeduper) Close() error { return d.rdb.Close() }
