package shared

import (
	"net/url"
	"strings"

	"server/internal/model"
)

// IsWebPlayableVideo 判断单个播放链接是否为网页端可直连播放的视频资源。
func IsWebPlayableVideo(link string) bool {
	raw := strings.TrimSpace(link)
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "" {
		scheme := strings.ToLower(u.Scheme)
		if scheme != "http" && scheme != "https" {
			return false
		}
	}
	path := strings.ToLower(u.Path)
	return strings.HasSuffix(path, ".m3u8") ||
		strings.HasSuffix(path, ".mp4") ||
		strings.HasSuffix(path, ".flv") ||
		strings.HasSuffix(path, ".webm")
}

// HasWebPlayableEpisode 判断一条播放线路是否至少包含一集网页端可直连播放的链接。
func HasWebPlayableEpisode(links []model.MovieUrlInfo) bool {
	for _, ep := range links {
		if IsWebPlayableVideo(ep.Link) {
			return true
		}
	}
	return false
}

// FilterPlaySourcesByTVBoxConfig 按当前主站播放源配置过滤播放线路列表：
// 未启用过滤时原样返回；启用后强制保留当前主站线路，按 IncludeManual 控制自建线路，其余按白名单保留。
func FilterPlaySourcesByTVBoxConfig(sources []model.PlayLinkVo, primarySourceID string, cfg model.TVBoxConfig) []model.PlayLinkVo {
	if !cfg.FilterSources || len(sources) == 0 {
		return sources
	}
	allowedSet := make(map[string]struct{}, len(cfg.AllowedSourceIDs))
	for _, id := range cfg.AllowedSourceIDs {
		allowedSet[id] = struct{}{}
	}
	filtered := make([]model.PlayLinkVo, 0, len(sources))
	for _, source := range sources {
		isManual := source.IsManual || source.SourceId == "manual"
		isPrimary := primarySourceID != "" && source.SourceId == primarySourceID
		if isManual {
			if !cfg.IncludeManual {
				continue
			}
		} else if !isPrimary {
			if _, ok := allowedSet[source.SourceId]; !ok {
				continue
			}
		}
		filtered = append(filtered, source)
	}
	return filtered
}

// MarkWebPlayableFlags 结合主站播放源白名单与网页可直连规则，为每条线路标注 webPlayable。
func MarkWebPlayableFlags(lines []model.PlayLinkVo, primarySourceID string, cfg model.TVBoxConfig) {
	if len(lines) == 0 {
		return
	}
	allowed := FilterPlaySourcesByTVBoxConfig(lines, primarySourceID, cfg)
	allowedIDs := make(map[string]struct{}, len(allowed))
	for _, line := range allowed {
		allowedIDs[line.Id] = struct{}{}
	}
	for i := range lines {
		_, inAllowed := allowedIDs[lines[i].Id]
		playable := inAllowed && HasWebPlayableEpisode(lines[i].LinkList)
		lines[i].WebPlayable = &playable
	}
}
