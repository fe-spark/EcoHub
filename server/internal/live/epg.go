package live

import (
	"context"
	"errors"
	"log"
	"sort"
	"strings"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/utils"

	"golang.org/x/sync/singleflight"
)

const (
	epgMaxBytes          = 30 << 20 // 30MB
	epgFetchTimeout      = 25 * time.Second
	epgCacheTTL          = 24 * time.Hour
	defaultEpgRetainDays = 2
	epgTimeLayout      = "20060102150405 -0700"
	epgNoTZLayout      = "20060102150405"
	maxEpgNowKeys      = 200
)

type epgIndex struct {
	UpdatedAt    int64                               `json:"updatedAt"`
	SourceCount  int                                 `json:"sourceCount"`
	ChannelCount int                                 `json:"channelCount"`
	ProgramCount int                                 `json:"programCount"`
	LastError    string                              `json:"lastError"`
	DisplayNames map[string]string                   `json:"displayNames"`
	AliasToKey   map[string]string                   `json:"aliasToKey"`
	ByKey        map[string][]model.LiveEpgProgramVO `json:"byKey"`
}

func (idx *epgIndex) resolveKey(raw string) string {
	k := strings.TrimSpace(raw)
	if k == "" || idx == nil {
		return ""
	}
	if _, ok := idx.ByKey[k]; ok {
		return k
	}
	if mapped, ok := idx.AliasToKey[strings.ToLower(k)]; ok {
		return mapped
	}
	norm := NormalizeChannelName(k)
	if _, ok := idx.ByKey[norm]; ok {
		return norm
	}
	if mapped, ok := idx.AliasToKey[strings.ToLower(norm)]; ok {
		return mapped
	}
	return k
}

type epgSourceTarget struct {
	url   string
	token string
}

var (
	epgIndexCache   gzipCache[*epgIndex]
	epgLocSH        = loadShanghaiLoc()
	epgRefreshGroup singleflight.Group
	epgXMLGroup     singleflight.Group
)

func loadShanghaiLoc() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// DropEpgCache 清空内存与 Redis 中的 EPG 缓存
func DropEpgCache() {
	epgIndexCache.drop(config.LiveEpgIndexCacheKey, config.LiveEpgXMLCacheKey)
	epgRefreshGroup.Forget("refresh-epg")
	epgXMLGroup.Forget("build-epg-xml")
}

func loadEpgIndex() *epgIndex {
	idx, ok := epgIndexCache.get(config.LiveEpgIndexCacheKey, epgCacheTTL)
	if !ok {
		return nil
	}
	return idx
}

// GetEpgStats 返回当前 EPG 索引摘要信息
func (s *LiveService) GetEpgStats() model.LiveEpgStatsVO {
	idx := loadEpgIndex()
	if idx == nil {
		return model.LiveEpgStatsVO{}
	}
	return model.LiveEpgStatsVO{
		ChannelCount: idx.ChannelCount,
		ProgramCount: idx.ProgramCount,
		SourceCount:  idx.SourceCount,
		UpdatedAt:    idx.UpdatedAt,
		LastError:    idx.LastError,
	}
}

// HasEpgData 判断当前是否存在可用的 EPG 索引
func (s *LiveService) HasEpgData() bool {
	idx := loadEpgIndex()
	return idx != nil && idx.ProgramCount > 0
}

// WarmupEpgOnStartup 启动后异步回填存量 merge_key 并预热 EPG 索引，避免重启清缓存后长达数小时无节目单
func (s *LiveService) WarmupEpgOnStartup() {
	if db.Mdb == nil {
		return
	}
	if err := BackfillChannelMergeKeys(db.Mdb); err != nil {
		log.Printf("[LiveEPG] 启动回填 merge_key 失败: %v", err)
	}
	if loadEpgIndex() != nil {
		return
	}
	if !s.HasEnabledChannels() || len(collectEpgTargets()) == 0 {
		return
	}
	if _, err := s.RefreshEpg(); err != nil {
		log.Printf("[LiveEPG] 启动预热 EPG 失败: %v", err)
	}
}

// RefreshEpg 聚合已启用直播源的自定义 EPG 与 x-tvg-url，构建紧凑内存与 Redis 索引
func (s *LiveService) RefreshEpg() (model.LiveEpgStatsVO, error) {
	val, err, _ := epgRefreshGroup.Do("refresh-epg", func() (any, error) {
		return s.refreshEpgOnce()
	})
	if val == nil {
		return model.LiveEpgStatsVO{}, err
	}
	return val.(model.LiveEpgStatsVO), err
}

