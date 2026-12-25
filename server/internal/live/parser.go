package live

import (
	"net/url"
	"regexp"
	"strings"

	"server/internal/model"
)

const defaultLiveGroup = "其他"

func normalizeGroupName(raw string) string {
	g := strings.TrimSpace(raw)
	switch strings.ToLower(g) {
	case "", "undefined", "null", "none", "默认分组":
		return defaultLiveGroup
	default:
		return g
	}
}

// ParsedChannel 单条解析出的直播频道线路
type ParsedChannel struct {
	GroupName string
	Name      string
	NormName  string
	Logo      string
	TvgID     string
	TvgName   string
	StreamURL string
}

// ParsedPlaylist 解析后的完整播放列表（含头部节目单地址）
type ParsedPlaylist struct {
	EpgURLs  []string
	Channels []ParsedChannel
}

var (
	extInfAttrRe     = regexp.MustCompile(`([a-zA-Z0-9_-]+)=["']([^"']*)["']`)
	bracketSuffixRe  = regexp.MustCompile(`[\(\[（【][^)\]）】]*[\)\]）】]`)
	qualitySuffixRe  = regexp.MustCompile(`(?i)(?:^|[\s\-_])(uhd|fhd|hd|sd|4k|8k|1080p|720p|高清|超清|蓝光|标清|流畅)+$`)
	cctvDashNumberRe = regexp.MustCompile(`(?i)^cctv[\s\-_]+(\d+\+?)(.*)$`)
)

// IsAllowedStreamURL 校验直播流 URL 协议及基本结构（仅允许 http/https 流地址）
func IsAllowedStreamURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 1024 {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "http" || scheme == "https"
}

// IsLikelyM3U8 判断流地址是否为 HLS (m3u8)
func IsLikelyM3U8(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return false
	}
	u, err := url.Parse(lower)
	if err == nil {
		if strings.Contains(strings.ToLower(u.Path), ".m3u8") {
			return true
		}
	}
	return strings.Contains(lower, ".m3u8") || strings.Contains(lower, "m3u8")
}

// NormalizeChannelName 生成用于跨源多线路聚合及 EPG 匹配的规范化频道名
func NormalizeChannelName(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return ""
	}
	s = strings.ReplaceAll(s, "\u3000", " ")
	s = bracketSuffixRe.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	for {
		next := strings.TrimSpace(qualitySuffixRe.ReplaceAllString(s, ""))
		if next == s || next == "" {
			break
		}
		s = next
	}
	if m := cctvDashNumberRe.FindStringSubmatch(s); len(m) >= 3 {
		rest := strings.TrimSpace(m[2])
		if rest == "" {
			s = "CCTV" + m[1]
		} else {
			s = "CCTV" + m[1] + rest
		}
	}
	s = strings.Join(strings.Fields(s), "")
	return strings.ToUpper(s)
}

// ParsePlaylistEx 解析 M3U 或 TXT 格式直播源，并提取 #EXTM3U 头部的 EPG 地址
func ParsePlaylistEx(raw string, kind string) ParsedPlaylist {
	cleaned := strings.TrimPrefix(raw, "\ufeff")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	trimmed := strings.TrimSpace(cleaned)
	if trimmed == "" {
		return ParsedPlaylist{}
	}

	isM3U := strings.EqualFold(kind, model.LiveSourceKindM3U) ||
		strings.HasPrefix(strings.ToUpper(trimmed), "#EXTM3U") ||
		strings.Contains(trimmed, "#EXTINF:")

	if isM3U {
		if pl := parseM3U(cleaned); len(pl.Channels) > 0 || len(pl.EpgURLs) > 0 {
			return pl
		}
	}
	return ParsedPlaylist{Channels: parseTXT(cleaned)}
}

