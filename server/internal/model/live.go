package model

import "time"

const (
	LiveSourceKindM3U = "m3u"
	LiveSourceKindTXT = "txt"

	LiveManagedKeyIPTVApi = "iptv_api"
)

// LiveSource 直播订阅源记录（生产环境仅托管 IPTV-API 单源）
type LiveSource struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ManagedKey      string    `gorm:"column:managed_key;size:32;index;default:''" json:"managedKey,omitempty"`
	Name            string    `gorm:"size:64;not null" json:"name"`
	Kind            string    `gorm:"size:16;not null;default:'m3u'" json:"kind"`
	URI             string    `gorm:"size:512" json:"uri"`
	AuthToken       string    `gorm:"column:auth_token;size:512;default:''" json:"-"`
	CustomEpgURL    string    `gorm:"column:custom_epg_url;size:1024;default:''" json:"customEpgUrl"`
	EpgURL          string    `gorm:"column:epg_url;size:1024" json:"epgUrl"`
	AllowPrivateNet bool      `gorm:"default:false" json:"allowPrivateNet"`
	Enabled         bool      `json:"enabled"`
	Sort            int       `gorm:"default:0" json:"sort"`
	ChannelCount    int       `gorm:"default:0" json:"channelCount"`
	LastSyncAt      int64     `gorm:"default:0" json:"lastSyncAt"`
	LastError       string    `gorm:"size:512" json:"lastError"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

func (LiveSource) TableName() string {
	return TableLiveSource
}

// LiveChannel 解析后的直播频道线路记录
type LiveChannel struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	SourceID  uint   `gorm:"index:idx_live_source_sort,priority:1;not null" json:"sourceId"`
	GroupName string `gorm:"size:64;index" json:"groupName"`
	Name       string `gorm:"size:128;index;not null" json:"name"`
	NormName   string `gorm:"size:128;index;not null" json:"normName"`
	MergeKey   string `gorm:"column:merge_key;size:128;index;default:''" json:"-"`
	Logo       string `gorm:"size:512" json:"logo"`
	TvgID     string `gorm:"column:tvg_id;size:128" json:"tvgId"`
	TvgName   string `gorm:"column:tvg_name;size:128" json:"tvgName"`
	StreamURL  string `gorm:"column:stream_url;size:1024;not null" json:"streamUrl"`
	Sort       int    `gorm:"index:idx_live_source_sort,priority:2;default:0" json:"sort"`
	Enabled    bool   `gorm:"not null" json:"enabled"`
	Customized bool   `gorm:"default:false" json:"customized"`
}

func (LiveChannel) TableName() string {
	return TableLiveChannel
}

// LiveStreamVO 单条直播流线路
type LiveStreamVO struct {
	SourceID   uint   `json:"sourceId"`
	SourceName string `json:"sourceName"`
	URL        string `json:"url"`
	IsM3u8     bool   `json:"isM3u8"`
}

// LiveChannelVO 聚合后的前台频道视图
type LiveChannelVO struct {
	Key       string         `json:"key"`
	GroupName string         `json:"groupName"`
	Name      string         `json:"name"`
	Logo      string         `json:"logo"`
	TvgID     string         `json:"tvgId"`
	TvgName   string         `json:"tvgName"`
	Streams   []LiveStreamVO `json:"streams"`
}

// LiveGroupVO 直播分组计数视图
type LiveGroupVO struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// LiveChannelsPayload 前台完整直播频道载荷
type LiveChannelsPayload struct {
	Groups   []LiveGroupVO   `json:"groups"`
	Channels []LiveChannelVO `json:"channels"`
}

// LiveChannelsPagePayload 前台分页直播频道载荷
type LiveChannelsPagePayload struct {
	Groups        []LiveGroupVO   `json:"groups"`
	Channels      []LiveChannelVO `json:"channels"`
	Total         int             `json:"total"`
	TotalChannels int             `json:"totalChannels"`
	Page          int             `json:"page"`
	PageSize      int             `json:"pageSize"`
	HasMore       bool            `json:"hasMore"`
}

// LiveEpgProgramVO 单条 EPG 节目项
type LiveEpgProgramVO struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Title string `json:"title"`
	Desc  string `json:"desc,omitempty"`
}

// LiveEpgNowVO 频道当前在播与下一节目
type LiveEpgNowVO struct {
	Current  *LiveEpgProgramVO `json:"current,omitempty"`
	Next     *LiveEpgProgramVO `json:"next,omitempty"`
	Progress float64           `json:"progress"`
}

// LiveEpgChannelPayload 单频道按日节目单响应
type LiveEpgChannelPayload struct {
	Key      string             `json:"key"`
	Date     string             `json:"date"`
	Programs []LiveEpgProgramVO `json:"programs"`
}

// LiveEpgStatsVO EPG 索引摘要统计
type LiveEpgStatsVO struct {
	ChannelCount int    `json:"channelCount"`
	ProgramCount int    `json:"programCount"`
	SourceCount  int    `json:"sourceCount"`
	UpdatedAt    int64  `json:"updatedAt"`
	LastError    string `json:"lastError"`
}

// LiveIPTVApiConfig 服务集成中的 IPTV-API 配置与同步状态
type LiveIPTVApiConfig struct {
	Enabled             bool   `json:"enabled"`
	BaseURL             string `json:"baseUrl"`
	ListPath            string `json:"listPath"`
	EpgPath             string `json:"epgPath"`
	AuthToken           string `json:"authToken,omitempty"`
	AuthTokenConfigured bool   `json:"authTokenConfigured,omitempty"`
	ClearAuthToken      bool   `json:"clearAuthToken,omitempty"`
	AllowPrivateNet     bool   `json:"allowPrivateNet"`
	// 只读同步状态（保存时忽略）
	ChannelCount int    `json:"channelCount,omitempty"`
	EpgCount     int    `json:"epgCount,omitempty"`
	LastSyncAt   int64  `json:"lastSyncAt,omitempty"`
	LastError    string `json:"lastError,omitempty"`
	SyncWarning  string `json:"syncWarning,omitempty"`
}

// LiveIPTVApiTestResultVO IPTV-API 连通性测试结果
type LiveIPTVApiTestResultVO struct {
	ChannelCount int  `json:"channelCount"`
	EpgAvailable bool `json:"epgAvailable"`
	LatencyMs    int  `json:"latencyMs"`
}

// LiveManageChannelGroupVO 后台按频道聚合后的视图（含旗下全部线路明细）
type LiveManageChannelGroupVO struct {
	Key          string        `json:"key"`
	Name         string        `json:"name"`
	GroupName    string        `json:"groupName"`
	Logo         string        `json:"logo"`
	Sort         int           `json:"sort"`
	Enabled      bool          `json:"enabled"`
	EnabledCount int           `json:"enabledCount"`
	TotalCount   int           `json:"totalCount"`
	Customized   bool          `json:"customized"`
	Streams      []LiveChannel `json:"streams"`
}

// LiveManageChannelsPayload 后台直播频道管理按频道聚合分页响应
type LiveManageChannelsPayload struct {
	Groups   []LiveGroupVO              `json:"groups"`
	Items    []LiveManageChannelGroupVO `json:"items"`
	Total    int64                      `json:"total"`
	Page     int                        `json:"page"`
	PageSize int                        `json:"pageSize"`
	EpgStats LiveEpgStatsVO             `json:"epgStats"`
}

// LiveChannelUpdateReq 后台编辑单条直播频道线路请求
type LiveChannelUpdateReq struct {
	Name      string `json:"name"`
	GroupName string `json:"groupName"`
	Logo      string `json:"logo"`
	Sort      int    `json:"sort"`
	Enabled   bool   `json:"enabled"`
}

// LiveChannelBatchEnabledReq 后台批量启停直播线路/频道请求
type LiveChannelBatchEnabledReq struct {
	IDs       []uint   `json:"ids"`
	MergeKeys []string `json:"mergeKeys"`
	Group     string   `json:"group"`
	Enabled   bool     `json:"enabled"`
}

// LiveChannelResetReq 后台恢复同步默认请求
type LiveChannelResetReq struct {
	IDs       []uint   `json:"ids"`
	MergeKeys []string `json:"mergeKeys"`
}