func (s *LiveService) refreshEpgOnce() (model.LiveEpgStatsVO, error) {
	verBefore := epgIndexCache.version()
	targets := collectEpgTargets()
	if len(targets) == 0 {
		idx := &epgIndex{
			UpdatedAt:    time.Now().Unix(),
			DisplayNames: map[string]string{},
			AliasToKey:   map[string]string{},
			ByKey:        map[string][]model.LiveEpgProgramVO{},
		}
		persistEpgIndexIfVersion(verBefore, idx)
		return model.LiveEpgStatsVO{UpdatedAt: idx.UpdatedAt}, nil
	}

	payload, err := s.GetPublicChannels()
	if err != nil {
		return s.GetEpgStats(), err
	}
	if len(payload.Channels) == 0 {
		return s.GetEpgStats(), nil
	}
	matcher := buildChannelEpgMatcher(payload.Channels)
	now := time.Now().In(epgLocSH)
	winStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, epgLocSH).Unix()
	winEnd := winStart + int64(defaultEpgRetainDays)*86400

	merged := make(map[string][]model.LiveEpgProgramVO, len(payload.Channels))
	displayNames := make(map[string]string, len(payload.Channels))
	aliasToKey := make(map[string]string, len(payload.Channels)*3)
	regAlias := func(alias, key string) {
		a := strings.ToLower(strings.TrimSpace(alias))
		if a == "" {
			return
		}
		if _, exists := aliasToKey[a]; !exists {
			aliasToKey[a] = key
		}
	}
	for _, ch := range payload.Channels {
		displayNames[ch.Key] = ch.Name
		regAlias(ch.Key, ch.Key)
		regAlias(ch.TvgID, ch.Key)
		regAlias(ch.TvgName, ch.Key)
		regAlias(ch.Name, ch.Key)
		regAlias(NormalizeChannelName(ch.TvgName), ch.Key)
		regAlias(NormalizeChannelName(ch.Name), ch.Key)
	}

	var errs []string
	var okSources int
	for _, t := range targets {
		data, _, fetchErr := liveGETBytes(nil, t.url, epgFetchTimeout, epgMaxBytes, t.token)
		if fetchErr != nil {
			errs = append(errs, fetchErr.Error())
			continue
		}
		chCnt, progCnt, parseErr := parseXMLTVInto(data, matcher, winStart, winEnd, merged)
		if parseErr != nil {
			errs = append(errs, parseErr.Error())
			continue
		}
		if chCnt > 0 || progCnt > 0 {
			okSources++
		}
	}

	if okSources == 0 && len(errs) > 0 {
		return s.GetEpgStats(), errors.New(strings.Join(errs, "；"))
	}

	totalPrograms := 0
	for k, progs := range merged {
		deduped := dedupeAndSortPrograms(progs)
		merged[k] = deduped
		totalPrograms += len(deduped)
	}
	// 上游返回成功但未匹配到任何节目（包括仅含 <channel> 骨架的 XML）时保留旧索引，避免瞬时异常清空节目单
	if totalPrograms == 0 {
		if prev := loadEpgIndex(); prev != nil && prev.ProgramCount > 0 {
			log.Printf("[LiveEPG] 本轮未匹配到有效节目单，保留旧 EPG 索引（%d 条）", prev.ProgramCount)
			return s.GetEpgStats(), nil
		}
	}

	lastErr := ""
	if len(errs) > 0 {
		lastErr = truncateErrMsg(strings.Join(errs, "；"))
	}
	idx := &epgIndex{
		UpdatedAt:    time.Now().Unix(),
		SourceCount:  okSources,
		ChannelCount: len(merged),
		ProgramCount: totalPrograms,
		LastError:    lastErr,
		DisplayNames: displayNames,
		AliasToKey:   aliasToKey,
		ByKey:        merged,
	}
	persistEpgIndexIfVersion(verBefore, idx)
	return model.LiveEpgStatsVO{
		ChannelCount: idx.ChannelCount,
		ProgramCount: idx.ProgramCount,
		SourceCount:  idx.SourceCount,
		UpdatedAt:    idx.UpdatedAt,
		LastError:    idx.LastError,
	}, nil
}

func persistEpgIndexIfVersion(verBefore uint64, idx *epgIndex) bool {
	if !epgIndexCache.setIfVersion(verBefore, config.LiveEpgIndexCacheKey, idx, epgCacheTTL) {
		return false
	}
	epgXMLGroup.Forget("build-epg-xml")
	if db.Rdb != nil {
		ctx, cancel := context.WithTimeout(db.Cxt, liveRedisOpTimeout)
		db.Rdb.Del(ctx, config.LiveEpgXMLCacheKey)
		cancel()
	}
	return true
}

func collectEpgTargets() []epgSourceTarget {
	var out []epgSourceTarget
	seen := make(map[string]struct{})
	add := func(raw string, token string) {
		u := strings.TrimSpace(raw)
		if u == "" || !utils.ValidURL(u) {
			return
		}
		if _, dup := seen[u]; dup {
			return
		}
		seen[u] = struct{}{}
		out = append(out, epgSourceTarget{
			url:   u,
			token: token,
		})
	}

	if db.Mdb != nil {
		if src, err := findManagedIPTVApiSource(); err == nil && src != nil && src.Enabled {
			if custom := strings.TrimSpace(src.CustomEpgURL); custom != "" {
				add(custom, tokenForSameOrigin(src.URI, custom, src.AuthToken))
			}
			for _, part := range strings.Split(src.EpgURL, ",") {
				add(part, tokenForSameOrigin(src.URI, part, src.AuthToken))
			}
		}
	}
	return out
}

