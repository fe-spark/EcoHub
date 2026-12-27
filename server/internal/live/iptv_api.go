package live

import (
	"errors"
	"io"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/utils"

	"gorm.io/gorm"
)

const (
	defaultIPTVApiName     = "IPTV-API"
	defaultIPTVApiListPath = "/m3u"
	defaultIPTVApiEpgPath  = "/epg/epg.xml"
)

// iptvApiEnabledState 三态缓存：0=未加载、1=禁用、2=启用，避免高频 /api/config/basic 每次直查 MySQL
var iptvApiEnabledState atomic.Int32

func resetIPTVApiEnabledCache() {
	iptvApiEnabledState.Store(0)
}

func defaultIPTVApiConfig() model.LiveIPTVApiConfig {
	return model.LiveIPTVApiConfig{
		Enabled:  false,
		ListPath: defaultIPTVApiListPath,
		EpgPath:  defaultIPTVApiEpgPath,
	}
}

func joinIPTVApiEndpoint(baseURL, rawPath string) string {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return ""
	}
	lower := strings.ToLower(p)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return p
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return base + p
}

func splitIPTVApiURI(fullURI string) (baseURL, pathPart string) {
	u, err := url.Parse(strings.TrimSpace(fullURI))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return strings.TrimSpace(fullURI), defaultIPTVApiListPath
	}
	baseURL = u.Scheme + "://" + u.Host
	pathPart = u.EscapedPath()
	if pathPart == "" {
		pathPart = "/"
	}
	if u.RawQuery != "" {
		pathPart += "?" + u.RawQuery
	}
	return baseURL, pathPart
}

func extractIPTVApiEpgPath(baseURL, customEpgURL string) string {
	epg := strings.TrimSpace(customEpgURL)
	if epg == "" {
		return ""
	}
	if baseURL != "" && isSameOriginURL(baseURL, epg) {
		_, p := splitIPTVApiURI(epg)
		return p
	}
	return epg
}

func inferIPTVApiKind(listPath string) string {
	clean := strings.ToLower(strings.TrimSpace(strings.Split(listPath, "?")[0]))
	if strings.HasSuffix(clean, ".txt") || strings.HasSuffix(clean, "/txt") {
		return model.LiveSourceKindTXT
	}
	return model.LiveSourceKindM3U
}

func findManagedIPTVApiSourceTx(gdb *gorm.DB) (*model.LiveSource, error) {
	if gdb == nil {
		return nil, errors.New("数据库未连接")
	}
	var src model.LiveSource
	err := gdb.Where("managed_key = ?", model.LiveManagedKeyIPTVApi).Order("id asc").First(&src).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &src, nil
}

func findManagedIPTVApiSource() (*model.LiveSource, error) {
	return findManagedIPTVApiSourceTx(db.Mdb)
}

func sourceToIPTVApiConfig(src *model.LiveSource) model.LiveIPTVApiConfig {
	if src == nil {
		return defaultIPTVApiConfig()
	}
	baseURL, listPath := splitIPTVApiURI(src.URI)
	epgStats := LiveSvc.GetEpgStats()
	return model.LiveIPTVApiConfig{
		Enabled:             src.Enabled,
		BaseURL:             baseURL,
		ListPath:            listPath,
		EpgPath:             extractIPTVApiEpgPath(baseURL, src.CustomEpgURL),
		AuthTokenConfigured: strings.TrimSpace(src.AuthToken) != "",
		ChannelCount:        src.ChannelCount,
		EpgCount:            epgStats.ProgramCount,
		LastSyncAt:          src.LastSyncAt,
		LastError:           src.LastError,
	}
}

// IsIPTVApiEnabled 判断服务集成中的 IPTV-API 是否已启用（带进程内三态缓存，供高频前台配置接口使用）
func (s *LiveService) IsIPTVApiEnabled() bool {
	if db.Mdb == nil {
		return false
	}
	switch iptvApiEnabledState.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	var id uint
	err := db.Mdb.Model(&model.LiveSource{}).
		Select("id").
		Where("managed_key = ? AND enabled = ?", model.LiveManagedKeyIPTVApi, true).
		Limit(1).
		Scan(&id).Error
	if err != nil {
		return false
	}
	if id > 0 {
		iptvApiEnabledState.Store(2)
		return true
	}
	iptvApiEnabledState.Store(1)
	return false
}

