package danmaku

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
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
	UseCache   bool
	Hint       sniffQueryHint
	AnimeID    int64
	AnimeTitle string
}

const (
	sniffPositiveCacheTTL = 7 * 24 * time.Hour
	sniffNegativeCacheTTL = 10 * time.Minute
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

// writeSniffCache 将确定的成功或空匹配结果写入 Redis；上游异常绝不入缓存
func writeSniffCache(useCache bool, cacheKey string, payload cachedSniffPayload, ttl time.Duration) {
	if !useCache || db.Rdb == nil || ttl <= 0 {
		return
	}
	if data, err := json.Marshal(payload); err == nil {
		db.Rdb.Set(db.Cxt, cacheKey, string(data), ttl)
	}
}

// SniffResult 弹幕嗅探结果别名，供管理后台测试接口复用。
type SniffResult = sniffResult

// FetchSniffedDanmaku 从公开弹幕库嗅探对应剧集弹幕。useCache=false 时跳过读写缓存（后台测试用）。
func FetchSniffedDanmaku(cfg model.DanmakuConfig, title string, episode int, useCache bool) SniffResult {
	return fetchSniffedDanmaku(cfg, title, episode, useCache)
}

// fetchSniffedDanmaku 从公开弹幕库嗅探对应剧集弹幕。useCache=false 时跳过读写缓存（后台测试用）。
func fetchSniffedDanmaku(cfg model.DanmakuConfig, title string, episode int, useCache bool) sniffResult {
	return fetchSniffedDanmakuWithOptions(cfg, title, episode, danmakuSniffOptions{UseCache: useCache})
}

func buildSniffCacheKey(baseURL, title string, episode int, opts danmakuSniffOptions) string {
	keyTitle := cacheTitleKey(title)
	if opts.AnimeID > 0 || strings.TrimSpace(opts.AnimeTitle) != "" {
		return fmt.Sprintf("%s:Danmaku:v5:%s:%s:sel:%d:%s:%d",
			config.RedisKeyPrefix,
			url.QueryEscape(baseURL),
			keyTitle,
			opts.AnimeID,
			url.QueryEscape(strings.TrimSpace(opts.AnimeTitle)),
			episode,
		)
	}
	hintCat := normalizeHintCategory(opts.Hint.Category)
	if opts.Hint.Year > 0 || hintCat != "" {
		return fmt.Sprintf("%s:Danmaku:v5:%s:%s:h:%d:%s:%d",
			config.RedisKeyPrefix,
			url.QueryEscape(baseURL),
			keyTitle,
			opts.Hint.Year,
			url.QueryEscape(hintCat),
			episode,
		)
	}
	return fmt.Sprintf("%s:Danmaku:v5:%s:%s:%d", config.RedisKeyPrefix, url.QueryEscape(baseURL), keyTitle, episode)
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
	if opts.UseCache && db.Rdb != nil {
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

	val, _, _ := danmakuSniffSF.Do(cacheKey, func() (any, error) {
		select {
		case danmakuSniffSem <- struct{}{}:
			defer func() { <-danmakuSniffSem }()
		case <-time.After(1500 * time.Millisecond):
			return sniffResult{Status: networkError, Reason: "弹幕嗅探并发繁忙，请稍后重试"}, nil
		}

		match, err := searchDandanplayEpisodeWithOptions(cfg, baseURL, title, episode, opts)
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
			}, sniffNegativeCacheTTL)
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

		items, err := loadDandanplayComments(cfg, baseURL, match.EpisodeID)
		res := sniffResult{
			AnimeID:       match.AnimeID,
			AnimeTitle:    match.AnimeTitle,
			EpisodeTitle:  match.EpisodeTitle,
			MatchBasis:    match.Basis,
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
				AnimeID:       match.AnimeID,
				AnimeTitle:    match.AnimeTitle,
				EpisodeTitle:  match.EpisodeTitle,
				MatchBasis:    match.Basis,
				Candidates:    match.Candidates,
				CandidateList: match.CandidateList,
			}, sniffNegativeCacheTTL)
			return res, nil
		}
		writeSniffCache(opts.UseCache, cacheKey, cachedSniffPayload{
			Status:        networkOK,
			Items:         items,
			AnimeID:       match.AnimeID,
			AnimeTitle:    match.AnimeTitle,
			EpisodeTitle:  match.EpisodeTitle,
			CandidateList: match.CandidateList,
		}, sniffPositiveCacheTTL)
		res.Items, res.Status = items, networkOK
		return res, nil
	})
	return val.(sniffResult)
}

