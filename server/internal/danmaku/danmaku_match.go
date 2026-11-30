package danmaku

import (
	"fmt"
	"regexp"
	"strconv"
)

type matchTier int

const (
	tierNone          matchTier = iota
	tierImplicitFirst           // 仅无编号 <-> 第1部/第1季（主体与版本不冲突）
	tierBaseSequel              // 主体一致 + 续作编号兼容
	tierNoMetaExact             // 去除年份/来源/分类/画质等非身份元信息后一致
	tierFullExact               // 完整标题归一化一致
)

func (t matchTier) String() string {
	switch t {
	case tierFullExact:
		return "full_exact"
	case tierNoMetaExact:
		return "no_meta_exact"
	case tierBaseSequel:
		return "base_sequel"
	case tierImplicitFirst:
		return "implicit_first"
	default:
		return "none"
	}
}

type danmakuCandidateScore struct {
	Anime     dandanAnime
	Info      danmakuTitleInfo
	Tier      matchTier
	YearExact bool
	KindExact bool
	EdPenalty int
}

var (
	epNumRe        = regexp.MustCompile(`\d{1,4}`)
	explicitCnEpRe = regexp.MustCompile(`第\s*0*([0-9]{1,4})\s*[集话期回]`)
	explicitEnEpRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:ep?|episode)\s*0*([0-9]{1,4})(?:$|[^a-z0-9])`)
	previewEpRe    = regexp.MustCompile(`(?i)(?:^|[\s_\-【\[(])(?:pv|trailer|预告片?|花絮|片花|先导片?|彩蛋|幕后)(?:$|[\s_\-0-9】\]):：])`)
	nonMainEpRe    = regexp.MustCompile(`(?i)(?:^|[\s_\-【\[(])(?:sp|ova|oad|番外)(?:$|[\s_\-0-9】\]):：])`)
	epNoiseStripRe = regexp.MustCompile(`(?i)(?:[\[【(]\s*(?:19|20)\d{2}\s*[\]】)]|\b(?:2160|1080|720|480)[pi]?\b|\b[48]k\b|[hx]26[45])`)
)

func sequelCompatible(q, c danmakuTitleInfo) (ok bool, exactKind bool) {
	if q.SequelNum == 0 && c.SequelNum == 0 {
		return true, true
	}
	if q.SequelNum > 0 && q.SequelNum == c.SequelNum {
		if q.SequelKind == c.SequelKind {
			return true, true
		}
		if q.SequelKind == sequelBare && (c.SequelKind == sequelSeason || c.SequelKind == sequelPart) {
			return true, false
		}
		if c.SequelKind == sequelBare && (q.SequelKind == sequelSeason || q.SequelKind == sequelPart) {
			return true, false
		}
	}
	return false, false
}

func editionsCompatible(queryEditions, candEditions []string) bool {
	if len(queryEditions) == 0 {
		return true
	}
	if len(queryEditions) != len(candEditions) {
		return false
	}
	set := make(map[string]struct{}, len(candEditions))
	for _, e := range candEditions {
		set[e] = struct{}{}
	}
	for _, e := range queryEditions {
		if _, ok := set[e]; !ok {
			return false
		}
	}
	return true
}

func evaluateCandidate(query, cand danmakuTitleInfo) (matchTier, bool) {
	if query.FullNorm == "" || cand.FullNorm == "" {
		return tierNone, false
	}
	if query.Year > 0 && cand.Year > 0 && query.Year != cand.Year {
		return tierNone, false
	}
	if query.FullNorm == cand.FullNorm {
		return tierFullExact, true
	}
	if !editionsCompatible(query.EditionTags, cand.EditionTags) {
		return tierNone, false
	}
	if query.NoMetaNorm != "" && query.NoMetaNorm == cand.NoMetaNorm {
		return tierNoMetaExact, true
	}
	if query.BaseNorm == "" || query.BaseNorm != cand.BaseNorm {
		return tierNone, false
	}
	if ok, exactKind := sequelCompatible(query, cand); ok {
		return tierBaseSequel, exactKind
	}
	if (query.SequelNum == 0 && cand.SequelNum == 1) || (query.SequelNum == 1 && cand.SequelNum == 0) {
		return tierImplicitFirst, false
	}
	return tierNone, false
}

func selectDandanplayEpisode(rawTitle string, targetEpisode int, candidates []dandanAnime) (dandanMatch, string) {
	if targetEpisode <= 0 {
		targetEpisode = 1
	}
	query := parseDanmakuTitle(rawTitle)
	if query.FullNorm == "" || len(candidates) == 0 {
		return dandanMatch{}, "没有匹配到这部片"
	}

	var scored []danmakuCandidateScore
	bestTier := tierNone
	for _, anime := range candidates {
		candInfo := parseDanmakuTitle(anime.AnimeTitle)
		tier, exactKind := evaluateCandidate(query, candInfo)
		if tier == tierNone {
			continue
		}
		if tier > bestTier {
			bestTier = tier
			scored = scored[:0]
		}
		if tier == bestTier {
			edPenalty := 0
			if len(query.EditionTags) == 0 && len(candInfo.EditionTags) > 0 {
				edPenalty = len(candInfo.EditionTags)
			}
			scored = append(scored, danmakuCandidateScore{
				Anime:     anime,
				Info:      candInfo,
				Tier:      tier,
				YearExact: query.Year > 0 && candInfo.Year == query.Year,
				KindExact: exactKind,
				EdPenalty: edPenalty,
			})
		}
	}

	if len(scored) == 0 {
		return dandanMatch{}, "没有匹配到这部片"
	}

	// 同层级内按：年份精确 > 编号类型精确 > 常规版本（无附加版别标签）收窄
	scored = filterBestSubScore(scored)

	// 判断是否存在跨作品歧义：多个候选且非同一作品的跨平台镜像时，拒选
	if len(scored) > 1 && !allSameWorkMirrors(scored) {
		return dandanMatch{}, "存在多个同名候选，未能确定作品"
	}

	// 仅在已确认作品（及其同作品多平台镜像）内严格查找目标集号
	for _, s := range scored {
		for _, ep := range s.Anime.Episodes {
			if parseEpisodeNumber(ep.EpisodeTitle) == targetEpisode {
				return dandanMatch{
					EpisodeID:    ep.EpisodeID,
					AnimeTitle:   s.Anime.AnimeTitle,
					EpisodeTitle: ep.EpisodeTitle,
					Basis:        s.Tier.String(),
				}, ""
			}
		}
	}

	return dandanMatch{
		AnimeTitle: scored[0].Anime.AnimeTitle,
		Basis:      scored[0].Tier.String(),
	}, fmt.Sprintf("已匹配《%s》，未找到第%d集", scored[0].Anime.AnimeTitle, targetEpisode)
}

func filterBestSubScore(scored []danmakuCandidateScore) []danmakuCandidateScore {
	if len(scored) <= 1 {
		return scored
	}
	hasYearExact := false
	hasKindExact := false
	minEdPenalty := scored[0].EdPenalty
	for _, s := range scored {
		if s.YearExact {
			hasYearExact = true
		}
		if s.KindExact {
			hasKindExact = true
		}
		if s.EdPenalty < minEdPenalty {
			minEdPenalty = s.EdPenalty
		}
	}
	out := make([]danmakuCandidateScore, 0, len(scored))
	for _, s := range scored {
		if hasYearExact && !s.YearExact {
			continue
		}
		if hasKindExact && !s.KindExact {
			continue
		}
		if s.EdPenalty > minEdPenalty {
			continue
		}
		out = append(out, s)
	}
	return out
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
		if s.Info.SourceTag == "" || s.Info.NoMetaNorm != first.NoMetaNorm || s.Info.Year != first.Year {
			return false
		}
		if _, dup := seenSources[s.Info.SourceTag]; dup {
			return false
		}
		seenSources[s.Info.SourceTag] = struct{}{}
	}
	return true
}

func parseEpisodeNumber(raw string) int {
	norm := normalizeDanmakuText(raw)
	if norm == "" {
		return 0
	}
	if previewEpRe.MatchString(norm) {
		return 0
	}
	if nonMainEpRe.MatchString(norm) && !explicitCnEpRe.MatchString(norm) {
		return 0
	}
	if m := explicitCnEpRe.FindStringSubmatch(norm); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 2000 {
			return n
		}
	}
	if m := explicitEnEpRe.FindStringSubmatch(norm); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 2000 {
			return n
		}
	}

	cleaned := epNoiseStripRe.ReplaceAllString(norm, " ")
	indices := epNumRe.FindAllStringIndex(cleaned, -1)
	result := 0
	for _, loc := range indices {
		start, end := loc[0], loc[1]
		numStr := cleaned[start:end]
		num, err := strconv.Atoi(numStr)
		if err != nil || num <= 0 || num > 2000 {
			continue
		}
		if end < len(cleaned) {
			after := cleaned[end]
			if after == 'p' || after == 'k' {
				continue
			}
		}
		if start > 0 {
			before := cleaned[start-1]
			if before == 'p' || before == 'k' {
				continue
			}
		}
		result = num
	}
	return result
}
