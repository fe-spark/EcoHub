package model

import "time"

const (
	TableWatchProgress  = "watch_progresses"
	TableFavorite       = "favorites"
	TableViewerSettings = "viewer_settings"
)

type ViewerSettings struct {
	ID               uint   `gorm:"primaryKey;autoIncrement:false" json:"-"`
	RegistrationMode string `gorm:"size:12;not null" json:"registrationMode"`
}

type ViewerInvite struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Digest    string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	MaxUses   int        `json:"maxUses"`
	Uses      int        `json:"uses"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Revoked   bool       `json:"revoked"`
	CreatedAt time.Time  `json:"createdAt"`
}

type WatchProgress struct {
	UserID       uint      `gorm:"primaryKey;autoIncrement:false;index:idx_watch_recent,priority:1" json:"-"`
	Mid          int64     `gorm:"primaryKey;autoIncrement:false" json:"id,string"`
	SourceID     string    `gorm:"size:96" json:"sourceId"`
	EpisodeIndex int       `json:"episodeIndex"`
	Episode      string    `gorm:"size:128" json:"episode"`
	CurrentTime  float64   `json:"currentTime"`
	Duration     float64   `json:"duration"`
	Revision     string    `gorm:"size:64;not null" json:"revision"`
	UpdatedAt    time.Time `gorm:"index:idx_watch_recent,priority:2" json:"updatedAt"`
}

type Favorite struct {
	UserID    uint      `gorm:"primaryKey;autoIncrement:false;index:idx_favorite_recent,priority:1" json:"-"`
	Mid       int64     `gorm:"primaryKey;autoIncrement:false" json:"id,string"`
	CreatedAt time.Time `gorm:"index:idx_favorite_recent,priority:2" json:"createdAt"`
}

func (ViewerSettings) TableName() string { return TableViewerSettings }
func (WatchProgress) TableName() string  { return TableWatchProgress }
func (Favorite) TableName() string       { return TableFavorite }
