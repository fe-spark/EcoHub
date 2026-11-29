package tmdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"server/internal/model"
)

func TestPickAutoScrapeCandidate(t *testing.T) {
	cands := []model.TMDBCandidate{
		{
			ID: 101, MediaType: "tv", Title: "沙丘", Year: "2024",
			Poster: "https://img/p101.jpg", Backdrop: "https://img/b101.jpg",
		},
		{
			ID: 102, MediaType: "movie", Title: "沙丘2", OriginalTitle: "Dune: Part Two", Year: "2020",
			Poster: "https://img/p102.jpg", Backdrop: "https://img/b102.jpg",
		},
		{
			ID: 103, MediaType: "movie", Title: "沙丘2", OriginalTitle: "Dune: Part Two", Year: "2024",
			Poster: "https://img/p103.jpg",
		},
		{
			ID: 104, MediaType: "movie", Title: "沙丘2", OriginalTitle: "Dune: Part Two", Year: "2024",
			Poster: "https://img/p104.jpg", Backdrop: "https://img/b104.jpg",
		},
	}

	got := pickAutoScrapeCandidate("沙丘2 [4K]", "沙丘2", "Dune: Part Two", 2024, "movie", cands)
	if got == nil || got.ID != 104 {
		t.Fatalf("expected candidate 104 with backdrop and exact year, got %+v", got)
	}

	// 允许 ±1 年偏差
	gotRelaxed := pickAutoScrapeCandidate("沙丘2", "沙丘2", "", 2025, "movie", cands)
	if gotRelaxed == nil || gotRelaxed.ID != 104 {
		t.Fatalf("expected ±1 year tolerance to match 104, got %+v", gotRelaxed)
	}

	// 副标题匹配（主名不同，副标题匹配 OriginalTitle）
	gotSub := pickAutoScrapeCandidate("沙丘：第二部", "沙丘：第二部", "Dune: Part Two", 2024, "movie", cands)
	if gotSub == nil || gotSub.ID != 104 {
		t.Fatalf("expected subtitle match to pick 104, got %+v", gotSub)
	}

	// 年份差距超过 1 年必须拒绝，避免误刮翻拍版本
	if badYear := pickAutoScrapeCandidate("沙丘2", "沙丘2", "", 2022, "movie", cands); badYear != nil {
		t.Fatalf("expected >1 year diff to reject match, got %+v", badYear)
	}

	// 模糊部分包含片名但非精确同名的条目必须拒绝
	fuzzyOnly := []model.TMDBCandidate{
		{ID: 201, MediaType: "movie", Title: "沙丘世界大战", Year: "2024", Backdrop: "https://img/b201.jpg"},
	}
	if fuzzy := pickAutoScrapeCandidate("沙丘", "沙丘", "", 2024, "movie", fuzzyOnly); fuzzy != nil {
		t.Fatalf("expected non-exact fuzzy candidate to be rejected, got %+v", fuzzy)
	}
}

