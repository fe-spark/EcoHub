package danmaku

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"server/internal/utils"
)

const (
	// 标题边缘分隔符。剥装饰和拆续作编号共用，避免两处各写一套。
	titleSeparators = " ·-_/：:．。、,，"
	titleTokenTrim  = titleSeparators + "[【("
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
	Category    string
	EditionTags []string
}

var (
	// 英文续作记号必须自成一词，分隔符在记号前面，避免把 Avengers 末尾的 s 当成 S2。
	sequelEngRe    = regexp.MustCompile(`(?i)^(.+?)(?:[\s·\-_/：:．。、,，]+|[\[【(]\s*)(season|series|part|vol|volume)\s*([0-9]{1,2})\s*[\]】)]?$`)
	sequelShortSRe = regexp.MustCompile(`(?i)^(.+?)(?:[\s·\-_/：:．。、,，]+|[\[【(]\s*)s\s*([0-9]{1,2})\s*[\]】)]?$`)
	sequelRomanRe  = regexp.MustCompile(`(?i)^(.+?)(?:[\s·\-_/：:]+)(i|ii|iii|iv|v|vi|vii|viii|ix|x)$`)

	// 续作单位是语法标记，不是片名名单。中文数字必须带「第」才算序号。
	sequelUnitKind = map[rune]sequelKind{
		'季': sequelSeason,
		'部': sequelPart,
		'期': sequelIssue,
		'篇': sequelArc,
		'章': sequelArc,
		'卷': sequelArc,
		'弹': sequelArc,
	}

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

// splitTrailingBareYear 拆出紧贴片名末尾的 4 位发行年份（如「神话2010」「平凡的世界2015」）。
// 仅在原片名不含括号年份、年份处于合理发行区间且剥离后正文非空时生效，避免误伤「2012」「银翼杀手2049」等固有数字片名。
func splitTrailingBareYear(raw string) (string, int, bool) {
	info := parseDanmakuTitle(raw)
	if info.Year > 0 {
		return "", 0, false
	}
	norm := normalizeDanmakuText(raw)
	if norm == "" {
		return "", 0, false
	}
	cur, editions := peelTrailingDecorations(norm, &danmakuTitleInfo{})
	if cur == "" {
		return "", 0, false
	}
	runes := []rune(strings.TrimRight(cur, ".!?！。？…~～"))
	if len(runes) < 5 {
		return "", 0, false
	}
	tail := runes[len(runes)-4:]
	for _, r := range tail {
		if !isASCIIDigit(r) {
			return "", 0, false
		}
	}
	headRunes := runes[:len(runes)-4]
	if isASCIIDigit(headRunes[len(headRunes)-1]) {
		return "", 0, false
	}
	year, err := strconv.Atoi(string(tail))
	maxYear := time.Now().Year() + 1
	if err != nil || year < 1900 || year > maxYear {
		return "", 0, false
	}
	base := strings.TrimSpace(strings.TrimRight(string(headRunes), titleSeparators))
	if base == "" {
		return "", 0, false
	}
	if len(editions) > 0 {
		base = joinEditions(base, editions)
	}
	return base, year, true
}

func cacheTitleKey(title string) string {
	info := parseDanmakuTitle(title)
	base := info.BaseNorm
	if base == "" {
		base = info.FullNorm
	}
	if base == "" {
		return strings.TrimSpace(title)
	}
	// 续作、年份、品类不同的片名不能共用一条缓存。
	return fmt.Sprintf("%s|%d|%d|%d|%s", base, info.SequelNum, int(info.SequelKind), info.Year, info.Category)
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

	// 只从末尾往回剥装饰。版别先摘下来，比较用的 NoMetaNorm 再按原顺序贴回去。
	cur, editions := peelTrailingDecorations(norm, &info)
	if cur == "" {
		cur = norm
	}
	info.NoMetaNorm = compactTitleKey(joinEditions(cur, editions))

	basePart, seqNum, seqKind := extractTrailingSequel(cur)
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
	title = strings.TrimRight(strings.TrimSpace(title), ".!?！。？…~～)]】")
	if title == "" {
		return "", 0, sequelNone
	}
	if base, num, kind, ok := splitUnitSequel(title); ok {
		return base, num, kind
	}
	if base, num, kind, ok := splitLexicalSequel(title); ok {
		return base, num, kind
	}
	if base, num, ok := splitBareSequel(title); ok {
		return base, num, sequelBare
	}
	return title, 0, sequelNone
}

func splitUnitSequel(title string) (string, int, sequelKind, bool) {
	s := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(title), ")]】"))
	runes := []rune(s)
	if len(runes) < 2 {
		return "", 0, sequelNone, false
	}
	kind, isUnit := sequelUnitKind[runes[len(runes)-1]]
	if !isUnit {
		return "", 0, sequelNone, false
	}
	base, numRaw, marked, separated, ok := takeTrailingNumber(string(runes[:len(runes)-1]))
	if !ok {
		return "", 0, sequelNone, false
	}
	num, parsed := parseChineseOrArabicInt(numRaw)
	if !parsed || num <= 0 || num > 50 {
		return "", 0, sequelNone, false
	}
	if !marked && (!isASCIIDigits(numRaw) || asciiNumberGlued(base, separated, numRaw)) {
		return "", 0, sequelNone, false
	}
	return base, num, kind, true
}

