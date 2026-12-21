package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"server/internal/mediaproxy"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"server/internal/config"
	filmsnapshot "server/internal/film/snapshot"
	"server/internal/infra/db"
	"server/internal/middleware"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/sourcecatalog"
	"server/internal/taxonomy"
	"server/internal/testutil"
)

func setupProvideRedisNilTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := gdb.AutoMigrate(model.AllModels...); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prev := db.Mdb
	db.Mdb = gdb
	t.Cleanup(func() { db.Mdb = prev })
	return gdb
}

func TestNormalizeMediaURL(t *testing.T) {
	mediaproxy.UpdateMediaProxyMemoryCache(model.MediaProxyConfig{Enabled: false})
	defer mediaproxy.InvalidateMediaProxyMemoryCache()

	tests := []struct {
		name    string
		raw     string
		baseURL string
		want    string
	}{
		{
			name:    "empty raw",
			raw:     "",
			baseURL: "https://example.com",
			want:    "",
		},
		{
			name:    "empty baseURL",
			raw:     "/path/to/pic.jpg",
			baseURL: "",
			want:    "/path/to/pic.jpg",
		},
		{
			name:    "absolute http url",
			raw:     "http://img.test.com/pic.jpg",
			baseURL: "https://example.com",
			want:    "http://img.test.com/pic.jpg",
		},
		{
			name:    "absolute https url",
			raw:     "https://img.test.com/pic.jpg",
			baseURL: "https://example.com",
			want:    "https://img.test.com/pic.jpg",
		},
		{
			name:    "protocol-relative url with https base",
			raw:     "//img.doubanio.com/view/photo/p123.jpg",
			baseURL: "https://example.com",
			want:    "https://img.doubanio.com/view/photo/p123.jpg",
		},
		{
			name:    "protocol-relative url with http base",
			raw:     "//img.doubanio.com/view/photo/p123.jpg",
			baseURL: "http://example.com",
			want:    "http://img.doubanio.com/view/photo/p123.jpg",
		},
		{
			name:    "root-relative url",
			raw:     "/api/upload/pic/poster/abc.jpg",
			baseURL: "https://example.com",
			want:    "https://example.com/api/upload/pic/poster/abc.jpg",
		},
		{
			name:    "relative url without leading slash",
			raw:     "api/upload/pic/poster/abc.jpg",
			baseURL: "https://example.com",
			want:    "https://example.com/api/upload/pic/poster/abc.jpg",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeMediaURL(tt.raw, tt.baseURL)
			if got != tt.want {
				t.Errorf("normalizeMediaURL(%q, %q) = %q, want %q", tt.raw, tt.baseURL, got, tt.want)
			}
		})
	}

	t.Run("media proxy enabled wraps external urls", func(t *testing.T) {
		mediaproxy.UpdateMediaProxyMemoryCache(model.MediaProxyConfig{Enabled: true})
		got := normalizeMediaURL("https://img.test.com/pic.jpg", "https://example.com")
		if !strings.HasPrefix(got, "https://i") || !strings.Contains(got, ".wp.com/img.test.com/pic.jpg") {
			t.Errorf("expected proxied url, got %q", got)
		}
	})
}

func TestHandleProvideConfig_RedisNilSafety(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 需要可用的库；原先靠别的用例泄漏的 db.Mdb 才能通过。
	setupProvideRedisNilTestDB(t)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/config", nil)
	c.Request.Host = "127.0.0.1:8080"

	ProvideHd.HandleProvideConfig(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", w.Code)
	}

	var res map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if _, ok := res["sites"]; !ok {
		t.Fatalf("expected sites in response")
	}
}

func setupProvideTestDB(t *testing.T) (*gorm.DB, *miniredis.Miniredis) {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared&_busy_timeout=10000", t.Name(), time.Now().UnixNano())
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}

	if err := gdb.AutoMigrate(model.AllModels...); err != nil {
		t.Fatalf("migrate models: %v", err)
	}

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("run miniredis: %v", err)
	}

	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})

	origMdb := db.Mdb
	origRdb := db.Rdb
	db.Mdb = gdb
	db.Rdb = client
	filmsnapshot.ClearActiveFilmReadModel()

	t.Cleanup(func() {
		filmsnapshot.WaitActiveFilmSearchIndexBuilt()
		_ = client.Close()
		mr.Close()
		db.Mdb = origMdb
		db.Rdb = origRdb
		filmsnapshot.ClearActiveFilmReadModel()
	})

	return gdb, mr
}

