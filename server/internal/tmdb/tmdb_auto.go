package tmdb

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/taxonomy"
	"server/internal/utils"

	"gorm.io/gorm"
)

var (
	// 清洗影视标题中常见的噪音标签。
	noiseRegexes = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\[.*?\]`),
		regexp.MustCompile(`(?i)【.*?】`),
		regexp.MustCompile(`(?i)[（(]?\b(4k|1080p|720p|2160p|hd|bd|tc|ts|dvd|web-dl|bluray|uhd|remux|h264|h265|x264|x265|hevc|aac)\b[）)]?`),
		regexp.MustCompile(`(?i)[0-9]+(帧|fps)`),
		regexp.MustCompile(`(?i)[-_—·\s\x{3000}]*(预告片|预告|先导片|先导预告|片花|花絮|特辑|彩蛋|幕后|采访|纯享版|精编版|精华版|速看版|解说版|正片)`),
		regexp.MustCompile(`(?i)[-_—·\s\x{3000}]+(trailer|teaser|pv|preview|sp)\b`),
		regexp.MustCompile(`(?i)[-_—·\s\x{3000}]*(普通话版|普通话|国粤双语|国语版|国语|粤语版|粤语|英语版|原声版|中配版|中配|配音版|译制版|重制版|重置版|真人版|剧场版|电影版|特别篇)`),
		regexp.MustCompile(`(?i)[-_—·\s\x{3000}]*(动态漫画|动态漫|有声漫|短剧|微短剧|竖屏剧)`),
		regexp.MustCompile(`(?i)(中文字幕|中英双字|双语字幕|抢先版|枪版|高清版|超清版|蓝光版|完整版|未删减版|无删减版|未删减|无删减|修复版|加长版|导演剪辑版|公映版)`),
		regexp.MustCompile(`(?i)(第[0-9一二三四五六七八九十]+[集期话]|更新至[0-9]+[集期话]|全[0-9]+[集期话]|完结|连载中|(Episode|EP)[0-9]+)`),
	}
	bracketYearRegex   = regexp.MustCompile(`[（(]\s*(19\d{2}|20\d{2})\s*[）)]`)
	emptyBracketsRegex = regexp.MustCompile(`[（(]\s*[）)]|[【\[]\s*[】\]]`)
	multiSpaceRegex    = regexp.MustCompile(`[\s\x{3000}]+`)
)

// AutoScrapeOutcome 描述单部影片按需自动 TMDB 刮削的结果状态。
type AutoScrapeOutcome struct {
	TmdbID         int64
	Scraped        bool
	AlreadyScraped bool
	HasCustomImage bool
	Miss           bool
}

// prepareManualSearch 只去掉采集噪音。片名正文里的数字保留，仅提取括号中的年份。
func prepareManualSearch(query, year string) (string, string) {
	rawQuery := strings.TrimSpace(query)
	searchQuery := rawQuery
	detectedYear := ""
	if match := bracketYearRegex.FindStringSubmatch(searchQuery); len(match) > 1 {
		detectedYear = match[1]
		searchQuery = bracketYearRegex.ReplaceAllString(searchQuery, " ")
	}
	for _, reg := range noiseRegexes {
		searchQuery = reg.ReplaceAllString(searchQuery, " ")
	}
	searchQuery = emptyBracketsRegex.ReplaceAllString(searchQuery, " ")
	searchQuery = strings.Trim(searchQuery, " \t\r\n\u3000-_·—:：.~～〜!！?？")
	searchQuery = multiSpaceRegex.ReplaceAllString(searchQuery, " ")
	if searchQuery == "" {
		searchQuery = rawQuery
	}
	year = strings.TrimSpace(year)
	if year == "" {
		year = detectedYear
	}
	return searchQuery, year
}

// LoadScrapedTMDBMids 批量查询影片已关联的 TMDB ID；若表尚未初始化或查询失败则返回空映射，避免影响读路径。
func LoadScrapedTMDBMids(ctx context.Context, mids []int64) map[int64]int64 {
	out := make(map[int64]int64, len(mids))
	if len(mids) == 0 || db.Mdb == nil {
		return out
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var rows []model.FilmTMDBScrape
	if err := db.Mdb.WithContext(ctx).
		Select("mid", "tmdb_id").
		Where("mid IN ? AND tmdb_id > 0", mids).
		Find(&rows).Error; err != nil {
		return out
	}
	for _, r := range rows {
		if r.Mid > 0 && r.TmdbID > 0 {
			out[r.Mid] = r.TmdbID
		}
	}
	return out
}

// AutoScrapeFilmIfUnscraped 对尚未刮削且无自定义横图的影片尝试按高置信度自动匹配并应用 TMDB 元数据。
func (s *TMDBService) AutoScrapeFilmIfUnscraped(ctx context.Context, mid int64) (AutoScrapeOutcome, error) {
	if mid <= 0 || db.Mdb == nil {
		return AutoScrapeOutcome{Miss: true}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	cfg, err := GetTMDBConfig()
	if err != nil {
		return AutoScrapeOutcome{}, err
	}
	if !cfg.Enabled || strings.TrimSpace(cfg.ApiKey) == "" {
		return AutoScrapeOutcome{}, nil
	}

	var existingScrape model.FilmTMDBScrape
	if err := db.Mdb.WithContext(ctx).Where("mid = ? AND tmdb_id > 0", mid).First(&existingScrape).Error; err == nil {
		return AutoScrapeOutcome{TmdbID: existingScrape.TmdbID, AlreadyScraped: true}, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return AutoScrapeOutcome{}, err
	}

	var film struct {
		Mid                int64
		Name               string
		SubTitle           string
		Year               int64
		Pid                int64
		CName              string
		OriginalCategory   string
		IsCustomPicture    bool
		CustomPictureSlide string
	}
	if err := db.Mdb.WithContext(ctx).Model(&model.FilmIndex{}).
		Select("mid", "name", "sub_title", "year", "pid", "c_name", "original_category", "is_custom_picture", "custom_picture_slide").
		Where("mid = ?", mid).
		First(&film).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return AutoScrapeOutcome{Miss: true}, nil
		}
		return AutoScrapeOutcome{}, err
	}

	if film.IsCustomPicture && strings.TrimSpace(film.CustomPictureSlide) != "" {
		return AutoScrapeOutcome{HasCustomImage: true}, nil
	}

	mediaType := inferAutoScrapeMediaType(film.Pid, film.CName, film.OriginalCategory)
	yearStr := ""
	if film.Year > 0 {
		yearStr = strconv.FormatInt(film.Year, 10)
	}
	cleanQuery, detectedYear := prepareManualSearch(film.Name, yearStr)
	if cleanQuery == "" {
		return AutoScrapeOutcome{Miss: true}, nil
	}

	expectedYear := int(film.Year)
	if expectedYear <= 0 && detectedYear != "" {
		if parsed, convErr := strconv.Atoi(detectedYear); convErr == nil && parsed > 0 {
			expectedYear = parsed
		}
	}

	cands, err := s.fetchTMDBCandidates(ctx, cfg, cleanQuery, detectedYear, mediaType)
	if err != nil {
		return AutoScrapeOutcome{}, err
	}
	best := pickAutoScrapeCandidate(film.Name, cleanQuery, film.SubTitle, expectedYear, mediaType, cands)
	if best == nil && detectedYear != "" {
		// 发行跨年常见 ±1 年偏差：若带年份参数未命中，再放宽 API 年份过滤，仅由本地高置信校验把关 [-1, +1]。
		if relaxedCands, retryErr := s.fetchTMDBCandidates(ctx, cfg, cleanQuery, "", mediaType); retryErr == nil {
			best = pickAutoScrapeCandidate(film.Name, cleanQuery, film.SubTitle, expectedYear, mediaType, relaxedCands)
		}
	}
	if best == nil {
		return AutoScrapeOutcome{Miss: true}, nil
	}

	if _, err := s.ApplyDetailWithCtx(ctx, model.TMDBApplyReq{
		Mid:       mid,
		TmdbID:    best.ID,
		MediaType: best.MediaType,
	}, true); err != nil {
		return AutoScrapeOutcome{}, err
	}
	return AutoScrapeOutcome{TmdbID: best.ID, Scraped: true}, nil
}

func inferAutoScrapeMediaType(pid int64, cName, originalCategory string) string {
	candidates := []string{
		taxonomy.GetMainCategoryName(pid),
		cName,
		originalCategory,
	}
	for _, raw := range candidates {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if strings.Contains(name, "电影") {
			return "movie"
		}
		if strings.Contains(name, "剧") ||
			strings.Contains(name, "动漫") ||
			strings.Contains(name, "动画") ||
			strings.Contains(name, "番") ||
			strings.Contains(name, "综艺") {
			return "tv"
		}
	}
	return ""
}

func pickAutoScrapeCandidate(rawName, cleanName, subTitle string, expectedYear int, mediaType string, cands []model.TMDBCandidate) *model.TMDBCandidate {
	if len(cands) == 0 {
		return nil
	}
	primaryNorms := make([]string, 0, 2)
	for _, n := range []string{cleanName, rawName} {
		if norm := utils.NormalizeIdentityTitle(n); norm != "" {
			primaryNorms = appendUniqueNorm(primaryNorms, norm)
		}
	}
	subNorm := utils.NormalizeIdentityTitle(subTitle)
	if len(primaryNorms) == 0 && subNorm == "" {
		return nil
	}

	var best *model.TMDBCandidate
	bestScore := -1
	for i := range cands {
		cand := &cands[i]
		if cand.ID <= 0 {
			continue
		}
		if mediaType != "" && cand.MediaType != mediaType {
			continue
		}
		// 至少需有一张海报或横图才值得覆盖片库展示。
		hasBackdrop := strings.TrimSpace(cand.Backdrop) != ""
		hasPoster := strings.TrimSpace(cand.Poster) != ""
		if !hasBackdrop && !hasPoster {
			continue
		}

		candTitleNorm := utils.NormalizeIdentityTitle(cand.Title)
		candOrigNorm := utils.NormalizeIdentityTitle(cand.OriginalTitle)
		matchedPrimary := containsAnyNorm(primaryNorms, candTitleNorm, candOrigNorm)
		matchedSub := subNorm != "" && (candTitleNorm == subNorm || candOrigNorm == subNorm)
		if !matchedPrimary && !matchedSub {
			continue
		}

		candYear := 0
		if strings.TrimSpace(cand.Year) != "" {
			candYear, _ = strconv.Atoi(strings.TrimSpace(cand.Year))
		}
		if expectedYear > 0 {
			if candYear <= 0 {
				continue
			}
			diff := candYear - expectedYear
			if diff < -1 || diff > 1 {
				continue
			}
		}

		score := 0
		if hasBackdrop {
			score += 500
		}
		if hasPoster {
			score += 100
		}
		if matchedPrimary {
			score += 300
		} else if matchedSub {
			score += 150
		}
		if expectedYear > 0 {
			if candYear == expectedYear {
				score += 200
			} else {
				score += 80
			}
		} else if candYear > 0 {
			score += 20
		}
		if cand.VoteAverage > 0 {
			score += 10
		}

		if score > bestScore {
			bestScore = score
			best = cand
		}
	}
	return best
}

func appendUniqueNorm(list []string, item string) []string {
	for _, v := range list {
		if v == item {
			return list
		}
	}
	return append(list, item)
}

func containsAnyNorm(targets []string, a, b string) bool {
	for _, t := range targets {
		if t != "" && (a == t || b == t) {
			return true
		}
	}
	return false
}

// SetAPIBaseURLForTest 允许单测临时替换 TMDB API 基地址并返回还原函数。
func SetAPIBaseURLForTest(base string) func() {
	prev := tmdbAPIBaseURL
	tmdbAPIBaseURL = strings.TrimRight(strings.TrimSpace(base), "/")
	return func() {
		tmdbAPIBaseURL = prev
	}
}
