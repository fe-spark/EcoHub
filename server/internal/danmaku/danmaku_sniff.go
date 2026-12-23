package danmaku

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
)

// sniffResult 一次全网弹幕嗅探的结果
type sniffResult struct {
	Items         []model.DanmakuItem
	Status        string // networkOK | networkEmpty | networkError
	Reason        string
	Cached        bool
	AnimeID       int64
	AnimeTitle    string             // 匹配到的作品名
	EpisodeTitle  string             // 匹配到的分集名
	MatchBasis    string             // 匹配依据（供后台测试诊断）
	Candidates    []string           // 候选作品标题列表（供后台测试诊断）
	CandidateList []DanmakuCandidate // 供观看者手动切换的候选列表
}

type danmakuSniffOptions struct {
	Ctx        context.Context
	UseCache   bool
	Refresh    bool
	Hint       sniffQueryHint
	AnimeID    int64
	AnimeTitle string
}

const (
	sniffPositiveCacheTTL  = 7 * 24 * time.Hour
	sniffNegativeCacheTTL  = 10 * time.Minute
	episodeEmptyCacheTTL   = 30 * time.Second // 已命中剧集但上游返回 0 条时，短缓存防上游抖动锁死 10 分钟
	searchPositiveCacheTTL = 30 * time.Minute
	searchNegativeCacheTTL = 10 * time.Minute
)

type cachedSniffPayload struct {
	Status        string              `json:"status"`
	Reason        string              `json:"reason,omitempty"`
	Items         []model.DanmakuItem `json:"items,omitempty"`
	AnimeID       int64               `json:"animeId,omitempty"`
	AnimeTitle    string              `json:"animeTitle,omitempty"`
	EpisodeTitle  string              `json:"episodeTitle,omitempty"`
	MatchBasis    string              `json:"matchBasis,omitempty"`
	Candidates    []string            `json:"candidates,omitempty"`
	CandidateList []DanmakuCandidate  `json:"candidateList,omitempty"`
}

// writeSniffCache 将确定的成功或空匹配结果写入 Redis；上游异常绝不入缓存。
// onlyIfAbsent 为真时使用 SetNX，防止并发慢请求的空结果覆盖刚刷新好的正缓存。
func writeSniffCache(useCache bool, cacheKey string, payload cachedSniffPayload, ttl time.Duration, onlyIfAbsent bool) {
	if !useCache || db.Rdb == nil || ttl <= 0 {
		return
	}
	if data, err := json.Marshal(payload); err == nil {
		if onlyIfAbsent {
			db.Rdb.SetNX(db.Cxt, cacheKey, string(data), ttl)
			return
		}
		db.Rdb.Set(db.Cxt, cacheKey, string(data), ttl)
	}
}

// SniffResult 弹幕嗅探结果别名，供管理后台测试接口复用。
type SniffResult = sniffResult

// FetchSniffedDanmaku 从公开弹幕库嗅探对应剧集弹幕。useCache=false 时跳过读写缓存（后台测试用）。
func FetchSniffedDanmaku(cfg model.DanmakuConfig, title string, episode int, useCache bool) SniffResult {
	return fetchSniffedDanmakuWithOptions(cfg, title, episode, danmakuSniffOptions{UseCache: useCache})
}

func buildSniffCacheKey(baseURL, title string, episode int, opts danmakuSniffOptions) string {
	keyTitle := cacheTitleKey(title)
	if opts.AnimeID > 0 || strings.TrimSpace(opts.AnimeTitle) != "" {
		return fmt.Sprintf("%s:Danmaku:v8:%s:%s:sel:%d:%s:%d",
			config.RedisKeyPrefix,
			url.QueryEscape(baseURL),
			keyTitle,
			opts.AnimeID,
			url.QueryEscape(strings.TrimSpace(opts.AnimeTitle)),
			episode,
		)
	}
	hintCat := normalizeHintCategory(opts.Hint.Category)
	epShape := ""
	if opts.Hint.TotalEpisodes == 1 {
		epShape = "s"
	} else if opts.Hint.TotalEpisodes > 1 {
		epShape = "m"
	}
	if opts.Hint.Year > 0 || hintCat != "" || epShape != "" {
		return fmt.Sprintf("%s:Danmaku:v8:%s:%s:h:%d:%s:%s:%d",
			config.RedisKeyPrefix,
			url.QueryEscape(baseURL),
			keyTitle,
			opts.Hint.Year,
			url.QueryEscape(hintCat),
			epShape,
			episode,
		)
	}
	return fmt.Sprintf("%s:Danmaku:v8:%s:%s:%d", config.RedisKeyPrefix, url.QueryEscape(baseURL), keyTitle, episode)
}

