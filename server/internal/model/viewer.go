package model

import "time"

const (
	TableWatchProgress      = "watch_progresses"
	TableFavorite           = "favorites"
	TableViewerSettings     = "viewer_settings"
	TableViewerInvite              = "viewer_invites"
	TableViewerSubscription        = "viewer_subscriptions"
	TableViewerSubscriptionRequest = "viewer_subscription_requests"
)

type ViewerSettings struct {
	ID               uint   `gorm:"primaryKey;autoIncrement:false" json:"-"`
	RegistrationMode string `gorm:"size:12;not null" json:"registrationMode"`
}

type ViewerInvite struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	Code          string     `gorm:"size:32;not null;default:''" json:"code"`
	Digest        string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	MaxUses       int        `json:"maxUses"`
	Uses          int        `json:"uses"`
	ExpiresAt     *time.Time `gorm:"index" json:"expiresAt"`
	InvalidatedAt *time.Time `gorm:"index" json:"-"`
	Revoked       bool       `json:"revoked"`
	CreatedAt     time.Time  `json:"createdAt"`
}

type ViewerSubscription struct {
	UserID       uint       `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Digest       string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	EncryptedKey []byte     `json:"-"`
	ExpiresAt    *time.Time `gorm:"index" json:"expiresAt"`
	CreatedAt    time.Time  `json:"createdAt"`
}

const (
	SubscriptionRequestPending  = "pending"
	SubscriptionRequestApproved = "approved"
	SubscriptionRequestRejected = "rejected"
)

type ViewerSubscriptionRequest struct {
	UserID       uint       `gorm:"primaryKey;autoIncrement:false" json:"userId"`
	Reason       string     `gorm:"size:256;not null" json:"reason"`
	Status       string     `gorm:"size:16;not null;index:idx_sub_req_status_created,priority:1" json:"status"`
	RejectReason string     `gorm:"size:256;not null;default:''" json:"rejectReason"`
	CreatedAt    time.Time  `gorm:"index:idx_sub_req_status_created,priority:2" json:"createdAt"`
	ReviewedAt   *time.Time `json:"reviewedAt"`
	ReviewedBy   *uint      `json:"reviewedBy"`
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

type UserAvatar struct {
	UserID   uint   `gorm:"primaryKey;autoIncrement:false"`
	Revision string `gorm:"size:32;not null"`
	JPEG     []byte `gorm:"not null"`
}

func (ViewerSettings) TableName() string     { return TableViewerSettings }
func (ViewerInvite) TableName() string       { return TableViewerInvite }
func (ViewerSubscription) TableName() string        { return TableViewerSubscription }
func (ViewerSubscriptionRequest) TableName() string { return TableViewerSubscriptionRequest }
func (WatchProgress) TableName() string      { return TableWatchProgress }
func (Favorite) TableName() string           { return TableFavorite }
