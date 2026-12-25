package live

import (
	"errors"
	"sort"
	"strings"

	"server/internal/infra/db"
	"server/internal/model"

	"gorm.io/gorm"
)

const (
	defaultManageLivePageSize = 10
	maxManageLivePageSize     = 200
)

// ListManageChannels 按频道聚合分页查询当前托管 IPTV-API 源（含分组频道计数与 EPG 概览）
func (s *LiveService) ListManageChannels(group, keyword, enabledFilter string, page, pageSize int) (model.LiveManageChannelsPayload, error) {
	empty := model.LiveManageChannelsPayload{
		Groups:   []model.LiveGroupVO{},
		Items:    []model.LiveManageChannelGroupVO{},
		Page:     1,
		PageSize: defaultManageLivePageSize,
		EpgStats: s.GetEpgStats(),
	}
	if db.Mdb == nil {
		return empty, errors.New("数据库未连接")
	}
	src, err := findManagedIPTVApiSource()
	if err != nil {
		return empty, err
	}
	if src == nil {
		return empty, nil
	}

	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultManageLivePageSize
	}
	if pageSize > maxManageLivePageSize {
		pageSize = maxManageLivePageSize
	}
	empty.Page = page
	empty.PageSize = pageSize

	var rows []model.LiveChannel
	if err := db.Mdb.
		Where("source_id = ?", src.ID).
		Order("sort asc, id asc").
		Find(&rows).Error; err != nil {
		return empty, err
	}
	if len(rows) == 0 {
		return empty, nil
	}

	// 按与前台一致的 merge_key 归并为频道列表
	channelIdxByKey := make(map[string]int, len(rows)/2+1)
	aggregated := make([]model.LiveManageChannelGroupVO, 0, len(rows)/2+1)
	for _, row := range rows {
		mk := strings.TrimSpace(row.MergeKey)
		if mk == "" {
			mk = truncateRunes(resolveChannelMergeKey(row.TvgName, row.NormName, row.Name), 128)
		}
		grpName := normalizeGroupName(row.GroupName)
		idx, exists := channelIdxByKey[mk]
		if !exists {
			idx = len(aggregated)
			channelIdxByKey[mk] = idx
			aggregated = append(aggregated, model.LiveManageChannelGroupVO{
				Key:       mk,
				Name:      row.Name,
				GroupName: grpName,
				Logo:      strings.TrimSpace(row.Logo),
				Sort:      row.Sort,
				Streams:   make([]model.LiveChannel, 0, 2),
			})
		} else if aggregated[idx].Logo == "" && strings.TrimSpace(row.Logo) != "" {
			aggregated[idx].Logo = strings.TrimSpace(row.Logo)
		}
		ch := &aggregated[idx]
		ch.Streams = append(ch.Streams, row)
		ch.TotalCount++
		if row.Enabled {
			ch.EnabledCount++
			ch.Enabled = true
		}
		if row.Customized {
			ch.Customized = true
		}
	}

	// 汇总全部分组频道数，“其他”沉底与前台保持一致
	groupCount := make(map[string]int, 16)
	groupOrder := make([]string, 0, 16)
	for i := range aggregated {
		g := aggregated[i].GroupName
		if _, seen := groupCount[g]; !seen {
			groupOrder = append(groupOrder, g)
		}
		groupCount[g]++
	}
	if len(groupOrder) > 1 {
		sort.SliceStable(groupOrder, func(i, j int) bool {
			return groupOrder[i] != defaultLiveGroup && groupOrder[j] == defaultLiveGroup
		})
	}
	groups := make([]model.LiveGroupVO, 0, len(groupOrder))
	for _, g := range groupOrder {
		groups = append(groups, model.LiveGroupVO{Name: g, Count: groupCount[g]})
	}

	// 按分组、关键词、启停状态过滤聚合后的频道
	grpFilter := strings.TrimSpace(group)
	kw := strings.ToLower(strings.TrimSpace(keyword))
	enabledMode := strings.ToLower(strings.TrimSpace(enabledFilter))

	filtered := make([]model.LiveManageChannelGroupVO, 0, len(aggregated))
	for _, ch := range aggregated {
		if grpFilter != "" && ch.GroupName != grpFilter {
			continue
		}
		switch enabledMode {
		case "true", "1":
			if !ch.Enabled {
				continue
			}
		case "false", "0":
			if ch.Enabled {
				continue
			}
		}
		if kw != "" {
			hit := strings.Contains(strings.ToLower(ch.Name), kw) ||
				strings.Contains(strings.ToLower(ch.GroupName), kw)
			if !hit {
				for _, st := range ch.Streams {
					if strings.Contains(strings.ToLower(st.Name), kw) ||
						strings.Contains(strings.ToLower(st.StreamURL), kw) {
						hit = true
						break
					}
				}
			}
			if !hit {
				continue
			}
		}
		filtered = append(filtered, ch)
	}

	total := len(filtered)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := min(start+pageSize, total)
	pageItems := filtered[start:end]

	return model.LiveManageChannelsPayload{
		Groups:   groups,
		Items:    pageItems,
		Total:    int64(total),
		Page:     page,
		PageSize: pageSize,
		EpgStats: empty.EpgStats,
	}, nil
}

