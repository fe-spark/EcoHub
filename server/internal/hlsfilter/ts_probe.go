package hlsfilter

import (
	"context"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultProbeTimeoutMs           = 12000
	defaultMaxProbes                = 32
	probeConcurrency                = 8
	offsetMatchToleranceSec         = 1.5
	timelineConservationTolerance   = 2.5
	minAdOffsetJumpSec              = 3.0
)

var (
	reMapTag        = regexp.MustCompile(`(?i)#EXT-X-MAP:`)
	rePlaylistVod   = regexp.MustCompile(`(?i)#EXT-X-PLAYLIST-TYPE\s*:\s*VOD\b`)
	reHTTPPrefix    = regexp.MustCompile(`(?i)^https?://`)
)

type timelineRun struct {
	blockIndices  []int
	startTime     float64
	duration      float64
	segmentCount  int
	hasFirstPTS   bool
	firstPTS      float64
	hasOffset     bool
	offset        float64
	codecSig      string
	hasUnresolved bool
	dropped       bool
}

func computeBlockStarts(blocks []*MediaBlock) []float64 {
	starts := make([]float64, len(blocks))
	acc := 0.0
	for i, b := range blocks {
		starts[i] = acc
		acc += b.Duration
	}
	return starts
}

func hasSameTimelineContinuity(sigA *TsSegmentSignature, startA float64, sigB *TsSegmentSignature, startB float64) bool {
	if sigA == nil || sigB == nil || !sigA.HasPTS || !sigB.HasPTS {
		return false
	}
	if sigA.CodecSig != "" && sigB.CodecSig != "" && sigA.CodecSig != sigB.CodecSig {
		return false
	}
	offsetA := sigA.PTS - startA
	offsetB := sigB.PTS - startB
	return math.Abs(offsetA-offsetB) <= offsetMatchToleranceSec
}

func pickInitialAnchors(count int) []int {
	raw := []int{0, count / 4, count / 2, (count * 3) / 4, count - 1}
	seen := map[int]bool{}
	var res []int
	for _, idx := range raw {
		if idx >= 0 && idx < count && !seen[idx] {
			seen[idx] = true
			res = append(res, idx)
		}
	}
	sort.Ints(res)
	return res
}

func buildTimelineRuns(blocks []*MediaBlock, blockStarts []float64, resolved []*TsSegmentSignature) []*timelineRun {
	var runs []*timelineRun
	for i, block := range blocks {
		sig := resolved[i]
		hasPTS := sig != nil && sig.HasPTS
		offset := 0.0
		if hasPTS {
			offset = sig.PTS - blockStarts[i]
		}
		var prev *timelineRun
		if len(runs) > 0 {
			prev = runs[len(runs)-1]
		}
		if prev != nil &&
			!prev.hasUnresolved &&
			hasPTS &&
			prev.hasOffset &&
			(prev.codecSig == "" || sig.CodecSig == "" || prev.codecSig == sig.CodecSig) &&
			math.Abs(prev.offset-offset) <= offsetMatchToleranceSec {
			prev.blockIndices = append(prev.blockIndices, i)
			prev.duration += block.Duration
			prev.segmentCount += len(block.Segments)
			if prev.codecSig == "" && sig.CodecSig != "" {
				prev.codecSig = sig.CodecSig
			}
		} else {
			codecSig := ""
			firstPTS := 0.0
			if sig != nil {
				codecSig = sig.CodecSig
				firstPTS = sig.PTS
			}
			runs = append(runs, &timelineRun{
				blockIndices:  []int{i},
				startTime:     blockStarts[i],
				duration:      block.Duration,
				segmentCount:  len(block.Segments),
				hasFirstPTS:   hasPTS,
				firstPTS:      firstPTS,
				hasOffset:     hasPTS,
				offset:        offset,
				codecSig:      codecSig,
				hasUnresolved: !hasPTS,
			})
		}
	}
	return runs
}

func findDominantCodec(runs []*timelineRun) string {
	durByCodec := map[string]float64{}
	total := 0.0
	for _, r := range runs {
		if r.codecSig == "" {
			continue
		}
		durByCodec[r.codecSig] += r.duration
		total += r.duration
	}
	if total <= 0 {
		return ""
	}
	for codec, dur := range durByCodec {
		if dur/total >= 0.65 {
			return codec
		}
	}
	return ""
}

