package danmaku

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"server/internal/infra/db"
	"server/internal/model"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestFetchSniffedDanmaku_FallbackMirror(t *testing.T) {
	setupDanmakuProxyDB(t, nil)
	searchBody := `{"success":true,"animes":[
		{"animeId":101,"animeTitle":"庆余年第二季(2024)【电视剧】from qq","episodes":[{"episodeId":1001,"episodeTitle":"第1集"}]},
		{"animeId":102,"animeTitle":"庆余年第二季(2024)【电视剧】from youku","episodes":[{"episodeId":2001,"episodeTitle":"第1集"}]}
	]}`
	mode := "empty_then_ok"
	mux := http.NewServeMux()
	mux.HandleFunc("/secret-token/api/v2/search/episodes", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(searchBody))
	})
	mux.HandleFunc("/secret-token/api/v2/comment/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		isPrimary := strings.HasSuffix(r.URL.Path, "/1001")
		switch mode {
		case "empty_then_ok":
			if isPrimary {
				_, _ = w.Write([]byte(`{"count":0,"comments":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"count":1,"comments":[{"p":"2,1,16777215,u","m":"范闲来了"}]}`))
		case "error_then_ok":
			if isPrimary {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"count":1,"comments":[{"p":"2,1,16777215,u","m":"备源成功"}]}`))
		case "error_then_empty":
			if isPrimary {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"count":0,"comments":[]}`))
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	res := fetchSniffedDanmaku(sniffCfg(srv), "庆余年2", 1, false)
	if res.Status != networkOK || len(res.Items) != 1 || res.Items[0].Text != "范闲来了" {
		t.Fatalf("expected mirror fallback ok, got %+v", res)
	}
	if res.AnimeID != 102 || !strings.Contains(res.AnimeTitle, "from youku") {
		t.Fatalf("expected matched anime updated to youku mirror, got id=%d title=%q", res.AnimeID, res.AnimeTitle)
	}

	// 主源 502 报错时可降级到备源并成功
	mode = "error_then_ok"
	resErrFallback := fetchSniffedDanmaku(sniffCfg(srv), "庆余年2", 1, false)
	if resErrFallback.Status != networkOK || len(resErrFallback.Items) != 1 || resErrFallback.Items[0].Text != "备源成功" {
		t.Fatalf("expected error_then_ok fallback success, got %+v", resErrFallback)
	}

	// 主源 502 且备源为空时不得掩盖为 networkEmpty
	mode = "error_then_empty"
	resErrMasked := fetchSniffedDanmaku(sniffCfg(srv), "庆余年2", 1, false)
	if resErrMasked.Status != networkError || !strings.Contains(resErrMasked.Reason, "502") {
		t.Fatalf("expected error preserved when primary failed and secondary empty, got %+v", resErrMasked)
	}
}

func TestFetchSniffedDanmaku_TimeoutStopsFallbackAndCanceledCtx(t *testing.T) {
	setupDanmakuProxyDB(t, nil)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)

	// 测试超时错误直接中止降级循环
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	match := dandanMatch{
		EpisodeID: 1001,
		Fallbacks: []dandanEpisodeTarget{{EpisodeID: 2001}},
	}
	_, _, err := fetchCommentsWithFallback(ctx, sniffCfg(srv), srv.URL, match)
	if !isDanmakuTimeoutError(err) || calls.Load() != 0 {
		t.Fatalf("expected immediate timeout stop with 0 HTTP calls, got err=%v calls=%d", err, calls.Load())
	}

	// 测试真实请求触发上下文超时后立即中止降级循环，不再继续请求第二个镜像
	var slowCalls atomic.Int32
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slowCalls.Add(1)
		time.Sleep(80 * time.Millisecond)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(slowSrv.Close)

	slowCtx, slowCancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer slowCancel()
	_, _, slowErr := fetchCommentsWithFallback(slowCtx, sniffCfg(slowSrv), slowSrv.URL, match)
	if !isDanmakuTimeoutError(slowErr) || slowCalls.Load() != 1 {
		t.Fatalf("expected timeout on 1st mirror to stop fallback, got err=%v slowCalls=%d", slowErr, slowCalls.Load())
	}

	// 外部请求已取消时不抢占信号量
	canceledCtx, cancelReq := context.WithCancel(context.Background())
	cancelReq()
	res := fetchSniffedDanmakuWithOptions(sniffCfg(srv), "庆余年2", 1, danmakuSniffOptions{Ctx: canceledCtx})
	if res.Status != networkError || calls.Load() != 0 {
		t.Fatalf("expected canceled request aborted early, got res=%+v calls=%d", res, calls.Load())
	}
}

