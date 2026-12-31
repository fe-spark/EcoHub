package live

import (
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

const (
	liveFetchTimeout = 20 * time.Second
	liveCacheTTL     = 6 * time.Hour
	maxPlaylistBytes = 10 << 20 // 10MB
)

type LiveService struct{}

var (
	LiveSvc            = new(LiveService)
	ErrLiveSyncRunning = errors.New("直播同步任务正在执行中")
	errLiveSyncStale   = errors.New("直播源配置已变更，已放弃旧同步")
	liveSfGroup        singleflight.Group
	liveChannelsCache  gzipCache[model.LiveChannelsPayload]
	liveSyncStateMu    sync.Mutex
	liveSyncRunning    bool
	liveSyncPending    bool
	liveWriteMu        sync.Mutex
)

// DropLiveCache 清理聚合直播频道缓存并推进版本号，阻断在途构建写回旧数据
func DropLiveCache() {
	resetIPTVApiEnabledCache()
	liveChannelsCache.drop(config.LiveChannelsCacheKey)
	invalidateProxiedLogos()
	invalidateProxiedStreams()
	liveSfGroup.Forget("public-channels")
	liveSfGroup.Forget("rehydrate-logos")
	liveSfGroup.Forget("rehydrate-streams")
}

// RunScheduledSync 供计划任务调用的直播定时同步入口。
// 返回 executed=false 且 err=nil 表示未启用或与在途同步撞车跳过（不刷新上次执行时间、不触发失败告警）。
func (s *LiveService) RunScheduledSync(manual bool) (bool, error) {
	if db.Mdb == nil {
		return false, errors.New("数据库未连接")
	}
	src, err := findManagedIPTVApiSource()
	if err != nil {
		return false, err
	}
	if src == nil || !src.Enabled {
		if manual {
			return false, errors.New("未启用 IPTV-API")
		}
		return false, nil
	}
	_, epgWarn, err := s.syncManagedSourceAndEpg(src)
	if errors.Is(err, ErrLiveSyncRunning) || errors.Is(err, errLiveSyncStale) {
		if !manual {
			if errors.Is(err, ErrLiveSyncRunning) {
				log.Printf("[LiveSync] 已有同步任务在执行，跳过本轮定时同步")
			} else {
				log.Printf("[LiveSync] 直播源配置已变更，跳过本轮旧同步结果")
			}
			return false, nil
		}
		return false, err
	}
	if err != nil {
		return true, err
	}
	if epgWarn != "" {
		return true, errors.New(epgWarn)
	}
	return true, nil
}

// SyncIPTVApi 同步已启用的 IPTV-API 托管源并刷新 EPG（返回可选的 EPG 告警信息）
func (s *LiveService) SyncIPTVApi() (*model.LiveSource, string, error) {
	if db.Mdb == nil {
		return nil, "", errors.New("数据库未连接")
	}
	src, err := findManagedIPTVApiSource()
	if err != nil {
		return nil, "", err
	}
	if src == nil || !src.Enabled {
		return src, "", nil
	}
	return s.syncManagedSourceAndEpg(src)
}

func (s *LiveService) runSingleManagedSync(src *model.LiveSource) (*model.LiveSource, string, error) {
	synced, err := s.syncSourceRecord(src)
	if err != nil {
		return synced, "", err
	}
	if _, epgErr := s.RefreshEpg(); epgErr != nil {
		return synced, "EPG 刷新失败: " + truncateErrMsg(epgErr.Error()), nil
	}
	return synced, "", nil
}

func tryAcquireLiveSync() bool {
	liveSyncStateMu.Lock()
	defer liveSyncStateMu.Unlock()
	if liveSyncRunning {
		return false
	}
	liveSyncRunning = true
	return true
}

func acquireLiveSyncOrMarkPending() bool {
	liveSyncStateMu.Lock()
	defer liveSyncStateMu.Unlock()
	if liveSyncRunning {
		liveSyncPending = true
		return false
	}
	liveSyncRunning = true
	return true
}

func clearLiveSyncPending() {
	liveSyncStateMu.Lock()
	liveSyncPending = false
	liveSyncStateMu.Unlock()
}

func (s *LiveService) releaseLiveSyncLock() {
	defer func() {
		liveSyncStateMu.Lock()
		liveSyncRunning = false
		liveSyncStateMu.Unlock()
	}()
	// 同一把互斥锁保护 running/pending 状态切换，避免释放锁前丢失 pending 唤醒
	for {
		liveSyncStateMu.Lock()
		if !liveSyncPending {
			liveSyncRunning = false
			liveSyncStateMu.Unlock()
			return
		}
		liveSyncPending = false
		liveSyncStateMu.Unlock()

		latest, lErr := findManagedIPTVApiSource()
		if lErr != nil {
			log.Printf("[LiveSync] 排空待同步配置读取源失败: %v", lErr)
			liveSyncStateMu.Lock()
			liveSyncPending = false
			liveSyncRunning = false
			liveSyncStateMu.Unlock()
			return
		}
		if latest == nil || !latest.Enabled {
			// 回到循环头复核 pending，防止查询期间有新启用配置登记的唤醒被丢弃
			continue
		}
		if _, epgWarn, err := s.runSingleManagedSync(latest); err != nil {
			log.Printf("[LiveSync] 排空待同步配置失败: %v", err)
		} else if epgWarn != "" {
			log.Printf("[LiveSync] 排空待同步配置告警: %s", epgWarn)
		}
	}
}

func (s *LiveService) syncManagedSourceAndEpg(src *model.LiveSource) (*model.LiveSource, string, error) {
	if !tryAcquireLiveSync() {
		return src, "", ErrLiveSyncRunning
	}
	defer s.releaseLiveSyncLock()
	return s.runSingleManagedSync(src)
}

// syncSavedManagedSource 供保存配置后调用：若与在途同步撞锁，则在互斥锁内原子登记 pending，由持锁方退出前排空执行
func (s *LiveService) syncSavedManagedSource(src *model.LiveSource) (*model.LiveSource, string, error) {
	if !acquireLiveSyncOrMarkPending() {
		return src, "", ErrLiveSyncRunning
	}
	defer s.releaseLiveSyncLock()
	return s.runSingleManagedSync(src)
}

func isLiveSourceConfigChanged(existing, snap *model.LiveSource) bool {
	if existing == nil || snap == nil {
		return true
	}
	return existing.URI != snap.URI ||
		existing.Kind != snap.Kind ||
		existing.AuthToken != snap.AuthToken ||
		existing.Enabled != snap.Enabled
}

func recordLiveSyncErrorIfUnchanged(snap *model.LiveSource, errMsg string) {
	if db.Mdb == nil || snap == nil {
		return
	}
	liveWriteMu.Lock()
	defer liveWriteMu.Unlock()
	_ = db.Mdb.Model(&model.LiveSource{}).
		Where("id = ? AND uri = ? AND kind = ? AND auth_token = ? AND enabled = ?",
			snap.ID, snap.URI, snap.Kind, snap.AuthToken, snap.Enabled).
		Updates(map[string]any{
			"last_sync_at": time.Now().Unix(),
			"last_error":   truncateErrMsg(errMsg),
		}).Error
}

func (s *LiveService) syncSourceRecord(src *model.LiveSource) (*model.LiveSource, error) {
	if src == nil {
		return nil, errors.New("IPTV-API 源不存在")
	}
	data, _, fetchErr := liveGETBytes(src.URI, liveFetchTimeout, maxPlaylistBytes, src.AuthToken)
	if fetchErr != nil {
		recordLiveSyncErrorIfUnchanged(src, fetchErr.Error())
		return nil, fetchErr
	}

	playlist := ParsePlaylistEx(string(data), src.Kind)
	if len(playlist.Channels) == 0 {
		errMsg := "未解析出有效的直播频道"
		recordLiveSyncErrorIfUnchanged(src, errMsg)
		return nil, errors.New(errMsg)
	}

	epgURLJoined := truncateRunes(strings.Join(playlist.EpgURLs, ","), 1024)
	channels := make([]model.LiveChannel, 0, len(playlist.Channels))
	for i, ch := range playlist.Channels {
		groupName := truncateRunes(ch.GroupName, 64)
		if groupName == "" {
			groupName = defaultLiveGroup
		}
		name := truncateRunes(ch.Name, 128)
		if name == "" {
			name = "未命名频道"
		}
		normName := truncateRunes(ch.NormName, 128)
		if normName == "" {
			normName = name
		}
		channels = append(channels, model.LiveChannel{
			SourceID:  src.ID,
			GroupName: groupName,
			Name:      name,
			NormName:  normName,
			MergeKey:  truncateRunes(resolveChannelMergeKey(ch.TvgName, normName, name), 128),
			Logo:      ch.Logo,
			TvgID:     truncateRunes(ch.TvgID, 128),
			TvgName:   truncateRunes(ch.TvgName, 128),
			StreamURL: ch.StreamURL,
			Sort:      i,
			Enabled:   true,
		})
	}

	now := time.Now().Unix()
	liveWriteMu.Lock()
	defer liveWriteMu.Unlock()

	err := db.Mdb.Transaction(func(tx *gorm.DB) error {
		var existing model.LiveSource
		if err := tx.First(&existing, src.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("IPTV-API 源已不存在")
			}
			return err
		}
		if isLiveSourceConfigChanged(&existing, src) {
			return errLiveSyncStale
		}
		// 保留管理员手动编辑过的元数据（customized=true）以及手动停用状态（enabled=false）
		var preservedRows []model.LiveChannel
		if err := tx.Where("source_id = ? AND (customized = ? OR enabled = ?)", src.ID, true, false).Find(&preservedRows).Error; err != nil {
			return err
		}
		customKey := func(groupName, streamURL string) string {
			return groupName + "\x00" + streamURL
		}
		exactMap := make(map[string]*model.LiveChannel, len(preservedRows))
		byURL := make(map[string][]*model.LiveChannel, len(preservedRows))
		used := make(map[uint]bool, len(preservedRows))
		for i := range preservedRows {
			row := &preservedRows[i]
			exactMap[customKey(row.GroupName, row.StreamURL)] = row
			byURL[row.StreamURL] = append(byURL[row.StreamURL], row)
		}
		matched := make([]bool, len(channels))
		applyPreserved := func(i int, prev *model.LiveChannel) {
			matched[i] = true
			used[prev.ID] = true
			if prev.Customized {
				channels[i].Name = prev.Name
				channels[i].NormName = prev.NormName
				channels[i].MergeKey = prev.MergeKey
				channels[i].GroupName = prev.GroupName
				channels[i].Logo = prev.Logo
				channels[i].Sort = prev.Sort
				channels[i].Customized = true
			}
			if !prev.Enabled {
				channels[i].Enabled = false
			}
		}
		// 第一轮：优先按 (group_name, stream_url) 精确匹配，防止同地址其他分组抢走自定义记录
		for i := range channels {
			if cand, ok := exactMap[customKey(channels[i].GroupName, channels[i].StreamURL)]; ok && !used[cand.ID] {
				applyPreserved(i, cand)
			}
		}
		// 第二轮：未命中的再按 stream_url 兜底消费（兼容管理员修改过分组名的情况）
		for i := range channels {
			if matched[i] {
				continue
			}
			for _, cand := range byURL[channels[i].StreamURL] {
				if !used[cand.ID] {
					applyPreserved(i, cand)
					break
				}
			}
		}
		if err := tx.Where("source_id = ?", src.ID).Delete(&model.LiveChannel{}).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(&channels, 200).Error; err != nil {
			return err
		}
		return tx.Model(&model.LiveSource{}).Where("id = ?", src.ID).Updates(map[string]any{
			"channel_count": len(channels),
			"epg_url":       epgURLJoined,
			"last_sync_at":  now,
			"last_error":    "",
		}).Error
	})
	if err != nil {
		return nil, err
	}

	DropLiveCache()
	src.ChannelCount = len(channels)
	src.EpgURL = epgURLJoined
	src.LastSyncAt = now
	src.LastError = ""
	return src, nil
}

func truncateRunes(msg string, maxLen int) string {
	trimmed := strings.TrimSpace(msg)
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) <= maxLen {
		return trimmed
	}
	return string(runes[:maxLen])
}

func truncateErrMsg(msg string) string {
	return truncateRunes(msg, 480)
}
