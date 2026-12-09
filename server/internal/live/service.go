package live

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/utils"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

const (
	liveFetchTimeout = 20 * time.Second
	liveCacheTTL     = 6 * time.Hour
	maxPlaylistBytes = 10 << 20 // 10MB
)

type LiveService struct{}

type liveCacheSnapshot struct {
	ver       uint64
	valid     bool
	expiresAt time.Time
	mdb       *gorm.DB
	rdb       *redis.Client
	payload   model.LiveChannelsPayload
}

var (
	LiveSvc         = new(LiveService)
	liveSfGroup     singleflight.Group
	liveCacheMu     sync.Mutex
	liveCacheVer    atomic.Uint64
	liveMemSnapshot liveCacheSnapshot
)

func isMissingLiveTableErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such table") ||
		strings.Contains(msg, "doesn't exist") ||
		strings.Contains(msg, "error 1146")
}

func normalizeSourceKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case model.LiveSourceKindM3U:
		return model.LiveSourceKindM3U
	case model.LiveSourceKindTXT:
		return model.LiveSourceKindTXT
	case model.LiveSourceKindManual:
		return model.LiveSourceKindManual
	default:
		return ""
	}
}

// DropLiveCache 清理聚合直播频道缓存并推进版本号，阻断在途构建写回旧数据
func DropLiveCache() {
	liveCacheMu.Lock()
	liveCacheVer.Add(1)
	liveMemSnapshot = liveCacheSnapshot{}
	if db.Rdb != nil {
		db.Rdb.Del(db.Cxt, config.LiveChannelsCacheKey)
	}
	liveCacheMu.Unlock()
	liveSfGroup.Forget("public-channels")
}

// ListSources 返回后台配置的所有直播源
func (s *LiveService) ListSources() ([]model.LiveSource, error) {
	if db.Mdb == nil {
		return nil, errors.New("数据库未连接")
	}
	var list []model.LiveSource
	if err := db.Mdb.Order("sort asc, id asc").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// SaveSource 新增或更新直播源，并立即尝试解析同步频道
func (s *LiveService) SaveSource(req model.LiveSourceSaveReq) (*model.LiveSource, string, error) {
	if db.Mdb == nil {
		return nil, "", errors.New("数据库未连接")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, "", errors.New("直播源名称不能为空")
	}
	kind := normalizeSourceKind(req.Kind)
	if kind == "" {
		return nil, "", errors.New("不支持的直播源类型")
	}
	uri := strings.TrimSpace(req.URI)
	content := strings.TrimSpace(req.Content)

	if kind == model.LiveSourceKindManual {
		if content == "" {
			return nil, "", errors.New("手动源内容不能为空")
		}
		uri = ""
		req.UseProxy = false
	} else {
		if !utils.IsSafeOutboundURL(uri) {
			return nil, "", errors.New("订阅地址无效或不允许访问内网地址")
		}
		content = ""
		if req.UseProxy {
			if ok, _ := isGlobalProxyReady(); !ok {
				return nil, "", errors.New("全局网络代理未开启，无法启用出站代理")
			}
		}
	}

	var src model.LiveSource
	if req.ID > 0 {
		if err := db.Mdb.First(&src, req.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, "", errors.New("直播源不存在")
			}
			return nil, "", err
		}
		src.Name = name
		src.Kind = kind
		src.URI = uri
		src.Content = content
		src.UseProxy = req.UseProxy
		src.Enabled = req.Enabled
		src.Sort = req.Sort
		if err := db.Mdb.Save(&src).Error; err != nil {
			return nil, "", err
		}
	} else {
		src = model.LiveSource{
			Name:     name,
			Kind:     kind,
			URI:      uri,
			Content:  content,
			UseProxy: req.UseProxy,
			Enabled:  req.Enabled,
			Sort:     req.Sort,
		}
		if err := db.Mdb.Create(&src).Error; err != nil {
			return nil, "", err
		}
	}

	synced, syncErr := s.syncSourceRecord(&src)
	if syncErr != nil {
		// 远端源允许先保存再排障，返回已保存对象及同步提示
		var latest model.LiveSource
		if err := db.Mdb.First(&latest, src.ID).Error; err == nil {
			src = latest
		}
		DropLiveCache()
		return &src, syncErr.Error(), nil
	}
	return synced, "", nil
}

// SetSourceState 切换直播源启停状态
func (s *LiveService) SetSourceState(id uint, enabled bool) error {
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	res := db.Mdb.Model(&model.LiveSource{}).Where("id = ?", id).Update("enabled", enabled)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("直播源不存在")
	}
	DropLiveCache()
	return nil
}

