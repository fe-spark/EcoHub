package hlsfilter

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const fallbackBaseURL = "https://m3u8.local/_base_/index.m3u8"

var (
	reStreamInf    = regexp.MustCompile(`(?i)#EXT-X-STREAM-INF\b`)
	reMediaTag     = regexp.MustCompile(`(?i)^#EXT-X-MEDIA:`)
	reUriAttr      = regexp.MustCompile(`(?i)(URI=")([^"]*)(")`)
	reCueOut       = regexp.MustCompile(`(?i)^#EXT-X-CUE-OUT(?::|-CONT\b|$)`)
	reCueIn        = regexp.MustCompile(`(?i)^#EXT-X-CUE-IN(?::|$)`)
	reExtInfDur    = regexp.MustCompile(`^#EXTINF:([\d.]+)`)
	reTrailingEol  = regexp.MustCompile(`\r?\n$`)
	reTrailDigits  = regexp.MustCompile(`^(.*?)(\d+)$`)
	reAllDigits    = regexp.MustCompile(`^\d+$`)
	reHex32        = regexp.MustCompile(`(?i)^[0-9a-f]{32}$`)
	reHex16Plus    = regexp.MustCompile(`(?i)^[0-9a-f]{16,}$`)
	reSepPrefix    = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_-]*?[_-])(\d+)$`)
	reWordPrefix   = regexp.MustCompile(`^([a-z]{2,12}|[A-Z]{2,12})(\d+)$`)
	reRandomAlnum  = regexp.MustCompile(`^[a-zA-Z0-9]{6,14}$`)
	reKeyMethodNon = regexp.MustCompile(`(?i)METHOD\s*=\s*NONE\b`)
	reAllNines     = regexp.MustCompile(`^9+$`)
)

// ParsedSegment 表示 M3U8 中的单个媒体切片及其上下文状态。
type ParsedSegment struct {
	RawURI    string
	DirPrefix string
	Stem      string
	Format    string
	Duration  float64
	ActiveKey string
	ActiveMap string
	InCueOut  bool
	PreTags   []string
	MatchPath string
	Dropped   bool
}

// MediaBlock 表示以 #EXT-X-DISCONTINUITY 分隔的连续片段块。
type MediaBlock struct {
	HasLeadingDiscontinuity bool
	Segments                []*ParsedSegment
	Duration                float64
	SingleDir               string
	HasSingleDir            bool
}

// ParsedPlaylist 表示解析后的媒体播放列表结构。
type ParsedPlaylist struct {
	HeaderLines []string
	Blocks      []*MediaBlock
	HasEndList  bool
}

// IsMasterPlaylist 判断是否为包含子清单引用的 Master Playlist。
func IsMasterPlaylist(text string) bool {
	return reStreamInf.MatchString(text)
}

func incrementDecimalString(digits string) string {
	b := []byte(digits)
	carry := byte(1)
	for i := len(b) - 1; i >= 0; i-- {
		sum := (b[i] - '0') + carry
		if sum >= 10 {
			b[i] = (sum - 10) + '0'
			carry = 1
		} else {
			b[i] = sum + '0'
			carry = 0
		}
	}
	if carry > 0 {
		return "1" + string(b)
	}
	return string(b)
}

// IsContiguousSequence 判断两个切片文件名主干是否构成连续自增序号。
func IsContiguousSequence(stemA, stemB string) bool {
	mA := reTrailDigits.FindStringSubmatch(stemA)
	mB := reTrailDigits.FindStringSubmatch(stemB)
	if mA == nil || mB == nil || mA[1] != mB[1] {
		return false
	}
	digitsA, digitsB := mA[2], mB[2]
	normA := strings.TrimLeft(digitsA, "0")
	if normA == "" {
		normA = "0"
	}
	normB := strings.TrimLeft(digitsB, "0")
	if normB == "" {
		normB = "0"
	}
	if incrementDecimalString(normA) != normB {
		return false
	}
	if len(digitsA) == len(digitsB) {
		return true
	}
	return len(digitsB) == len(digitsA)+1 && reAllNines.MatchString(normA)
}

func classifyStemFormat(stem string) string {
	if reAllDigits.MatchString(stem) {
		return "digits"
	}
	if reHex32.MatchString(stem) {
		return "hex32"
	}
	if reHex16Plus.MatchString(stem) {
		return "hex16_plus"
	}
	if m := reSepPrefix.FindStringSubmatch(stem); m != nil {
		return "prefix_digits:" + m[1]
	}
	if m := reWordPrefix.FindStringSubmatch(stem); m != nil {
		return "prefix_digits:" + m[1]
	}
	if reRandomAlnum.MatchString(stem) {
		return "random_alnum"
	}
	return "other"
}

// NormalizeKey 归一化 EXT-X-KEY 标签，METHOD=NONE 视作无加密。
func NormalizeKey(keyLine string) string {
	if keyLine == "" || reKeyMethodNon.MatchString(keyLine) {
		return ""
	}
	return keyLine
}

func resolveURLRef(baseURL, rawRef string) string {
	trimmed := strings.TrimSpace(rawRef)
	if trimmed == "" || baseURL == "" {
		return trimmed
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return trimmed
	}
	ref, err := url.Parse(trimmed)
	if err != nil {
		return trimmed
	}
	return base.ResolveReference(ref).String()
}

func parseSegmentLocation(rawURI, baseURL string) (dirPrefix, stem, matchPath string) {
	effectiveBase := baseURL
	if effectiveBase == "" {
		effectiveBase = fallbackBaseURL
	}
	baseParsed, errBase := url.Parse(effectiveBase)
	refParsed, errRef := url.Parse(rawURI)
	if errBase == nil && errRef == nil {
		resolved := baseParsed.ResolveReference(refParsed)
		pathname := resolved.Path
		if pathname == "" {
			pathname = "/"
		}
		lastSlash := strings.LastIndex(pathname, "/")
		dirPath := "/"
		filename := pathname
		if lastSlash >= 0 {
			dirPath = pathname[:lastSlash+1]
			filename = pathname[lastSlash+1:]
		}
		if dotIdx := strings.LastIndex(filename, "."); dotIdx > 0 {
			stem = filename[:dotIdx]
		} else {
			stem = filename
		}
		isSynthetic := strings.EqualFold(resolved.Hostname(), "m3u8.local")
		cleanedPath := pathname
		if isSynthetic {
			cleanedPath = strings.TrimPrefix(pathname, "/_base_")
		}
		query := ""
		if resolved.RawQuery != "" {
			query = "?" + resolved.RawQuery
		}
		hostPart := ""
		if !isSynthetic {
			hostPart = resolved.Hostname()
		}
		matchPath = hostPart + cleanedPath + query
		origin := resolved.Scheme + "://" + resolved.Host
		dirPrefix = origin + dirPath
		return dirPrefix, stem, matchPath
	}

	clean := strings.SplitN(strings.SplitN(rawURI, "#", 2)[0], "?", 2)[0]
	lastSlash := strings.LastIndex(clean, "/")
	filename := clean
	if lastSlash >= 0 {
		dirPrefix = clean[:lastSlash+1]
		filename = clean[lastSlash+1:]
	}
	if dotIdx := strings.LastIndex(filename, "."); dotIdx > 0 {
		stem = filename[:dotIdx]
	} else {
		stem = filename
	}
	return dirPrefix, stem, rawURI
}

func computeBlockStats(block *MediaBlock) {
	var duration float64
	singleDir := ""
	mixedDir := false
	for i, seg := range block.Segments {
		duration += seg.Duration
		if i == 0 {
			singleDir = seg.DirPrefix
		} else if seg.DirPrefix != singleDir {
			mixedDir = true
		}
	}
	block.Duration = duration
	if !mixedDir && len(block.Segments) > 0 {
		block.SingleDir = singleDir
		block.HasSingleDir = true
	} else {
		block.SingleDir = ""
		block.HasSingleDir = false
	}
}

func isBlockFullyDropped(block *MediaBlock) bool {
	for _, seg := range block.Segments {
		if !seg.Dropped {
			return false
		}
	}
	return true
}

func dropWholeBlock(block *MediaBlock) {
	for _, seg := range block.Segments {
		seg.Dropped = true
	}
}

func getRemainingBlockDir(block *MediaBlock) (string, bool) {
	dir := ""
	has := false
	for _, seg := range block.Segments {
		if seg.Dropped {
			continue
		}
		if !has {
			dir = seg.DirPrefix
			has = true
		} else if seg.DirPrefix != dir {
			return "", false
		}
	}
	return dir, has
}

// ParseMediaBlocks 将媒体 M3U8 清单解析为带上下文状态的媒体块集合。
func ParseMediaBlocks(m3u8Text, baseURL string) ParsedPlaylist {
	rawLines := strings.Split(strings.ReplaceAll(m3u8Text, "\r\n", "\n"), "\n")
	var headerLines []string
	var blocks []*MediaBlock
	currentBlock := &MediaBlock{}

	inBody := false
	currentKey := ""
	currentMap := ""
	inCueOut := false
	var pendingDuration float64
	var pendingSegTags []string
	hasEndList := false

	for _, rawLine := range rawLines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		if trimmed == "#EXT-X-ENDLIST" {
			hasEndList = true
			break
		}
		if strings.HasPrefix(trimmed, "#EXT-X-KEY:") {
			currentKey = trimmed
			continue
		}
		if strings.HasPrefix(trimmed, "#EXT-X-MAP:") {
			currentMap = trimmed
			continue
		}
		if reCueOut.MatchString(trimmed) {
			inBody = true
			inCueOut = true
			continue
		}
		if reCueIn.MatchString(trimmed) {
			inBody = true
			inCueOut = false
			continue
		}
		if trimmed == "#EXT-X-DISCONTINUITY" {
			inBody = true
			if len(currentBlock.Segments) > 0 {
				computeBlockStats(currentBlock)
				blocks = append(blocks, currentBlock)
				currentBlock = &MediaBlock{HasLeadingDiscontinuity: true}
			} else {
				currentBlock.HasLeadingDiscontinuity = true
			}
			pendingSegTags = nil
			pendingDuration = 0
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			if strings.HasPrefix(trimmed, "#EXTINF:") {
				inBody = true
				if m := reExtInfDur.FindStringSubmatch(trimmed); m != nil {
					if v, err := strconv.ParseFloat(m[1], 64); err == nil {
						pendingDuration = v
					}
				}
				pendingSegTags = append(pendingSegTags, trimmed)
			} else if !inBody {
				headerLines = append(headerLines, trimmed)
			} else {
				pendingSegTags = append(pendingSegTags, trimmed)
			}
			continue
		}

		inBody = true
		dirPrefix, stem, matchPath := parseSegmentLocation(trimmed, baseURL)
		currentBlock.Segments = append(currentBlock.Segments, &ParsedSegment{
			RawURI:    trimmed,
			DirPrefix: dirPrefix,
			Stem:      stem,
			Format:    classifyStemFormat(stem),
			Duration:  pendingDuration,
			ActiveKey: currentKey,
			ActiveMap: currentMap,
			InCueOut:  inCueOut,
			PreTags:   pendingSegTags,
			MatchPath: matchPath,
		})
		pendingSegTags = nil
		pendingDuration = 0
	}

	if len(currentBlock.Segments) > 0 {
		computeBlockStats(currentBlock)
		blocks = append(blocks, currentBlock)
	}

	return ParsedPlaylist{
		HeaderLines: headerLines,
		Blocks:      blocks,
		HasEndList:  hasEndList,
	}
}

// RebuildM3u8Playlist 重建安全播放列表，保留必要的 DISCONTINUITY 与 KEY/MAP 状态。
func RebuildM3u8Playlist(pl ParsedPlaylist, eol string, hasTrailingNewline bool) string {
	outLines := make([]string, 0, len(pl.HeaderLines)+64)
	outLines = append(outLines, pl.HeaderLines...)
	lastEmittedKey := ""
	lastEmittedMap := ""
	var lastKeptSeg *ParsedSegment
	hadDropSinceLastKept := false

	for _, block := range pl.Blocks {
		isFirstKeptInBlock := true
		for _, seg := range block.Segments {
			if seg.Dropped {
				hadDropSinceLastKept = true
				continue
			}

			if lastKeptSeg == nil || !hadDropSinceLastKept {
				if isFirstKeptInBlock && block.HasLeadingDiscontinuity && !hadDropSinceLastKept {
					outLines = append(outLines, "#EXT-X-DISCONTINUITY")
				}
			} else {
				contiguousSplice := lastKeptSeg.DirPrefix == seg.DirPrefix &&
					IsContiguousSequence(lastKeptSeg.Stem, seg.Stem)
				if !contiguousSplice {
					outLines = append(outLines, "#EXT-X-DISCONTINUITY")
				}
			}

			normK := NormalizeKey(seg.ActiveKey)
			if normK != lastEmittedKey {
				if normK != "" {
					outLines = append(outLines, normK)
				} else {
					outLines = append(outLines, "#EXT-X-KEY:METHOD=NONE")
				}
				lastEmittedKey = normK
			}
			if seg.ActiveMap != "" && seg.ActiveMap != lastEmittedMap {
				outLines = append(outLines, seg.ActiveMap)
				lastEmittedMap = seg.ActiveMap
			}

			outLines = append(outLines, seg.PreTags...)
			outLines = append(outLines, seg.RawURI)

			lastKeptSeg = seg
			hadDropSinceLastKept = false
			isFirstKeptInBlock = false
		}
	}

	if pl.HasEndList {
		outLines = append(outLines, "#EXT-X-ENDLIST")
	}

	res := strings.Join(outLines, eol)
	if hasTrailingNewline {
		res += eol
	}
	return res
}
