package banner

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"server/internal/film/catalog"
	"server/internal/film/shared"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/sourcecatalog"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"server/internal/film/snapshot"
)

func setupBannerRedisForTest(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("start miniredis: %v", err)
	}
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	origRdb := db.Rdb
	db.Rdb = client
	t.Cleanup(func() {
		db.Rdb = origRdb
		_ = client.Close()
		mr.Close()
	})
	return mr
}

func TestBuildSafeBooleanFTQuery(t *testing.T) {
	cases := []struct {
		in     string
		wantOK bool
	}{
		{in: "C", wantOK: false},
		{in: "C++", wantOK: false},
		{in: "IT", wantOK: false},
		{in: "The", wantOK: false},
		{in: "in on", wantOK: false},
		{in: "Spider-Man", wantOK: true},
		{in: "(500) Days", wantOK: true},
		{in: "流浪地球", wantOK: true},
	}
	for _, tc := range cases {
		q, ok := buildSafeBooleanFTQuery(tc.in)
		if ok != tc.wantOK {
			t.Fatalf("buildSafeBooleanFTQuery(%q) ok=%v (query=%q), want %v", tc.in, ok, q, tc.wantOK)
		}
	}
}

func TestSearchBannerFilmOptions_NonPrimaryStreamAndRankedCache(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	if err := gdb.AutoMigrate(&model.FilmNameFTS{}, &model.FilmNameFTSState{}); err != nil {
		t.Fatalf("migrate fts: %v", err)
	}
	if err := sourcecatalog.RefreshCollectSourceCatalog(); err != nil {
		t.Fatalf("refresh catalog: %v", err)
	}
	setupBannerRedisForTest(t)

	// Seed 25 films on non-primary src2
	for i := 1; i <= 25; i++ {
		mid := int64(200 + i)
		seedBannerFilm(t, gdb, mid, "src2", 10, fmt.Sprintf("跨站大剧第%02d部", i), int64(i*10))
		if i%2 == 0 {
			gdb.Create(&model.FilmSourcePlaylist{
				Mid: mid, SourceId: "src2", LineKind: model.LineKindPlay, GroupIndex: 1,
				GroupName: "备用线", EpisodeCount: 12, LastEpisode: "第12集",
			})
		}
	}
	// Backfill film_name_fts from seeded films so small-source & FTS path sees real index rows
	if _, err := catalog.BackfillFilmNameFTS(context.Background(), gdb, nil); err != nil {
		t.Fatalf("backfill fts: %v", err)
	}
	if !shared.IsFilmNameFTSBackfillReady(gdb) {
		t.Fatalf("expected backfill ready after BackfillFilmNameFTS")
	}

	// 1. Non-primary empty keyword streams mid DESC with cursor without COUNT(*)
	p1 := &dto.Page{Current: 1, PageSize: 10}
	page1, paging1, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "", 0, p1)
	if err != nil {
		t.Fatalf("stream page 1 failed: %v", err)
	}
	if paging1.Mode != "stream" || !paging1.HasMore || paging1.NextCursor == 0 || len(page1) != 10 {
		t.Fatalf("unexpected page1 paging/len: %+v len=%d", paging1, len(page1))
	}
	if page1[0].Mid != 225 || page1[9].Mid != 216 {
		t.Fatalf("expected descending mids 225..216, got %d..%d", page1[0].Mid, page1[9].Mid)
	}
	// Verify lineCount & episodeSummary populated
	if page1[1].Mid == 224 && (page1[1].LineCount != 2 || page1[1].EpisodeSummary != "第12集") {
		t.Fatalf("expected mid=224 lineCount=2 epSummary=第12集, got %+v", page1[1])
	}

	p2 := &dto.Page{Current: 2, PageSize: 10}
	page2, paging2, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "", paging1.NextCursor, p2)
	if err != nil {
		t.Fatalf("stream page 2 failed: %v", err)
	}
	if !paging2.HasMore || len(page2) != 10 || page2[0].Mid != 215 || page2[9].Mid != 206 {
		t.Fatalf("unexpected page2: paging=%+v first=%d last=%d", paging2, page2[0].Mid, page2[9].Mid)
	}

	p3 := &dto.Page{Current: 3, PageSize: 10}
	page3, paging3, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "", paging2.NextCursor, p3)
	if err != nil {
		t.Fatalf("stream page 3 failed: %v", err)
	}
	if paging3.HasMore || len(page3) != 5 || page3[0].Mid != 205 || page3[4].Mid != 201 {
		t.Fatalf("unexpected page3: paging=%+v len=%d", paging3, len(page3))
	}

	// 2. Single-character keyword matches in stream mode
	shortP := &dto.Page{Current: 1, PageSize: 10}
	shortList, shortPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "大", 0, shortP)
	if err != nil || shortPaging.Mode != "stream" || !shortPaging.HasMore || shortPaging.NextCursor != 216 || len(shortList) != 10 {
		t.Fatalf("expected 1-char non-primary stream matches: err=%v len=%d paging=%+v", err, len(shortList), shortPaging)
	}

	// 3. Infix keyword matches on small source also use stream mode
	kwP := &dto.Page{Current: 1, PageSize: 50}
	kwList, kwPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "大剧第1", 0, kwP)
	if err != nil {
		t.Fatalf("infix small-source search failed: %v", err)
	}
	if kwPaging.Mode != "stream" || kwPaging.PageSize != 50 || kwPaging.HasMore || kwPaging.Total != 0 || len(kwList) != 10 {
		t.Fatalf("unexpected small-source stream result: paging=%+v len=%d", kwPaging, len(kwList))
	}
	if kwList[0].Mid != 219 || kwList[9].Mid != 210 {
		t.Fatalf("expected descending mids 219..210, got %d..%d", kwList[0].Mid, kwList[9].Mid)
	}

	// 4. Redis cache hit and version invalidation on BumpSearchCacheVersion
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := SearchBannerFilmOptionsWithCursor(cancelCtx, "src2", "", 0, &dto.Page{Current: 1, PageSize: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context canceled error, got %v", err)
	}
	writeCrossSearchCachedMids("src2", "测试缓存", []int64{225, 224})
	cachedMids, ok := readCrossSearchCachedMids("src2", "测试缓存")
	if !ok || len(cachedMids) != 2 || cachedMids[0] != 225 {
		t.Fatalf("expected Redis []mid roundtrip, got ok=%v mids=%v", ok, cachedMids)
	}
	snapshot.BumpSearchCacheVersion()
	if _, stillCached := readCrossSearchCachedMids("src2", "测试缓存"); stillCached {
		t.Fatalf("expected BumpSearchCacheVersion to invalidate cross-search mids cache immediately")
	}

	// Verify singleflight cancel isolation helper behavior (detaches inner context)
	ch := crossSearchSF.DoChan("iso-key", func() (any, error) {
		time.Sleep(20 * time.Millisecond)
		return []int64{1, 2}, nil
	})
	reqACtx, reqACancel := context.WithCancel(context.Background())
	reqACancel()
	select {
	case <-reqACtx.Done():
	case <-ch:
		t.Fatalf("cancelled request should return immediately")
	}
	select {
	case res := <-ch:
		if res.Err != nil || len(res.Val.([]int64)) != 2 {
			t.Fatalf("concurrent waiter B should still receive valid result: %+v", res)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for singleflight result")
	}

	// 5. Large-source SQL cursor & Redis cache path (override thresholds)
	origCap, origWin, origLimit := crossSourceSmallCap, crossSourceStreamWindowSize, crossSourceRankedProbeLimit
	crossSourceSmallCap = 10
	crossSourceStreamWindowSize = 5
	t.Cleanup(func() {
		crossSourceSmallCap = origCap
		crossSourceStreamWindowSize = origWin
		crossSourceRankedProbeLimit = origLimit
	})

	// Redis cache hit serves sliced cursor pages on large source without DB scan
	writeCrossSearchCachedMids("src2", "大剧", []int64{225, 224, 223})
	c1, c1Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "大剧", 0, &dto.Page{Current: 1, PageSize: 2})
	if err != nil || len(c1) != 2 || !c1Paging.HasMore || c1Paging.NextCursor != 224 || c1[0].Mid != 225 {
		t.Fatalf("expected Redis cache slice page 1: err=%v len=%d paging=%+v", err, len(c1), c1Paging)
	}
	c2, c2Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "大剧", c1Paging.NextCursor, &dto.Page{Current: 2, PageSize: 2})
	if err != nil || len(c2) != 1 || c2Paging.HasMore || c2[0].Mid != 223 {
		t.Fatalf("expected Redis cache slice page 2: err=%v len=%d paging=%+v", err, len(c2), c2Paging)
	}

	// Sparse keyword at tail (mid=201) MUST be returned directly with hasMore=false
	sparseList, sparsePaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "第01部", 0, &dto.Page{Current: 1, PageSize: 5})
	if err != nil || len(sparseList) != 1 || sparseList[0].Mid != 201 || sparsePaging.HasMore || sparsePaging.NextCursor != 0 {
		t.Fatalf("expected sparse keyword mid=201 on page 1 without hasMore, got err=%v list=%+v paging=%+v", err, sparseList, sparsePaging)
	}

	// Non-existent keyword must return 0 items with hasMore=false (no fake load-more)
	missList, missPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "不存在的影片", 0, &dto.Page{Current: 1, PageSize: 5})
	if err != nil || len(missList) != 0 || missPaging.HasMore || missPaging.NextCursor != 0 {
		t.Fatalf("expected empty non-existent search without hasMore, got err=%v list=%+v paging=%+v", err, missList, missPaging)
	}

	// Newly ingested film matching previously missed keyword must be searchable right after BumpSearchCacheVersion
	seedBannerFilm(t, gdb, 299, "src2", 10, "不存在的影片新片", 999)
	if err := shared.UpsertFilmNameFTSTx(gdb, []model.FilmNameFTS{{Mid: 299, Name: "不存在的影片新片"}}); err != nil {
		t.Fatalf("upsert fts 299: %v", err)
	}
	snapshot.BumpSearchCacheVersion()
	afterIngestList, afterIngestPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "不存在的影片", 0, &dto.Page{Current: 1, PageSize: 5})
	if err != nil || len(afterIngestList) != 1 || afterIngestList[0].Mid != 299 || afterIngestPaging.HasMore {
		t.Fatalf("expected newly ingested mid=299 immediately after version bump, got err=%v list=%+v paging=%+v", err, afterIngestList, afterIngestPaging)
	}

	// FTS backfill not ready yet on large source must scan film_index and return tail match directly
	if err := shared.SaveFilmNameFTSBackfillState(gdb, 0, false); err != nil {
		t.Fatalf("reset fts backfill state: %v", err)
	}
	notReadyList, notReadyPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "第02部", 0, &dto.Page{Current: 1, PageSize: 5})
	if err != nil || len(notReadyList) != 1 || notReadyList[0].Mid != 202 || notReadyPaging.HasMore {
		t.Fatalf("expected tail match mid=202 when FTS not ready, got err=%v list=%+v paging=%+v", err, notReadyList, notReadyPaging)
	}

	// Large-source SQL cursor path must NEVER truncate across cursor pages (returns all 25 films)
	crossSourceRankedProbeLimit = 7
	s1, s1Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "跨站大剧", 0, &dto.Page{Current: 1, PageSize: 10})
	if err != nil || len(s1) != 10 || s1[0].Mid != 225 || s1[9].Mid != 216 || !s1Paging.HasMore || s1Paging.NextCursor != 216 {
		t.Fatalf("expected uncapped stream page 1 225..216, got err=%v list=%+v paging=%+v", err, s1, s1Paging)
	}
	s2, s2Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "跨站大剧", s1Paging.NextCursor, &dto.Page{Current: 2, PageSize: 10})
	if err != nil || len(s2) != 10 || s2[0].Mid != 215 || s2[9].Mid != 206 || !s2Paging.HasMore || s2Paging.NextCursor != 206 {
		t.Fatalf("expected uncapped stream page 2 215..206, got err=%v list=%+v paging=%+v", err, s2, s2Paging)
	}
	s3, s3Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "跨站大剧", s2Paging.NextCursor, &dto.Page{Current: 3, PageSize: 10})
	if err != nil || len(s3) != 5 || s3[0].Mid != 205 || s3[4].Mid != 201 || s3Paging.HasMore || s3Paging.NextCursor != 0 {
		t.Fatalf("expected uncapped stream page 3 205..201 with hasMore=false, got err=%v list=%+v paging=%+v", err, s3, s3Paging)
	}
}
