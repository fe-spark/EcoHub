package danmaku

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"server/internal/utils"
)

type sequelKind int

const (
	sequelNone sequelKind = iota
	sequelBare
	sequelSeason
	sequelPart
	sequelIssue
	sequelArc
)

type danmakuTitleInfo struct {
	Raw         string
	FullNorm    string
	NoMetaNorm  string
	BaseNorm    string
	SequelNum   int
	SequelKind  sequelKind
	Year        int
	SourceTag   string
	EditionTags []string
}

var (
	trailingBracketSourceRe = regexp.MustCompile(`(?i)([\])】])\s*(?:from|来源[:：]?)\s*([a-z0-9_\-\x{4e00}-\x{9fa5}]+)\s*$`)
	trailingKnownSourceRe   = regexp.MustCompile(`(?i)[\s\-_·]+(?:来源[:：]?\s*([a-z0-9_\-\x{4e00}-\x{9fa5}]+)|from\s+(360|qq|tencent|iqiyi|qiyi|youku|mgtv|mango|bilibili|bili|acfun|sohu|letv|leshi|pptv|migu|xigua|1905|cctv|cntv|hanju|renren|rr|douban))\s*$`)
	trailingBracketYrRe     = regexp.MustCompile(`[\s\-_·/]*[\[【(]\s*((?:19|20)\d{2})\s*[\]】)]\s*$`)
	trailingCategoryRe      = regexp.MustCompile(`(?i)[\s\-_·/]*[\[【(]\s*(?:电视剧|电影|动漫|动画|番剧|剧集|综艺|纪录片|短剧|网剧|国漫|日漫|美剧|韩剧|港剧|台剧|陆剧)\s*[\]】)]\s*$`)
	trailingTechLangRe      = regexp.MustCompile(`(?i)[\s\-_·/]*(?:[\[【(]\s*(?:4k|8k|2160p|1080p|720p|480p|hd|bd|bdrip|bluray|web-?dl|uhd|国语|国漫|中字|双字|中英双字|双语|普通话|粤语|英语|日语|韩语|原声|高清|超清|蓝光)\s*[\]】)]|\b(?:4k|8k|2160p|1080p|720p|480p|h264|h265|x264|x265|hevc|hd|bd)\b|(?:国语|中字|双字|普通话|粤语))\s*$`)
	trailingEditionRe       = regexp.MustCompile(`(?i)[\s\-_·/]*(?:[\[【(]\s*(dvd版|tv版|网络版|未删减版|无删减版|完整版|加长版|修复版|重制版|重置版|蓝光版|抢先版|先行版|公映版|导演剪辑版)\s*[\]】)]|(dvd版|tv版|网络版|未删减版|无删减版|完整版|加长版|修复版|重制版|重置版|蓝光版|抢先版|先行版|公映版|导演剪辑版))\s*$`)

	sequelUnitRe    = regexp.MustCompile(`(?i)^(.+?)[\s·\-_/：:．。、,，]*[\[【(]?\s*第?([一二三四五六七八九十百千万零两〇0-9]+)(季|部|期|篇|章|卷|弹)\s*[\]】)]?$`)
	sequelEngRe     = regexp.MustCompile(`(?i)^(.+?)[\s·\-_/：:．。、,，]*[\[【(]?\s*(season|series|part|vol|volume)\s*([0-9]{1,2})\s*[\]】)]?$`)
	sequelShortSRe  = regexp.MustCompile(`(?i)^(.+?)[\s·\-_/：:．。、,，]*[\[【(]?\s*s\s*([0-9]{1,2})\s*[\]】)]?$`)
	sequelBareNumRe = regexp.MustCompile(`^(.+?)[\s·\-_/：:．。、,，]*([0-9]{1,2})$`)
	sequelRomanRe   = regexp.MustCompile(`(?i)^(.+?)(?:[\s·\-_/：:]+)(i|ii|iii|iv|v|vi|vii|viii|ix|x)$`)

	searchYearTagRe = regexp.MustCompile(`[\[【(]\s*(?:19|20)\d{2}\s*[\]】)]`)
	searchNoiseRe   = regexp.MustCompile(`(?i)(?:【[^】]*】|\[[^\]]*\]|\b(?:4k|8k|2160p|1080p|720p|480p|hd|bd|tc|ts|h264|h265|x264|x265)\b|国语|国漫|中字|双字|普通话|粤语|先行版|抢先版|预告片)`)
)