func fetchSniffedDanmakuWithOptions(cfg model.DanmakuConfig, title string, episode int, opts danmakuSniffOptions) sniffResult {
	if strings.TrimSpace(cfg.ApiURL) == "" && strings.TrimSpace(cfg.AppID) == "" {
		return sniffResult{Status: networkError, Reason: "未配置自建弹幕接口，也没有填写弹弹play AppId"}
	}
	baseURL := resolveDanmuBaseURL(cfg)
	if cleanSearchTitle(title) == "" {
		return sniffResult{Status: networkEmpty, Reason: "缺少有效片名"}
	}
	cacheKey := buildSniffCacheKey(baseURL, title, episode, opts)
	if opts.UseCache && !opts.Refresh && db.Rdb != nil {
		if data, err := db.Rdb.Get(db.Cxt, cacheKey).Result(); err == nil && data != "" {
			var cached cachedSniffPayload
			if json.Unmarshal([]byte(data), &cached) == nil {
				switch cached.Status {
				case networkOK:
					if len(cached.Items) > 0 {
						return sniffResult{
							Items:         cached.Items,
							Status:        networkOK,
							Cached:        true,
							AnimeID:       cached.AnimeID,
							AnimeTitle:    cached.AnimeTitle,
							EpisodeTitle:  cached.EpisodeTitle,
							CandidateList: cached.CandidateList,
						}
					}
				case networkEmpty:
					return sniffResult{
						Status:        networkEmpty,
						Reason:        cached.Reason,
						Cached:        true,
						AnimeID:       cached.AnimeID,
						AnimeTitle:    cached.AnimeTitle,
						MatchBasis:    cached.MatchBasis,
						Candidates:    cached.Candidates,
						CandidateList: cached.CandidateList,
					}
				}
			}
		}
	}

	reqCtx := opts.Ctx
	if reqCtx == nil {
		reqCtx = context.Background()
	}
	if err := reqCtx.Err(); err != nil {
		return sniffResult{Status: networkError, Reason: "请求已取消"}
	}

	sfKey := cacheKey
	if opts.Refresh {
		sfKey = cacheKey + ":refresh"
	}
	ch := danmakuSniffSF.DoChan(sfKey, func() (any, error) {
		select {
		case danmakuSniffSem <- struct{}{}:
			defer func() { <-danmakuSniffSem }()
		case <-time.After(1500 * time.Millisecond):
			return sniffResult{Status: networkError, Reason: "弹幕嗅探并发繁忙，请稍后重试"}, nil
		}

		budgetCtx, cancel := context.WithTimeout(context.Background(), danmakuSniffBudget(cfg))
		defer cancel()

		searchOpts := opts
		searchOpts.Ctx = budgetCtx
		match, err := searchDandanplayEpisodeWithOptions(cfg, baseURL, title, episode, searchOpts)
		if err != nil {
			return sniffResult{Status: networkError, Reason: upstreamReason(err)}, nil
		}
		if match.EpisodeID <= 0 {
			reason := match.Reason
			if reason == "" {
				reason = "没有匹配到这部片"
			}
			// 明确未匹配或存在多候选歧义时写入短时负缓存，防止冷门片反复打穿上游并发信号量
			writeSniffCache(opts.UseCache, cacheKey, cachedSniffPayload{
				Status:        networkEmpty,
				Reason:        reason,
				AnimeID:       match.AnimeID,
				AnimeTitle:    match.AnimeTitle,
				MatchBasis:    match.Basis,
				Candidates:    match.Candidates,
				CandidateList: match.CandidateList,
			}, sniffNegativeCacheTTL, true)
			return sniffResult{
				Status:        networkEmpty,
				Reason:        reason,
				AnimeID:       match.AnimeID,
				AnimeTitle:    match.AnimeTitle,
				MatchBasis:    match.Basis,
				Candidates:    match.Candidates,
				CandidateList: match.CandidateList,
			}, nil
		}

		items, hit, err := fetchCommentsWithFallback(budgetCtx, cfg, baseURL, match)
		res := sniffResult{
			AnimeID:       hit.AnimeID,
			AnimeTitle:    hit.AnimeTitle,
			EpisodeTitle:  hit.EpisodeTitle,
			MatchBasis:    hit.Basis,
			Candidates:    match.Candidates,
			CandidateList: match.CandidateList,
		}
		if err != nil {
			res.Status, res.Reason = networkError, upstreamReason(err)
			return res, nil
		}
		if len(items) == 0 {
			res.Status, res.Reason = networkEmpty, "匹配到了这部片，但这一集没有弹幕"
			writeSniffCache(opts.UseCache, cacheKey, cachedSniffPayload{
				Status:        networkEmpty,
				Reason:        res.Reason,
				AnimeID:       hit.AnimeID,
				AnimeTitle:    hit.AnimeTitle,
				EpisodeTitle:  hit.EpisodeTitle,
				MatchBasis:    hit.Basis,
				Candidates:    match.Candidates,
				CandidateList: match.CandidateList,
			}, episodeEmptyCacheTTL, true)
			return res, nil
		}
		writeSniffCache(opts.UseCache, cacheKey, cachedSniffPayload{
			Status:        networkOK,
			Items:         items,
			AnimeID:       hit.AnimeID,
			AnimeTitle:    hit.AnimeTitle,
			EpisodeTitle:  hit.EpisodeTitle,
			CandidateList: match.CandidateList,
		}, sniffPositiveCacheTTL, false)
		res.Items, res.Status = items, networkOK
		return res, nil
	})
	select {
	case r := <-ch:
		return r.Val.(sniffResult)
	case <-reqCtx.Done():
		// 调用方已断开时，共享嗅探仍在后台跑。结果若已就绪就返回它，避免把「请求已取消」写进还能被读到的响应。
		select {
		case r := <-ch:
			return r.Val.(sniffResult)
		default:
			return sniffResult{Status: networkError, Reason: "请求已取消"}
		}
	}
}

