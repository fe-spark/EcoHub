package danmaku

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

func buildOrderedCandidates(query danmakuTitleInfo, raw []dandanAnime, preferred []danmakuCandidateScore, targetEpisode int, forceInclude ...dandanAnime) []DanmakuCandidate {
	const maxCandidates = 20
	out := make([]DanmakuCandidate, 0, min(len(raw), maxCandidates))
	addedIdx := make(map[int]struct{}, len(raw))
	rawIdxByKey := make(map[string][]int, len(raw))
	for i, a := range raw {
		k := fmt.Sprintf("%d\x00%s", a.AnimeID, strings.TrimSpace(a.AnimeTitle))
		rawIdxByKey[k] = append(rawIdxByKey[k], i)
	}

	appendAnime := func(a dandanAnime) {
		if len(out) >= maxCandidates || len(a.Episodes) == 0 || strings.TrimSpace(a.AnimeTitle) == "" {
			return
		}
		ep, ok := findEpisodeInAnime(a, targetEpisode)
		// 仅保留存在当前目标剧集且 episodeId 有效的可选择作品，避免前端展示选不到的无效条目
		if !ok || ep.EpisodeID <= 0 {
			return
		}
		out = append(out, DanmakuCandidate{
			AnimeID:      a.AnimeID,
			AnimeTitle:   strings.TrimSpace(a.AnimeTitle),
			EpisodeCount: len(a.Episodes),
			EpisodeID:    ep.EpisodeID,
			EpisodeTitle: ep.EpisodeTitle,
		})
	}

	appendByRawKey := func(a dandanAnime) {
		k := fmt.Sprintf("%d\x00%s", a.AnimeID, strings.TrimSpace(a.AnimeTitle))
		for _, idx := range rawIdxByKey[k] {
			if _, seen := addedIdx[idx]; seen {
				continue
			}
			addedIdx[idx] = struct{}{}
			appendAnime(raw[idx])
			return
		}
	}

	hasExactBase := false
	for _, a := range forceInclude {
		if query.BaseNorm != "" && parseDanmakuTitle(a.AnimeTitle).BaseNorm == query.BaseNorm {
			hasExactBase = true
		}
		appendByRawKey(a)
	}
	for _, s := range preferred {
		appendByRawKey(s.Anime)
	}
	// 已有明确匹配候选时不再追加上游模糊搜索的无关噪声条目（如拆字/别名搜出的无关片名）。
	if len(out) > len(forceInclude) {
		return out
	}

	// 未命中或手动选片时，优先补充同片名主体的候选；若不存在精确主体，再补充标题包含关系的候选。
	if query.BaseNorm == "" {
		return out
	}
	var partialIdx []int
	for i, a := range raw {
		if len(out) >= maxCandidates {
			break
		}
		if _, seen := addedIdx[i]; seen {
			continue
		}
		candBase := parseDanmakuTitle(a.AnimeTitle).BaseNorm
		if candBase == "" {
			continue
		}
		if candBase == query.BaseNorm {
			addedIdx[i] = struct{}{}
			before := len(out)
			appendAnime(a)
			if len(out) > before {
				hasExactBase = true
			}
			continue
		}
		if strings.Contains(candBase, query.BaseNorm) || strings.Contains(query.BaseNorm, candBase) {
			partialIdx = append(partialIdx, i)
		}
	}
	if !hasExactBase {
		for _, idx := range partialIdx {
			if len(out) >= maxCandidates {
				break
			}
			addedIdx[idx] = struct{}{}
			appendAnime(raw[idx])
		}
	}
	return out
}

// candidateEpisodeCountCompatible 判断弹幕候选总集数与当前影片总集数是否量级兼容。
// 避免多集剧/年番混入 1 集剧场版、6 集速览版、12 集合集篇等无关条目，也避免单集电影混入长篇剧集。
func candidateEpisodeCountCompatible(candCount, totalEpisodes int) bool {
	if totalEpisodes <= 0 || candCount <= 0 {
		return true
	}
	if totalEpisodes == 1 {
		return candCount <= 3
	}
	if candCount <= 1 {
		return false
	}
	if totalEpisodes >= 6 {
		minCount := int(math.Ceil(float64(totalEpisodes) * 0.4))
		if minCount < 2 {
			minCount = 2
		}
		return candCount >= minCount
	}
	return true
}