var romanMap = map[string]int{
	"i": 1, "ii": 2, "iii": 3, "iv": 4, "v": 5,
	"vi": 6, "vii": 7, "viii": 8, "ix": 9, "x": 10,
}

func normalizeDanmakuText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case r == '\u3000':
			b.WriteByte(' ')
		case r >= '\uFF01' && r <= '\uFF5E':
			b.WriteRune(r - 0xFEE0)
		default:
			b.WriteRune(r)
		}
	}
	simplified := utils.TraditionalToSimplified(b.String())
	return strings.ToLower(strings.Join(strings.Fields(simplified), " "))
}

// compactTitleKey 移除标点与多余空白用于作品名比对，相邻 ASCII 数字之间保留空格防拼合。
func compactTitleKey(s string) string {
	s = normalizeDanmakuText(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	var lastWritten rune
	pendingSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if pendingSpace && lastWritten != 0 && isASCIIDigit(lastWritten) && isASCIIDigit(r) {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			lastWritten = r
			pendingSpace = false
			continue
		}
		if lastWritten != 0 {
			pendingSpace = true
		}
	}
	return b.String()
}

func isASCIIDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

func cleanSearchTitle(title string) string {
	s := normalizeDanmakuText(title)
	if s == "" {
		return ""
	}
	s = searchYearTagRe.ReplaceAllString(s, " ")
	s = searchNoiseRe.ReplaceAllString(s, " ")
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return strings.TrimSpace(title)
	}
	return s
}

func cacheTitleKey(title string) string {
	if norm := compactTitleKey(title); norm != "" {
		return norm
	}
	return strings.TrimSpace(title)
}

func parseDanmakuTitle(raw string) danmakuTitleInfo {
	norm := normalizeDanmakuText(raw)
	if norm == "" {
		return danmakuTitleInfo{Raw: raw}
	}

	info := danmakuTitleInfo{
		Raw:      raw,
		FullNorm: compactTitleKey(norm),
	}

	// 1. 剥离末尾非身份元信息（来源、年份、分类、清晰度/语种），保留版本修饰词（如 DVD版/TV版）
	cur := norm
	for {
		prev := cur
		if m := trailingBracketSourceRe.FindStringSubmatchIndex(cur); len(m) == 6 {
			if info.SourceTag == "" {
				info.SourceTag = strings.TrimSpace(cur[m[4]:m[5]])
			}
			// m[3] 为闭合括号结束字节偏移，保证 UTF-8 边界安全
			cur = strings.TrimSpace(cur[:m[3]])
		}
		if m := trailingKnownSourceRe.FindStringSubmatchIndex(cur); len(m) == 6 {
			tag := ""
			if m[2] >= 0 && m[3] > m[2] {
				tag = cur[m[2]:m[3]]
			} else if m[4] >= 0 && m[5] > m[4] {
				tag = cur[m[4]:m[5]]
			}
			if tag != "" && info.SourceTag == "" {
				info.SourceTag = strings.TrimSpace(tag)
			}
			cur = strings.TrimSpace(cur[:m[0]])
		}
		if m := trailingCategoryRe.FindStringSubmatchIndex(cur); len(m) == 2 {
			cur = strings.TrimSpace(cur[:m[0]])
		}
		if m := trailingBracketYrRe.FindStringSubmatchIndex(cur); len(m) == 4 {
			candidate := strings.TrimSpace(cur[:m[0]])
			if candidate != "" {
				if info.Year == 0 {
					info.Year, _ = strconv.Atoi(cur[m[2]:m[3]])
				}
				cur = candidate
			}
		}
		if m := trailingTechLangRe.FindStringSubmatchIndex(cur); len(m) == 2 {
			candidate := strings.TrimSpace(cur[:m[0]])
			if candidate != "" {
				cur = candidate
			}
		}
		cur = strings.TrimRight(cur, " ·-_/：:．。、,，")
		if cur == prev {
			break
		}
	}

	if cur == "" {
		cur = norm
	}
	info.NoMetaNorm = compactTitleKey(cur)

	// 2. 剥离末尾封装/版本词并记录 EditionTags，再提取末尾续作编号与主体名称
	baseCur := cur
	for {
		m := trailingEditionRe.FindStringSubmatch(baseCur)
		loc := trailingEditionRe.FindStringIndex(baseCur)
		if len(loc) != 2 || len(m) < 3 {
			break
		}
		candidate := strings.TrimSpace(baseCur[:loc[0]])
		if candidate == "" {
			break
		}
		tag := m[1]
		if tag == "" {
			tag = m[2]
		}
		if tag != "" {
			info.EditionTags = appendUniqueStr(info.EditionTags, tag)
		}
		baseCur = strings.TrimRight(candidate, " ·-_/：:．。、,，")
	}

	basePart, seqNum, seqKind := extractTrailingSequel(baseCur)
	info.BaseNorm = compactTitleKey(basePart)
	info.SequelNum = seqNum
	info.SequelKind = seqKind
	if info.BaseNorm == "" {
		info.BaseNorm = info.NoMetaNorm
		info.SequelNum = 0
		info.SequelKind = sequelNone
	}
	return info
}