func splitLexicalSequel(title string) (string, int, sequelKind, bool) {
	if m := sequelEngRe.FindStringSubmatch(title); len(m) == 4 {
		base := strings.TrimSpace(m[1])
		num, err := strconv.Atoi(m[3])
		if base != "" && err == nil && num > 0 && num <= 50 {
			kind := sequelSeason
			switch {
			case strings.EqualFold(m[2], "part"):
				kind = sequelPart
			case strings.HasPrefix(strings.ToLower(m[2]), "vol"):
				kind = sequelArc
			}
			return base, num, kind, true
		}
	}
	if m := sequelShortSRe.FindStringSubmatch(title); len(m) == 3 {
		base := strings.TrimSpace(m[1])
		num, err := strconv.Atoi(m[2])
		if base != "" && err == nil && num > 0 && num <= 50 {
			return base, num, sequelSeason, true
		}
	}
	if m := sequelRomanRe.FindStringSubmatch(title); len(m) == 3 {
		base := strings.TrimSpace(m[1])
		if num, ok := romanMap[strings.ToLower(m[2])]; ok && base != "" {
			return base, num, sequelBare, true
		}
	}
	return "", 0, sequelNone, false
}

// splitBareSequel 只认末尾 1 到 2 位阿拉伯数字。更长的数字是片名的一部分。
func splitBareSequel(title string) (string, int, bool) {
	h := []rune(strings.TrimSpace(title))
	end := len(h)
	start := end
	for start > 0 && end-start < 2 && isASCIIDigit(h[start-1]) {
		start--
	}
	if start == end {
		return "", 0, false
	}
	numRaw := string(h[start:end])
	prefixEnd := start
	separated := false
	for prefixEnd > 0 && strings.ContainsRune(titleSeparators, h[prefixEnd-1]) {
		separated = true
		prefixEnd--
	}
	base := strings.TrimSpace(string(h[:prefixEnd]))
	num, err := strconv.Atoi(numRaw)
	if base == "" || err != nil || num < 1 || num > 30 || asciiNumberGlued(base, separated, numRaw) {
		return "", 0, false
	}
	return base, num, true
}

// takeTrailingNumber 取末尾能解析的最长数字。「第」算序号标记，不算进主体。
func takeTrailingNumber(head string) (base, numRaw string, marked, separated, ok bool) {
	h := []rune(strings.TrimSpace(head))
	if len(h) == 0 {
		return
	}
	end := len(h)
	start := end
	for start > 0 {
		if _, parsed := parseChineseOrArabicInt(string(h[start-1 : end])); !parsed {
			break
		}
		start--
	}
	if start == end {
		return
	}
	numRaw = string(h[start:end])
	prefix := h[:start]
	for len(prefix) > 0 && prefix[len(prefix)-1] == ' ' {
		prefix = prefix[:len(prefix)-1]
	}
	if len(prefix) > 0 && prefix[len(prefix)-1] == '第' {
		marked = true
		prefix = prefix[:len(prefix)-1]
	}
	rawPrefix := string(prefix)
	trimmed := strings.TrimRight(rawPrefix, titleTokenTrim)
	base = strings.TrimSpace(trimmed)
	if base == "" {
		return "", "", false, false, false
	}
	return base, numRaw, marked, trimmed != rawPrefix, true
}

// asciiNumberGlued 为真表示数字粘在英文或更长数字上，例如 mp3、2012。
func asciiNumberGlued(base string, separated bool, numRaw string) bool {
	if separated || !isASCIIDigits(numRaw) {
		return false
	}
	runes := []rune(base)
	if len(runes) == 0 {
		return false
	}
	last := runes[len(runes)-1]
	return isASCIIAlpha(last) || isASCIIDigit(last)
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isASCIIDigit(r) {
			return false
		}
	}
	return true
}

func isASCIIAlpha(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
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
