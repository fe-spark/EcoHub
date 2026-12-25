package live

import (
	"sort"
	"strings"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/mediaproxy"
	"server/internal/model"

	"gorm.io/gorm"
)

const (
	defaultLivePageSize = 80
	maxLivePageSize     = 2000
)

// GetPublicChannels 获取聚合后的前台可用直播分组与多线路频道列表
func (s *LiveService) GetPublicChannels() (model.LiveChannelsPayload, error) {
	if db.Mdb == nil {
		return model.LiveChannelsPayload{Groups: []model.LiveGroupVO{}, Channels: []model.LiveChannelVO{}}, nil
	}
	if snap, ok := liveChannelsCache.get(config.LiveChannelsCacheKey, liveCacheTTL); ok {
		return snap, nil
	}

	val, err, _ := liveSfGroup.Do("public-channels", func() (any, error) {
		if snap, ok := liveChannelsCache.get(config.LiveChannelsCacheKey, liveCacheTTL); ok {
			return snap, nil
		}
		verBefore := liveChannelsCache.version()
		payload, buildErr := buildPublicChannelsFromDB(verBefore)
		if buildErr != nil {
			return model.LiveChannelsPayload{}, buildErr
		}
		liveChannelsCache.setIfVersion(verBefore, config.LiveChannelsCacheKey, payload, liveCacheTTL)
		return payload, nil
	})
	if err != nil {
		return model.LiveChannelsPayload{}, err
	}
	return val.(model.LiveChannelsPayload), nil
}