// UpdateManageChannel 编辑单条频道线路并标记 customized=true，确保后续同步保留改动
func (s *LiveService) UpdateManageChannel(id uint, req model.LiveChannelUpdateReq) (model.LiveChannel, error) {
	if db.Mdb == nil {
		return model.LiveChannel{}, errors.New("数据库未连接")
	}
	src, err := findManagedIPTVApiSource()
	if err != nil {
		return model.LiveChannel{}, err
	}
	if src == nil {
		return model.LiveChannel{}, errors.New("IPTV-API 源不存在")
	}

	name := truncateRunes(strings.TrimSpace(req.Name), 128)
	if name == "" {
		return model.LiveChannel{}, errors.New("频道名称不能为空")
	}
	groupName := truncateRunes(normalizeGroupName(req.GroupName), 64)
	normName := truncateRunes(NormalizeChannelName(name), 128)
	if normName == "" {
		normName = name
	}
	rawLogo := strings.TrimSpace(req.Logo)
	logo := ""
	if rawLogo != "" {
		logo = sanitizeLogoURL(rawLogo)
		if logo == "" {
			return model.LiveChannel{}, errors.New("台标地址无效")
		}
	}

	liveWriteMu.Lock()
	defer liveWriteMu.Unlock()

	var ch model.LiveChannel
	if err := db.Mdb.Where("id = ? AND source_id = ?", id, src.ID).First(&ch).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.LiveChannel{}, errors.New("频道线路不存在")
		}
		return model.LiveChannel{}, err
	}

	metaChanged := ch.Name != name || ch.GroupName != groupName || ch.Logo != logo || ch.Sort != req.Sort
	nextCustomized := ch.Customized || metaChanged
	mergeKey := truncateRunes(resolveChannelMergeKey(ch.TvgName, normName, name), 128)
	updates := map[string]any{
		"name":       name,
		"norm_name":  normName,
		"merge_key":  mergeKey,
		"group_name": groupName,
		"logo":       logo,
		"sort":       req.Sort,
		"enabled":    req.Enabled,
		"customized": nextCustomized,
	}
	if err := db.Mdb.Model(&model.LiveChannel{}).Where("id = ?", ch.ID).Updates(updates).Error; err != nil {
		return model.LiveChannel{}, err
	}
	ch.Name = name
	ch.NormName = normName
	ch.MergeKey = mergeKey
	ch.GroupName = groupName
	ch.Logo = logo
	ch.Sort = req.Sort
	ch.Enabled = req.Enabled
	ch.Customized = nextCustomized

	DropLiveCache()
	return ch, nil
}