func TestHandleProvide_FullPipeline(t *testing.T) {
	gdb, mr := setupProvideTestDB(t)
	const version = "v_tvbox_pipeline"

	// 1. 初始化分类数据
	catRoot := model.Category{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1, StableKey: "movie"}
	catSub := model.Category{Id: 10, Pid: 1, Name: "科幻片", Show: true, Sort: 1, StableKey: "scifi"}
	if err := gdb.Create(&catRoot).Error; err != nil {
		t.Fatalf("create catRoot: %v", err)
	}
	if err := gdb.Create(&catSub).Error; err != nil {
		t.Fatalf("create catSub: %v", err)
	}

	if err := gdb.Create(&model.FilmSource{
		Id:    "src_default",
		Name:  "默认主源",
		State: true,
		Sort:  0,
	}).Error; err != nil {
		t.Fatalf("create default film source: %v", err)
	}

	// 2. 初始化影片快照与详情
	// 影片 201: 两集，相对路径海报
	snap201 := model.FilmListSnapshot{
		SnapshotVersion: version,
		Mid:             201,
		SourceId:        "src_default",
		Name:            "流浪地球",
		Pid:             1,
		Cid:             10,
		CategoryKey:     "source:src_default:1",
		RootCategoryKey: "source:src_default:1",
		Hits:            500,
		Year:            2021,
		Area:            "中国大陆",
		Language:        "汉语普通话",
		Remarks:         "HD中字",
		Picture:         "/upload/pic/201.jpg",
		UpdateStamp:     time.Now().Unix(),
	}
	if err := filmsnapshot.WriteLiveFilmsFromSnapshots([]model.FilmListSnapshot{snap201}); err != nil {
		t.Fatalf("create snap201: %v", err)
	}
	detail201 := model.MovieDetail{
		Id:       201,
		Name:     "流浪地球",
		Picture:  "/upload/pic/201.jpg",
		PlayFrom: []string{"默认主源"},
		PlayList: [][]model.MovieUrlInfo{
			{
				{Episode: "01", Link: "http://video/201_01.m3u8"},
				{Episode: "02", Link: "http://video/201_02.m3u8"},
			},
		},
		MovieDescriptor: model.MovieDescriptor{
			Year:     "2021",
			Area:     "中国大陆",
			Language: "汉语普通话",
			Remarks:  "HD中字",
		},
	}
	rawUrls201, _ := json.Marshal(detail201.PlayList[0])
	if err := gdb.Model(&model.FilmIndex{}).Where("mid = ?", 201).Update("content", "流浪地球内容简介").Error; err != nil {
		t.Fatalf("update film index 201: %v", err)
	}
	if err := gdb.Create(&model.FilmSourcePlaylist{
		Mid:          201,
		SourceId:     "src_default",
		LineKind:     "play",
		GroupIndex:   0,
		GroupName:    "默认主源",
		EpisodeCount: len(detail201.PlayList[0]),
		Content:      string(rawUrls201),
	}).Error; err != nil {
		t.Fatalf("create playlist 201: %v", err)
	}

	// 影片 202: 绝对路径海报
	snap202 := model.FilmListSnapshot{
		SnapshotVersion: version,
		Mid:             202,
		SourceId:        "src_default",
		Name:            "星际穿越",
		Pid:             1,
		Cid:             10,
		CategoryKey:     "source:src_default:1",
		RootCategoryKey: "source:src_default:1",
		Hits:            800,
		Year:            2014,
		Area:            "美国",
		Language:        "英语",
		Remarks:         "超清",
		Picture:         "https://img.test.com/202.jpg",
		UpdateStamp:     time.Now().Unix(),
	}
	if err := filmsnapshot.WriteLiveFilmsFromSnapshots([]model.FilmListSnapshot{snap202}); err != nil {
		t.Fatalf("create snap202: %v", err)
	}
	detail202 := model.MovieDetail{
		Id:       202,
		Name:     "星际穿越",
		Picture:  "https://img.test.com/202.jpg",
		PlayFrom: []string{"默认主源"},
		PlayList: [][]model.MovieUrlInfo{
			{
				{Episode: "HD", Link: "http://video/202_hd.m3u8"},
			},
		},
		MovieDescriptor: model.MovieDescriptor{
			Year:     "2014",
			Area:     "美国",
			Language: "英语",
			Remarks:  "超清",
		},
	}
	rawUrls202, _ := json.Marshal(detail202.PlayList[0])
	if err := gdb.Model(&model.FilmIndex{}).Where("mid = ?", 202).Update("content", "星际穿越内容简介").Error; err != nil {
		t.Fatalf("update film index 202: %v", err)
	}
	if err := gdb.Create(&model.FilmSourcePlaylist{
		Mid:          202,
		SourceId:     "src_default",
		LineKind:     "play",
		GroupIndex:   0,
		GroupName:    "默认主源",
		EpisodeCount: len(detail202.PlayList[0]),
		Content:      string(rawUrls202),
	}).Error; err != nil {
		t.Fatalf("create playlist 202: %v", err)
	}

	_ = filmsnapshot.SetActiveSnapshotVersion(version)
	_ = filmsnapshot.LoadActiveFilmReadModel(version)
	filmsnapshot.WaitActiveFilmSearchIndexBuilt()

	gin.SetMode(gin.TestMode)

	// A. 验证 GET /api/provide/config
	t.Run("ProvideConfig", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/config", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvideConfig(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		sites, ok := res["sites"].([]any)
		if !ok || len(sites) == 0 {
			t.Fatalf("expected non-empty sites")
		}
		firstSite := sites[0].(map[string]any)
		if firstSite["key"] != "source_src_default" {
			t.Fatalf("expected primary site key, got %v", firstSite["key"])
		}
		api, _ := firstSite["api"].(string)
		if !strings.Contains(api, "/api/provide/vod") || strings.Contains(api, "source=") {
			t.Fatalf("primary api = %v", api)
		}
		for _, item := range sites {
			name, _ := item.(map[string]any)["name"].(string)
			if strings.Contains(name, "全量") {
				t.Fatalf("不应再有全量站点: %v", name)
			}
		}
	})

	// A1. 验证 GET /api/provide/tvbox (别名)
	t.Run("ProvideTVBoxAlias", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/tvbox", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvideConfig(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
	})

	// A2. 验证 GET /api/provide/app (原生客户端软件源配置)
	t.Run("ProvideAppConfig", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/app", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvideApp(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res["code"] != float64(1) {
			t.Fatalf("expected code 1, got %v", res["code"])
		}
		data, ok := res["data"].(map[string]any)
		if !ok {
			t.Fatalf("expected data object, got %v", res["data"])
		}
		if data["api_base"] != "http://127.0.0.1:8080/api" {
			t.Fatalf("expected api_base http://127.0.0.1:8080/api, got %v", data["api_base"])
		}
	})

	// B. 验证 GET /api/provide/vod?ac=list
	t.Run("ProvideVodList", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=list&t=1", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvide(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res struct {
			Code    int               `json:"code"`
			Msg     string            `json:"msg"`
			Page    int               `json:"page"`
			Total   int               `json:"total"`
			List    []model.FilmList  `json:"list"`
			Class   []model.FilmClass `json:"class"`
			Filters map[string]any    `json:"filters"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res.Code != 1 {
			t.Fatalf("expected code=1, got %d", res.Code)
		}
		if len(res.List) != 2 {
			t.Fatalf("expected 2 items in list, got %d", len(res.List))
		}
		// 校验海报 URL 是否补全了 baseURL
		foundNormalizedPic := false
		for _, item := range res.List {
			if item.VodID == 201 && strings.HasPrefix(item.VodPic, "http://127.0.0.1:8080/upload/pic/201.jpg") {
				foundNormalizedPic = true
			}
		}
		if !foundNormalizedPic {
			t.Fatalf("expected vod_pic to be normalized with base URL, got: %+v", res.List)
		}
	})

	// C. 验证 GET /api/provide/vod?ac=detail&ids=201,202 (带 ids 详情批量拉取)
	t.Run("ProvideVodDetailWithIds", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&ids=201,202", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvide(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res struct {
			Code    int                `json:"code"`
			Msg     string             `json:"msg"`
			Total   int                `json:"total"`
			List    []model.FilmDetail `json:"list"`
			Class   any                `json:"class"`
			Filters any                `json:"filters"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res.Code != 1 || len(res.List) != 2 {
			t.Fatalf("expected code=1 and 2 details, got code=%d, count=%d", res.Code, len(res.List))
		}
		if res.Class != nil {
			t.Fatalf("expected class to be omitted in detail response, got: %v", res.Class)
		}
		if res.Filters != nil {
			t.Fatalf("expected filters to be omitted in detail response, got: %v", res.Filters)
		}

		// 验证 TVBox 标准格式：
		// 1. VodPlayFrom 以 $$$ 分隔
		// 2. VodPlayURL 格式为 "集数$链接#集数$链接$$$..."
		var detail201Res *model.FilmDetail
		for i := range res.List {
			if res.List[i].VodID == 201 {
				detail201Res = &res.List[i]
				break
			}
		}
		if detail201Res == nil {
			t.Fatalf("detail 201 not found")
		}
		if detail201Res.VodPlayFrom != "默认主源" {
			t.Fatalf("expected VodPlayFrom '默认主源', got %q", detail201Res.VodPlayFrom)
		}
		expectedPlayURL := "01$http://video/201_01.m3u8#02$http://video/201_02.m3u8"
		if detail201Res.VodPlayURL != expectedPlayURL {
			t.Fatalf("expected VodPlayURL %q, got %q", expectedPlayURL, detail201Res.VodPlayURL)
		}
		if !strings.HasPrefix(detail201Res.VodPic, "http://127.0.0.1:8080/upload/pic/201.jpg") {
			t.Fatalf("expected normalized VodPic, got %q", detail201Res.VodPic)
		}

		// 验证缓存命中：执行完毕后 Redis 中应有独立 vod 详情缓存（不污染 Web 详情缓存）
		cachedVal, err := mr.Get(fmt.Sprintf("%s:vod:%d", config.FilmPlayInfoKey, 201))
		if err != nil || cachedVal == "" {
			t.Fatalf("expected Redis vod cache to be populated for film 201")
		}
	})

	// D. 验证 GET /api/provide/vod?ac=detail&t=1&pg=1 (无 ids 分页详情拉取)
	t.Run("ProvideVodDetailPaginationWithoutIds", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&t=1&pg=1", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvide(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res struct {
			Code        int                `json:"code"`
			Page        int                `json:"page"`
			Total       int                `json:"total"`
			RecordCount int                `json:"recordcount"`
			List        []model.FilmDetail `json:"list"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res.Code != 1 || len(res.List) != 2 {
			t.Fatalf("expected code=1 and 2 items, got code=%d, len=%d", res.Code, len(res.List))
		}
	})

	// E. 验证 GET /api/provide/vod?ac=videolist&ids=202 (ac=videolist 别名兼容)
	t.Run("ProvideVodVideoListAlias", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=videolist&ids=202", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvide(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res struct {
			Code int                `json:"code"`
			List []model.FilmDetail `json:"list"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res.Code != 1 || len(res.List) != 1 || res.List[0].VodID != 202 {
			t.Fatalf("expected code=1 and item 202, got %+v", res)
		}
	})
	// 验证分类停用全链路拦截：当根分类 1 或子分类 10 停用时，详情与列表均应阻断
	t.Run("ProvideVodCategoryVisibilityInterception", func(t *testing.T) {
		taxonomy.SetCategoryShowForTest(map[int64]bool{1: false, 10: true})
		taxonomy.TouchCategoryVersion()
		defer taxonomy.SetCategoryShowForTest(map[int64]bool{})

		// 验证 ids 详情拉取被拦截（返回空列表）
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&ids=201,202", nil)
		c.Request.Host = "127.0.0.1:8080"
		ProvideHd.HandleProvide(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		var resDetail struct {
			Code int                `json:"code"`
			List []model.FilmDetail `json:"list"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resDetail); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(resDetail.List) != 0 {
			t.Fatalf("expected 0 details when category disabled, got %d", len(resDetail.List))
		}

		// 验证分类列表拉取被拦截
		w2 := httptest.NewRecorder()
		c2, _ := gin.CreateTestContext(w2)
		c2.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=list&t=1", nil)
		c2.Request.Host = "127.0.0.1:8080"
		ProvideHd.HandleProvide(c2)
		var resList struct {
			Code int              `json:"code"`
			List []model.FilmList `json:"list"`
		}
		if err := json.Unmarshal(w2.Body.Bytes(), &resList); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(resList.List) != 0 {
			t.Fatalf("expected 0 list items when category disabled, got %d", len(resList.List))
		}
	})

	// F. 验证 GET /api/provide/vod?wd=星际 (关键字搜索)
	t.Run("ProvideVodKeywordSearch", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?wd=星际", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvide(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res struct {
			Code int              `json:"code"`
			List []model.FilmList `json:"list"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res.Code != 1 || len(res.List) != 1 || res.List[0].VodID != 202 {
			t.Fatalf("expected search match 202, got %+v", res)
		}
	})

	// G. 验证异常与边缘用例：不存在的 ID
	t.Run("ProvideVodNonExistentId", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&ids=99999", nil)
		c.Request.Host = "127.0.0.1:8080"

		ProvideHd.HandleProvide(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res struct {
			Code int                `json:"code"`
			List []model.FilmDetail `json:"list"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res.Code != 1 || len(res.List) != 0 {
			t.Fatalf("expected empty list for non-existent id, got %+v", res)
		}
	})

	// H. 验证反向代理请求头 (X-Forwarded-Proto / X-Forwarded-Host) 下海报 URL 补全
	t.Run("ProvideVodProxyHeaderNormalization", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=detail&ids=201", nil)
		c.Request.Host = "internal-backend:8080"
		c.Request.Header.Set("X-Forwarded-Proto", "https")
		c.Request.Header.Set("X-Forwarded-Host", "tvbox.ecohub.com")

		ProvideHd.HandleProvide(c)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}

		var res struct {
			Code int                `json:"code"`
			List []model.FilmDetail `json:"list"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if res.Code != 1 || len(res.List) != 1 {
			t.Fatalf("expected 1 detail, got %+v", res)
		}
		expectedPicPrefix := "https://tvbox.ecohub.com/upload/pic/201.jpg"
		if res.List[0].VodPic != expectedPicPrefix {
			t.Fatalf("expected proxy normalized pic %q, got %q", expectedPicPrefix, res.List[0].VodPic)
		}
	})
}

func TestProvideVodList_SingleFlightAndJitter(t *testing.T) {
	gdb, mr := setupProvideTestDB(t)
	const version = "v_tvbox_jitter"

	_ = gdb.Create(&model.Category{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1, StableKey: "movie"}).Error
	_ = gdb.Create(&model.FilmSource{Id: "src_default", Name: "默认主源", State: true, Sort: 0}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src_default", SourceTypeId: 1, RawName: "电影"}).Error
	_ = gdb.Create(&model.CategoryMapping{SourceId: "src_default", SourceTypeId: 1, CategoryId: 1}).Error

	snap := model.FilmListSnapshot{
		SnapshotVersion: version,
		Mid:             301,
		SourceId:        "src_default",
		Name:            "黑客帝国",
		Pid:             1,
		Cid:             10,
		CategoryKey:     "source:src_default:1",
		RootCategoryKey: "source:src_default:1",
		Hits:            100,
	}
	_ = filmsnapshot.WriteLiveFilmsFromSnapshots([]model.FilmListSnapshot{snap})
	_ = gdb.Create(&model.FilmSourcePlaylist{Mid: 301, SourceId: "src_default", LineKind: "play", Content: "[]"}).Error
	_ = filmsnapshot.SetActiveSnapshotVersion(version)
	_ = filmsnapshot.LoadActiveFilmReadModel(version)
	filmsnapshot.WaitActiveFilmSearchIndexBuilt()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=list&t=1&pg=1", nil)
	c.Request.Host = "tvbox.ecohub.com"
	ProvideHd.HandleProvide(c)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	// 检查 Redis 是否缓存了该分页，且 TTL 带有 >= 12h 的随机 Jitter
	ruleVersion := taxonomy.GetRuleVersion()
	categoryVersion := taxonomy.GetCategoryVersion()
	cacheKey := fmt.Sprintf("%s:v%s:r%s:c%s:src_%s:T1:C0:P1:S:L20", config.TVBoxList, version, ruleVersion, categoryVersion, "src_default")

	ttl := mr.TTL(cacheKey)
	if ttl < 12*time.Hour {
		t.Fatalf("expected TVBox list cache TTL >= 12h, got %v", ttl)
	}
	if ttl > 12*time.Hour+15*time.Minute {
		t.Fatalf("expected TVBox list cache TTL <= 12h15m, got %v", ttl)
	}
}

func TestProvideVodList_EmptyList_ShortTTL(t *testing.T) {
	gdb, mr := setupProvideTestDB(t)
	const version = "v_tvbox_empty"

	_ = gdb.Create(&model.FilmSource{Id: "src_default", Name: "默认主源", State: true, Sort: 0}).Error
	_ = filmsnapshot.SetActiveSnapshotVersion(version)
	_ = filmsnapshot.LoadActiveFilmReadModel(version)
	filmsnapshot.WaitActiveFilmSearchIndexBuilt()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	// 请求无数据的分类 t=999
	c.Request, _ = http.NewRequest(http.MethodGet, "/api/provide/vod?ac=list&t=999&pg=1", nil)
	c.Request.Host = "tvbox.ecohub.com"
	ProvideHd.HandleProvide(c)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	ruleVersion := taxonomy.GetRuleVersion()
	categoryVersion := taxonomy.GetCategoryVersion()
	cacheKey := fmt.Sprintf("%s:v%s:r%s:c%s:src_%s:T999:C0:P1:S:L20", config.TVBoxList, version, ruleVersion, categoryVersion, "src_default")

	ttl := mr.TTL(cacheKey)
	if ttl <= 0 || ttl > 65*time.Second {
		t.Fatalf("expected empty TVBox list cache TTL around 60s, got %v", ttl)
	}
}

func TestHandleProvide_SingleFlight_ConcurrentDataRace(t *testing.T) {
	gdb, _ := setupProvideTestDB(t)
	const version = "v_tvbox_race_test"

	_ = gdb.Create(&model.Category{Id: 1, Pid: 0, Name: "电影", Show: true, Sort: 1, StableKey: "movie"}).Error
	_ = gdb.Create(&model.FilmSource{Id: "src_default", Name: "默认主源", State: true, Sort: 0}).Error
	_ = gdb.Create(&model.SourceCategory{SourceId: "src_default", SourceTypeId: 1, RawName: "电影"}).Error
	_ = gdb.Create(&model.CategoryMapping{SourceId: "src_default", SourceTypeId: 1, CategoryId: 1}).Error

	snap := model.FilmListSnapshot{
		SnapshotVersion: version,
		Mid:             501,
		SourceId:        "src_default",
		Name:            "并发竞态电影",
		Pid:             1,
		Cid:             10,
		CategoryKey:     "source:src_default:1",
		RootCategoryKey: "source:src_default:1",
		Picture:         "/static/poster.jpg", // 相对路径，依赖 baseURL 归一化
		Hits:            500,
	}
	_ = filmsnapshot.WriteLiveFilmsFromSnapshots([]model.FilmListSnapshot{snap})
	_ = gdb.Create(&model.FilmSourcePlaylist{Mid: 501, SourceId: "src_default", LineKind: "play", Content: "[]"}).Error
	_ = filmsnapshot.SetActiveSnapshotVersion(version)
	_ = filmsnapshot.LoadActiveFilmReadModel(version)
	filmsnapshot.WaitActiveFilmSearchIndexBuilt()

	const concurrency = 30
	var wg sync.WaitGroup
	wg.Add(concurrency)

	errCh := make(chan error, concurrency)

	for i := 0; i < concurrency; i++ {
		go func(idx int) {
			defer wg.Done()

			host := "192.168.1.88:8080"
			expectedPrefix := "http://192.168.1.88:8080"
			if idx%2 == 0 {
				host = "tv.public-domain.com"
				expectedPrefix = "http://tv.public-domain.com"
			}

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			req, _ := http.NewRequest(http.MethodGet, "/api/provide/vod?ac=list&t=1&pg=1", nil)
			req.Host = host
			c.Request = req

			ProvideHd.HandleProvide(c)

			if w.Code != http.StatusOK {
				errCh <- fmt.Errorf("idx %d: expected 200, got %d", idx, w.Code)
				return
			}

			var body struct {
				List []struct {
					VodPic string `json:"vod_pic"`
				} `json:"list"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				errCh <- fmt.Errorf("idx %d: unmarshal failed: %v", idx, err)
				return
			}

			if len(body.List) == 0 {
				errCh <- fmt.Errorf("idx %d: expected non-empty list", idx)
				return
			}

			actualPic := body.List[0].VodPic
			expectedPic := expectedPrefix + "/static/poster.jpg"
			if actualPic != expectedPic {
				errCh <- fmt.Errorf("idx %d: host %s expected pic %s, got %s (cross-host pollution)", idx, host, expectedPic, actualPic)
				return
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatal(err)
	}
}

func TestHandleProvideConfig_ThreeModes(t *testing.T) {
	gdb := setupProvideRedisNilTestDB(t)
	if err := repobase.SaveSiteBasic(model.BasicConfig{}); err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.FilmSource{
		Id:    "src_hdr",
		Name:  "主站",
		Uri:   "https://hdr.example/api",
		State: true,
		Sort:  0,
	}).Error; err != nil {
		t.Fatal(err)
	}
	sourcecatalog.InvalidatePrimarySourceCache()
	t.Cleanup(sourcecatalog.InvalidatePrimarySourceCache)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/provide/tvbox", middleware.ProvideKeyGuard(), ProvideHd.HandleProvideConfig)
	r.GET("/api/provide/app", middleware.ProvideKeyGuard(), ProvideHd.HandleProvideApp)

	// 1. 站点共享订阅（legacy）：免密钥直接返回，不回显请求头里的 key
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/provide/tvbox", nil)
	req.Host = "movie.example.com"
	req.Header.Set("X-Provide-Key", "ignored-key")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "key=") {
		t.Fatalf("legacy config must succeed without embedding key: %d body=%s", w.Code, w.Body.String())
	}

	wApp := httptest.NewRecorder()
	reqApp, _ := http.NewRequest(http.MethodGet, "/api/provide/app", nil)
	reqApp.Host = "movie.example.com"
	r.ServeHTTP(wApp, reqApp)
	if wApp.Code != http.StatusOK || strings.Contains(wApp.Body.String(), "key=") {
		t.Fatalf("legacy app must succeed without key: %d body=%s", wApp.Code, wApp.Body.String())
	}

	// 2. 仅账号专属订阅（account）：App 源 403，无 key 401
	if err := repobase.SaveSiteBasic(model.BasicConfig{SubscriptionsRequireAccount: true}); err != nil {
		t.Fatal(err)
	}
	wAccApp := httptest.NewRecorder()
	r.ServeHTTP(wAccApp, reqApp)
	if wAccApp.Code != http.StatusForbidden {
		t.Fatalf("account mode app expected 403, got %d", wAccApp.Code)
	}
	wAccNoKey := httptest.NewRecorder()
	r.ServeHTTP(wAccNoKey, httptest.NewRequest(http.MethodGet, "/api/provide/tvbox", nil))
	if wAccNoKey.Code != http.StatusUnauthorized {
		t.Fatalf("account mode tvbox without key expected 401, got %d", wAccNoKey.Code)
	}

	// 3. 关闭第三方订阅（disabled）：全部 403
	if err := repobase.SaveSiteBasic(model.BasicConfig{SubscriptionsDisabled: true}); err != nil {
		t.Fatal(err)
	}
	disabled := httptest.NewRecorder()
	r.ServeHTTP(disabled, req)
	if disabled.Code != http.StatusForbidden {
		t.Fatalf("disabled subscriptions must reject provide request: %d %s", disabled.Code, disabled.Body.String())
	}
}