func TestAutoScrapeFilmIfUnscraped(t *testing.T) {
	gdb := setupTMDBApplyTestDB(t)

	if err := gdb.Create([]model.FilmIndex{
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 2001, FirstSourceId: "src1"},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 1, CName: "动作", OriginalCategory: "电影"},
			FilmIndexContent: model.FilmIndexContent{
				Name:    "测试科幻大片 [1080P]",
				Year:    2025, // 故意与 TMDB 2024 差 1 年，验证退回跨年容差重试
				Picture: "https://old/poster.jpg",
			},
		},
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 2002, FirstSourceId: "src1"},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 1, CName: "动作", OriginalCategory: "电影"},
			FilmIndexContent: model.FilmIndexContent{
				Name:               "已有自定义横图影片",
				Year:               2024,
				IsCustomPicture:    true,
				CustomPictureSlide: "https://custom/slide.jpg",
			},
		},
	}).Error; err != nil {
		t.Fatalf("seed film_index: %v", err)
	}

	var searchHits, detailHits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/movie":
			searchHits.Add(1)
			yearParam := r.URL.Query().Get("year")
			var results []model.RawTMDBItem
			if yearParam == "" {
				results = []model.RawTMDBItem{
					{
						ID:           8888,
						MediaType:    "movie",
						Title:        "测试科幻大片",
						ReleaseDate:  "2024-12-20",
						PosterPath:   "/p8888.jpg",
						BackdropPath: "/b8888.jpg",
						VoteAverage:  8.5,
					},
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
		case "/movie/8888":
			detailHits.Add(1)
			resp := model.TMDBDetailRaw{
				RawTMDBItem: model.RawTMDBItem{
					ID:           8888,
					MediaType:    "movie",
					Title:        "测试科幻大片",
					ReleaseDate:  "2024-12-20",
					PosterPath:   "/p8888.jpg",
					BackdropPath: "/b8888.jpg",
					VoteAverage:  8.5,
					Overview:     "自动补全后的高清晰简介",
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	defer SetAPIBaseURLForTest(ts.URL)()

	// 1. TMDB 未开启时不发任何请求
	_ = SaveTMDBConfig(model.TMDBConfig{Enabled: false, ApiKey: "k"})
	outDisabled, err := TMDBSvc.AutoScrapeFilmIfUnscraped(context.Background(), 2001)
	if err != nil || outDisabled.Scraped || searchHits.Load() != 0 {
		t.Fatalf("expected disabled TMDB to skip, out=%+v err=%v hits=%d", outDisabled, err, searchHits.Load())
	}

	// 2. 开启 TMDB 后自动匹配并写入 film_index 与 film_tmdb_scrapes
	_ = SaveTMDBConfig(model.TMDBConfig{
		Enabled:     true,
		ApiKey:      "test-key",
		Language:    "zh-CN",
		ImageDomain: "https://image.tmdb.org/t/p",
	})
	out, err := TMDBSvc.AutoScrapeFilmIfUnscraped(context.Background(), 2001)
	if err != nil || !out.Scraped || out.TmdbID != 8888 {
		t.Fatalf("expected auto scrape success for 2001, out=%+v err=%v", out, err)
	}
	if searchHits.Load() != 2 || detailHits.Load() != 1 {
		t.Fatalf("expected year+relaxed search (2 hits) and 1 detail hit, got search=%d detail=%d", searchHits.Load(), detailHits.Load())
	}

	var updatedFilm model.FilmIndex
	if err := gdb.Where("mid = ?", 2001).First(&updatedFilm).Error; err != nil {
		t.Fatalf("query updated film: %v", err)
	}
	if !updatedFilm.IsCustomPicture || updatedFilm.CustomPictureSlide != "https://image.tmdb.org/t/p/original/b8888.jpg" {
		t.Fatalf("expected TMDB backdrop written, got isCustom=%v slide=%q", updatedFilm.IsCustomPicture, updatedFilm.CustomPictureSlide)
	}

	var scrapeRec model.FilmTMDBScrape
	if err := gdb.Where("mid = ?", 2001).First(&scrapeRec).Error; err != nil || scrapeRec.TmdbID != 8888 {
		t.Fatalf("expected film_tmdb_scrapes row with tmdbId=8888, err=%v rec=%+v", err, scrapeRec)
	}

	// 3. 再次调用直接命中 AlreadyScraped，不新增 HTTP 请求
	outAgain, err := TMDBSvc.AutoScrapeFilmIfUnscraped(context.Background(), 2001)
	if err != nil || !outAgain.AlreadyScraped || outAgain.TmdbID != 8888 || searchHits.Load() != 2 {
		t.Fatalf("expected cached scrape hit without extra HTTP, out=%+v err=%v hits=%d", outAgain, err, searchHits.Load())
	}

	// 4. 已有自定义横图的影片直接跳过
	outCustom, err := TMDBSvc.AutoScrapeFilmIfUnscraped(context.Background(), 2002)
	if err != nil || !outCustom.HasCustomImage || searchHits.Load() != 2 {
		t.Fatalf("expected custom image film skipped, out=%+v err=%v hits=%d", outCustom, err, searchHits.Load())
	}
}
