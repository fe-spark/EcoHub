package user

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"github.com/redis/go-redis/v9"
)

type TokenCheckStatus int

const (
	TokenValid TokenCheckStatus = iota
	TokenMissing
)

func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func sessionKeys(userID uint) []string {
	key := fmt.Sprintf(config.UserTokenKey, userID)
	return []string{key + ":sessions", key + ":devices", key + ":device-labels"}
}

const pruneDevices = `
local function prune()
	local devices = redis.call('HGETALL', KEYS[2])
	for i=1,#devices,2 do
		if not redis.call('ZSCORE', KEYS[1], devices[i+1]) then
			redis.call('HDEL', KEYS[2], devices[i])
			redis.call('HDEL', KEYS[3], devices[i+1])
		end
	end
end
`

var revokeSessions = redis.NewScript(pruneDevices + `
 for _,digest in ipairs(ARGV) do redis.call('ZREM',KEYS[1],digest) end
 prune()
 return 1
`)
var issueSession = redis.NewScript(pruneDevices + `
	redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', ARGV[1])
	prune()
	local previous = redis.call('HGET', KEYS[2], ARGV[4])
	if previous then
		redis.call('ZREM', KEYS[1], previous)
		redis.call('HDEL', KEYS[3], previous)
	elseif redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[2]) then
		local oldest = redis.call('ZRANGE', KEYS[1], 0, 0)[1]
		if oldest then
			redis.call('ZREM', KEYS[1], oldest)
			prune()
		end
	end
	local expires = tonumber(ARGV[3])
	local last = redis.call('ZREVRANGE', KEYS[1], 0, 0, 'WITHSCORES')
	if #last > 0 then expires = math.max(expires, tonumber(last[2]) + 1) end
	redis.call('ZADD', KEYS[1], expires, ARGV[5])
	redis.call('HSET', KEYS[2], ARGV[4], ARGV[5])
	redis.call('HSET', KEYS[3], ARGV[5], ARGV[6])
	redis.call('PEXPIREAT', KEYS[1], expires)
	redis.call('PEXPIREAT', KEYS[2], expires)
	redis.call('PEXPIREAT', KEYS[3], expires)
	return 1
`)

func saveUserSession(token string, userID uint, deviceID string, _ int) error {
	return saveDeviceSession(token, userID, deviceID, "")
}

func saveDeviceSession(token string, userID uint, deviceID, label string) error {
	if db.Rdb == nil || token == "" || userID == 0 {
		return errors.New("登录状态不可用")
	}
	digest := tokenDigest(token)
	if deviceID == "" {
		deviceID = digest
	}
	now := time.Now()
	return issueSession.Run(db.Cxt, db.Rdb, sessionKeys(userID),
		now.UnixMilli(), model.MaxDeviceLimit, now.Add(config.AuthTokenExpires*time.Hour).UnixMilli(), deviceID, digest, label).Err()
}

// SaveUserToken saves a session when no browser device ID is available.
func SaveUserToken(token string, userID uint, _ int) error {
	return saveDeviceSession(token, userID, "", "")
}

func CheckUserToken(userID uint, _ int, token string) (TokenCheckStatus, error) {
	if db.Rdb == nil || userID == 0 || token == "" {
		return TokenMissing, errors.New("登录状态不可用")
	}
	expires, err := db.Rdb.ZScore(db.Cxt, sessionKeys(userID)[0], tokenDigest(token)).Result()
	if errors.Is(err, redis.Nil) {
		return TokenMissing, nil
	}
	if err != nil {
		return TokenMissing, err
	}
	if expires <= float64(time.Now().UnixMilli()) {
		return TokenMissing, nil
	}
	return TokenValid, nil
}

func RevokeUserToken(userID uint, _ int, token string) error {
	if db.Rdb == nil || userID == 0 || token == "" {
		return errors.New("登录状态不可用")
	}
	return revokeSessions.Run(db.Cxt, db.Rdb, sessionKeys(userID), tokenDigest(token)).Err()
}

func ClearUserToken(userID uint) error {
	if db.Rdb == nil || userID == 0 {
		return errors.New("登录状态不可用")
	}
	return db.Rdb.Del(db.Cxt, sessionKeys(userID)...).Err()
}
