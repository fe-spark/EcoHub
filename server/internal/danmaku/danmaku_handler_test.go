package danmaku

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func TestDanmakuHandler_GetAndPost(t *testing.T) {
	gin.SetMode(gin.TestMode)

	_ = repobase.SaveSiteBasic(model.BasicConfig{
		Danmaku: model.DanmakuConfig{
			Enabled:   true,
			AutoSniff: false, // 禁用外网嗅探，避免单测走外网
		},
	})

	r := gin.New()
	r.GET("/api/film/danmaku", DanmakuHd.GetDanmaku)
	r.POST("/api/film/danmaku", DanmakuHd.PostDanmaku)

	// 1. 发送空内容应当报错
	wPost := httptest.NewRecorder()
	reqPost, _ := http.NewRequest(http.MethodPost, "/api/film/danmaku", bytes.NewBufferString(`{"mid":1,"text":""}`))
	reqPost.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wPost, reqPost)

	var errResp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	_ = json.Unmarshal(wPost.Body.Bytes(), &errResp)
	if errResp.Code == 0 {
		t.Fatalf("expected error for empty danmaku text, got code=0")
	}

	// 2. 获取空弹幕列表
	wGet := httptest.NewRecorder()
	reqGet, _ := http.NewRequest(http.MethodGet, "/api/film/danmaku?mid=1&episode=1", nil)
	r.ServeHTTP(wGet, reqGet)

	if wGet.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", wGet.Code)
	}

	var getResp struct {
		Code int                 `json:"code"`
		Data []model.DanmakuItem `json:"data"`
		Meta *danmakuMeta        `json:"meta"`
	}
	if err := json.Unmarshal(wGet.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if getResp.Code != 0 {
		t.Fatalf("code = %d, want 0", getResp.Code)
	}
	if getResp.Data == nil || getResp.Meta == nil || getResp.Meta.NetworkStatus != networkDisabled {
		t.Fatalf("want data array and meta.networkStatus=disabled, got %s", wGet.Body.String())
	}

	// 3. 测试集数智能识别解析
	if ep := parseEpisodeNumber("【qq】 庆余年第二季_05"); ep != 5 {
		t.Fatalf("parseEpisodeNumber want 5, got %d", ep)
	}
	if ep := parseEpisodeNumber("HD1080P第12话4K"); ep != 12 {
		t.Fatalf("parseEpisodeNumber want 12, got %d", ep)
	}
}

func TestDanmakuHandler_PostValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, payload := range []map[string]any{
		{"mid": 0, "time": 10, "text": "hello", "mode": 0},
		{"mid": 100, "time": -1, "text": "hello", "mode": 0},
		{"mid": 100, "time": 10, "text": "hello", "mode": 9},
		{"mid": 100, "time": 10, "text": "hello", "color": "javascript:1"},
	} {
		b, _ := json.Marshal(payload)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/film/danmaku", bytes.NewReader(b))
		c.Request.Header.Set("Content-Type", "application/json")
		DanmakuHd.PostDanmaku(c)
		var resp dto.Response
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v body=%s", err, w.Body.String())
		}
		if resp.Code != dto.FAILED {
			t.Fatalf("expected validation failure for %+v, got %+v", payload, resp)
		}
	}
}

