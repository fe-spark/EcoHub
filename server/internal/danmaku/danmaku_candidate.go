package danmaku

import (
	"fmt"
	"sort"
	"strings"
)

func buildOrderedCandidates(raw []dandanAnime, preferred []danmakuCandidateScore, targetEpisode int) []DanmakuCandidate {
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

	for _, s := range preferred {
		k := fmt.Sprintf("%d\x00%s", s.Anime.AnimeID, strings.TrimSpace(s.Anime.AnimeTitle))
		for _, idx := range rawIdxByKey[k] {
			if _, seen := addedIdx[idx]; seen {
				continue
			}
			addedIdx[idx] = struct{}{}
			appendAnime(raw[idx])
			break
		}
	}
	for i, a := range raw {
		if len(out) >= maxCandidates {
			break
		}
		if _, seen := addedIdx[i]; seen {
			continue
		}
		addedIdx[i] = struct{}{}
		appendAnime(a)
	}
	return out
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
	seenSources := map[string]struct{}{first.SourceTag: {}}
	for _, s := range scored[1:] {
		if s.Info.SourceTag == "" || s.Info.NoMetaNorm != first.NoMetaNorm || s.Info.Year != first.Year || s.Info.Category != first.Category {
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