func markAdTimelineRuns(runs []*timelineRun) {
	dominantCodec := findDominantCodec(runs)

	for r := 1; r < len(runs)-1; r++ {
		run := runs[r]
		if run.hasUnresolved || run.dropped {
			continue
		}
		if run.duration > maxMidrollDuration || run.segmentCount > maxIslandSegments {
			continue
		}
		prevIdx := r - 1
		for prevIdx >= 0 && runs[prevIdx].dropped {
			prevIdx--
		}
		nextIdx := r + 1
		for nextIdx < len(runs) && runs[nextIdx].dropped {
			nextIdx++
		}
		if prevIdx < 0 || nextIdx >= len(runs) {
			continue
		}
		prev := runs[prevIdx]
		next := runs[nextIdx]
		if prev.hasUnresolved || next.hasUnresolved {
			continue
		}
		if prev.duration <= run.duration || next.duration <= run.duration {
			continue
		}

		sameFlankCodec := false
		if dominantCodec != "" {
			sameFlankCodec = prev.codecSig == dominantCodec && next.codecSig == dominantCodec
		} else {
			sameFlankCodec = prev.codecSig == "" || next.codecSig == "" || prev.codecSig == next.codecSig
		}

		codecMismatch := dominantCodec != "" && sameFlankCodec && run.codecSig != "" && run.codecSig != dominantCodec
		timelineConservation := sameFlankCodec &&
			prev.hasOffset && next.hasOffset && run.hasOffset &&
			math.Abs(prev.offset-run.offset) > minAdOffsetJumpSec &&
			math.Abs(prev.offset-next.offset-run.duration) <= timelineConservationTolerance
		ptsResetIsland := sameFlankCodec &&
			run.hasFirstPTS && run.firstPTS < 5 && run.startTime > 20 &&
			prev.hasOffset && run.hasOffset &&
			math.Abs(prev.offset-run.offset) > 5

		if codecMismatch || timelineConservation || ptsResetIsland {
			run.dropped = true
		}
	}

	if len(runs) >= 2 && !runs[0].hasUnresolved && !runs[0].dropped {
		first := runs[0]
		var second *timelineRun
		for _, r := range runs[1:] {
			if !r.dropped && !r.hasUnresolved {
				second = r
				break
			}
		}
		if second != nil &&
			first.duration <= maxPrerollDuration &&
			first.segmentCount <= maxIslandSegments &&
			second.segmentCount >= minDominantSegments {
			codecMismatch := dominantCodec != "" && second.codecSig == dominantCodec && first.codecSig != "" && first.codecSig != dominantCodec
			nextStartsAtZero := first.duration >= 3 &&
				second.hasFirstPTS && second.firstPTS < 5 &&
				first.hasOffset && second.hasOffset &&
				math.Abs(first.offset-second.offset) >= first.duration*0.6
			if codecMismatch || nextStartsAtZero {
				first.dropped = true
			}
		}
	}

	if len(runs) >= 2 {
		last := runs[len(runs)-1]
		var prev *timelineRun
		for i := len(runs) - 2; i >= 0; i-- {
			if !runs[i].dropped && !runs[i].hasUnresolved {
				prev = runs[i]
				break
			}
		}
		if !last.hasUnresolved && !last.dropped && prev != nil &&
			last.duration <= maxPrerollDuration &&
			last.segmentCount <= maxIslandSegments &&
			prev.segmentCount >= minDominantSegments {
			codecMismatch := dominantCodec != "" && prev.codecSig == dominantCodec && last.codecSig != "" && last.codecSig != dominantCodec
			ptsResetTail := last.hasFirstPTS && last.firstPTS < 5 && last.startTime > 20 &&
				prev.hasOffset && last.hasOffset &&
				math.Abs(prev.offset-last.offset) > 5
			if codecMismatch || ptsResetTail {
				last.dropped = true
			}
		}
	}
}