func searchDandanplayEpisode(cfg model.DanmakuConfig, baseURL, title string, targetEpisode int) (dandanMatch, error) {
	return searchDandanplayEpisodeWithOptions(cfg, baseURL, title, targetEpisode, danmakuSniffOptions{})
}

func searchDandanplayEpisodeWithOptions(cfg model.DanmakuConfig, baseURL, title string, targetEpisode int, opts danmakuSniffOptions) (dandanMatch, error) {
	searchTitle := cleanSearchTitle(title)
	if searchTitle == "" {
		searchTitle = strings.TrimSpace(title)
	}

	var animes []dandanAnime
	searchCacheKey := fmt.Sprintf("%s:DanmakuSearch:v1:%s:%s", config.RedisKeyPrefix, url.QueryEscape(baseURL), url.QueryEscape(searchTitle))
	if opts.UseCache && db.Rdb != nil {
		if data, err := db.Rdb.Get(db.Cxt, searchCacheKey).Result(); err == nil && data != "" {
			var cached []dandanAnime
			if json.Unmarshal([]byte(data), &cached) == nil {
				if cached == nil {
					animes = []dandanAnime{}
				} else {
					animes = cached
				}
			}
		}
	}

	if animes == nil {
		apiPath := "/api/v2/search/episodes"
		apiURL := fmt.Sprintf("%s/search/episodes?anime=%s", baseURL, url.QueryEscape(searchTitle))
		req, err := http.NewRequest("GET", apiURL, nil)
		if err != nil {
			return dandanMatch{}, &danmakuUpstreamError{reason: "弹幕接口地址无效"}
		}
		req.Header.Set("User-Agent", "EcoHub-Client/3.0")
		req.Header.Set("Accept", "application/json")
		signDandanplayRequest(req, cfg.AppID, cfg.AppSecret, apiPath)

		client, err := danmakuHTTPClient(6*time.Second, apiURL)
		if err != nil {
			log.Printf("[Danmaku] 读取网络代理配置失败 err=%v", err)
			return dandanMatch{}, errProxyConfig
		}
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("[Danmaku] 请求弹幕搜索失败 title=%s err=%v", searchTitle, err)
			return dandanMatch{}, requestFailure(err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			log.Printf("[Danmaku] 弹幕源返回状态码 status=%d (若使用官方接口请在后台配置 AppId 与 AppSecret，或使用自建免鉴权 danmu-api)", resp.StatusCode)
			return dandanMatch{}, statusFailure(resp.StatusCode, strings.TrimSpace(cfg.ApiURL) == "")
		}

		body, err := readLimitedDanmakuBody(resp.Body)
		if err != nil {
			return dandanMatch{}, requestFailure(err)
		}

		var res struct {
			Success      bool          `json:"success"`
			ErrorMessage string        `json:"errorMessage"`
			Animes       []dandanAnime `json:"animes"`
		}
		if err := json.Unmarshal(body, &res); err != nil {
			return dandanMatch{}, &danmakuUpstreamError{reason: "弹幕接口返回的内容无法解析"}
		}
		if !res.Success && strings.TrimSpace(res.ErrorMessage) != "" {
			return dandanMatch{}, &danmakuUpstreamError{reason: "弹幕接口报错：" + truncateRunes(res.ErrorMessage, 60)}
		}
		if res.Animes == nil {
			animes = []dandanAnime{}
		} else {
			animes = res.Animes
		}
		if opts.UseCache && db.Rdb != nil {
			ttl := searchNegativeCacheTTL
			if len(animes) > 0 {
				ttl = searchPositiveCacheTTL
			}
			if data, err := json.Marshal(animes); err == nil {
				db.Rdb.Set(db.Cxt, searchCacheKey, string(data), ttl)
			}
		}
	}

	if len(animes) == 0 {
		return dandanMatch{Candidates: []string{}}, nil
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
	return match, nil
}

func loadDandanplayComments(cfg model.DanmakuConfig, baseURL string, episodeID int64) ([]model.DanmakuItem, error) {
	apiPath := fmt.Sprintf("/api/v2/comment/%d", episodeID)
	apiURL := fmt.Sprintf("%s/comment/%d?withRelated=true&chConvert=1", baseURL, episodeID)
	req, err := http.NewRequest("GET", apiURL, nil)
	if err != nil {
		return nil, &danmakuUpstreamError{reason: "弹幕接口地址无效"}
	}
	req.Header.Set("User-Agent", "EcoHub-Client/3.0")
	req.Header.Set("Accept", "application/json")
	signDandanplayRequest(req, cfg.AppID, cfg.AppSecret, apiPath)

	client, err := danmakuHTTPClient(18*time.Second, apiURL)
	if err != nil {
		log.Printf("[Danmaku] 读取网络代理配置失败 err=%v", err)
		return nil, errProxyConfig
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("[Danmaku] 请求弹幕详情失败 episodeID=%d err=%v", episodeID, err)
		return nil, requestFailure(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("[Danmaku] 获取弹幕内容失败 status=%d", resp.StatusCode)
		return nil, statusFailure(resp.StatusCode, strings.TrimSpace(cfg.ApiURL) == "")
	}

	body, err := readLimitedDanmakuBody(resp.Body)
	if err != nil {
		return nil, requestFailure(err)
	}

	var res struct {
		Comments []struct {
			P string `json:"p"` // "time,mode,color,user"
			M string `json:"m"` // 弹幕文字
		} `json:"comments"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, &danmakuUpstreamError{reason: "弹幕接口返回的内容无法解析"}
	}
	if len(res.Comments) == 0 {
		return nil, nil
	}

	items := make([]model.DanmakuItem, 0, len(res.Comments))
	for _, c := range res.Comments {
		if c.M == "" {
			continue
		}
		parts := strings.Split(c.P, ",")
		if len(parts) < 3 {
			continue
		}
		t, err := strconv.ParseFloat(parts[0], 64)
		if err != nil || t < 0 || t > 86400 {
			continue
		}
		modeVal, _ := strconv.Atoi(parts[1])
		colorInt, colorErr := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)

		mode := 0 // scroll
		if modeVal == 5 {
			mode = 1 // top
		} else if modeVal == 4 {
			mode = 2 // bottom
		}

		color := "#ffffff"
		if colorErr == nil && colorInt >= 0 && colorInt <= 0xffffff {
			color = fmt.Sprintf("#%06x", colorInt)
		}

		items = append(items, model.DanmakuItem{
			Text:  c.M,
			Time:  t,
			Color: color,
			Mode:  mode,
		})
	}
	return thinDanmaku(items), nil
}

// thinDanmaku 去掉同一时刻的重复句，再把仍挤在同一时刻的句子匀开。不限每秒条数。
func thinDanmaku(items []model.DanmakuItem) []model.DanmakuItem {
	const maxIn = 30000
	if len(items) > maxIn {
		items = items[:maxIn]
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Time < items[j].Time })
	seen := map[string]struct{}{}
	out := make([]model.DanmakuItem, 0, len(items))
	for _, it := range items {
		key := fmt.Sprintf("%d\n%s", int(it.Time*10), strings.TrimSpace(it.Text))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, it)
	}
	spreadSameMoment(out)
	return out
}

// spreadSameMoment 把同一时刻的句子摊到下一时刻之前，最多占满 1 秒。
// 弹幕源只给整秒时，不摊开就会在同一帧一起出发，屏上排成一竖条。
func spreadSameMoment(items []model.DanmakuItem) {
	for i := 0; i < len(items); {
		j := i + 1
		for j < len(items) && items[j].Time == items[i].Time {
			j++
		}
		if n := j - i; n > 1 {
			end := items[i].Time + 1
			if j < len(items) && items[j].Time < end {
				end = items[j].Time
			}
			span := end - items[i].Time
			for k := 1; k < n; k++ {
				items[i+k].Time += span * float64(k) / float64(n)
			}
		}
		i = j
	}
}