func extractTrailingSequel(title string) (string, int, sequelKind) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", 0, sequelNone
	}

	if m := sequelUnitRe.FindStringSubmatch(title); len(m) == 4 {
		base := strings.TrimSpace(m[1])
		num, ok := parseChineseOrArabicInt(m[2])
		if base != "" && ok && num > 0 && num <= 50 {
			return base, num, mapUnitToSequelKind(m[3])
		}
	}
	if m := sequelEngRe.FindStringSubmatch(title); len(m) == 4 {
		base := strings.TrimSpace(m[1])
		num, err := strconv.Atoi(m[3])
		if base != "" && err == nil && num > 0 && num <= 50 {
			kind := sequelSeason
			if strings.EqualFold(m[2], "part") {
				kind = sequelPart
			} else if strings.HasPrefix(strings.ToLower(m[2]), "vol") {
				kind = sequelArc
			}
			return base, num, kind
		}
	}
	if m := sequelShortSRe.FindStringSubmatch(title); len(m) == 3 {
		base := strings.TrimSpace(m[1])
		num, err := strconv.Atoi(m[2])
		if base != "" && err == nil && num > 0 && num <= 50 {
			return base, num, sequelSeason
		}
	}
	if m := sequelRomanRe.FindStringSubmatch(title); len(m) == 3 {
		base := strings.TrimSpace(m[1])
		if num, ok := romanMap[strings.ToLower(m[2])]; ok && base != "" {
			return base, num, sequelBare
		}
	}
	if m := sequelBareNumRe.FindStringSubmatch(title); len(m) == 3 {
		base := strings.TrimSpace(m[1])
		num, err := strconv.Atoi(m[2])
		// 仅允许合理的续作序号（1..30），且紧贴在主体后时要求主体末字符非 ASCII 字母（排除 mp3/ps5/h264 等型号词）
		if base != "" && err == nil && num >= 1 && num <= 30 {
			runes := []rune(base)
			last := runes[len(runes)-1]
			if !isASCIIAlpha(last) || strings.HasSuffix(title, " "+m[2]) || strings.ContainsAny(string(title[len(m[1]):len(title)-len(m[2])]), " ·-_/:：") {
				return base, num, sequelBare
			}
		}
	}
	return title, 0, sequelNone
}

func isASCIIAlpha(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func mapUnitToSequelKind(unit string) sequelKind {
	switch unit {
	case "季":
		return sequelSeason
	case "部":
		return sequelPart
	case "期":
		return sequelIssue
	default:
		return sequelArc
	}
}

func parseChineseOrArabicInt(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(raw); err == nil {
		return n, n > 0
	}
	values := map[rune]int{'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	units := map[rune]int{'十': 10, '百': 100, '千': 1000, '万': 10000}
	total, section, number := 0, 0, 0
	for _, ch := range []rune(raw) {
		if v, ok := values[ch]; ok {
			number = v
			continue
		}
		unit, ok := units[ch]
		if !ok {
			return 0, false
		}
		if unit == 10000 {
			if number == 0 && section == 0 {
				section = 1
			} else {
				section += number
			}
			total += section * unit
			section, number = 0, 0
			continue
		}
		if number == 0 {
			number = 1
		}
		section += number * unit
		number = 0
	}
	total += section + number
	return total, total > 0
}

func appendUniqueStr(list []string, item string) []string {
	for _, v := range list {
		if v == item {
			return list
		}
	}
	return append(list, item)
}
