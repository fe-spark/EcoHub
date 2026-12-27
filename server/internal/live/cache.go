package live

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"

	"server/internal/infra/db"
)

const liveRedisOpTimeout = 2 * time.Second

func isGzipBytes(raw []byte) bool {
	return len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b
}

func encodeGzipJSON(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeGzipJSON[T any](raw []byte) (T, error) {
	var out T
	data := raw
	if isGzipBytes(raw) {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return out, err
		}
		defer gz.Close()
		uncompressed, err := io.ReadAll(gz)
		if err != nil {
			return out, err
		}
		data = uncompressed
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, err
	}
	return out, nil
}

// gzipCache 统一的轻量内存 + Redis(gzip) 缓存，避免在频道与 EPG 两处重复维护多套快照逻辑
type gzipCache[T any] struct {
	mu        sync.RWMutex
	valid     bool
	ver       uint64
	expiresAt time.Time
	val       T
}

func (c *gzipCache[T]) version() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ver
}

func (c *gzipCache[T]) getMem() (T, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.valid || (!c.expiresAt.IsZero() && time.Now().After(c.expiresAt)) {
		var zero T
		return zero, false
	}
	return c.val, true
}

func (c *gzipCache[T]) get(redisKey string, ttl time.Duration) (T, bool) {
	if v, ok := c.getMem(); ok {
		return v, true
	}
	if db.Rdb == nil || redisKey == "" {
		var zero T
		return zero, false
	}
	verBefore := c.version()
	ctx, cancel := context.WithTimeout(db.Cxt, liveRedisOpTimeout)
	raw, err := db.Rdb.Get(ctx, redisKey).Bytes()
	cancel()
	if err != nil || len(raw) == 0 {
		var zero T
		return zero, false
	}
	val, err := decodeGzipJSON[T](raw)
	if err != nil {
		var zero T
		return zero, false
	}
	c.setMemIfVersion(verBefore, val, ttl)
	return val, true
}

func (c *gzipCache[T]) writeMemLocked(val T, ttl time.Duration) {
	c.valid = true
	c.val = val
	if ttl > 0 {
		c.expiresAt = time.Now().Add(ttl)
	} else {
		c.expiresAt = time.Time{}
	}
}

func encodeGzipIfEnabled(redisKey string, val any) []byte {
	if db.Rdb == nil || redisKey == "" {
		return nil
	}
	data, err := encodeGzipJSON(val)
	if err != nil {
		return nil
	}
	return data
}

func (c *gzipCache[T]) setMemIfVersion(verBefore uint64, val T, ttl time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ver != verBefore {
		return false
	}
	c.writeMemLocked(val, ttl)
	return true
}

func (c *gzipCache[T]) writeRedisAndVerify(expectedVer uint64, redisKey string, encoded []byte, ttl time.Duration) {
	if db.Rdb == nil || redisKey == "" || len(encoded) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(db.Cxt, liveRedisOpTimeout)
	db.Rdb.Set(ctx, redisKey, encoded, ttl)
	cancel()
	// 锁外写入期间若发生过 drop 或更新的 set，立即清理可能迟到写回的旧快照
	if c.version() != expectedVer {
		delCtx, delCancel := context.WithTimeout(db.Cxt, liveRedisOpTimeout)
		db.Rdb.Del(delCtx, redisKey)
		delCancel()
	}
}

func (c *gzipCache[T]) setIfVersion(verBefore uint64, redisKey string, val T, ttl time.Duration) bool {
	encoded := encodeGzipIfEnabled(redisKey, val)
	c.mu.Lock()
	if c.ver != verBefore {
		c.mu.Unlock()
		return false
	}
	c.ver++
	newVer := c.ver
	c.writeMemLocked(val, ttl)
	c.mu.Unlock()
	c.writeRedisAndVerify(newVer, redisKey, encoded, ttl)
	return true
}

func (c *gzipCache[T]) set(redisKey string, val T, ttl time.Duration) {
	encoded := encodeGzipIfEnabled(redisKey, val)
	c.mu.Lock()
	c.ver++
	newVer := c.ver
	c.writeMemLocked(val, ttl)
	c.mu.Unlock()
	c.writeRedisAndVerify(newVer, redisKey, encoded, ttl)
}

func (c *gzipCache[T]) drop(redisKeys ...string) {
	c.mu.Lock()
	c.ver++
	c.valid = false
	var zero T
	c.val = zero
	c.expiresAt = time.Time{}
	c.mu.Unlock()
	if db.Rdb != nil && len(redisKeys) > 0 {
		ctx, cancel := context.WithTimeout(db.Cxt, liveRedisOpTimeout)
		db.Rdb.Del(ctx, redisKeys...)
		cancel()
	}
}
