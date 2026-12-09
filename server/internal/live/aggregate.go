package live

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/mediaproxy"
	"server/internal/model"
)

const (
	defaultLivePageSize = 80
	maxLivePageSize     = 200
)

type liveBuildResult struct {
	payload model.LiveChannelsPayload
	stale   bool
}

func loadLiveMemCache() (model.LiveChannelsPayload, bool) {
	now := time.Now()
	liveCacheMu.Lock()
	defer liveCacheMu.Unlock()
	if !liveMemSnapshot.valid ||
		liveMemSnapshot.ver != liveCacheVer.Load() ||
		liveMemSnapshot.mdb != db.Mdb ||
		liveMemSnapshot.rdb != db.Rdb ||
		now.After(liveMemSnapshot.expiresAt) {
		return model.LiveChannelsPayload{}, false
	}
	return liveMemSnapshot.payload, true
}

func encodeLiveCacheBytes(payload model.LiveChannelsPayload) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeLiveCacheBytes(raw []byte) (model.LiveChannelsPayload, error) {
	var payload model.LiveChannelsPayload
	data := raw
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return payload, err
		}
		defer gz.Close()
		uncompressed, err := io.ReadAll(gz)
		if err != nil {
			return payload, err
		}
		data = uncompressed
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return payload, err
	}
	return payload, nil
}

func readLiveRedisCache() (model.LiveChannelsPayload, bool) {
	if db.Rdb == nil {
		return model.LiveChannelsPayload{}, false
	}
	verBefore := liveCacheVer.Load()
	mdbSnap, rdbSnap := db.Mdb, db.Rdb
	raw, err := rdbSnap.Get(db.Cxt, config.LiveChannelsCacheKey).Bytes()
	if err != nil || len(raw) == 0 {
		return model.LiveChannelsPayload{}, false
	}
	cached, err := decodeLiveCacheBytes(raw)
	if err != nil {
		return model.LiveChannelsPayload{}, false
	}

	liveCacheMu.Lock()
	if liveCacheVer.Load() == verBefore && db.Mdb == mdbSnap && db.Rdb == rdbSnap {
		liveMemSnapshot = liveCacheSnapshot{
			ver:       verBefore,
			valid:     true,
			expiresAt: time.Now().Add(liveCacheTTL),
			mdb:       mdbSnap,
			rdb:       rdbSnap,
			payload:   cached,
		}
	}
	liveCacheMu.Unlock()
	return cached, true
}

func storeLiveCacheIfCurrent(verBefore uint64, payload model.LiveChannelsPayload) bool {
	var encoded []byte
	if db.Rdb != nil {
		if data, err := encodeLiveCacheBytes(payload); err == nil {
			encoded = data
		}
	}

	liveCacheMu.Lock()
	defer liveCacheMu.Unlock()
	if liveCacheVer.Load() != verBefore {
		return true
	}
	liveMemSnapshot = liveCacheSnapshot{
		ver:       verBefore,
		valid:     true,
		expiresAt: time.Now().Add(liveCacheTTL),
		mdb:       db.Mdb,
		rdb:       db.Rdb,
		payload:   payload,
	}
	if db.Rdb != nil && len(encoded) > 0 {
		db.Rdb.Set(db.Cxt, config.LiveChannelsCacheKey, encoded, liveCacheTTL)
	}
	return false
}

// GetPublicChannels 获取聚合后的前台可用直播分组与多线路频道列表
func (s *LiveService) GetPublicChannels() (model.LiveChannelsPayload, error) {
	if db.Mdb == nil {
		return model.LiveChannelsPayload{Groups: []model.LiveGroupVO{}, Channels: []model.LiveChannelVO{}}, nil
	}
	if snap, ok := loadLiveMemCache(); ok {
		return snap, nil
	}
	if cached, ok := readLiveRedisCache(); ok {
		return cached, nil
	}

	val, err, _ := liveSfGroup.Do("public-channels", func() (any, error) {
		verBefore := liveCacheVer.Load()
		if snap, ok := loadLiveMemCache(); ok {
			return liveBuildResult{payload: snap}, nil
		}
		if cached, ok := readLiveRedisCache(); ok {
			return liveBuildResult{payload: cached}, nil
		}
		payload, buildErr := buildPublicChannelsFromDB()
		if buildErr != nil {
			return liveBuildResult{}, buildErr
		}
		stale := storeLiveCacheIfCurrent(verBefore, payload)
		return liveBuildResult{payload: payload, stale: stale}, nil
	})
	if err != nil {
		return model.LiveChannelsPayload{}, err
	}
	res := val.(liveBuildResult)
	if res.stale {
		return buildPublicChannelsFromDB()
	}
	return res.payload, nil
}