func fetchDandanplaySearchAnimes(cfg model.DanmakuConfig, baseURL, searchTitle string, opts danmakuSniffOptions) ([]dandanAnime, error) {
	searchCacheKey := fmt.Sprintf("%s:DanmakuSearch:v1:%s:%s", config.RedisKeyPrefix, url.QueryEscape(baseURL), url.QueryEscape(searchTitle))
	if opts.UseCache && !opts.Refresh && db.Rdb != nil {
		if data, err := db.Rdb.Get(db.Cxt, searchCacheKey).Result(); err == nil && data != "" {
			var cached []dandanAnime
			if json.Unmarshal([]byte(data), &cached) == nil {
				if cached == nil {
					return []dandanAnime{}, nil
				}
				return cached, nil
			}
		}
	}

	apiPath := "/api/v2/search/episodes"
	apiURL := fmt.Sprintf("%s/search/episodes?anime=%s", baseURL, url.QueryEscape(searchTitle))
	body, err := doDandanplayGET(opts.Ctx, cfg, apiURL, apiPath, danmakuSearchTimeout(cfg), fmt.Sprintf("请求弹幕搜索 title=%s", searchTitle))
	if err != nil {
		return nil, err
	}

	var res struct {
		Success      bool          `json:"success"`
		ErrorMessage string        `json:"errorMessage"`
		Animes       []dandanAnime `json:"animes"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, &danmakuUpstreamError{reason: "弹幕接口返回的内容无法解析"}
	}
	if !res.Success && strings.TrimSpace(res.ErrorMessage) != "" {
		return nil, &danmakuUpstreamError{reason: "弹幕接口报错：" + truncateRunes(res.ErrorMessage, 60)}
	}
	animes := res.Animes
	if animes == nil {
		animes = []dandanAnime{}
	}
	if opts.UseCache && db.Rdb != nil {
		if data, err := json.Marshal(animes); err == nil {
			if len(animes) > 0 {
				db.Rdb.Set(db.Cxt, searchCacheKey, string(data), searchPositiveCacheTTL)
			} else {
				db.Rdb.SetNX(db.Cxt, searchCacheKey, string(data), searchNegativeCacheTTL)
			}
		}
	}
	return animes, nil
}

func matchDandanplayAnimes(title string, targetEpisode int, animes []dandanAnime, opts danmakuSniffOptions) dandanMatch {
	if len(animes) == 0 {
		return dandanMatch{Candidates: []string{}}
	}
	candidates := make([]string, 0, min(len(animes), 20))
	for i, anime := range animes {
		if i >= 20 {
			break
		}
		if t := strings.TrimSpace(anime.AnimeTitle); t != "" {
			candidates = append(candidates, t)
		}
	}

	var match dandanMatch
	var reason string
	if opts.AnimeID > 0 || strings.TrimSpace(opts.AnimeTitle) != "" {
		match, reason = selectDandanplayCandidateByChoice(title, animes, targetEpisode, opts.AnimeID, opts.AnimeTitle)
	} else {
		match, reason = selectDandanplayEpisodeWithHint(title, targetEpisode, animes, opts.Hint)
	}
	match.Reason = reason
	match.Candidates = candidates
	return match
}

func searchDandanplayEpisodeWithOptions(cfg model.DanmakuConfig, baseURL, title string, targetEpisode int, opts danmakuSniffOptions) (dandanMatch, error) {
	searchTitle := cleanSearchTitle(title)
	if searchTitle == "" {
		searchTitle = strings.TrimSpace(title)
	}

	animes, err := fetchDandanplaySearchAnimes(cfg, baseURL, searchTitle, opts)
	if err != nil {
		return dandanMatch{}, err
	}
	match := matchDandanplayAnimes(title, targetEpisode, animes, opts)
	if match.EpisodeID > 0 || match.AnimeID > 0 || strings.Contains(match.Reason, "多个同名候选") {
		return match, nil
	}

	// 采集站片名末尾紧贴 4 位发行年份（如「神话2010」）时，先在首轮已有候选集内按去尾年重算，未命中再发起去尾年二次搜索。
	baseTitle, bareYear, hasBareYear := splitTrailingBareYear(title)
	if !hasBareYear {
		return match, nil
	}
	fallbackTitle := fmt.Sprintf("%s (%d)", baseTitle, bareYear)
	if len(animes) > 0 {
		retryMatch := matchDandanplayAnimes(fallbackTitle, targetEpisode, animes, opts)
		if retryMatch.EpisodeID > 0 || retryMatch.AnimeID > 0 || strings.Contains(retryMatch.Reason, "多个同名候选") {
			return retryMatch, nil
		}
	}
	fallbackSearch := cleanSearchTitle(baseTitle)
	if fallbackSearch == "" || fallbackSearch == searchTitle {
		return match, nil
	}
	fallbackAnimes, err := fetchDandanplaySearchAnimes(cfg, baseURL, fallbackSearch, opts)
	if err != nil {
		if len(animes) > 0 {
			return match, nil
		}
		return dandanMatch{}, err
	}
	if len(fallbackAnimes) > 0 {
		fallbackMatch := matchDandanplayAnimes(fallbackTitle, targetEpisode, fallbackAnimes, opts)
		if fallbackMatch.EpisodeID > 0 || fallbackMatch.AnimeID > 0 || strings.Contains(fallbackMatch.Reason, "多个同名候选") || len(animes) == 0 {
			return fallbackMatch, nil
		}
	}
	return match, nil
}

// fetchCommentsWithFallback 依次尝试主匹配及其同类备用候选；任一候选拉到有效弹幕即返回对应作品信息。
// 若遇超时错误或整体预算耗尽，立即中止继续串行降级；若存在报错且无一候选成功，则保留错误不按空集缓存。
func fetchCommentsWithFallback(ctx context.Context, cfg model.DanmakuConfig, baseURL string, match dandanMatch) ([]model.DanmakuItem, dandanEpisodeTarget, error) {
	primary := dandanEpisodeTarget{
		EpisodeID:    match.EpisodeID,
		AnimeID:      match.AnimeID,
		AnimeTitle:   match.AnimeTitle,
		EpisodeTitle: match.EpisodeTitle,
		Basis:        match.Basis,
	}
	targets := make([]dandanEpisodeTarget, 0, 1+len(match.Fallbacks))
	targets = append(targets, primary)
	targets = append(targets, match.Fallbacks...)

	var (
		sawEmpty    bool
		emptyTarget dandanEpisodeTarget
		lastErr     error
	)
	for _, target := range targets {
		if target.EpisodeID <= 0 {
			continue
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			if lastErr == nil {
				lastErr = requestFailure(ctxErr)
			}
			break
		}
		items, err := loadDandanplayComments(ctx, cfg, baseURL, target.EpisodeID)
		if err != nil {
			lastErr = err
			if isDanmakuTimeoutError(err) {
				break
			}
			continue
		}
		if len(items) > 0 {
			return items, target, nil
		}
		if !sawEmpty {
			sawEmpty = true
			emptyTarget = target
		}
	}
	if lastErr != nil {
		return nil, primary, lastErr
	}
	if sawEmpty {
		return nil, emptyTarget, nil
	}
	return nil, primary, nil
}