// DeleteSource 删除直播源及其下所有解析频道
func (s *LiveService) DeleteSource(id uint) error {
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	err := db.Mdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("source_id = ?", id).Delete(&model.LiveChannel{}).Error; err != nil {
			return err
		}
		res := tx.Delete(&model.LiveSource{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("直播源不存在")
		}
		return nil
	})
	if err != nil {
		return err
	}
	DropLiveCache()
	return nil
}

// SyncSource 拉取并解析远端订阅直播源的频道列表
func (s *LiveService) SyncSource(id uint) (*model.LiveSource, error) {
	if db.Mdb == nil {
		return nil, errors.New("数据库未连接")
	}
	var src model.LiveSource
	if err := db.Mdb.First(&src, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("直播源不存在")
		}
		return nil, err
	}
	if src.Kind == model.LiveSourceKindManual {
		return nil, errors.New("本地文本源不支持同步，请直接编辑保存")
	}
	return s.syncSourceRecord(&src)
}

func (s *LiveService) syncSourceRecord(src *model.LiveSource) (*model.LiveSource, error) {
	if src == nil {
		return nil, errors.New("直播源不存在")
	}
	var rawContent string
	if src.Kind == model.LiveSourceKindManual {
		rawContent = src.Content
	} else {
		var fetchErr error
		rawContent, fetchErr = fetchRemotePlaylist(src.URI, src.UseProxy)
		if fetchErr != nil {
			_ = db.Mdb.Model(&model.LiveSource{}).Where("id = ?", src.ID).Updates(map[string]any{
				"last_sync_at": time.Now().Unix(),
				"last_error":   truncateErrMsg(fetchErr.Error()),
			}).Error
			return nil, fetchErr
		}
	}

	parsed := ParsePlaylist(rawContent, src.Kind)
	if len(parsed) == 0 {
		errMsg := "未解析出有效的直播频道"
		_ = db.Mdb.Model(&model.LiveSource{}).Where("id = ?", src.ID).Updates(map[string]any{
			"last_sync_at": time.Now().Unix(),
			"last_error":   errMsg,
		}).Error
		return nil, errors.New(errMsg)
	}

	channels := make([]model.LiveChannel, 0, len(parsed))
	for i, ch := range parsed {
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
			Logo:      ch.Logo,
			TvgID:     truncateRunes(ch.TvgID, 128),
			StreamURL: ch.StreamURL,
			Sort:      i,
			Enabled:   true,
		})
	}

	now := time.Now().Unix()
	err := db.Mdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("source_id = ?", src.ID).Delete(&model.LiveChannel{}).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(&channels, 200).Error; err != nil {
			return err
		}
		return tx.Model(&model.LiveSource{}).Where("id = ?", src.ID).Updates(map[string]any{
			"channel_count": len(channels),
			"last_sync_at":  now,
			"last_error":    "",
		}).Error
	})
	if err != nil {
		return nil, err
	}

	DropLiveCache()
	src.ChannelCount = len(channels)
	src.LastSyncAt = now
	src.LastError = ""
	return src, nil
}

// ListSourceChannels 返回后台单个直播源解析出的频道清单
func (s *LiveService) ListSourceChannels(sourceID uint, keyword string) ([]model.LiveChannel, error) {
	if db.Mdb == nil {
		return nil, errors.New("数据库未连接")
	}
	q := db.Mdb.Model(&model.LiveChannel{}).Where("source_id = ?", sourceID)
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("name LIKE ? OR group_name LIKE ?", like, like)
	}
	var list []model.LiveChannel
	if err := q.Order("sort asc, id asc").Limit(1000).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func isGlobalProxyReady() (bool, string) {
	cfg, err := repobase.GetProxyConfig()
	if err != nil {
		return false, ""
	}
	proxyURL := strings.TrimSpace(cfg.ProxyURL)
	if !cfg.Enabled || proxyURL == "" {
		return false, ""
	}
	return true, proxyURL
}

func fetchRemotePlaylist(rawURI string, useProxy bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), liveFetchTimeout)
	defer cancel()

	var proxyURL string
	if useProxy {
		ok, resolved := isGlobalProxyReady()
		if !ok {
			return "", errors.New("全局网络代理未开启，无法通过出站代理同步")
		}
		proxyURL = resolved
	}

	req := &utils.RequestInfo{
		Uri:      rawURI,
		ProxyURL: proxyURL,
		Ctx:      ctx,
		Header: http.Header{
			"User-Agent": []string{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36"},
		},
	}
	utils.ApiGet(req)
	if req.Err != "" {
		return "", errors.New(req.Err)
	}
	if len(req.Resp) > maxPlaylistBytes {
		return "", errors.New("直播源响应超过大小限制")
	}
	return string(req.Resp), nil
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
