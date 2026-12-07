package shared

import (
	"encoding/json"
	"strings"

	"server/internal/model"
	"server/internal/utils"
)

// CleanedPlayLine 清洗并应用来源站域名替换规则后的单条播放线路。
type CleanedPlayLine struct {
	GroupIndex  int
	GroupName   string
	LastEpisode string
	Links       []model.MovieUrlInfo
}

// MaxImportSyncLinesRunes import_sync_lines 数据库列最大字符数。
const MaxImportSyncLinesRunes = 512

// NormalizeImportLineNames 清洗并按忽略大小写顺序去重线路名称列表。
func NormalizeImportLineNames(names []string) []string {
	clean := make([]string, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, n := range names {
		trimmed := strings.TrimSpace(n)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		clean = append(clean, trimmed)
	}
	return clean
}

// BuildImportSyncLinesJSON 将选定追更的来源线路名称序列化为紧凑 JSON（空切片返回空串）。
func BuildImportSyncLinesJSON(names []string) string {
	clean := NormalizeImportLineNames(names)
	if len(clean) == 0 {
		return ""
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ParseImportSyncLinesJSON 反序列化存储的来源追更线路名列表。
func ParseImportSyncLinesJSON(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		return nil
	}
	return NormalizeImportLineNames(names)
}

// CleanSourcePlayRows 解析播放线路行并应用来源站的域名替换规则。
func CleanSourcePlayRows(src *model.FilmSource, rows []model.FilmSourcePlaylist) []CleanedPlayLine {
	if len(rows) == 0 {
		return nil
	}
	var rules []utils.DomainReplaceRule
	if src != nil && strings.TrimSpace(src.DomainReplaceRules) != "" {
		rules = utils.ParseDomainReplaceRules(src.DomainReplaceRules)
	}
	out := make([]CleanedPlayLine, 0, len(rows))
	for _, r := range rows {
		if r.LineKind != "" && r.LineKind != model.LineKindPlay {
			continue
		}
		var links []model.MovieUrlInfo
		if err := json.Unmarshal([]byte(r.Content), &links); err != nil {
			continue
		}
		cleanLinks := make([]model.MovieUrlInfo, 0, len(links))
		for _, link := range links {
			u := strings.TrimSpace(link.Link)
			if u == "" {
				continue
			}
			if len(rules) > 0 {
				u = utils.ApplyDomainReplaceRules(u, rules)
			}
			cleanLinks = append(cleanLinks, model.MovieUrlInfo{
				Episode: strings.TrimSpace(link.Episode),
				Link:    u,
			})
		}
		if len(cleanLinks) == 0 {
			continue
		}
		gName := strings.TrimSpace(r.GroupName)
		if gName == "" && src != nil {
			gName = strings.TrimSpace(src.Name)
		}
		if gName == "" && src != nil {
			gName = src.Id
		}
		if gName == "" {
			gName = r.SourceId
		}
		lastEp := strings.TrimSpace(r.LastEpisode)
		if lastEp == "" {
			lastEp = cleanLinks[len(cleanLinks)-1].Episode
		}
		out = append(out, CleanedPlayLine{
			GroupIndex:  r.GroupIndex,
			GroupName:   gName,
			LastEpisode: lastEp,
			Links:       cleanLinks,
		})
	}
	return out
}

// FilterCleanedPlayLinesByNames 按指定线路名筛选（filterNames 为空时保留全部）。
func FilterCleanedPlayLinesByNames(lines []CleanedPlayLine, filterNames []string) []CleanedPlayLine {
	if len(filterNames) == 0 {
		return lines
	}
	want := make(map[string]struct{}, len(filterNames))
	for _, n := range filterNames {
		if t := strings.TrimSpace(n); t != "" {
			want[strings.ToLower(t)] = struct{}{}
		}
	}
	if len(want) == 0 {
		return lines
	}
	out := make([]CleanedPlayLine, 0, len(lines))
	for _, l := range lines {
		if _, ok := want[strings.ToLower(strings.TrimSpace(l.GroupName))]; ok {
			out = append(out, l)
		}
	}
	return out
}
