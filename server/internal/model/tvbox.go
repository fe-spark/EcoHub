package model

import "time"

// TVBoxDirectSite 自定义直连源站配置（写入 /api/provide/tvbox 的 sites 列表）
type TVBoxDirectSite struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Type       int    `json:"type"`       // 0: XML, 1: JSON
	API        string `json:"api"`        // 直连源接口地址
	Searchable bool   `json:"searchable"` // 是否参与搜索
	Enabled    bool   `json:"enabled"`    // 是否启用
}

// TVBoxConfig 按主站维度独立保存的 TVBox 源配置
type TVBoxConfig struct {
	SourceID          string            `json:"sourceId,omitempty"` // 所属主站采集源 ID
	FilterSources     bool              `json:"filterSources"`      // 主站详情是否启用附加播放源白名单过滤
	AllowedSourceIDs  []string          `json:"allowedSourceIds"`   // 允许额外下发给 TVBox 详情的附加采集源 ID 列表
	IncludeManual     bool              `json:"includeManual"`      // 启用过滤时是否保留自建/手动线路
	DirectSourceIDs   []string          `json:"directSourceIds"`    // 作为直连站点下发到 TVBox 订阅的采集源 ID 列表
	CustomDirectSites []TVBoxDirectSite `json:"customDirectSites"`  // 自定义直连源地址列表
}

// TVBoxConfigRecord TVBox 配置持久化模型 (MySQL，以 source_id 为主键)
type TVBoxConfigRecord struct {
	SourceId  string    `gorm:"primaryKey;size:32"`
	Payload   string    `gorm:"type:text"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`
}

func (TVBoxConfigRecord) TableName() string {
	return TableTVBoxConfig
}