// ShouldProbeM3u8WithTs 判断播放列表是否需要进一步做 MPEG-TS 头部探测。
func ShouldProbeM3u8WithTs(m3u8Text, baseURL string, allowNonHTTPBase bool) bool {
	if m3u8Text == "" || !strings.Contains(m3u8Text, "#EXTM3U") || IsMasterPlaylist(m3u8Text) {
		return false
	}
	if reMapTag.MatchString(m3u8Text) {
		return false
	}
	if !allowNonHTTPBase && !reHTTPPrefix.MatchString(baseURL) {
		return false
	}

	parsed := ParseMediaBlocks(m3u8Text, baseURL)
	isVOD := parsed.HasEndList || rePlaylistVod.MatchString(m3u8Text)
	if !isVOD || len(parsed.Blocks) < 3 {
		return false
	}

	totalSegs := 0
	formatCounts := map[string]int{}
	for _, block := range parsed.Blocks {
		for _, seg := range block.Segments {
			if NormalizeKey(seg.ActiveKey) != "" {
				return false
			}
			totalSegs++
			formatCounts[seg.Format]++
		}
	}
	if totalSegs < minDominantSegments {
		return false
	}

	dominantFormat := ""
	for fmtName, cnt := range formatCounts {
		if float64(cnt)/float64(totalSegs) >= 0.8 {
			dominantFormat = fmtName
			break
		}
	}
	return nonSequentialFormats[dominantFormat] || dominantFormat == "other" || len(parsed.Blocks) >= 8
}