func parseM3U(raw string) ParsedPlaylist {
	lines := strings.Split(raw, "\n")
	var out ParsedPlaylist
	epgSeen := make(map[string]struct{}, 2)

	type extMeta struct {
		group   string
		name    string
		logo    string
		tvgID   string
		tvgName string
	}
	var pending *extMeta
	currentGroup := ""

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(line), "#EXTM3U") {
			for _, u := range extractM3UEpgURLs(line) {
				if _, dup := epgSeen[u]; !dup {
					epgSeen[u] = struct{}{}
					out.EpgURLs = append(out.EpgURLs, u)
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#EXTGRP:") {
			grp := strings.TrimSpace(strings.TrimPrefix(line, "#EXTGRP:"))
			if grp != "" {
				currentGroup = grp
				if pending != nil && pending.group == "" {
					pending.group = grp
				}
			}
			continue
		}
		if strings.HasPrefix(line, "#EXTINF:") {
			meta := &extMeta{group: currentGroup}
			header := strings.TrimPrefix(line, "#EXTINF:")
			if commaIdx := findExtInfComma(header); commaIdx >= 0 {
				attrsPart := header[:commaIdx]
				meta.name = strings.TrimSpace(header[commaIdx+1:])
				for _, match := range extInfAttrRe.FindAllStringSubmatch(attrsPart, -1) {
					key := strings.ToLower(match[1])
					val := strings.TrimSpace(match[2])
					switch key {
					case "group-title":
						if val != "" {
							meta.group = val
						}
					case "tvg-logo":
						meta.logo = val
					case "tvg-id":
						meta.tvgID = val
					case "tvg-name":
						meta.tvgName = val
						if meta.name == "" {
							meta.name = val
						}
					}
				}
			} else {
				meta.name = strings.TrimSpace(header)
			}
			pending = meta
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}

		if pending != nil {
			streamURL := strings.TrimSpace(line)
			if IsAllowedStreamURL(streamURL) {
				name := strings.TrimSpace(pending.name)
				if name == "" {
					name = "未命名频道"
				}
				group := normalizeGroupName(pending.group)
				norm := NormalizeChannelName(name)
				if norm == "" {
					norm = name
				}
				out.Channels = append(out.Channels, ParsedChannel{
					GroupName: group,
					Name:      name,
					NormName:  norm,
					Logo:      sanitizeLogoURL(pending.logo),
					TvgID:     pending.tvgID,
					TvgName:   pending.tvgName,
					StreamURL: streamURL,
				})
			}
			pending = nil
		}
	}
	return out
}

func extractM3UEpgURLs(headerLine string) []string {
	var urls []string
	for _, match := range extInfAttrRe.FindAllStringSubmatch(headerLine, -1) {
		key := strings.ToLower(match[1])
		if key != "x-tvg-url" && key != "url-tvg" && key != "tvg-url" {
			continue
		}
		for _, part := range strings.Split(match[2], ",") {
			u := strings.TrimSpace(part)
			if IsAllowedStreamURL(u) {
				urls = append(urls, u)
			}
		}
	}
	return urls
}

func findExtInfComma(header string) int {
	inQuote := byte(0)
	for i := 0; i < len(header); i++ {
		ch := header[i]
		if ch == '"' || ch == '\'' {
			if inQuote == 0 {
				inQuote = ch
			} else if inQuote == ch {
				inQuote = 0
			}
			continue
		}
		if ch == ',' && inQuote == 0 {
			return i
		}
	}
	return -1
}

func parseTXT(raw string) []ParsedChannel {
	lines := strings.Split(raw, "\n")
	var out []ParsedChannel
	currentGroup := defaultLiveGroup

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if grp, ok := parseTXTGenreHeader(line); ok {
			currentGroup = normalizeGroupName(grp)
			continue
		}
		commaIdx := strings.Index(line, ",")
		if commaIdx <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:commaIdx])
		urlsPart := strings.TrimSpace(line[commaIdx+1:])
		if name == "" || urlsPart == "" {
			continue
		}
		norm := NormalizeChannelName(name)
		if norm == "" {
			norm = name
		}
		for _, candidate := range strings.Split(urlsPart, "#") {
			streamURL := cleanStreamToken(candidate)
			if !IsAllowedStreamURL(streamURL) {
				continue
			}
			out = append(out, ParsedChannel{
				GroupName: currentGroup,
				Name:      name,
				NormName:  norm,
				StreamURL: streamURL,
			})
		}
	}
	return out
}

func parseTXTGenreHeader(line string) (string, bool) {
	commaIdx := strings.LastIndex(line, ",")
	if commaIdx < 0 {
		return "", false
	}
	if !strings.EqualFold(strings.TrimSpace(line[commaIdx+1:]), "#genre#") {
		return "", false
	}
	return strings.TrimSpace(line[:commaIdx]), true
}

func cleanStreamToken(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.LastIndex(s, "$"); idx > 0 {
		// 兼容 TVBox TXT "http://.../index.m3u8$高清" 写法，同时避免误截断 URL 路径或查询参数中的 $
		suffix := strings.TrimSpace(s[idx+1:])
		if !strings.ContainsAny(suffix, "/?&=:") {
			candidate := strings.TrimSpace(s[:idx])
			if IsAllowedStreamURL(candidate) {
				return candidate
			}
		}
	}
	return s
}

func sanitizeLogoURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 512 || strings.ContainsAny(trimmed, "\r\n\t ") {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Hostname() == "" {
			return ""
		}
		return trimmed
	}
	if strings.HasPrefix(trimmed, "//") {
		u, err := url.Parse("https:" + trimmed)
		if err != nil || u.Hostname() == "" {
			return ""
		}
		return trimmed
	}
	return ""
}