func TestDanmakuHandler_CandidateChoiceAndMeta(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupDanmakuProxyDB(t, nil)
	if err := db.Mdb.AutoMigrate(&model.SiteConfigRecord{}, &model.FilmIndex{}, &model.DanmakuRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Mdb.Create(&model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 99},
		FilmIndexCategory: model.FilmIndexCategory{OriginalCategory: "电视剧", CName: "国产剧"},
		FilmIndexContent:  model.FilmIndexContent{Name: "神雕侠侣", Year: 2006},
	}).Error; err != nil {
		t.Fatal(err)
	}

	searchBody := `{"success":true,"animes":[
		{"animeId":101,"animeTitle":"神雕侠侣（1995）","episodes":[{"episodeId":1001,"episodeTitle":"第1集"},{"episodeId":1002,"episodeTitle":"第2集"}]},
		{"animeId":102,"animeTitle":"神雕侠侣（2006）","episodes":[{"episodeId":2001,"episodeTitle":"第1集"},{"episodeId":2002,"episodeTitle":"第2集"}]}
	]}`
	srv := newFakeDanmuAPI(t,
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(searchBody))
		},
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"count":1,"comments":[{"p":"2,1,16777215,u","m":"过儿"}]}`))
		},
	)
	if err := repobase.SaveSiteBasic(model.BasicConfig{
		Danmaku: sniffCfg(srv),
	}); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/api/film/danmaku", DanmakuHd.GetDanmaku)

	// 1. 无片库年份提示且不传选择时触发多同名候选，返回 empty + candidates
	w1 := httptest.NewRecorder()
	req1, _ := http.NewRequest(http.MethodGet, "/api/film/danmaku?mid=1&episode=2&title=%E7%A5%9E%E9%9B%95%E4%BE%A0%E4%BE%A3", nil)
	r.ServeHTTP(w1, req1)

	var resp1 struct {
		Code int                 `json:"code"`
		Data []model.DanmakuItem `json:"data"`
		Meta danmakuMeta         `json:"meta"`
	}
	if err := json.Unmarshal(w1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("decode resp1: %v", err)
	}
	if resp1.Meta.NetworkStatus != networkEmpty || !strings.Contains(resp1.Meta.NetworkReason, "多个同名候选") {
		t.Fatalf("expected ambiguity meta, got %+v", resp1.Meta)
	}
	if len(resp1.Meta.Candidates) != 2 || resp1.Meta.Candidates[0].AnimeID != 101 || resp1.Meta.Candidates[1].EpisodeID != 2002 {
		t.Fatalf("unexpected candidates: %+v", resp1.Meta.Candidates)
	}

	// 2. 传入用户选中的 animeId & animeTitle，正常加载弹幕且仍携带候选列表
	w2 := httptest.NewRecorder()
	req2, _ := http.NewRequest(http.MethodGet, "/api/film/danmaku?mid=1&episode=2&title=%E7%A5%9E%E9%9B%95%E4%BE%A0%E4%BE%A3&animeId=102&animeTitle=%E7%A5%9E%E9%9B%95%E4%BE%A0%E4%BE%A3%EF%BC%882006%EF%BC%89", nil)
	r.ServeHTTP(w2, req2)

	var resp2 struct {
		Code int                 `json:"code"`
		Data []model.DanmakuItem `json:"data"`
		Meta danmakuMeta         `json:"meta"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("decode resp2: %v", err)
	}
	if resp2.Meta.NetworkStatus != networkOK || resp2.Meta.MatchedAnime != "神雕侠侣（2006）" || resp2.Meta.MatchedAnimeID != 102 {
		t.Fatalf("expected ok matched meta, got %+v", resp2.Meta)
	}
	if len(resp2.Data) != 1 || resp2.Data[0].Text != "过儿" || len(resp2.Meta.Candidates) != 2 {
		t.Fatalf("unexpected data/candidates: data=%+v candidates=%+v", resp2.Data, resp2.Meta.Candidates)
	}

	// 3. mid=99 存在片库年份 2006，自动消歧命中 2006 版
	w3 := httptest.NewRecorder()
	req3, _ := http.NewRequest(http.MethodGet, "/api/film/danmaku?mid=99&episode=1&title=%E7%A5%9E%E9%9B%95%E4%BE%A0%E4%BE%A3", nil)
	r.ServeHTTP(w3, req3)

	var resp3 struct {
		Code int                 `json:"code"`
		Data []model.DanmakuItem `json:"data"`
		Meta danmakuMeta         `json:"meta"`
	}
	if err := json.Unmarshal(w3.Body.Bytes(), &resp3); err != nil {
		t.Fatalf("decode resp3: %v", err)
	}
	if resp3.Meta.NetworkStatus != networkOK || resp3.Meta.MatchedAnime != "神雕侠侣（2006）" {
		t.Fatalf("expected hint disambiguation ok, got %+v", resp3.Meta)
	}
}