type channelEpgMatcher struct {
	byTvgID map[string][]string
	byName  map[string][]string
	byNorm  map[string][]string
}

func buildChannelEpgMatcher(channels []model.LiveChannelVO) *channelEpgMatcher {
	m := &channelEpgMatcher{
		byTvgID: make(map[string][]string, len(channels)),
		byName:  make(map[string][]string, len(channels)),
		byNorm:  make(map[string][]string, len(channels)),
	}
	appendUnique := func(dst map[string][]string, k, chKey string) {
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "" {
			return
		}
		for _, exist := range dst[k] {
			if exist == chKey {
				return
			}
		}
		dst[k] = append(dst[k], chKey)
	}
	for _, ch := range channels {
		appendUnique(m.byTvgID, ch.TvgID, ch.Key)
		appendUnique(m.byName, ch.TvgName, ch.Key)
		appendUnique(m.byName, ch.Name, ch.Key)
		appendUnique(m.byNorm, ch.Key, ch.Key)
		appendUnique(m.byNorm, NormalizeChannelName(ch.TvgName), ch.Key)
		appendUnique(m.byNorm, NormalizeChannelName(ch.Name), ch.Key)
	}
	return m
}

func (m *channelEpgMatcher) matchChannel(xmlID string, displayNames []string) []string {
	var hits []string
	seen := make(map[string]struct{})
	add := func(keys []string) {
		for _, k := range keys {
			if _, ok := seen[k]; !ok {
				seen[k] = struct{}{}
				hits = append(hits, k)
			}
		}
	}
	if xmlID != "" {
		add(m.byTvgID[strings.ToLower(strings.TrimSpace(xmlID))])
		add(m.byName[strings.ToLower(strings.TrimSpace(xmlID))])
		add(m.byNorm[strings.ToLower(NormalizeChannelName(xmlID))])
	}
	for _, dn := range displayNames {
		add(m.byName[strings.ToLower(strings.TrimSpace(dn))])
		add(m.byNorm[strings.ToLower(NormalizeChannelName(dn))])
	}
	return hits
}

// GetEpgNow 批量获取频道的当前在播与下一节目（要求显式传入 keys，单次上限 maxEpgNowKeys，O(log P) 二分查找）
func (s *LiveService) GetEpgNow(keys []string) map[string]model.LiveEpgNowVO {
	res := make(map[string]model.LiveEpgNowVO)
	if len(keys) == 0 {
		return res
	}
	idx := loadEpgIndex()
	if idx == nil || len(idx.ByKey) == 0 {
		return res
	}
	now := time.Now().Unix()
	pick := func(key string) {
		progs := idx.ByKey[key]
		if len(progs) == 0 {
			return
		}
		// progs 已按 Start 升序排列：二分定位首个 Start > now 的节目
		pos := sort.Search(len(progs), func(i int) bool {
			return progs[i].Start > now
		})
		curIdx := -1
		if pos > 0 {
			for j := pos - 1; j >= 0 && j >= pos-8; j-- {
				if progs[j].Start <= now && now < progs[j].End {
					curIdx = j
					break
				}
			}
		}
		var vo model.LiveEpgNowVO
		if curIdx >= 0 {
			cur := progs[curIdx]
			vo.Current = &cur
			if cur.End > cur.Start {
				vo.Progress = float64(now-cur.Start) / float64(cur.End-cur.Start)
			}
			if pos < len(progs) {
				nxt := progs[pos]
				vo.Next = &nxt
			}
			res[key] = vo
			return
		}
		if pos < len(progs) {
			nxt := progs[pos]
			vo.Next = &nxt
			res[key] = vo
		}
	}
	seen := make(map[string]struct{}, min(len(keys), maxEpgNowKeys))
	for _, raw := range keys {
		k := strings.TrimSpace(raw)
		if k == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		pick(k)
		if len(seen) >= maxEpgNowKeys {
			break
		}
	}
	return res
}

// GetChannelEpg 获取单频道指定日期（YYYY-MM-DD，默认当天）的节目单
func (s *LiveService) GetChannelEpg(key, dateStr string) model.LiveEpgChannelPayload {
	day := parseTargetDay(dateStr)
	out := model.LiveEpgChannelPayload{
		Key:      strings.TrimSpace(key),
		Date:     day.Format("2006-01-02"),
		Programs: []model.LiveEpgProgramVO{},
	}
	idx := loadEpgIndex()
	if idx == nil || len(idx.ByKey) == 0 {
		return out
	}
	resolved := idx.resolveKey(out.Key)
	progs := idx.ByKey[resolved]
	if len(progs) > 0 {
		out.Key = resolved
	}
	dayStart := day.Unix()
	dayEnd := dayStart + 86400
	for _, p := range progs {
		if p.End <= dayStart || p.Start >= dayEnd {
			continue
		}
		out.Programs = append(out.Programs, p)
	}
	return out
}

func parseTargetDay(dateStr string) time.Time {
	s := strings.TrimSpace(dateStr)
	if s != "" {
		if t, err := time.ParseInLocation("2006-01-02", s, epgLocSH); err == nil {
			return t
		}
	}
	now := time.Now().In(epgLocSH)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, epgLocSH)
}
