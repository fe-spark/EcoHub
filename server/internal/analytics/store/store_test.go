package store

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"server/internal/analytics/types"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/testutil"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAdmitBoundedHashFieldAndCompactTopIntMap(t *testing.T) {
	ResetBoundedHashGateForTest()
	key := "test:app:models:20261128"
	big := map[string]int64{}
	for i := 0; i < MaxBoundedHashFields+80; i++ {
		name := fmt.Sprintf("Device-Model-LongName-%04d", i)
		got := AdmitBoundedHashField(key, name)
		if i < MaxBoundedHashFields && got != name {
			t.Fatalf("within limit want %q, got %q", name, got)
		}
		if i >= MaxBoundedHashFields && got != "other" {
			t.Fatalf("overflow want other, got %q", got)
		}
		big[name] = int64(i + 1)
	}
	compacted := CompactTopIntMap(big, 80, 32768)
	raw, err := json.Marshal(compacted)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 32768 || compacted["other"] <= 0 {
		t.Fatalf("unexpected compact result len=%d other=%d", len(raw), compacted["other"])
	}
}

func TestWriteBatch_BucketSlotsAndClearData(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.AccessDailyStats{}, &model.AccessDailyTop{}); err != nil {
		t.Fatal(err)
	}
	prevRdb, prevMdb := db.Rdb, db.Mdb
	db.Rdb, db.Mdb = rdb, gdb
	t.Cleanup(func() { db.Rdb, db.Mdb = prevRdb, prevMdb })

	now := time.Now().In(time.Local)
	dayKey := now.Format("20060102")
	WriteBatch([]*types.Event{
		{
			Ts:         now,
			Method:     "PAGE",
			Path:       "/play",
			Page:       "/play",
			Action:     types.ActionPlay,
			ClientType: "web",
			UAFamily:   "chrome",
			OS:         "macOS",
			Resource:   "101",
			PlayMember: "101",
			UVMember:   "u1",
		},
		{
			Ts:         now,
			Method:     "GET",
			Path:       "/api/provide/vod",
			Action:     types.ActionPlay,
			Status:     200,
			LatencyMs:  40,
			ClientType: "tvbox",
			Resource:   "101",
			PlayMember: "101",
			UVMember:   "u2",
		},
	})

	rawBucket, err := rdb.HGetAll(db.Cxt, BucketKey(dayKey)).Result()
	if err != nil {
		t.Fatal(err)
	}
	series, totalPV := FoldBucketMap(now, now, rawBucket)
	if len(series) == 0 || totalPV != 2 {
		t.Fatalf("expected totalPV=2 in bucket hash, got len=%d totalPV=%d", len(series), totalPV)
	}

	stats, err := GetDataStats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.RedisKeyCount == 0 {
		t.Fatal("expected non-zero redis keys before cleanup")
	}

	res, err := ClearData(0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.DeletedRedisKeys == 0 {
		t.Fatal("expected deleted redis keys > 0")
	}
}

func TestFoldBucketMap_AppPlatformPVAndEstimateP95(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	prevRdb := db.Rdb
	db.Rdb = rdb
	t.Cleanup(func() { db.Rdb = prevRdb })

	now := time.Now().In(time.Local)
	dayKey := now.Format("20060102")
	WriteBatch([]*types.Event{
		{Ts: now, Method: "PAGE", Path: "/play", Page: "/play", Action: types.ActionPlay, ClientType: "android", Resource: "1", PlayMember: "1", UVMember: "a1"},
		{Ts: now, Method: "PAGE", Path: "/play", Page: "/play", Action: types.ActionPlay, ClientType: "harmony", Resource: "2", PlayMember: "2", UVMember: "h1"},
		{Ts: now, Method: "PAGE", Path: "/play", Page: "/play", Action: types.ActionPlay, ClientType: "ios", Resource: "3", PlayMember: "3", UVMember: "i1"},
	})

	rawBucket, err := rdb.HGetAll(db.Cxt, BucketKey(dayKey)).Result()
	if err != nil {
		t.Fatal(err)
	}
	series, totalPV := FoldBucketMap(now, now, rawBucket)
	if totalPV != 3 || len(series) == 0 {
		t.Fatalf("expected totalPV=3, got %d", totalPV)
	}
	last := series[len(series)-1]
	if last.AndroidPV != 1 || last.HarmonyPV != 1 || last.IosPV != 1 || last.AppPV != 3 {
		t.Fatalf("unexpected platform series point: %+v", last)
	}

	if got := EstimateP95(map[string]int64{"bInf": 1}); got != 2000 {
		t.Fatalf("expected EstimateP95(bInf)=2000, got %d", got)
	}

	actions, err := rdb.HGetAll(db.Cxt, ActionKey(dayKey)).Result()
	if err != nil {
		t.Fatal(err)
	}
	if actions[types.ActionPlay] != "3" || actions[types.ActionProvide] != "" {
		t.Fatalf("unexpected page action map: %+v", actions)
	}

	// 验证 TVBox 点播只计入 play 一次，不再双重叠加到 provide
	WriteBatch([]*types.Event{
		{Ts: now, Method: "GET", Path: "/api/provide/vod", Action: types.ActionPlay, Status: 200, ClientType: "tvbox", Resource: "9", PlayMember: "9", UVMember: "t1"},
	})
	actionsAfter, err := rdb.HGetAll(db.Cxt, ActionKey(dayKey)).Result()
	if err != nil {
		t.Fatal(err)
	}
	if actionsAfter[types.ActionPlay] != "4" || actionsAfter[types.ActionProvide] != "" {
		t.Fatalf("expected no double counting on provide action, got %+v", actionsAfter)
	}

	hasRedis, err := HasRedisData()
	if err != nil || !hasRedis {
		t.Fatalf("expected HasRedisData()=true, got %v err=%v", hasRedis, err)
	}
	if _, err := ClearData(0, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Set(db.Cxt, RolledDayMetaKey, now.Format("2006-01-02"), 0).Err(); err != nil {
		t.Fatal(err)
	}
	hasAfterWatermarkOnly, err := HasRedisData()
	if err != nil || hasAfterWatermarkOnly {
		t.Fatalf("expected HasRedisData()=false when only RolledDayMetaKey exists, got %v err=%v", hasAfterWatermarkOnly, err)
	}
}