// BatchSetChannelsEnabled 按线路 ID、聚合频道 mergeKeys 或分组批量启停（不标记 customized=true）
func (s *LiveService) BatchSetChannelsEnabled(req model.LiveChannelBatchEnabledReq) (int64, error) {
	if db.Mdb == nil {
		return 0, errors.New("数据库未连接")
	}
	src, err := findManagedIPTVApiSource()
	if err != nil {
		return 0, err
	}
	if src == nil {
		return 0, errors.New("IPTV-API 源不存在")
	}

	mergeKeys := make([]string, 0, len(req.MergeKeys))
	for _, k := range req.MergeKeys {
		if trimmed := strings.TrimSpace(k); trimmed != "" {
			mergeKeys = append(mergeKeys, trimmed)
		}
	}
	grp := strings.TrimSpace(req.Group)
	if len(req.IDs) == 0 && len(mergeKeys) == 0 && grp == "" {
		return 0, errors.New("请指定要操作的频道、线路或分组")
	}

	liveWriteMu.Lock()
	defer liveWriteMu.Unlock()

	q := db.Mdb.Model(&model.LiveChannel{}).Where("source_id = ?", src.ID)
	switch {
	case len(req.IDs) > 0:
		q = q.Where("id IN ?", req.IDs)
	case len(mergeKeys) > 0:
		q = q.Where("merge_key IN ?", mergeKeys)
	default:
		q = q.Where("group_name = ?", grp)
	}
	res := q.Update("enabled", req.Enabled)
	if res.Error != nil {
		return 0, res.Error
	}
	if res.RowsAffected > 0 {
		DropLiveCache()
	}
	return res.RowsAffected, nil
}

// ResetChannelsCustomized 清除手动维护标记并立即从上游同步还原默认配置
func (s *LiveService) ResetChannelsCustomized(req model.LiveChannelResetReq) (int64, string, error) {
	if db.Mdb == nil {
		return 0, "", errors.New("数据库未连接")
	}
	src, err := findManagedIPTVApiSource()
	if err != nil {
		return 0, "", err
	}
	if src == nil {
		return 0, "", errors.New("IPTV-API 源不存在")
	}

	mergeKeys := make([]string, 0, len(req.MergeKeys))
	for _, k := range req.MergeKeys {
		if trimmed := strings.TrimSpace(k); trimmed != "" {
			mergeKeys = append(mergeKeys, trimmed)
		}
	}
	if len(req.IDs) == 0 && len(mergeKeys) == 0 {
		return 0, "", errors.New("请指定要恢复的频道或线路")
	}

	canSync := src.Enabled && strings.TrimSpace(src.URI) != ""
	if canSync {
		// 先抢占同步锁，避免撞锁时提前清除 customized 标记导致用户改动丢失
		if !liveSyncRunning.CompareAndSwap(false, true) {
			return 0, "同步执行中", nil
		}
		defer s.releaseLiveSyncLock()
	}

	var targetIDs []uint
	liveWriteMu.Lock()
	q := db.Mdb.Model(&model.LiveChannel{}).
		Where("source_id = ? AND customized = ?", src.ID, true)
	if len(req.IDs) > 0 {
		q = q.Where("id IN ?", req.IDs)
	} else {
		q = q.Where("merge_key IN ?", mergeKeys)
	}
	if err := q.Pluck("id", &targetIDs).Error; err != nil {
		liveWriteMu.Unlock()
		return 0, "", err
	}
	if len(targetIDs) == 0 {
		liveWriteMu.Unlock()
		return 0, "", nil
	}
	// 仅还原元数据（名称/分组/排序/台标），保留独立的 enabled 启停状态
	res := db.Mdb.Model(&model.LiveChannel{}).
		Where("source_id = ? AND id IN ?", src.ID, targetIDs).
		Update("customized", false)
	liveWriteMu.Unlock()
	if res.Error != nil {
		return 0, "", res.Error
	}
	if res.RowsAffected == 0 {
		return 0, "", nil
	}

	// 立即从上游同步一次使默认名称/分组/排序/台标生效；同步失败时回滚 customized 标记
	if canSync {
		if _, syncErr := s.syncSourceRecord(src); syncErr != nil {
			if !errors.Is(syncErr, errLiveSyncStale) {
				liveWriteMu.Lock()
				_ = db.Mdb.Model(&model.LiveChannel{}).
					Where("source_id = ? AND id IN ?", src.ID, targetIDs).
					Update("customized", true).Error
				liveWriteMu.Unlock()
			}
			DropLiveCache()
			if errors.Is(syncErr, errLiveSyncStale) {
				return 0, errLiveSyncStale.Error(), nil
			}
			return 0, truncateErrMsg(syncErr.Error()), nil
		}
		return res.RowsAffected, "", nil
	}
	DropLiveCache()
	return res.RowsAffected, "", nil
}