// GetIPTVApiLastSyncAt 返回当前托管 IPTV-API 源最近一次成功同步时间（Unix 秒，未配置或未同步返回 0）
func (s *LiveService) GetIPTVApiLastSyncAt() int64 {
	if db.Mdb == nil {
		return 0
	}
	var lastSyncAt int64
	if err := db.Mdb.Model(&model.LiveSource{}).
		Select("last_sync_at").
		Where("managed_key = ?", model.LiveManagedKeyIPTVApi).
		Order("id asc").
		Limit(1).
		Scan(&lastSyncAt).Error; err != nil {
		return 0
	}
	return lastSyncAt
}

// GetIPTVApiConfig 读取服务集成中的 IPTV-API 配置与同步状态
func (s *LiveService) GetIPTVApiConfig() (model.LiveIPTVApiConfig, error) {
	if db.Mdb == nil {
		return defaultIPTVApiConfig(), nil
	}
	src, err := findManagedIPTVApiSource()
	if err != nil {
		return defaultIPTVApiConfig(), err
	}
	return sourceToIPTVApiConfig(src), nil
}

func upsertManagedIPTVApiSourceLocked(tx *gorm.DB, req model.LiveIPTVApiConfig) (model.LiveSource, bool, bool, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	listPath := strings.TrimSpace(req.ListPath)
	if listPath == "" {
		listPath = defaultIPTVApiListPath
	}
	listURL := joinIPTVApiEndpoint(baseURL, listPath)
	if !utils.ValidURL(listURL) || utils.IsBlockedMetadataURL(listURL) {
		return model.LiveSource{}, false, false, errors.New("服务地址或列表路径无效")
	}
	epgURL := joinIPTVApiEndpoint(baseURL, req.EpgPath)
	if epgURL != "" && (!utils.ValidURL(epgURL) || utils.IsBlockedMetadataURL(epgURL)) {
		return model.LiveSource{}, false, false, errors.New("EPG 路径无效")
	}

	existing, err := findManagedIPTVApiSourceTx(tx)
	if err != nil {
		return model.LiveSource{}, false, false, err
	}

	kind := inferIPTVApiKind(listPath)
	authToken := strings.TrimSpace(req.AuthToken)
	nextToken := authToken
	epgChanged := true
	needSync := true

	var src model.LiveSource
	if existing != nil {
		if req.ClearAuthToken {
			nextToken = ""
		} else if authToken == "" && isSameOriginURL(existing.URI, listURL) {
			nextToken = existing.AuthToken
		} else if authToken == "" {
			nextToken = ""
		}
		sourceChanged := existing.URI != listURL || existing.Kind != kind
		epgChanged = sourceChanged || existing.CustomEpgURL != epgURL
		needSync = !existing.Enabled ||
			epgChanged ||
			existing.AuthToken != nextToken ||
			existing.LastSyncAt == 0
		updates := map[string]any{
			"kind":           kind,
			"uri":            listURL,
			"custom_epg_url": epgURL,
			"auth_token":     nextToken,
			"enabled":        req.Enabled,
		}
		if sourceChanged {
			// 源地址或协议格式变更时清空旧源频道与同步元数据，避免新配置复用旧源频道长达 6 小时
			if err := tx.Where("source_id = ?", existing.ID).Delete(&model.LiveChannel{}).Error; err != nil {
				return model.LiveSource{}, false, false, err
			}
			updates["epg_url"] = ""
			updates["channel_count"] = 0
			updates["last_sync_at"] = 0
			updates["last_error"] = ""
		}
		// 仅更新配置字段，避免全量 Save 覆盖同步任务写入的运行时状态（除非源本身已切换）
		if err := tx.Model(&model.LiveSource{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
			return model.LiveSource{}, false, false, err
		}
		src = *existing
		src.Kind = kind
		src.URI = listURL
		src.CustomEpgURL = epgURL
		src.AuthToken = nextToken
		src.Enabled = req.Enabled
		if sourceChanged {
			src.EpgURL = ""
			src.ChannelCount = 0
			src.LastSyncAt = 0
			src.LastError = ""
		}
		return src, needSync, epgChanged, nil
	}

	src = model.LiveSource{
		ManagedKey:      model.LiveManagedKeyIPTVApi,
		Name:            defaultIPTVApiName,
		Kind:            kind,
		URI:             listURL,
		AuthToken:       nextToken,
		CustomEpgURL: epgURL,
		Enabled:      req.Enabled,
	}
	if err := tx.Create(&src).Error; err != nil {
		return model.LiveSource{}, false, false, err
	}
	return src, needSync, epgChanged, nil
}

func disableManagedIPTVApiSourceLocked(tx *gorm.DB) (*model.LiveSource, error) {
	existing, err := findManagedIPTVApiSourceTx(tx)
	if err != nil || existing == nil {
		return nil, err
	}
	// 清空服务地址停用时一并删除旧频道、重置状态与 Token，避免界面残留过期计数或“已配置”提示
	if err := tx.Where("source_id = ?", existing.ID).Delete(&model.LiveChannel{}).Error; err != nil {
		return nil, err
	}
	updates := map[string]any{
		"enabled":        false,
		"uri":            "",
		"custom_epg_url": "",
		"epg_url":        "",
		"channel_count":  0,
		"last_sync_at":   0,
		"last_error":     "",
		"auth_token":     "",
	}
	if err := tx.Model(&model.LiveSource{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	existing.Enabled = false
	existing.URI = ""
	existing.CustomEpgURL = ""
	existing.EpgURL = ""
	existing.ChannelCount = 0
	existing.LastSyncAt = 0
	existing.LastError = ""
	existing.AuthToken = ""
	return existing, nil
}

// SaveIPTVApiConfig 保存服务集成中的 IPTV-API 配置；仅当启用且存在有效改动（或尚未同步）时主动同步
func (s *LiveService) SaveIPTVApiConfig(req model.LiveIPTVApiConfig) (model.LiveIPTVApiConfig, string, bool, error) {
	if db.Mdb == nil {
		return defaultIPTVApiConfig(), "", false, errors.New("数据库未连接")
	}

	if strings.TrimRight(strings.TrimSpace(req.BaseURL), "/") == "" {
		if req.Enabled {
			return defaultIPTVApiConfig(), "", false, errors.New("请输入 IPTV-API 服务地址")
		}
		var savedCfg model.LiveIPTVApiConfig
		liveWriteMu.Lock()
		txErr := db.Mdb.Transaction(func(tx *gorm.DB) error {
			existing, err := disableManagedIPTVApiSourceLocked(tx)
			if err != nil {
				return err
			}
			savedCfg = sourceToIPTVApiConfig(existing)
			return nil
		})
		liveWriteMu.Unlock()
		if txErr != nil {
			return defaultIPTVApiConfig(), "", false, txErr
		}
		clearLiveSyncPending()
		DropLiveCache()
		DropEpgCache()
		return savedCfg, "", false, nil
	}

	var src model.LiveSource
	var needSync, epgChanged bool
	liveWriteMu.Lock()
	txErr := db.Mdb.Transaction(func(tx *gorm.DB) error {
		var err error
		src, needSync, epgChanged, err = upsertManagedIPTVApiSourceLocked(tx, req)
		return err
	})
	liveWriteMu.Unlock()
	if txErr != nil {
		return defaultIPTVApiConfig(), "", false, txErr
	}
	if !src.Enabled {
		clearLiveSyncPending()
		DropLiveCache()
		DropEpgCache()
		return sourceToIPTVApiConfig(&src), "", false, nil
	}
	if !needSync {
		resetIPTVApiEnabledCache()
		return sourceToIPTVApiConfig(&src), "", false, nil
	}
	if epgChanged {
		DropLiveCache()
		DropEpgCache()
	} else {
		resetIPTVApiEnabledCache()
	}

	synced, epgWarn, syncErr := s.syncSavedManagedSource(&src)
	if syncErr != nil {
		if latest, lErr := findManagedIPTVApiSource(); lErr == nil && latest != nil {
			src = *latest
		}
		if errors.Is(syncErr, ErrLiveSyncRunning) {
			return sourceToIPTVApiConfig(&src), "同步任务执行中，完成后将自动同步最新配置", false, nil
		}
		if errors.Is(syncErr, errLiveSyncStale) {
			return sourceToIPTVApiConfig(&src), errLiveSyncStale.Error(), false, nil
		}
		DropLiveCache()
		return sourceToIPTVApiConfig(&src), syncErr.Error(), true, nil
	}
	return sourceToIPTVApiConfig(synced), epgWarn, true, nil
}

// TestIPTVApi 测试 IPTV-API 服务连通性、可解析频道数及 EPG 可用性
func (s *LiveService) TestIPTVApi(req model.LiveIPTVApiConfig) (model.LiveIPTVApiTestResultVO, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if baseURL == "" {
		return model.LiveIPTVApiTestResultVO{}, errors.New("请输入 IPTV-API 服务地址")
	}
	listPath := strings.TrimSpace(req.ListPath)
	if listPath == "" {
		listPath = defaultIPTVApiListPath
	}
	listURL := joinIPTVApiEndpoint(baseURL, listPath)
	if !utils.ValidURL(listURL) || utils.IsBlockedMetadataURL(listURL) {
		return model.LiveIPTVApiTestResultVO{}, errors.New("服务地址或列表路径无效")
	}

	token := strings.TrimSpace(req.AuthToken)
	if token == "" && !req.ClearAuthToken {
		if existing, err := findManagedIPTVApiSource(); err == nil && existing != nil {
			token = tokenForSameOrigin(existing.URI, listURL, existing.AuthToken)
		}
	}

	start := time.Now()
	data, _, err := liveGETBytes(listURL, 15*time.Second, maxPlaylistBytes, token)
	if err != nil {
		return model.LiveIPTVApiTestResultVO{}, err
	}
	pl := ParsePlaylistEx(string(data), inferIPTVApiKind(listPath))
	if len(pl.Channels) == 0 {
		return model.LiveIPTVApiTestResultVO{}, errors.New("连接成功，但未解析出有效频道")
	}

	epgAvailable := false
	epgURL := joinIPTVApiEndpoint(baseURL, req.EpgPath)
	if epgURL != "" && utils.ValidURL(epgURL) && !utils.IsBlockedMetadataURL(epgURL) {
		epgTok := tokenForSameOrigin(listURL, epgURL, token)
		if epgData, _, epgErr := liveGETPrefixBytes(epgURL, 10*time.Second, 64<<10, epgTok); epgErr == nil && looksLikeXMLTV(epgData) {
			epgAvailable = true
		}
	}

	return model.LiveIPTVApiTestResultVO{
		ChannelCount: len(pl.Channels),
		EpgAvailable: epgAvailable,
		LatencyMs:    int(time.Since(start).Milliseconds()),
	}, nil
}

func looksLikeXMLTV(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	r, cleanup, err := openMaybeGzip(raw)
	if err != nil {
		return false
	}
	defer cleanup()
	sample, err := io.ReadAll(io.LimitReader(r, 4<<10))
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false
	}
	return strings.Contains(strings.ToLower(string(sample)), "<tv")
}

// ValidateIPTVApiBackup 校验备份包中的 IPTV-API 配置
func ValidateIPTVApiBackup(cfg model.LiveIPTVApiConfig) error {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		if cfg.Enabled {
			return errors.New("IPTV-API 服务地址不能为空")
		}
		return nil
	}
	listPath := strings.TrimSpace(cfg.ListPath)
	if listPath == "" {
		listPath = defaultIPTVApiListPath
	}
	listURL := joinIPTVApiEndpoint(baseURL, listPath)
	if !utils.ValidURL(listURL) || utils.IsBlockedMetadataURL(listURL) {
		return errors.New("IPTV-API 服务地址或列表路径无效")
	}
	if epgPath := strings.TrimSpace(cfg.EpgPath); epgPath != "" {
		epgURL := joinIPTVApiEndpoint(baseURL, epgPath)
		if !utils.ValidURL(epgURL) || utils.IsBlockedMetadataURL(epgURL) {
			return errors.New("IPTV-API EPG 路径无效")
		}
	}
	return nil
}

// ExportIPTVApiBackup 导出 IPTV-API 配置（剔除运行时状态与敏感 Token）
func (s *LiveService) ExportIPTVApiBackup() (model.LiveIPTVApiConfig, error) {
	cfg, err := s.GetIPTVApiConfig()
	if err != nil {
		return defaultIPTVApiConfig(), err
	}
	cfg.AuthToken = ""
	cfg.AuthTokenConfigured = false
	cfg.ClearAuthToken = false
	cfg.ChannelCount = 0
	cfg.EpgCount = 0
	cfg.LastSyncAt = 0
	cfg.LastError = ""
	return cfg, nil
}

// ImportIPTVApiBackup 仅校验并落库 IPTV-API 配置（清理缓存，不在导入接口内阻塞拉取远端网络）
func (s *LiveService) ImportIPTVApiBackup(cfg *model.LiveIPTVApiConfig) error {
	if cfg == nil {
		return nil
	}
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	if err := ValidateIPTVApiBackup(*cfg); err != nil {
		return err
	}
	if strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/") == "" {
		liveWriteMu.Lock()
		txErr := db.Mdb.Transaction(func(tx *gorm.DB) error {
			_, err := disableManagedIPTVApiSourceLocked(tx)
			return err
		})
		liveWriteMu.Unlock()
		if txErr != nil {
			return txErr
		}
		clearLiveSyncPending()
		DropLiveCache()
		DropEpgCache()
		return nil
	}
	liveWriteMu.Lock()
	txErr := db.Mdb.Transaction(func(tx *gorm.DB) error {
		_, _, _, err := upsertManagedIPTVApiSourceLocked(tx, *cfg)
		return err
	})
	liveWriteMu.Unlock()
	if txErr != nil {
		return txErr
	}
	DropLiveCache()
	DropEpgCache()
	return nil
}
