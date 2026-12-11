package hlsfilter

import (
	"math"
	"regexp"
	"strings"
)

const (
	maxRemovalRatio           = 0.20
	minDominantSegments       = 20
	minDominantDirRatio       = 0.65
	maxMidrollDuration        = 45.0
	maxPrerollDuration        = 45.0
	maxIslandSegments         = 25
	softMaxRemovedSeconds     = 180.0
	softMaxRemovedDurRatio    = 0.05
	hardMaxRemovedSeconds     = 360.0
	keyNoneSentinel           = "__NONE__"
)

var adPathPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)adjump`),
	regexp.MustCompile(`(?i)guanggao`),
	regexp.MustCompile(`(?i)adplayer`),
	regexp.MustCompile(`(?i)/cms/ad/`),
	regexp.MustCompile(`(?i)redtraffic`),
}

var nonSequentialFormats = map[string]bool{
	"hex32":        true,
	"hex16_plus":   true,
	"random_alnum": true,
}

// StripResult 表示单次 M3U8 去广结果。
type StripResult struct {
	Content          string
	RemovedCount     int
	RemovedDuration  float64
	ProbeIncomplete  bool
}

// PassesRemovalSafetyCheck 执行删片比例与时长熔断校验，防止误删正片。
func PassesRemovalSafetyCheck(totalSegments int, totalDuration float64, removedCount int, removedDuration float64) bool {
	if removedCount <= 0 || totalSegments <= 0 {
		return false
	}
	remaining := totalSegments - removedCount
	durationRatio := 1.0
	if totalDuration > 0 {
		durationRatio = removedDuration / totalDuration
	}
	if remaining == 0 ||
		float64(removedCount)/float64(totalSegments) > maxRemovalRatio ||
		removedDuration > hardMaxRemovedSeconds ||
		(removedDuration > softMaxRemovedSeconds && durationRatio > softMaxRemovedDurRatio) {
		return false
	}
	return true
}

func matchesAdPath(seg *ParsedSegment) bool {
	for _, re := range adPathPatterns {
		if re.MatchString(seg.MatchPath) {
			return true
		}
	}
	return false
}

func normalizedKeyTag(seg *ParsedSegment) string {
	k := NormalizeKey(seg.ActiveKey)
	if k == "" {
		return keyNoneSentinel
	}
	return k
}

func hasStrongDigitLengthJump(stemA, stemB string) bool {
	mA := reTrailDigits.FindStringSubmatch(stemA)
	mB := reTrailDigits.FindStringSubmatch(stemB)
	if mA == nil || mB == nil {
		return false
	}
	diff := len(mA[2]) - len(mB[2])
	if diff < 0 {
		diff = -diff
	}
	return diff >= 3 && !IsContiguousSequence(stemA, stemB)
}

func applyDiscontinuityAdRules(blocks []*MediaBlock, dominantDir, dominantFormat, dominantKey string) {
	midRollAdDirs := map[string]bool{}

	hasRemainingDomBefore := func(idx int) bool {
		for i := 0; i < idx; i++ {
			if !isBlockFullyDropped(blocks[i]) {
				if dir, ok := getRemainingBlockDir(blocks[i]); ok && dir == dominantDir {
					return true
				}
			}
		}
		return false
	}
	hasRemainingDomAfter := func(idx int) bool {
		for i := idx + 1; i < len(blocks); i++ {
			if !isBlockFullyDropped(blocks[i]) {
				if dir, ok := getRemainingBlockDir(blocks[i]); ok && dir == dominantDir {
					return true
				}
			}
		}
		return false
	}

	for b, block := range blocks {
		if block.HasSingleDir &&
			block.SingleDir != dominantDir &&
			block.HasLeadingDiscontinuity &&
			isBlockFullyDropped(block) &&
			block.Duration <= maxMidrollDuration &&
			len(block.Segments) <= maxIslandSegments &&
			hasRemainingDomBefore(b) &&
			hasRemainingDomAfter(b) {
			midRollAdDirs[block.SingleDir] = true
		}
	}

	// 规则 2a：跨目录片头与中插孤岛
	for b, block := range blocks {
		if isBlockFullyDropped(block) || !block.HasSingleDir || block.SingleDir == dominantDir {
			continue
		}
		if len(block.Segments) > maxIslandSegments {
			continue
		}
		var nextBlock *MediaBlock
		if b+1 < len(blocks) {
			nextBlock = blocks[b+1]
		}
		domBefore := hasRemainingDomBefore(b)
		domAfter := hasRemainingDomAfter(b)

		if block.HasLeadingDiscontinuity &&
			domBefore &&
			domAfter &&
			block.Duration <= maxMidrollDuration &&
			nextBlock != nil &&
			nextBlock.HasLeadingDiscontinuity {
			dropWholeBlock(block)
			midRollAdDirs[block.SingleDir] = true
		} else if !domBefore &&
			domAfter &&
			block.Duration <= maxPrerollDuration &&
			nextBlock != nil &&
			nextBlock.HasLeadingDiscontinuity {
			if nextDir, ok := getRemainingBlockDir(nextBlock); ok && nextDir == dominantDir {
				dropWholeBlock(block)
				midRollAdDirs[block.SingleDir] = true
			}
		}
	}

	// 规则 2b：复用中插广告目录的片尾广告
	for b := 1; b < len(blocks); b++ {
		block := blocks[b]
		if isBlockFullyDropped(block) || !block.HasLeadingDiscontinuity {
			continue
		}
		if !block.HasSingleDir || block.SingleDir == dominantDir || !midRollAdDirs[block.SingleDir] {
			continue
		}
		if block.Duration > maxPrerollDuration || len(block.Segments) > maxIslandSegments {
			continue
		}
		if !hasRemainingDomBefore(b) || hasRemainingDomAfter(b) {
			continue
		}
		dropWholeBlock(block)
	}

	// 规则 3a：同目录片头广告（首块与主导块之间存在格式/数字跳变或密钥不一致）
	if len(blocks) >= 2 {
		firstBlock := blocks[0]
		secondBlock := blocks[1]
		secondDir, secondIsDom := getRemainingBlockDir(secondBlock)
		if !isBlockFullyDropped(firstBlock) &&
			firstBlock.HasSingleDir && firstBlock.SingleDir == dominantDir &&
			firstBlock.Duration <= maxPrerollDuration &&
			len(firstBlock.Segments) <= maxIslandSegments &&
			secondBlock.HasLeadingDiscontinuity &&
			!isBlockFullyDropped(secondBlock) &&
			secondIsDom && secondDir == dominantDir {
			var nextSeg *ParsedSegment
			for _, seg := range secondBlock.Segments {
				if !seg.Dropped {
					nextSeg = seg
					break
				}
			}
			var lastPreSeg *ParsedSegment
			if n := len(firstBlock.Segments); n > 0 {
				lastPreSeg = firstBlock.Segments[n-1]
			}
			if nextSeg != nil && lastPreSeg != nil {
				keyMismatch := dominantKey != "" &&
					normalizedKeyTag(nextSeg) == dominantKey &&
					allSegmentsMatch(firstBlock.Segments, func(s *ParsedSegment) bool { return normalizedKeyTag(s) != dominantKey })
				formatMismatch := dominantFormat != "" &&
					dominantFormat != "other" &&
					nextSeg.Format == dominantFormat &&
					(dominantFormat != "random_alnum" || len(firstBlock.Segments) >= 2) &&
					allSegmentsMatch(firstBlock.Segments, func(s *ParsedSegment) bool { return s.Format != dominantFormat })
				digitJump := dominantFormat == "digits" &&
					nextSeg.Format == "digits" &&
					hasStrongDigitLengthJump(lastPreSeg.Stem, nextSeg.Stem)
				if keyMismatch || formatMismatch || digitJump {
					dropWholeBlock(firstBlock)
				}
			}
		}
	}

	// 规则 3b：同目录中插孤岛
	shortBlocks := 0
	for _, b := range blocks {
		if len(b.Segments) <= 8 || b.Duration <= maxMidrollDuration {
			shortBlocks++
		}
	}
	isFragmented := len(blocks) >= 10 && float64(shortBlocks)/float64(len(blocks)) > 0.45

	for b := 1; b < len(blocks)-1; b++ {
		block := blocks[b]
		prevBlock := blocks[b-1]
		nextBlock := blocks[b+1]
		if isBlockFullyDropped(block) || !block.HasLeadingDiscontinuity || !nextBlock.HasLeadingDiscontinuity {
			continue
		}
		if !block.HasSingleDir || block.SingleDir != dominantDir {
			continue
		}
		if block.Duration > maxMidrollDuration || len(block.Segments) > maxIslandSegments {
			continue
		}
		if isBlockFullyDropped(prevBlock) || isBlockFullyDropped(nextBlock) {
			continue
		}
		prevDir, prevOk := getRemainingBlockDir(prevBlock)
		nextDir, nextOk := getRemainingBlockDir(nextBlock)
		if !prevOk || !nextOk || prevDir != dominantDir || nextDir != dominantDir {
			continue
		}

		var prevSeg, nextSeg *ParsedSegment
		for i := len(prevBlock.Segments) - 1; i >= 0; i-- {
			if !prevBlock.Segments[i].Dropped {
				prevSeg = prevBlock.Segments[i]
				break
			}
		}
		for _, seg := range nextBlock.Segments {
			if !seg.Dropped {
				nextSeg = seg
				break
			}
		}
		if prevSeg == nil || nextSeg == nil || len(block.Segments) == 0 {
			continue
		}

		contiguousAround := IsContiguousSequence(prevSeg.Stem, nextSeg.Stem) &&
			!IsContiguousSequence(prevSeg.Stem, block.Segments[0].Stem)
		formatMismatch := !contiguousAround &&
			dominantFormat != "" &&
			dominantFormat != "other" &&
			prevSeg.Format == dominantFormat &&
			nextSeg.Format == dominantFormat &&
			(dominantFormat != "random_alnum" || len(block.Segments) >= 2) &&
			allSegmentsMatch(block.Segments, func(s *ParsedSegment) bool { return s.Format != dominantFormat })
		keyMismatch := dominantKey != "" &&
			normalizedKeyTag(prevSeg) == dominantKey &&
			normalizedKeyTag(nextSeg) == dominantKey &&
			allSegmentsMatch(block.Segments, func(s *ParsedSegment) bool { return normalizedKeyTag(s) != dominantKey })
		nonSequentialIsland := !isFragmented &&
			dominantFormat != "" &&
			nonSequentialFormats[dominantFormat] &&
			len(prevBlock.Segments) >= 10 &&
			len(nextBlock.Segments) >= 10 &&
			prevBlock.Duration >= block.Duration*2 &&
			nextBlock.Duration >= block.Duration*2

		if contiguousAround || formatMismatch || keyMismatch || nonSequentialIsland {
			dropWholeBlock(block)
		}
	}
}

func allSegmentsMatch(segs []*ParsedSegment, pred func(*ParsedSegment) bool) bool {
	for _, s := range segs {
		if !pred(s) {
			return false
		}
	}
	return true
}

// StripM3u8Ads 使用纯文本与结构启发式规则过滤 M3U8 媒体清单中的广告切片。
func StripM3u8Ads(m3u8Text, baseURL string) StripResult {
	noop := StripResult{Content: m3u8Text}
	if m3u8Text == "" || !strings.Contains(m3u8Text, "#EXTM3U") || IsMasterPlaylist(m3u8Text) {
		return noop
	}

	eol := "\n"
	if strings.Contains(m3u8Text, "\r\n") {
		eol = "\r\n"
	}
	hasTrailingNewline := reTrailingEol.MatchString(m3u8Text)
	parsed := ParseMediaBlocks(m3u8Text, baseURL)

	totalSegments := 0
	totalDuration := 0.0
	dirDurationMap := map[string]float64{}
	formatCountMap := map[string]int{}
	keyDurationMap := map[string]float64{}

	for _, block := range parsed.Blocks {
		for _, seg := range block.Segments {
			totalSegments++
			totalDuration += seg.Duration
			dirDurationMap[seg.DirPrefix] += seg.Duration
			formatCountMap[seg.Format]++
			keyDurationMap[normalizedKeyTag(seg)] += seg.Duration
		}
	}
	if totalSegments == 0 {
		return noop
	}

	dominantDir := ""
	dominantDirDuration := -1.0
	for dir, dur := range dirDurationMap {
		if dur > dominantDirDuration {
			dominantDirDuration = dur
			dominantDir = dir
		}
	}
	dominantDirRatio := 0.0
	if totalDuration > 0 {
		dominantDirRatio = dominantDirDuration / totalDuration
	}

	dominantFormat := ""
	for fmtName, cnt := range formatCountMap {
		if float64(cnt)/float64(totalSegments) >= 0.8 {
			dominantFormat = fmtName
			break
		}
	}

	dominantKey := ""
	if totalDuration > 0 {
		for k, dur := range keyDurationMap {
			if dur/totalDuration >= 0.8 {
				dominantKey = k
				break
			}
		}
	}

	for _, block := range parsed.Blocks {
		for _, seg := range block.Segments {
			if seg.InCueOut || matchesAdPath(seg) {
				seg.Dropped = true
			}
		}
	}

	if totalSegments >= minDominantSegments && dominantDirRatio >= minDominantDirRatio {
		applyDiscontinuityAdRules(parsed.Blocks, dominantDir, dominantFormat, dominantKey)
	}

	removedCount := 0
	removedDuration := 0.0
	for _, block := range parsed.Blocks {
		for _, seg := range block.Segments {
			if seg.Dropped {
				removedCount++
				removedDuration += seg.Duration
			}
		}
	}
	if !PassesRemovalSafetyCheck(totalSegments, totalDuration, removedCount, removedDuration) {
		return noop
	}

	return StripResult{
		Content:         RebuildM3u8Playlist(parsed, eol, hasTrailingNewline),
		RemovedCount:    removedCount,
		RemovedDuration: math.Round(removedDuration*1000) / 1000,
	}
}
