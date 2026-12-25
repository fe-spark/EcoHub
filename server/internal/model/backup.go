package model

// ConfigBackupVersion 配置备份格式版本（导入时校验）
const ConfigBackupVersion = 1

// ConfigBackup 站点配置备份包（不含影视库存与账号密码）
type ConfigBackup struct {
	Version      int                 `json:"version"`
	ExportedAt   string              `json:"exportedAt"`
	AppVersion   string              `json:"appVersion,omitempty"`
	Site         *BasicConfig        `json:"site,omitempty"`
	FilmSources        []FilmSource              `json:"filmSources"`
	BannerSlots        []BannerSlot              `json:"bannerSlots"`
	BannerQuickConfigs []BannerQuickConfigBackup `json:"bannerQuickConfigs"`
	Banners            []LegacyBanner            `json:"banners,omitempty"` // 旧版备份的全局轮播，只用于导入
	MappingRules []MappingRuleExport `json:"mappingRules"`
	Proxy        *ProxyConfig        `json:"proxy,omitempty"`
	TMDB         *TMDBConfig         `json:"tmdb,omitempty"`
	Analytics    *AnalyticsConfig    `json:"analytics,omitempty"`
	Notify       *NotifyConfig       `json:"notify,omitempty"`
	TVBoxConfigs []TVBoxConfig       `json:"tvboxConfigs"`
	IPTVApi      *LiveIPTVApiConfig  `json:"iptvApi,omitempty"`
}

// MappingRuleExport 映射规则导出结构（不带数据库 ID）
type MappingRuleExport struct {
	SourceId  string `json:"sourceId,omitempty"`
	Group     string `json:"group"`
	Raw       string `json:"raw"`
	Target    string `json:"target"`
	MatchType string `json:"matchType"`
	Remarks   string `json:"remarks"`
}

// ConfigBackupModules 导入时选择恢复的模块
type ConfigBackupModules struct {
	Site         bool `json:"site"`
	FilmSources  bool `json:"filmSources"`
	Banners      bool `json:"banners"`
	MappingRules bool `json:"mappingRules"`
	Proxy        bool `json:"proxy"`
	TMDB         bool `json:"tmdb"`
	Analytics    bool `json:"analytics"`
	Notify       bool `json:"notify"`
	TVBox        bool `json:"tvbox"`
	Live         bool `json:"live"`
}

// ConfigBackupExportRequest 配置备份导出请求
type ConfigBackupExportRequest struct {
	Password string `json:"password"`
}

// ConfigBackupImportRequest 配置备份导入请求
type ConfigBackupImportRequest struct {
	Password string              `json:"password"`
	Modules  ConfigBackupModules `json:"modules"`
	Backup   ConfigBackup        `json:"backup"`
}

// Any 是否至少勾选一个模块
func (m ConfigBackupModules) Any() bool {
	return m.Site || m.FilmSources || m.Banners || m.MappingRules || m.Proxy || m.TMDB || m.Notify || m.Analytics || m.TVBox || m.Live
}
