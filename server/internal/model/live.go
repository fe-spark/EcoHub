package model

import "time"

const (
	LiveSourceKindM3U    = "m3u"
	LiveSourceKindTXT    = "txt"
	LiveSourceKindManual = "manual"
)

// LiveSource 直播订阅源配置
type LiveSource struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Name         string    `gorm:"size:64;not null" json:"name"`
	Kind         string    `gorm:"size:16;not null;default:'m3u'" json:"kind"`
	URI          string    `gorm:"size:512" json:"uri"`
	Content      string    `gorm:"type:mediumtext" json:"content,omitempty"`
	UseProxy     bool      `gorm:"default:false" json:"useProxy"`
	Enabled      bool      `gorm:"default:true" json:"enabled"`
	Sort         int       `gorm:"default:0" json:"sort"`
	ChannelCount int       `gorm:"default:0" json:"channelCount"`
	LastSyncAt   int64     `gorm:"default:0" json:"lastSyncAt"`
	LastError    string    `gorm:"size:512" json:"lastError"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

func (LiveSource) TableName() string {
	return TableLiveSource
}

// LiveChannel 解析后的直播频道线路记录
type LiveChannel struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	SourceID  uint   `gorm:"index:idx_live_source_sort,priority:1;not null" json:"sourceId"`
	GroupName string `gorm:"size:64;index" json:"groupName"`
	Name      string `gorm:"size:128;index;not null" json:"name"`
	NormName  string `gorm:"size:128;index;not null" json:"normName"`
	Logo      string `gorm:"size:512" json:"logo"`
	TvgID     string `gorm:"size:128" json:"tvgId"`
	StreamURL string `gorm:"size:1024;not null" json:"streamUrl"`
	Sort      int    `gorm:"index:idx_live_source_sort,priority:2;default:0" json:"sort"`
	Enabled   bool   `gorm:"default:true" json:"enabled"`
}

func (LiveChannel) TableName() string {
	return TableLiveChannel
}

// LiveSourceSaveReq 直播源新增或编辑请求
type LiveSourceSaveReq struct {
	ID       uint   `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	URI      string `json:"uri"`
	Content  string `json:"content"`
	UseProxy bool   `json:"useProxy"`
	Enabled  bool   `json:"enabled"`
	Sort     int    `json:"sort"`
}

// LiveSourceStateReq 直播源启停请求
type LiveSourceStateReq struct {
	Enabled bool `json:"enabled"`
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
	Streams   []LiveStreamVO `json:"streams"`
}

// LiveGroupVO 频道分组统计
type LiveGroupVO struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// LiveChannelsPayload 前台聚合频道列表响应
type LiveChannelsPayload struct {
	Groups   []LiveGroupVO   `json:"groups"`
	Channels []LiveChannelVO `json:"channels"`
}

// LiveChannelsPagePayload 分页与过滤后的前台直播频道响应
type LiveChannelsPagePayload struct {
	Groups        []LiveGroupVO   `json:"groups"`
	Channels      []LiveChannelVO `json:"channels"`
	Total         int             `json:"total"`
	TotalChannels int             `json:"totalChannels"`
	Page          int             `json:"page"`
	PageSize      int             `json:"pageSize"`
	HasMore       bool            `json:"hasMore"`
}
