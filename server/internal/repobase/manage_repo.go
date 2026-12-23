package repobase

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"sync"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"gorm.io/gorm"
)

var siteBasicSaveMu sync.Mutex

// ExistSiteConfig 判断 MySQL 中是否已有网站配置。
func ExistSiteConfig() (bool, error) {
	if db.Mdb == nil {
		return false, errors.New("数据库未连接")
	}
	var count int64
	if err := db.Mdb.Model(&model.SiteConfigRecord{}).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// NormalizeSiteURL 规范化网站访问地址，仅保留 scheme://host[:port]（不支持子路径），非法地址返回空。
func NormalizeSiteURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		if !strings.Contains(raw, ".") || strings.ContainsAny(raw, " \t\r\n") {
			return ""
		}
		raw = "https://" + strings.TrimLeft(raw, "/")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	if strings.ContainsAny(parsed.Host, " \t\r\n/\\@?#") {
		return ""
	}
	return scheme + "://" + parsed.Host
}

// SaveSiteBasic 保存网站基本配置信息 (MySQL + Redis 短期缓存)
func SaveSiteBasic(c model.BasicConfig) error {
	c.SiteURL = NormalizeSiteURL(c.SiteURL)
	c.Tip = model.NormalizeTipConfig(c.Tip)
	c.Notice = model.NormalizeNoticeConfig(c.Notice)
	tipJSON, err := model.EncodeTipJSON(c.Tip)
	if err != nil {
		return err
	}
	noticeJSON, err := model.EncodeNoticeJSON(c.Notice)
	if err != nil {
		return err
	}
	danmakuJSON, err := model.EncodeDanmakuJSON(c.Danmaku)
	if err != nil {
		return err
	}
	mediaProxyJSON, err := model.EncodeMediaProxyJSON(c.MediaProxy)
	if err != nil {
		return err
	}
	rec := model.SiteConfigRecord{
		SiteName: c.SiteName, SiteURL: c.SiteURL, Logo: c.Logo,
		Keyword: c.Keyword, Describe: c.Describe, State: c.State, Hint: c.Hint,
		SubscriptionsDisabled:       c.SubscriptionsDisabled,
		SubscriptionsRequireAccount: c.SubscriptionsRequireAccount,
		PrivateAccess:               c.PrivateAccess,
		DanmakuJSON:                 danmakuJSON,
		TipJSON:        tipJSON,
		NoticeJSON:     noticeJSON,
		MediaProxyJSON: mediaProxyJSON,
	}
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	siteBasicSaveMu.Lock()
	defer siteBasicSaveMu.Unlock()
	if err := db.Mdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.SiteConfigRecord{}).Error; err != nil {
			return err
		}
		return tx.Create(&rec).Error
	}); err != nil {
		return err
	}

	dropErr := DropConfigCache(config.SiteConfigBasic)
	ClearIndexPageCache()
	ClearProvideNetworkConfigCache()
	return dropErr
}

func cachedBasicHasDanmaku(data string) bool {
	var probe struct {
		Danmaku json.RawMessage `json:"danmaku"`
	}
	if err := json.Unmarshal([]byte(data), &probe); err != nil {
		return false
	}
	raw := strings.TrimSpace(string(probe.Danmaku))
	return raw != "" && raw != "null"
}

// GetSiteBasic 读取网站基本配置。没有记录时返回默认赞赏和公告，不写入缓存。
func GetSiteBasic() (model.BasicConfig, error) {
	return LoadCachedConfig(
		config.SiteConfigBasic,
		func(data string) (model.BasicConfig, error) {
			if !cachedBasicHasDanmaku(data) {
				return model.BasicConfig{}, errors.New("站点配置缓存缺少弹幕字段")
			}
			var cached model.BasicConfig
			if err := json.Unmarshal([]byte(data), &cached); err != nil {
				return model.BasicConfig{}, err
			}
			cached.SiteURL = NormalizeSiteURL(cached.SiteURL)
			cached.Tip = model.NormalizeTipConfig(cached.Tip)
			cached.Notice = model.NormalizeNoticeConfig(cached.Notice)
			return cached, nil
		},
		func() (model.BasicConfig, string, bool, error) {
			if db.Mdb == nil {
				return model.BasicConfig{}, "", false, errors.New("数据库未连接")
			}
			var rec model.SiteConfigRecord
			if err := db.Mdb.Order("id DESC").First(&rec).Error; err != nil {
				if RecordNotFound(err) {
					return model.BasicConfig{
						Danmaku:    model.DefaultDanmakuConfig(),
						Tip:        model.DefaultTipConfig(),
						Notice:     model.DefaultNoticeConfig(),
						MediaProxy: model.DefaultMediaProxyConfig(),
					}, "", false, nil
				}
				return model.BasicConfig{}, "", false, err
			}
			tip, err := model.DecodeTipJSON(rec.TipJSON)
			if err != nil {
				return model.BasicConfig{}, "", false, err
			}
			notice, err := model.DecodeNoticeJSON(rec.NoticeJSON)
			if err != nil {
				return model.BasicConfig{}, "", false, err
			}
			danmaku, err := model.DecodeDanmakuJSON(rec.DanmakuJSON)
			if err != nil {
				return model.BasicConfig{}, "", false, err
			}
			mediaProxy, err := model.DecodeMediaProxyJSON(rec.MediaProxyJSON)
			if err != nil {
				return model.BasicConfig{}, "", false, err
			}
			c := model.BasicConfig{
				SiteName: rec.SiteName, SiteURL: NormalizeSiteURL(rec.SiteURL), Logo: rec.Logo,
				Keyword: rec.Keyword, Describe: rec.Describe, State: rec.State, Hint: rec.Hint,
				SubscriptionsDisabled:       rec.SubscriptionsDisabled,
				SubscriptionsRequireAccount: rec.SubscriptionsRequireAccount,
				PrivateAccess:               rec.PrivateAccess,
				Danmaku:                     danmaku,
				Tip:                         tip,
				Notice:                      notice,
				MediaProxy:                  mediaProxy,
			}
			raw, err := json.Marshal(c)
			if err != nil {
				return model.BasicConfig{}, "", false, err
			}
			return c, string(raw), true, nil
		},
	)
}
