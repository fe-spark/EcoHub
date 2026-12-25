package portal

import (
	"net/url"
	"strings"

	"server/internal/config"
	"server/internal/httpx"
	"server/internal/live"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/sourcecatalog"
)

// displaySiteName 网站设置里的名称。没填时用 EcoHub。
func displaySiteName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "EcoHub"
	}
	return name
}

var defaultTVBoxSiteHeaders = map[string]string{
	"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36",
}

func buildTVBoxSiteEntry(key, name string, siteType int, api string, searchable bool) map[string]any {
	searchVal := 0
	if searchable {
		searchVal = 1
	}
	return map[string]any{
		"key":         key,
		"name":        name,
		"type":        siteType,
		"api":         api,
		"searchable":  searchVal,
		"quickSearch": searchVal,
		"filterable":  1,
		"header":      defaultTVBoxSiteHeaders,
	}
}

func appendProvideKey(rawURL, key string) string {
	if key == "" {
		return rawURL
	}
	return rawURL + "?key=" + url.QueryEscape(key)
}

// buildTVBoxLives 生成 TVBox/影视仓标准 lives 配置（仅存在可用节目单时注入 DIYP EPG 地址）。
func buildTVBoxLives(baseURL, key string, includeEpg bool) []map[string]any {
	liveURL := baseURL + "/api/provide/live?format=m3u"
	if key != "" {
		liveURL += "&key=" + url.QueryEscape(key)
	}
	entry := map[string]any{
		"name":       "直播",
		"type":       0,
		"url":        liveURL,
		"playerType": 1,
	}
	if includeEpg {
		epgURL := baseURL + "/api/provide/live/epg/diyp?ch={name}&date={date}"
		if key != "" {
			epgURL += "&key=" + url.QueryEscape(key)
		}
		entry["epg"] = epgURL
	}
	return []map[string]any{entry}
}

func resolveEffectiveProvideBaseURL(siteURL, fallbackBaseURL string) (string, error) {
	if siteURL != "" {
		return siteURL, nil
	}
	baseURL := strings.TrimRight(fallbackBaseURL, "/")
	if baseURL == "" {
		return "", httpx.ErrMissingBaseURL
	}
	return baseURL, nil
}

// buildTVBoxConfig 使用订阅守卫确认的密钥与模式生成 TVBox 配置。
func (p *ProvideService) buildTVBoxConfig(fallbackBaseURL, key string, mode model.SubscriptionMode) (map[string]any, error) {
	basic, err := repobase.GetSiteBasic()
	if err != nil {
		return nil, err
	}
	baseURL, err := resolveEffectiveProvideBaseURL(basic.SiteURL, fallbackBaseURL)
	if err != nil {
		return nil, err
	}
	primary := sourcecatalog.CurrentPrimarySource()
	primaryID := ""
	if primary != nil {
		primaryID = primary.Id
	}
	tvboxCfg, err := repobase.GetTVBoxConfigForProvide(primaryID)
	if err != nil {
		return nil, err
	}
	if mode == model.SubscriptionAccount {
		tvboxCfg.DirectSourceIDs = nil
		tvboxCfg.CustomDirectSites = nil
	}

	siteName := displaySiteName(basic.SiteName)
	apiPath := baseURL + "/api/provide/vod"
	sites := make([]map[string]any, 0, 1+len(tvboxCfg.DirectSourceIDs)+len(tvboxCfg.CustomDirectSites))
	usedKeys := make(map[string]struct{}, 4)

	if primary != nil {
		sourceApi := appendProvideKey(apiPath, key)
		primaryKey := "source_" + primary.Id
		usedKeys[primaryKey] = struct{}{}
		sites = append(sites, buildTVBoxSiteEntry(primaryKey, siteName, 1, sourceApi, true))
	}

	if len(tvboxCfg.DirectSourceIDs) > 0 {
		directSet := make(map[string]struct{}, len(tvboxCfg.DirectSourceIDs))
		for _, id := range tvboxCfg.DirectSourceIDs {
			directSet[id] = struct{}{}
		}
		enabledSources, listErr := sourcecatalog.GetEnabledCollectSourceList()
		if listErr != nil {
			return nil, listErr
		}
		for _, src := range enabledSources {
			if _, ok := directSet[src.Id]; !ok || strings.TrimSpace(src.Uri) == "" {
				continue
			}
			siteKey := "direct_" + src.Id
			if _, dup := usedKeys[siteKey]; dup {
				continue
			}
			usedKeys[siteKey] = struct{}{}
			name := strings.TrimSpace(src.Name)
			if name == "" {
				name = src.Id
			}
			siteType := 1
			if src.ResolveFormat() == model.SourceFormatXML {
				siteType = 0
			}
			sites = append(sites, buildTVBoxSiteEntry(siteKey, name, siteType, src.Uri, true))
		}
	}

	for _, custom := range tvboxCfg.CustomDirectSites {
		if !custom.Enabled || strings.TrimSpace(custom.API) == "" {
			continue
		}
		siteKey := strings.TrimSpace(custom.Key)
		if siteKey == "" {
			continue
		}
		if _, dup := usedKeys[siteKey]; dup {
			continue
		}
		usedKeys[siteKey] = struct{}{}
		name := strings.TrimSpace(custom.Name)
		if name == "" {
			name = siteKey
		}
		sites = append(sites, buildTVBoxSiteEntry(siteKey, name, custom.Type, custom.API, custom.Searchable))
	}

	result := map[string]any{
		"spider":    "",
		"wallpaper": "",
		"logo":      "",
		"sites":     sites,
	}
	if live.LiveSvc.HasEnabledChannels() {
		result["lives"] = buildTVBoxLives(baseURL, key, live.LiveSvc.HasEpgData())
	}
	return result, nil
}

// buildAppSourceConfig 使用订阅守卫确认的密钥生成原生客户端配置。
// TODO(清理旧版App源): 仅供 HandleProvideApp 使用，随其一并删除。
func (p *ProvideService) buildAppSourceConfig(fallbackBaseURL, key string) (map[string]any, error) {
	basic, err := repobase.GetSiteBasic()
	if err != nil {
		return nil, err
	}
	baseURL, err := resolveEffectiveProvideBaseURL(basic.SiteURL, fallbackBaseURL)
	if err != nil {
		return nil, err
	}
	siteName := displaySiteName(basic.SiteName)
	hasLive := live.LiveSvc.HasEnabledChannels()

	return map[string]any{
		"code": 1,
		"msg":  "EcoHub 客户端软件源在线",
		"data": map[string]any{
			"site_name":      siteName,
			"site_url":       baseURL,
			"api_base":       baseURL + "/api",
			"version":        config.Version,
			"private_access": basic.PrivateAccess,
			"live_enabled":   hasLive,
			"live_url":       appendProvideKey(baseURL+"/api/provide/live", key),
			"status":         "online",
		},
	}, nil
}
