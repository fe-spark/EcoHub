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

	// 3. Infix keyword matches on small source also use stream mode and pageSize clamp <= 20
	kwP := &dto.Page{Current: 1, PageSize: 50}
	kwList, kwPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "大剧第1", 0, kwP)
	if err != nil {
		t.Fatalf("infix small-source search failed: %v", err)
	}
	if kwPaging.Mode != "stream" || kwPaging.PageSize != 20 || kwPaging.HasMore || kwPaging.Total != 0 || len(kwList) != 10 {
		t.Fatalf("unexpected small-source stream result: paging=%+v len=%d", kwPaging, len(kwList))
	}
	if kwList[0].Mid != 219 || kwList[9].Mid != 210 {
		t.Fatalf("expected descending mids 219..210, got %d..%d", kwList[0].Mid, kwList[9].Mid)
	}

	// 4. Redis cache hit and no cache poison on cancelled context
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := SearchBannerFilmOptionsWithCursor(cancelCtx, "src2", "", 0, &dto.Page{Current: 1, PageSize: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context canceled error, got %v", err)
	}
	// Redis roundtrip stores descending []mid
	writeCrossSearchCachedMids("src2", "测试缓存", []int64{225, 224})
	cachedMids, ok := readCrossSearchCachedMids("src2", "测试缓存")
	if !ok || len(cachedMids) != 2 || cachedMids[0] != 225 {
		t.Fatalf("expected Redis stream []mid roundtrip, got ok=%v mids=%v", ok, cachedMids)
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

	// 5. Large-source windowed scan & Redis cache hit path (override thresholds)
	origCap, origWin, origMaxWin := crossSourceSmallCap, crossSourceStreamWindowSize, crossSourceStreamMaxWindows
	crossSourceSmallCap = 10
	crossSourceStreamWindowSize = 5
	crossSourceStreamMaxWindows = 2
	t.Cleanup(func() {
		crossSourceSmallCap = origCap
		crossSourceStreamWindowSize = origWin
		crossSourceStreamMaxWindows = origMaxWin
	})

	// Redis cache hit serves sliced cursor pages on large source without DB scan
	writeCrossSearchCachedMids("src2", "大剧", []int64{225, 224, 223})
	c1, c1Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "大剧", 0, &dto.Page{Current: 1, PageSize: 2})
	if err != nil || len(c1) != 2 || !c1Paging.HasMore || c1Paging.NextCursor != 224 || c1[0].Mid != 225 {
		t.Fatalf("expected Redis cache slice page 1: err=%v len=%d paging=%+v", err, len(c1), c1Paging)
	}

	// Windowed scan with sparse keyword where first 2 windows (10 rows) have 0 hits should keep hasMore=true & advance cursor
	sparseList, sparsePaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "第01部", 0, &dto.Page{Current: 1, PageSize: 5})
	if err != nil {
		t.Fatalf("large-source sparse window search failed: %v", err)
	}
	if len(sparseList) != 0 || !sparsePaging.HasMore || sparsePaging.NextCursor <= 0 {
		t.Fatalf("expected hasMore=true with advanced cursor after empty scan window, got len=%d paging=%+v", len(sparseList), sparsePaging)
	}
	// Continuing from nextCursor reaches mid=201
	sparseList2, sparsePaging2, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "第01部", sparsePaging.NextCursor, &dto.Page{Current: 2, PageSize: 5})
	if err != nil {
		t.Fatalf("large-source sparse window page 2 failed: %v", err)
	}
	if len(sparseList2) != 0 || !sparsePaging2.HasMore {
		t.Fatalf("expected page 2 to continue scanning toward 201, got len=%d paging=%+v", len(sparseList2), sparsePaging2)
	}
	sparseList3, sparsePaging3, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "第01部", sparsePaging2.NextCursor, &dto.Page{Current: 3, PageSize: 5})
	if err != nil || len(sparseList3) != 1 || sparseList3[0].Mid != 201 || sparsePaging3.HasMore {
		t.Fatalf("expected page 3 to find mid=201 and reach end, got err=%v list=%+v paging=%+v", err, sparseList3, sparsePaging3)
	}

	// Sparse hit in window 1 (mid=225) followed by empty window 2 (down to 216) must advance nextCursor to scanCursor=216 instead of rewinding to 225
	headHit, headPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src2", "第25部", 0, &dto.Page{Current: 1, PageSize: 5})
	if err != nil {
		t.Fatalf("head-hit sparse window search failed: %v", err)
	}
	if len(headHit) != 1 || headHit[0].Mid != 225 || !headPaging.HasMore || headPaging.NextCursor != 216 {
		t.Fatalf("expected head hit mid=225 with nextCursor=216 (scanCursor), got len=%d paging=%+v", len(headHit), headPaging)
	}
}

func TestFinalizeStreamWindowPage_AdvancesScanCursorWhenUntruncated(t *testing.T) {
	page := &dto.Page{Current: 1, PageSize: 5}

	// Case 1: untruncated and not exhausted -> must advance to scanCursor, not last hit
	mids, paging := finalizeStreamWindowPage([]int64{999}, false, 900, page)
	if len(mids) != 1 || mids[0] != 999 || !paging.HasMore || paging.NextCursor != 900 {
		t.Fatalf("expected nextCursor=900, got mids=%v paging=%+v", mids, paging)
	}

	// Case 2: truncated (> pageSize) -> must use last returned mid to avoid skipping remaining collected hits
	mids, paging = finalizeStreamWindowPage([]int64{999, 998, 997, 996, 995, 994}, false, 900, page)
	if len(mids) != 5 || mids[4] != 995 || !paging.HasMore || paging.NextCursor != 995 {
		t.Fatalf("expected truncated nextCursor=995, got mids=%v paging=%+v", mids, paging)
	}

	// Case 3: exhausted and untruncated -> hasMore=false, nextCursor=0
	mids, paging = finalizeStreamWindowPage([]int64{999}, true, 900, page)
	if len(mids) != 1 || paging.HasMore || paging.NextCursor != 0 {
		t.Fatalf("expected exhausted end, got mids=%v paging=%+v", mids, paging)
	}
}