// filterCandidatesByTotalEpisodes 按当前影片总集数过滤量级悬殊的弹幕候选，保留当前已选/已匹配项并在全被滤空时安全兜底。
func filterCandidatesByTotalEpisodes(candidates []DanmakuCandidate, totalEpisodes int, keepAnimeID int64, keepAnimeTitle string) []DanmakuCandidate {
	if totalEpisodes <= 0 || len(candidates) == 0 {
		return candidates
	}
	keepTitle := strings.TrimSpace(keepAnimeTitle)
	filtered := make([]DanmakuCandidate, 0, len(candidates))
	for _, c := range candidates {
		isKept := (keepAnimeID > 0 && c.AnimeID == keepAnimeID) || (keepTitle != "" && strings.TrimSpace(c.AnimeTitle) == keepTitle)
		if isKept || candidateEpisodeCountCompatible(c.EpisodeCount, totalEpisodes) {
			filtered = append(filtered, c)
		}
	}
	if len(filtered) == 0 {
		return candidates
	}
	return filtered
}

func bestRanked(scored []danmakuCandidateScore) []danmakuCandidateScore {
	if len(scored) <= 1 {
		return scored
	}
	best := scored[0]
	for _, item := range scored[1:] {
		if outranks(item, best) {
			best = item
		}
	}
	out := make([]danmakuCandidateScore, 0, len(scored))
	for _, item := range scored {
		if sameRank(item, best) {
			out = append(out, item)
		}
	}
	return out
}

func outranks(a, b danmakuCandidateScore) bool {
	if a.Tier != b.Tier {
		return a.Tier > b.Tier
	}
	if a.YearExact != b.YearExact {
		return a.YearExact
	}
	if a.KindExact != b.KindExact {
		return a.KindExact
	}
	if a.HintScore != b.HintScore {
		return a.HintScore > b.HintScore
	}
	return a.EdPenalty < b.EdPenalty
}

func sameRank(a, b danmakuCandidateScore) bool {
	return a.Tier == b.Tier && a.YearExact == b.YearExact && a.KindExact == b.KindExact && a.HintScore == b.HintScore && a.EdPenalty == b.EdPenalty
}

// allSameWorkMirrors 判断多个最高优先级候选是否为同一作品的多平台镜像（仅来源标记不同）。
func allSameWorkMirrors(scored []danmakuCandidateScore) bool {
	if len(scored) <= 1 {
		return true
	}
	first := scored[0].Info
	if first.SourceTag == "" {
		return false
	}
	firstCat := canonicalDanmakuCategory(first.Category)
	seenSources := map[string]struct{}{first.SourceTag: {}}
	for _, s := range scored[1:] {
		if s.Info.SourceTag == "" || s.Info.NoMetaNorm != first.NoMetaNorm || s.Info.Year != first.Year || canonicalDanmakuCategory(s.Info.Category) != firstCat {
			return false
		}
		if _, dup := seenSources[s.Info.SourceTag]; dup {
			return false
		}
		seenSources[s.Info.SourceTag] = struct{}{}
	}
	return true
}

func appendUniqueEpisodeTarget(out []dandanEpisodeTarget, seenEp map[int64]struct{}, anime dandanAnime, targetEpisode int, basis string, limit int) []dandanEpisodeTarget {
	if len(out) >= limit {
		return out
	}
	ep, ok := findEpisodeInAnime(anime, targetEpisode)
	if !ok || ep.EpisodeID <= 0 {
		return out
	}
	if _, dup := seenEp[ep.EpisodeID]; dup {
		return out
	}
	seenEp[ep.EpisodeID] = struct{}{}
	return append(out, dandanEpisodeTarget{
		EpisodeID:    ep.EpisodeID,
		AnimeID:      anime.AnimeID,
		AnimeTitle:   anime.AnimeTitle,
		EpisodeTitle: ep.EpisodeTitle,
		Basis:        basis,
	})
}

func collectScoredTargets(allScored []danmakuCandidateScore, targetEpisode, limit int) []dandanEpisodeTarget {
	ranked := make([]danmakuCandidateScore, len(allScored))
	copy(ranked, allScored)
	sort.SliceStable(ranked, func(i, j int) bool {
		return outranks(ranked[i], ranked[j])
	})

	out := make([]dandanEpisodeTarget, 0, limit)
	seenEp := make(map[int64]struct{}, limit)
	for _, s := range ranked {
		out = appendUniqueEpisodeTarget(out, seenEp, s.Anime, targetEpisode, s.Tier.String(), limit)
	}
	return out
}

func collectMatchedChoiceTargets(matched []dandanAnime, targetEpisode, limit int) []dandanEpisodeTarget {
	out := make([]dandanEpisodeTarget, 0, limit)
	seenEp := make(map[int64]struct{}, limit)
	for _, c := range matched {
		out = appendUniqueEpisodeTarget(out, seenEp, c, targetEpisode, "manual", limit)
	}
	return out
}