// GetPublicChannelsPage 按分组、关键词和页码返回分页后的前台直播频道列表；
// httpsOnly 为 true 时仅保留非明文 http:// 线路（用于 HTTPS 部署环境避免浏览器混合内容拦截）。
func (s *LiveService) GetPublicChannelsPage(group, keyword string, page, pageSize int, httpsOnly bool) (model.LiveChannelsPagePayload, error) {
	payload, err := s.GetPublicChannels()
	if err != nil {
		return model.LiveChannelsPagePayload{}, err
	}
	if httpsOnly {
		payload = filterChannelsForHTTPS(payload)
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultLivePageSize
	}
	if pageSize > maxLivePageSize {
		pageSize = maxLivePageSize
	}

	grp := strings.TrimSpace(group)
	if grp == "__all__" {
		grp = ""
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))

	var matched []model.LiveChannelVO
	if grp == "" && kw == "" {
		matched = payload.Channels
	} else {
		matched = make([]model.LiveChannelVO, 0, min(len(payload.Channels), pageSize))
		for _, ch := range payload.Channels {
			if grp != "" && ch.GroupName != grp {
				continue
			}
			if kw != "" &&
				!strings.Contains(strings.ToLower(ch.Name), kw) &&
				!strings.Contains(strings.ToLower(ch.GroupName), kw) {
				continue
			}
			matched = append(matched, ch)
		}
	}

	total := len(matched)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}

	pageItems := make([]model.LiveChannelVO, end-start)
	copy(pageItems, matched[start:end])
	for i := range pageItems {
		pageItems[i].Logo = mediaproxy.WrapMediaURL(pageItems[i].Logo)
	}

	groups := payload.Groups
	if groups == nil {
		groups = []model.LiveGroupVO{}
	}

	return model.LiveChannelsPagePayload{
		Groups:        groups,
		Channels:      pageItems,
		Total:         total,
		TotalChannels: len(payload.Channels),
		Page:          page,
		PageSize:      pageSize,
		HasMore:       end < total,
	}, nil
}

func isPlainHTTPStreamURL(raw string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "http://")
}

func filterChannelsForHTTPS(payload model.LiveChannelsPayload) model.LiveChannelsPayload {
	if len(payload.Channels) == 0 {
		return payload
	}
	channels := make([]model.LiveChannelVO, 0, len(payload.Channels))
	groupCount := make(map[string]int, len(payload.Groups))
	for _, ch := range payload.Channels {
		allowed := make([]model.LiveStreamVO, 0, len(ch.Streams))
		for _, st := range ch.Streams {
			if isPlainHTTPStreamURL(st.URL) {
				continue
			}
			allowed = append(allowed, st)
		}
		if len(allowed) == 0 {
			continue
		}
		chCopy := ch
		chCopy.Streams = allowed
		channels = append(channels, chCopy)
		groupCount[ch.GroupName]++
	}
	groups := make([]model.LiveGroupVO, 0, len(payload.Groups))
	for _, grp := range payload.Groups {
		if cnt := groupCount[grp.Name]; cnt > 0 {
			groups = append(groups, model.LiveGroupVO{
				Name:  grp.Name,
				Count: cnt,
			})
		}
	}
	return model.LiveChannelsPayload{
		Groups:   groups,
		Channels: channels,
	}
}

func buildPublicChannelsFromDB() (model.LiveChannelsPayload, error) {
	empty := model.LiveChannelsPayload{
		Groups:   []model.LiveGroupVO{},
		Channels: []model.LiveChannelVO{},
	}
	var sources []model.LiveSource
	if err := db.Mdb.Where("enabled = ?", true).Order("sort asc, id asc").Find(&sources).Error; err != nil {
		if isMissingLiveTableErr(err) {
			return empty, nil
		}
		return empty, err
	}
	if len(sources) == 0 {
		return empty, nil
	}

	// 按源配置的优先级逐源读取并归并同名频道
	channelIdxByKey := make(map[string]int, 128)
	streamSeen := make(map[string]map[string]struct{}, 128)
	channels := make([]model.LiveChannelVO, 0, 128)
	groupCount := make(map[string]int)
	groupOrder := make([]string, 0, 16)

	for _, src := range sources {
		var rows []model.LiveChannel
		if err := db.Mdb.
			Select("group_name, name, norm_name, logo, tvg_id, stream_url").
			Where("source_id = ? AND enabled = ?", src.ID, true).
			Order("sort asc, id asc").
			Find(&rows).Error; err != nil {
			if isMissingLiveTableErr(err) {
				return empty, nil
			}
			return empty, err
		}

		for _, ch := range rows {
			norm := ch.NormName
			if norm == "" {
				norm = NormalizeChannelName(ch.Name)
			}
			if norm == "" {
				norm = ch.Name
			}
			group := strings.TrimSpace(ch.GroupName)
			if group == "" {
				group = defaultLiveGroup
			}

			// 同归并键跨分组归入首次出现分组，避免同一卫视在不同源分入不同组被拆散
			key := norm
			idx, exists := channelIdxByKey[key]
			if !exists {
				idx = len(channels)
				channelIdxByKey[key] = idx
				streamSeen[key] = make(map[string]struct{}, 2)
				channels = append(channels, model.LiveChannelVO{
					Key:       key,
					GroupName: group,
					Name:      ch.Name,
					Logo:      strings.TrimSpace(ch.Logo),
					TvgID:     ch.TvgID,
					Streams:   []model.LiveStreamVO{},
				})
				if _, seenGroup := groupCount[group]; !seenGroup {
					groupOrder = append(groupOrder, group)
				}
				groupCount[group]++
			} else {
				if channels[idx].Logo == "" && ch.Logo != "" {
					channels[idx].Logo = strings.TrimSpace(ch.Logo)
				}
				if channels[idx].TvgID == "" && ch.TvgID != "" {
					channels[idx].TvgID = ch.TvgID
				}
			}

			if _, dupURL := streamSeen[key][ch.StreamURL]; dupURL {
				continue
			}
			streamSeen[key][ch.StreamURL] = struct{}{}
			channels[idx].Streams = append(channels[idx].Streams, model.LiveStreamVO{
				SourceID:   src.ID,
				SourceName: src.Name,
				URL:        ch.StreamURL,
				IsM3u8:     IsLikelyM3U8(ch.StreamURL),
			})
		}
	}

	if len(channels) == 0 {
		return empty, nil
	}

	groups := make([]model.LiveGroupVO, 0, len(groupOrder))
	for _, name := range groupOrder {
		groups = append(groups, model.LiveGroupVO{
			Name:  name,
			Count: groupCount[name],
		})
	}

	return model.LiveChannelsPayload{
		Groups:   groups,
		Channels: channels,
	}, nil
}