// GetPublicChannelsPage 按分组、关键词和页码返回分页后的前台直播频道列表
func (s *LiveService) GetPublicChannelsPage(group, keyword string, page, pageSize int) (model.LiveChannelsPagePayload, error) {
	payload, err := s.GetPublicChannels()
	if err != nil {
		return model.LiveChannelsPagePayload{}, err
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
			if kw != "" {
				hit := strings.Contains(strings.ToLower(ch.Name), kw) ||
					strings.Contains(strings.ToLower(ch.GroupName), kw)
				if !hit {
					continue
				}
			}
			matched = append(matched, ch)
		}
	}

	total := len(matched)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := min(start+pageSize, total)

	pageItems := make([]model.LiveChannelVO, end-start)
	copy(pageItems, matched[start:end])
	for i := range pageItems {
		if !strings.HasPrefix(pageItems[i].Logo, "/api/live/logo/") {
			pageItems[i].Logo = mediaproxy.WrapMediaURL(pageItems[i].Logo)
		}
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

func resolveChannelMergeKey(tvgName, normName, name string) string {
	if key := NormalizeChannelName(tvgName); key != "" {
		return key
	}
	if key := strings.TrimSpace(normName); key != "" {
		return key
	}
	if key := NormalizeChannelName(name); key != "" {
		return key
	}
	return name
}

// BackfillChannelMergeKeys 按主键游标分批为存量缺少 merge_key 的直播频道回填归并键（幂等、防 N+1）
func BackfillChannelMergeKeys(gdb *gorm.DB) error {
	if gdb == nil {
		return nil
	}
	const batchSize = 500
	var lastID uint
	for {
		var rows []struct {
			ID       uint
			TvgName  string
			NormName string
			Name     string
		}
		if err := gdb.Model(&model.LiveChannel{}).
			Select("id, tvg_name, norm_name, name").
			Where("id > ? AND merge_key = ''", lastID).
			Order("id asc").
			Limit(batchSize).
			Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		lastID = rows[len(rows)-1].ID

		var sqlCase strings.Builder
		sqlCase.WriteString("CASE id")
		args := make([]any, 0, len(rows)*2)
		ids := make([]uint, 0, len(rows))
		for _, r := range rows {
			mk := truncateRunes(resolveChannelMergeKey(r.TvgName, r.NormName, r.Name), 128)
			sqlCase.WriteString(" WHEN ? THEN ?")
			args = append(args, r.ID, mk)
			ids = append(ids, r.ID)
		}
		sqlCase.WriteString(" END")

		liveWriteMu.Lock()
		txErr := gdb.Model(&model.LiveChannel{}).
			Where("id IN ? AND merge_key = ''", ids).
			Update("merge_key", gorm.Expr(sqlCase.String(), args...)).Error
		liveWriteMu.Unlock()
		if txErr != nil {
			return txErr
		}
		if len(rows) < batchSize {
			return nil
		}
	}
}

func buildPublicChannelsFromDB(verBefore uint64) (model.LiveChannelsPayload, error) {
	empty := model.LiveChannelsPayload{
		Groups:   []model.LiveGroupVO{},
		Channels: []model.LiveChannelVO{},
	}

	src, err := findManagedIPTVApiSource()
	if err != nil {
		return empty, err
	}
	if src == nil || !src.Enabled {
		resetProxiedLogosIfVersion(verBefore, make(map[string]logoProxyEntry))
		return empty, nil
	}

	channelIdxByKey := make(map[string]int, 128)
	streamSeen := make(map[string]map[string]struct{}, 128)
	channels := make([]model.LiveChannelVO, 0, 128)
	nextLogoMap := make(map[string]logoProxyEntry)

	var rows []model.LiveChannel
	if err := db.Mdb.
		Select("group_name, name, norm_name, logo, tvg_id, tvg_name, stream_url").
		Where("source_id = ? AND enabled = ?", src.ID, true).
		Order("sort asc, id asc").
		Find(&rows).Error; err != nil {
		return empty, err
	}

	for _, ch := range rows {
		group := normalizeGroupName(ch.GroupName)
		// 优先按规范化 tvg-name 归并，避免同频道因显示名带不同后缀被拆成多个单线频道
		key := resolveChannelMergeKey(ch.TvgName, ch.NormName, ch.Name)

		logoVal := strings.TrimSpace(ch.Logo)
		// 跨源内网台标禁止继承 allowPrivateNet；公网 HTTP 台标走公网安全拨号反代解决混合内容
		if allowLogoPrivate, needProxy := resolveLogoProxyPolicy(src.URI, logoVal, src.AllowPrivateNet); needProxy {
			h := computeLogoHash(logoVal)
			if _, exists := nextLogoMap[h]; exists || len(nextLogoMap) < maxLogoEntries {
				nextLogoMap[h] = logoProxyEntry{
					targetURL:    logoVal,
					allowPrivate: allowLogoPrivate,
					token:        tokenForSameOrigin(src.URI, logoVal, src.AuthToken),
				}
				logoVal = "/api/live/logo/" + h
			}
		}

		idx, exists := channelIdxByKey[key]
		if !exists {
			idx = len(channels)
			channelIdxByKey[key] = idx
			streamSeen[key] = make(map[string]struct{}, 2)
			channels = append(channels, model.LiveChannelVO{
				Key:       key,
				GroupName: group,
				Name:      ch.Name,
				Logo:      logoVal,
				TvgID:     ch.TvgID,
				TvgName:   ch.TvgName,
				Streams:   []model.LiveStreamVO{},
			})
		} else {
			if channels[idx].Logo == "" && logoVal != "" {
				channels[idx].Logo = logoVal
			}
			if channels[idx].TvgID == "" && ch.TvgID != "" {
				channels[idx].TvgID = ch.TvgID
			}
			if channels[idx].TvgName == "" && ch.TvgName != "" {
				channels[idx].TvgName = ch.TvgName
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

	resetProxiedLogosIfVersion(verBefore, nextLogoMap)
	if len(channels) == 0 {
		return empty, nil
	}

	groupCount := make(map[string]int)
	groupOrder := make([]string, 0, 16)
	for i := range channels {
		ch := &channels[i]
		if _, seen := groupCount[ch.GroupName]; !seen {
			groupOrder = append(groupOrder, ch.GroupName)
		}
		groupCount[ch.GroupName]++
	}

	// “其他”分组固定沉底排在末尾，其余分组保持上游顺序
	if len(groupOrder) > 1 {
		sort.SliceStable(groupOrder, func(i, j int) bool {
			return groupOrder[i] != defaultLiveGroup && groupOrder[j] == defaultLiveGroup
		})
		groupRank := make(map[string]int, len(groupOrder))
		for i, name := range groupOrder {
			groupRank[name] = i
		}
		sort.SliceStable(channels, func(i, j int) bool {
			return groupRank[channels[i].GroupName] < groupRank[channels[j].GroupName]
		})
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
	if snap, ok := liveChannelsCache.getMem(); ok {
		return len(snap.Channels) > 0
	}
	src, err := findManagedIPTVApiSource()
	if err != nil || src == nil || !src.Enabled {
		return false
	}
	var chID uint
	err = db.Mdb.Model(&model.LiveChannel{}).
		Select("id").
		Where("source_id = ? AND enabled = ?", src.ID, true).
		Limit(1).
		Scan(&chID).Error
	return err == nil && chID > 0
}