// StripM3u8AdsWithTsProbe 先执行纯文本规则过滤，再对疑似非线性/高频断点列表执行 TS PTS+SPS 二分探测。
func StripM3u8AdsWithTsProbe(ctx context.Context, m3u8Text, baseURL string, probeFn TsSegmentProbeFn, httpClient *http.Client) StripResult {
	textResult := StripM3u8Ads(m3u8Text, baseURL)
	hasCustomProbe := probeFn != nil
	if !ShouldProbeM3u8WithTs(textResult.Content, baseURL, hasCustomProbe) {
		return textResult
	}
	if probeFn == nil {
		if httpClient == nil {
			return textResult
		}
		probeFn = func(pCtx context.Context, segURL string) *TsSegmentSignature {
			return fetchTsSegmentSignatureWithClient(pCtx, httpClient, segURL)
		}
	}

	eol := "\n"
	if strings.Contains(textResult.Content, "\r\n") {
		eol = "\r\n"
	}
	hasTrailingNewline := reTrailingEol.MatchString(textResult.Content)
	parsed := ParseMediaBlocks(textResult.Content, baseURL)
	if len(parsed.Blocks) < 3 {
		return textResult
	}

	blockStarts := computeBlockStarts(parsed.Blocks)
	totalSegments := 0
	totalDuration := 0.0
	for _, b := range parsed.Blocks {
		totalSegments += len(b.Segments)
		totalDuration += b.Duration
	}

	rawProbes := make([]*TsSegmentSignature, len(parsed.Blocks))
	probed := make([]bool, len(parsed.Blocks))

	probeCtx, cancel := context.WithTimeout(ctx, defaultProbeTimeoutMs*time.Millisecond)
	defer cancel()
	probesUsed := 0

	probeIndices := func(indices []int) {
		var pending []int
		for _, idx := range indices {
			if idx >= 0 && idx < len(parsed.Blocks) && !probed[idx] {
				pending = append(pending, idx)
			}
		}
		for i := 0; i < len(pending) && probesUsed < defaultMaxProbes && probeCtx.Err() == nil; i += probeConcurrency {
			room := defaultMaxProbes - probesUsed
			take := probeConcurrency
			if room < take {
				take = room
			}
			end := i + take
			if end > len(pending) {
				end = len(pending)
			}
			batch := pending[i:end]
			probesUsed += len(batch)

			var wg sync.WaitGroup
			for _, idx := range batch {
				wg.Add(1)
				go func(blockIdx int) {
					defer wg.Done()
					segURL := resolveURLRef(baseURL, parsed.Blocks[blockIdx].Segments[0].RawURI)
					if segURL != "" {
						rawProbes[blockIdx] = probeFn(probeCtx, segURL)
					}
					probed[blockIdx] = true
				}(idx)
			}
			wg.Wait()
		}
	}

	probeIndices(pickInitialAnchors(len(parsed.Blocks)))
	hasAnyPTS := false
	for _, p := range rawProbes {
		if p != nil && p.HasPTS {
			hasAnyPTS = true
			break
		}
	}
	if !hasAnyPTS {
		if probeCtx.Err() != nil {
			textResult.ProbeIncomplete = true
		}
		return textResult
	}

	for probesUsed < defaultMaxProbes && probeCtx.Err() == nil {
		var validIndices []int
		for i, sig := range rawProbes {
			if probed[i] && sig != nil && sig.HasPTS {
				validIndices = append(validIndices, i)
			}
		}
		var nextToProbe []int
		for i := 0; i+1 < len(validIndices); i++ {
			left := validIndices[i]
			right := validIndices[i+1]
			if hasSameTimelineContinuity(rawProbes[left], blockStarts[left], rawProbes[right], blockStarts[right]) {
				continue
			}
			var candidates []int
			for k := left + 1; k < right; k++ {
				if !probed[k] {
					candidates = append(candidates, k)
				}
			}
			if len(candidates) == 0 {
				continue
			}
			if len(candidates) <= 3 {
				nextToProbe = append(nextToProbe, candidates...)
			} else if len(candidates) >= 8 && defaultMaxProbes-probesUsed >= 8 {
				nextToProbe = append(nextToProbe, candidates[len(candidates)/3], candidates[(len(candidates)*2)/3])
			} else {
				nextToProbe = append(nextToProbe, candidates[len(candidates)/2])
			}
		}
		if len(nextToProbe) == 0 {
			break
		}
		probeIndices(nextToProbe)
	}

	resolved := make([]*TsSegmentSignature, len(rawProbes))
	copy(resolved, rawProbes)
	var finalValid []int
	for i, sig := range resolved {
		if sig != nil && sig.HasPTS {
			finalValid = append(finalValid, i)
		}
	}
	for i := 0; i+1 < len(finalValid); i++ {
		left, right := finalValid[i], finalValid[i+1]
		if right <= left+1 {
			continue
		}
		leftSig, rightSig := resolved[left], resolved[right]
		if hasSameTimelineContinuity(leftSig, blockStarts[left], rightSig, blockStarts[right]) {
			baseOffset := leftSig.PTS - blockStarts[left]
			sharedCodec := leftSig.CodecSig
			if sharedCodec == "" {
				sharedCodec = rightSig.CodecSig
			}
			for k := left + 1; k < right; k++ {
				if !probed[k] || resolved[k] == nil {
					resolved[k] = &TsSegmentSignature{
						HasPTS:   true,
						PTS:      baseOffset + blockStarts[k],
						CodecSig: sharedCodec,
					}
				}
			}
		}
	}

	runs := buildTimelineRuns(parsed.Blocks, blockStarts, resolved)
	markAdTimelineRuns(runs)

	tsRemovedCount := 0
	tsRemovedDuration := 0.0
	for _, run := range runs {
		if !run.dropped {
			continue
		}
		for _, blockIdx := range run.blockIndices {
			dropWholeBlock(parsed.Blocks[blockIdx])
			tsRemovedCount += len(parsed.Blocks[blockIdx].Segments)
			tsRemovedDuration += parsed.Blocks[blockIdx].Duration
		}
	}
	if tsRemovedCount == 0 {
		if probeCtx.Err() != nil {
			textResult.ProbeIncomplete = true
		}
		return textResult
	}

	combinedRemovedCount := textResult.RemovedCount + tsRemovedCount
	combinedRemovedDuration := textResult.RemovedDuration + tsRemovedDuration
	if !PassesRemovalSafetyCheck(
		totalSegments+textResult.RemovedCount,
		totalDuration+textResult.RemovedDuration,
		combinedRemovedCount,
		combinedRemovedDuration,
	) {
		if probeCtx.Err() != nil {
			textResult.ProbeIncomplete = true
		}
		return textResult
	}

	return StripResult{
		Content:         RebuildM3u8Playlist(parsed, eol, hasTrailingNewline),
		RemovedCount:    combinedRemovedCount,
		RemovedDuration: math.Round(combinedRemovedDuration*1000) / 1000,
		ProbeIncomplete: probeCtx.Err() != nil,
	}
}