// HasEnabledChannels 判断当前是否存在可用的直播频道
func (s *LiveService) HasEnabledChannels() bool {
	if db.Mdb == nil {
		return false
	}
	if snap, ok := loadLiveMemCache(); ok {
		return len(snap.Channels) > 0
	}
	var sourceIDs []uint
	if err := db.Mdb.Model(&model.LiveSource{}).Where("enabled = ?", true).Pluck("id", &sourceIDs).Error; err != nil {
		return false
	}
	if len(sourceIDs) == 0 {
		return false
	}
	var chID uint
	err := db.Mdb.Model(&model.LiveChannel{}).
		Select("id").
		Where("source_id IN ? AND enabled = ?", sourceIDs, true).
		Limit(1).
		Scan(&chID).Error
	return err == nil && chID > 0
}

// WriteProvideLiveText 流式输出供 TVBox 或播放器订阅的直播列表文本
func (s *LiveService) WriteProvideLiveText(w io.Writer, format string) error {
	payload, err := s.GetPublicChannels()
	if err != nil {
		return err
	}
	return writeProvideLivePayload(w, payload, format)
}

var (
	lineBreakReplacer = strings.NewReplacer("\r", " ", "\n", " ")
	txtFieldReplacer  = strings.NewReplacer("\r", " ", "\n", " ", ",", "，")
)

func writeProvideLivePayload(w io.Writer, payload model.LiveChannelsPayload, format string) error {
	if strings.EqualFold(strings.TrimSpace(format), model.LiveSourceKindM3U) {
		if _, err := io.WriteString(w, "#EXTM3U\n"); err != nil {
			return err
		}
		for _, ch := range payload.Channels {
			displayName := strings.TrimSpace(lineBreakReplacer.Replace(ch.Name))
			wrappedLogo := mediaproxy.WrapMediaURL(ch.Logo)
			for _, st := range ch.Streams {
				if _, err := fmt.Fprintf(
					w,
					"#EXTINF:-1 tvg-id=%q tvg-name=%q tvg-logo=%q group-title=%q,%s\n%s\n",
					strings.TrimSpace(lineBreakReplacer.Replace(ch.TvgID)),
					displayName,
					wrappedLogo,
					strings.TrimSpace(lineBreakReplacer.Replace(ch.GroupName)),
					displayName,
					st.URL,
				); err != nil {
					return err
				}
			}
		}
		return nil
	}

	channelsByGroup := make(map[string][]model.LiveChannelVO, len(payload.Groups))
	for _, ch := range payload.Channels {
		channelsByGroup[ch.GroupName] = append(channelsByGroup[ch.GroupName], ch)
	}
	for i, grp := range payload.Groups {
		if i > 0 {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(w, "%s,#genre#\n", strings.TrimSpace(txtFieldReplacer.Replace(grp.Name))); err != nil {
			return err
		}
		for _, ch := range channelsByGroup[grp.Name] {
			safeName := strings.TrimSpace(txtFieldReplacer.Replace(ch.Name))
			for _, st := range ch.Streams {
				if _, err := fmt.Fprintf(w, "%s,%s\n", safeName, st.URL); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// BuildProvideLiveText 生成供 TVBox 或播放器订阅的直播列表文本
func (s *LiveService) BuildProvideLiveText(format string) (string, error) {
	var b strings.Builder
	if err := s.WriteProvideLiveText(&b, format); err != nil {
		return "", err
	}
	return b.String(), nil
}