func TestDanmakuHandler_Latest2000LocalVisible(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupDanmakuProxyDB(t, nil)
	if err := db.Mdb.AutoMigrate(&model.SiteConfigRecord{}, &model.DanmakuRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := repobase.SaveSiteBasic(model.BasicConfig{
		Danmaku: model.DanmakuConfig{Enabled: true, AutoSniff: false},
	}); err != nil {
		t.Fatal(err)
	}

	records := make([]model.DanmakuRecord, 0, 2005)
	for i := 0; i < 2005; i++ {
		tm := float64(10 + (i % 500))
		if i == 0 {
			tm = 1.0 // 最早插入、时间最靠前的旧弹幕
		}
		if i == 2004 {
			tm = 999.0 // 最新插入、时间较靠后的新弹幕
		}
		records = append(records, model.DanmakuRecord{
			Mid:     888,
			Episode: 1,
			Time:    tm,
			Text:    fmt.Sprintf("msg-%d", i),
			Color:   "#ffffff",
			Mode:    0,
		})
	}
	if err := db.Mdb.CreateInBatches(&records, 200).Error; err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/api/film/danmaku", DanmakuHd.GetDanmaku)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/film/danmaku?mid=888&episode=1", nil)
	r.ServeHTTP(w, req)

	var resp struct {
		Code int                 `json:"code"`
		Data []model.DanmakuItem `json:"data"`
		Meta danmakuMeta         `json:"meta"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	if resp.Code != 0 || len(resp.Data) != 2000 || resp.Meta.Local != 2000 {
		t.Fatalf("expected 2000 local danmakus, got len=%d local=%d code=%d", len(resp.Data), resp.Meta.Local, resp.Code)
	}
	var foundOldest, foundNewest bool
	for i, item := range resp.Data {
		if i > 0 && item.Time < resp.Data[i-1].Time {
			t.Fatalf("danmakus not sorted ascending at index %d: %v < %v", i, item.Time, resp.Data[i-1].Time)
		}
		if item.Text == "msg-0" {
			foundOldest = true
		}
		if item.Text == "msg-2004" {
			foundNewest = true
		}
	}
	if foundOldest {
		t.Fatalf("expected oldest record msg-0 to be evicted past 2000 limit")
	}
	if !foundNewest {
		t.Fatalf("expected newest record msg-2004 to be returned")
	}
}

func TestDanmakuHandler_RefreshBypassesEmptyCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupDanmakuProxyDB(t, nil)
	if err := db.Mdb.AutoMigrate(&model.SiteConfigRecord{}, &model.DanmakuRecord{}); err != nil {
		t.Fatal(err)
	}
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

	ready := false
	srv := newFakeDanmuAPI(t,
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fakeSearchHit))
		},
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			if !ready {
				_, _ = w.Write([]byte(`{"count":0,"comments":[]}`))
				return
			}
			_, _ = w.Write([]byte(`{"count":1,"comments":[{"p":"1,1,16777215,u","m":"刷新成功"}]}`))
		},
	)
	if err := repobase.SaveSiteBasic(model.BasicConfig{Danmaku: sniffCfg(srv)}); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/api/film/danmaku", DanmakuHd.GetDanmaku)

	doReq := func(rawURL string) (string, int, bool) {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, rawURL, nil)
		r.ServeHTTP(w, req)
		var resp struct {
			Code int                 `json:"code"`
			Data []model.DanmakuItem `json:"data"`
			Meta danmakuMeta         `json:"meta"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode %s: %v", rawURL, err)
		}
		return resp.Meta.NetworkStatus, len(resp.Data), resp.Meta.NetworkCached
	}

	if st, cnt, cached := doReq("/api/film/danmaku?mid=1&episode=1&title=%E6%B5%8B%E8%AF%95%E5%8A%A8%E7%94%BB"); st != networkEmpty || cnt != 0 || cached {
		t.Fatalf("first req got status=%s count=%d cached=%v", st, cnt, cached)
	}
	ready = true
	if st, cnt, cached := doReq("/api/film/danmaku?mid=1&episode=1&title=%E6%B5%8B%E8%AF%95%E5%8A%A8%E7%94%BB"); st != networkEmpty || cnt != 0 || !cached {
		t.Fatalf("cached req got status=%s count=%d cached=%v", st, cnt, cached)
	}
	if st, cnt, cached := doReq("/api/film/danmaku?mid=1&episode=1&title=%E6%B5%8B%E8%AF%95%E5%8A%A8%E7%94%BB&refresh=1"); st != networkOK || cnt != 1 || cached {
		t.Fatalf("refresh req got status=%s count=%d cached=%v", st, cnt, cached)
	}
}

func TestDanmakuHandler_TotalEpisodesFiltersCandidatesAndSeparatesCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupDanmakuProxyDB(t, nil)
	if err := db.Mdb.AutoMigrate(&model.SiteConfigRecord{}, &model.DanmakuRecord{}); err != nil {
		t.Fatal(err)
	}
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

	searchBody := `{"success":true,"animes":[
		{"animeId":10,"animeTitle":"初恋【电影】from qq","episodes":[{"episodeId":1001,"episodeTitle":"正片"}]},
		{"animeId":20,"animeTitle":"初恋【电视剧】from youku","episodes":[
			{"episodeId":2001,"episodeTitle":"第1集"},{"episodeId":2002,"episodeTitle":"第2集"},
			{"episodeId":2003,"episodeTitle":"第3集"},{"episodeId":2004,"episodeTitle":"第4集"},
			{"episodeId":2005,"episodeTitle":"第5集"},{"episodeId":2006,"episodeTitle":"第6集"}
		]}
	]}`
	srv := newFakeDanmuAPI(t,
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(searchBody))
		},
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"count":1,"comments":[{"p":"1,1,16777215,u","m":"弹幕"}]}`))
		},
	)
	if err := repobase.SaveSiteBasic(model.BasicConfig{Danmaku: sniffCfg(srv)}); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/api/film/danmaku", DanmakuHd.GetDanmaku)

	doReq := func(rawURL string) danmakuMeta {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, rawURL, nil)
		r.ServeHTTP(w, req)
		var resp struct {
			Meta danmakuMeta `json:"meta"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode %s: %v", rawURL, err)
		}
		return resp.Meta
	}

	movieMeta := doReq("/api/film/danmaku?mid=0&episode=1&totalEpisodes=1&title=%E5%88%9D%E6%81%8B")
	if movieMeta.NetworkStatus != networkOK || movieMeta.MatchedAnimeID != 10 || len(movieMeta.Candidates) != 1 {
		t.Fatalf("movie request mismatch: %+v", movieMeta)
	}

	seriesMeta := doReq("/api/film/danmaku?mid=0&episode=1&totalEpisodes=6&title=%E5%88%9D%E6%81%8B")
	if seriesMeta.NetworkStatus != networkOK || seriesMeta.MatchedAnimeID != 20 || len(seriesMeta.Candidates) != 1 || seriesMeta.Candidates[0].AnimeID != 20 {
		t.Fatalf("series request should not hit movie cache and should filter out movie candidate: %+v", seriesMeta)
	}
}
