package model

import "time"

// 轮播图片模式。follow 跟随片库封面；custom 用本行的覆盖图。
const (
	BannerImageFollow = "follow"
	BannerImageCustom = "custom"
)

// BannerSlot 一个采集站的一条轮播。展示字段在读取时从片库组装，这里只存排序和后台改过的覆盖项。
type BannerSlot struct {
	Id               string    `gorm:"primaryKey;size:64" json:"id"`
	SourceId         string    `gorm:"size:32;not null;uniqueIndex:uidx_banner_slot_source_mid,priority:1;index:idx_banner_slot_source_sort,priority:1" json:"sourceId"`
	Mid              int64     `gorm:"not null;uniqueIndex:uidx_banner_slot_source_mid,priority:2;index" json:"mid"`
	Sort             int64     `gorm:"not null;default:0;index:idx_banner_slot_source_sort,priority:2" json:"sort"`
	ImageMode        string    `gorm:"size:16;not null;default:'follow'" json:"imageMode"`
	PosterOverride   string    `gorm:"size:512" json:"posterOverride,omitempty"`
	BackdropOverride string    `gorm:"size:512" json:"backdropOverride,omitempty"`
	BlurbOverride    string    `gorm:"type:text" json:"blurbOverride,omitempty"`
	ScoreOverride    float64   `json:"scoreOverride,omitempty"`
	YearOverride     int64     `json:"yearOverride,omitempty"`
	TmdbID           int64     `json:"tmdbId,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

func (BannerSlot) TableName() string {
	return TableBannerSlot
}

// BannerQuickQuota 一键排片里单个分类的排片配额。
type BannerQuickQuota struct {
	CategoryID int64 `json:"categoryId"`
	Count      int   `json:"count"`
}

// BannerQuickConfigBackup 配置备份里单个采集站的轮播一键排片配置。
type BannerQuickConfigBackup struct {
	SourceId        string             `json:"sourceId"`
	Strategy        string             `json:"strategy"`
	Quotas          []BannerQuickQuota `json:"quotas"`
	ManualMode      bool               `json:"manualMode"`
	AutoSync        bool               `json:"autoSync"`
	AutoScrape      bool               `json:"autoScrape"`
	FilterUnscraped bool               `json:"filterUnscraped"`
}

// BannerQuickConfig 采集站的首页轮播一键排片配置。
// 当 ManualMode 为 true 时，仅手动添加轮播与手动刮削，不自动重排、不自动刮削且不受系统 TMDB 开关影响。
// 当 AutoSync 为 true 时，每次采集完成后按该配置中的排序策略与分类配额自动重新排片。
// 当 AutoScrape 为 true 且系统已启用 TMDB 时，手动与自动排片完成后为未刮削影片补全 TMDB 元数据；
// 当同时开启 FilterUnscraped 时，仅保留并展示已刮削成功的影片。
type BannerQuickConfig struct {
	SourceId        string     `gorm:"primaryKey;size:32" json:"sourceId"`
	Strategy        string     `gorm:"size:16;not null;default:'hot'" json:"strategy"`
	QuotasJSON      string     `gorm:"type:text;not null" json:"-"`
	ManualMode      bool       `gorm:"not null;default:false" json:"manualMode"`
	AutoSync        bool       `gorm:"not null;default:false" json:"autoSync"`
	AutoScrape      bool       `gorm:"not null;default:false" json:"autoScrape"`
	FilterUnscraped bool       `gorm:"not null;default:false" json:"filterUnscraped"`
	ConfigVersion   int64      `gorm:"not null;default:1" json:"-"`
	LastSyncedAt    *time.Time `json:"lastSyncedAt,omitempty"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

func (BannerQuickConfig) TableName() string {
	return TableBannerQuickConfig
}

// Banner 首页 /home 返回的轮播。Web、Android、鸿蒙按这些键读取，字段不要改。
type Banner struct {
	Id            string  `json:"id"`
	Mid           int64   `json:"mid"`
	Name          string  `json:"name"`
	Year          int64   `json:"year"`
	CName         string  `json:"cName"`
	Poster        string  `json:"poster"`
	Picture       string  `json:"picture"`
	PictureSlide  string  `json:"pictureSlide"`
	CustomPicture string  `json:"customPicture"`
	Remark        string  `json:"remark"`
	Sort          int64   `json:"sort"`
	IsCustomPic   bool    `json:"isCustomPic"`
	Area          string  `json:"area,omitempty"`
	ClassTag      string  `json:"classTag,omitempty"`
	Actor         string  `json:"actor,omitempty"`
	Director      string  `json:"director,omitempty"`
	Blurb         string  `json:"blurb,omitempty"`
	Score         float64 `json:"score,omitempty"`
	TmdbID        int64   `json:"tmdbId,omitempty"`
	IsScraped     bool    `json:"isScraped"`
}

type Banners []Banner

// BannerValues 一组可覆盖的展示值。片库值和覆盖值都用它。
type BannerValues struct {
	Poster   string  `json:"poster"`
	Backdrop string  `json:"backdrop"`
	Blurb    string  `json:"blurb"`
	Score    float64 `json:"score"`
	Year     int64   `json:"year"`
}

// BannerAdminItem 后台列表和排片预览的一行：组装后的展示字段，加上图片模式、覆盖值和片库值。
type BannerAdminItem struct {
	Banner
	SourceId  string       `json:"sourceId"`
	ImageMode string       `json:"imageMode"`
	Overrides BannerValues `json:"overrides"`
	Library   BannerValues `json:"library"`
	// Unavailable 影片已不在片库，或在该站已没有播放线路。首页不展示这一行；后台照常列出，可删除、参与排序。
	Unavailable bool `json:"unavailable,omitempty"`
}

// LegacyBanner 旧表 banners_record 和旧版备份里的一行，只用于迁移和导入旧备份。
type LegacyBanner struct {
	Id            string  `json:"id"`
	Mid           int64   `json:"mid"`
	Year          int64   `json:"year"`
	Poster        string  `json:"poster"`
	Picture       string  `json:"picture"`
	PictureSlide  string  `json:"pictureSlide"`
	CustomPicture string  `json:"customPicture"`
	Blurb         string  `json:"blurb"`
	Score         float64 `json:"score"`
	Sort          int64   `json:"sort"`
	IsCustomPic   bool    `json:"isCustomPic"`
	TmdbID        int64   `json:"tmdbId"`
}

// BannerOverrideURLMax 覆盖图地址的最大长度，和 PosterOverride/BackdropOverride 的列定义一致。
const BannerOverrideURLMax = 512

// SanitizeBannerSlot 清理导入或迁移进来的轮播行：非法的覆盖值丢弃（回到跟随片库），不让整批写入失败。
func SanitizeBannerSlot(s *BannerSlot) {
	if s.ImageMode != BannerImageCustom {
		s.ImageMode = BannerImageFollow
		s.PosterOverride = ""
		s.BackdropOverride = ""
	}
	if len(s.PosterOverride) > BannerOverrideURLMax {
		s.PosterOverride = ""
	}
	if len(s.BackdropOverride) > BannerOverrideURLMax {
		s.BackdropOverride = ""
	}
	if s.ScoreOverride < 0 || s.ScoreOverride > 10 || s.ScoreOverride != s.ScoreOverride {
		s.ScoreOverride = 0
	}
	if s.YearOverride < 0 || s.YearOverride > 9999 {
		s.YearOverride = 0
	}
	if s.TmdbID < 0 {
		s.TmdbID = 0
	}
}
