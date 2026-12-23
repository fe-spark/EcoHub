package types

import "time"

// 行为动作常量
const (
	ActionSearch   = "search"
	ActionPlay     = "play"
	ActionLive     = "live"
	ActionBrowse   = "browse"
	ActionClassify = "classify"
	ActionProvide  = "provide"
	ActionConfig   = "config"
)

// 模块常量
const (
	ModuleWeb   = "web"
	ModuleApp   = "app"
	ModuleTvbox = "tvbox"
)

// Event 采集到的单条访问或页面埋点事件
type Event struct {
	Ts              time.Time `json:"ts"`
	Node            string    `json:"node,omitempty"`
	Method          string    `json:"method"`
	Path            string    `json:"path"`
	Route           string    `json:"route"`
	Action          string    `json:"action"`
	Status          int       `json:"status"`
	LatencyMs       int64     `json:"latencyMs"`
	ClientType      string    `json:"clientType"`
	Internal        string    `json:"internal,omitempty"`
	IPHash          string    `json:"-"`
	IPPreview       string    `json:"ipPreview"`
	UAFamily        string    `json:"uaFamily"`
	Resource        string    `json:"resource"`
	ResourceTitle   string    `json:"resourceTitle,omitempty"`
	ResourcePoster  string    `json:"resourcePoster,omitempty"`
	ResourceCat     string    `json:"resourceCat,omitempty"`
	ResourceRootCat string    `json:"resourceRootCat,omitempty"`
	ResourceHref    string    `json:"resourceHref,omitempty"`
	Page            string    `json:"page,omitempty"`
	PageTitle       string    `json:"pageTitle,omitempty"`
	AppVersion      string    `json:"appVersion,omitempty"`
	DeviceModel     string    `json:"deviceModel,omitempty"`
	DeviceId        string    `json:"deviceId,omitempty"`
	OS              string    `json:"os,omitempty"`
	Query             string    `json:"query,omitempty"`
	CollectSourceId   string    `json:"collectSourceId,omitempty"`
	CollectSourceName string    `json:"-"`
	Screen          string    `json:"-"`
	ClientIP        string    `json:"-"`
	UserAgent       string    `json:"-"`
	Host            string    `json:"-"`
	PlayMember      string    `json:"-"`
	UVMember        string    `json:"-"`
}

// TrackViewPayload 客户端页面埋点请求体
type TrackViewPayload struct {
	Action         string `json:"action"`
	Resource       string `json:"resource"`
	ResourceTitle  string `json:"resource_title"`
	ResourcePoster  string `json:"resource_poster"`
	ResourceCat     string `json:"resource_cat"`
	ResourceRootCat string `json:"resource_root_cat"`
	Source          string `json:"source"`
	CollectSource  string `json:"collect_source"`
	Path           string `json:"path"`
	Page           string `json:"page"`
	PageTitle      string `json:"page_title"`
	AppVersion     string `json:"app_version"`
	DeviceModel    string `json:"device_model"`
	DeviceId       string `json:"device_id"`
	Screen         string `json:"screen"`
}