func TestWriteSniffCache_SetNXDoesNotOverwritePositive(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)
	origRdb := db.Rdb
	db.Rdb = redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = db.Rdb.Close()
		db.Rdb = origRdb
	})

	const key = "test:danmaku:setnx"
	writeSniffCache(true, key, cachedSniffPayload{
		Status: networkOK,
		Items:  []model.DanmakuItem{{Text: "正缓存", Time: 1}},
	}, time.Minute, false)
	writeSniffCache(true, key, cachedSniffPayload{
		Status: networkEmpty,
		Reason: "匹配到了这部片，但这一集没有弹幕",
	}, episodeEmptyCacheTTL, true)

	raw, err := db.Rdb.Get(db.Cxt, key).Result()
	if err != nil {
		t.Fatal(err)
	}
	var got cachedSniffPayload
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != networkOK || len(got.Items) != 1 || got.Items[0].Text != "正缓存" {
		t.Fatalf("SetNX empty overwrote positive cache: %+v", got)
	}
}

func TestFetchSniffedDanmaku_RefreshBypassesCacheAndShortEmptyTTL(t *testing.T) {
	setupDanmakuProxyDB(t, nil)
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mr.Close)

	origRdb := db.Rdb
	db.Rdb = redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = db.Rdb.Close()
		db.Rdb = origRdb
	})

	searchCalls := 0
	returnComments := false
	epID := "101"
	mux := http.NewServeMux()
	mux.HandleFunc("/secret-token/api/v2/search/episodes", func(w http.ResponseWriter, r *http.Request) {
		searchCalls++
		w.Header().Set("Content-Type", "application/json")
		title := r.URL.Query().Get("anime")
		if title == "" {
			title = "测试动画"
		}
		b, _ := json.Marshal(title)
		_, _ = w.Write([]byte(`{"success":true,"animes":[{"animeId":1,"animeTitle":` + string(b) + `,"episodes":[{"episodeId":` + epID + `,"episodeTitle":"第1话"}]}]}`))
	})
	mux.HandleFunc("/secret-token/api/v2/comment/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !returnComments || !strings.HasSuffix(r.URL.Path, "/"+epID) {
			_, _ = w.Write([]byte(`{"count":0,"comments":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"count":1,"comments":[{"p":"1.5,1,16777215,u","m":"恢复弹幕"}]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cfg := sniffCfg(srv)
	res1 := fetchSniffedDanmakuWithOptions(cfg, "测试动画", 1, danmakuSniffOptions{UseCache: true})
	if res1.Status != networkEmpty || res1.Cached {
		t.Fatalf("res1 = %+v, want empty uncached", res1)
	}

	// 未传 Refresh 时命中短时负缓存
	returnComments = true
	epID = "202"
	res2 := fetchSniffedDanmakuWithOptions(cfg, "测试动画", 1, danmakuSniffOptions{UseCache: true})
	if res2.Status != networkEmpty || !res2.Cached {
		t.Fatalf("res2 = %+v, want empty cached", res2)
	}

	// Refresh=true 跳过结果缓存和搜索缓存（拿到新的 episodeId=202）并回写正缓存
	res3 := fetchSniffedDanmakuWithOptions(cfg, "测试动画", 1, danmakuSniffOptions{UseCache: true, Refresh: true})
	if res3.Status != networkOK || res3.Cached || len(res3.Items) != 1 || searchCalls != 2 {
		t.Fatalf("res3 = %+v searchCalls=%d, want ok uncached with fresh search", res3, searchCalls)
	}

	res4 := fetchSniffedDanmakuWithOptions(cfg, "测试动画", 1, danmakuSniffOptions{UseCache: true})
	if res4.Status != networkOK || !res4.Cached || len(res4.Items) != 1 {
		t.Fatalf("res4 = %+v, want ok cached after refresh", res4)
	}

	// 验证空集负缓存 TTL 为短窗口（30s），快进后自动失效
	returnComments = false
	res5 := fetchSniffedDanmakuWithOptions(cfg, "空集过期测试", 1, danmakuSniffOptions{UseCache: true})
	if res5.Status != networkEmpty {
		t.Fatalf("res5 = %+v, want empty", res5)
	}
	mr.FastForward(episodeEmptyCacheTTL + time.Second)
	returnComments = true
	res6 := fetchSniffedDanmakuWithOptions(cfg, "空集过期测试", 1, danmakuSniffOptions{UseCache: true})
	if res6.Status != networkOK || res6.Cached {
		t.Fatalf("res6 = %+v, want empty cache expired after %v", res6, episodeEmptyCacheTTL)
	}
}

func TestSelectDandanplayEpisode_SingleSeasonOneFallback(t *testing.T) {
	ep1Candidates := []dandanAnime{
		{AnimeID: 4874577, AnimeTitle: "仙逆 第一季(2023)【国漫】from tencent", Episodes: []dandanEpisode{ep(182414, "【qq】 仙逆 第1话 离乡"), ep(182583, "【qq】 仙逆 第170话")}},
		{AnimeID: 245754, AnimeTitle: "仙逆(2023)【动漫】from 360", Episodes: []dandanEpisode{ep(182254, "【qq】 第1集")}},
	}
	// 第1集：无季号源存在该集时仍优先主匹配，同时将唯一第一季放入备用降级队列
	gotEp1, reason1 := selectDandanplayEpisodeWithHint("仙逆", 1, ep1Candidates, sniffQueryHint{Year: 2023, Category: "动漫"})
	if reason1 != "" || gotEp1.AnimeID != 245754 || len(gotEp1.Fallbacks) != 1 || gotEp1.Fallbacks[0].AnimeID != 4874577 {
		t.Fatalf("unexpected ep1 match: %+v reason=%q", gotEp1, reason1)
	}

	// 第170集：无季号源缺集且不存在第2季时，自动兜底到唯一第一季候选
	gotEp170, reason170 := selectDandanplayEpisodeWithHint("仙逆", 170, ep1Candidates, sniffQueryHint{Year: 2023, Category: "动漫"})
	if reason170 != "" || gotEp170.AnimeID != 4874577 || gotEp170.EpisodeID != 182583 {
		t.Fatalf("expected season-1 fallback for ep170, got %+v reason=%q", gotEp170, reason170)
	}

	// 仅存在第一季且无第2季时，无季号查询直接命中第一季
	onlySeason1 := []dandanAnime{
		{AnimeID: 4874577, AnimeTitle: "仙逆 第一季(2023)【国漫】from tencent", Episodes: []dandanEpisode{ep(182583, "【qq】 仙逆 第170话")}},
	}
	gotSoleS1, reasonSole := selectDandanplayEpisodeWithHint("仙逆", 170, onlySeason1, sniffQueryHint{Year: 2023, Category: "动漫"})
	if reasonSole != "" || gotSoleS1.AnimeID != 4874577 || gotSoleS1.EpisodeID != 182583 {
		t.Fatalf("expected sole season-1 match, got %+v reason=%q", gotSoleS1, reasonSole)
	}

	// 一旦候选中存在第2季及以上续作，严禁把无季号源缺集兜底到第一季
	multiSeason := []dandanAnime{
		{AnimeID: 1, AnimeTitle: "神探狄仁杰(2004)", Episodes: []dandanEpisode{ep(11, "第1集")}},
		{AnimeID: 2, AnimeTitle: "神探狄仁杰第一部(2004)", Episodes: []dandanEpisode{ep(21, "第1集"), ep(22, "第2集")}},
		{AnimeID: 3, AnimeTitle: "神探狄仁杰第二部(2006)", Episodes: []dandanEpisode{ep(31, "第1集")}},
	}
	gotMulti, reasonMulti := selectDandanplayEpisodeWithHint("神探狄仁杰", 2, multiSeason, sniffQueryHint{})
	if gotMulti.EpisodeID != 0 || !strings.Contains(reasonMulti, "未找到第2集") {
		t.Fatalf("multi-season work must not fallback to season 1, got %+v reason=%q", gotMulti, reasonMulti)
	}
}

func TestDanmakuTimeouts(t *testing.T) {
	custom := model.DanmakuConfig{ApiURL: "https://danmu.example.com/token"}
	official := model.DanmakuConfig{}
	if danmakuSearchTimeout(custom) <= danmakuSearchTimeout(official) {
		t.Fatalf("custom search timeout should exceed official")
	}
	if danmakuCommentTimeout(custom) <= danmakuCommentTimeout(official) {
		t.Fatalf("custom comment timeout should exceed official")
	}
}
