package danmaku

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// dandanMatch 选择结果。请求层只负责把它填进响应，不参与比较。
type dandanMatch struct {
	EpisodeID    int64
	AnimeTitle   string
	EpisodeTitle string
	Basis        string
	Reason       string
	Candidates   []string
}

type dandanEpisode struct {
	EpisodeID    int64  `json:"episodeId"`
	EpisodeTitle string `json:"episodeTitle"`
}

type dandanAnime struct {
	AnimeTitle string          `json:"animeTitle"`
	Episodes   []dandanEpisode `json:"episodes"`
}

type matchTier int

const (
	tierNone        matchTier = iota
	tierBaseSequel            // 主体一致，且两边都有可对上的续作编号
	tierNoMetaExact           // 去除年份/来源/分类/画质等非身份元信息后一致
	tierFullExact             // 完整标题归一化一致
)

func (t matchTier) String() string {
	switch t {
	case tierFullExact:
		return "full_exact"
	case tierNoMetaExact:
		return "no_meta_exact"
	case tierBaseSequel:
		return "base_sequel"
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
	explicitEnEpRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:ep?|episode)\s*0*([0-9]{1,4})(?:$|[^a-z0-9])`)
	previewEpRe    = regexp.MustCompile(`(?i)(?:^|[\s_\-【\[(\d集话期回])(?:pv|trailer|预告片?|花絮|片花|先导片?|彩蛋|幕后)(?:$|[\s_\-0-9】\]):：])`)
	nonMainEpRe    = regexp.MustCompile(`(?i)(?:^|[\s_\-【\[(\d集话期回])(?:sp|ova|oad|番外)(?:$|[\s_\-0-9】\]):：])`)
	extraMarkRe    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:sp|ova|oad)(?:[^a-z0-9]|$)|预告|花絮|片花|先导片|彩蛋|幕后|番外|特别篇`)
	epNoiseStripRe = regexp.MustCompile(`(?i)(?:[\[【(]\s*(?:19|20)\d{2}\s*[\]】)]|\b(?:2160|1080|720|480)[pi]?\b|\b[48]k\b|[hx]26[45])`)
)

var episodeUnitKind = map[rune]struct{}{
	'集': {},
	'话': {},
	'期': {},
	'回': {},
}

func sequelShapeEqual(a, b danmakuTitleInfo) bool {
	return a.SequelNum == b.SequelNum && a.SequelKind == b.SequelKind
}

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
	if query.Category != "" && cand.Category != "" && query.Category != cand.Category {
		return tierNone, false
	}
	// 紧凑串相同只说明表面一致。「Love 2」和「Love2」会收成同一个串，续作结构不同就不能当精确命中。
	if query.FullNorm == cand.FullNorm && sequelShapeEqual(query, cand) {
		return tierFullExact, true
	}
	if !editionsCompatible(query.EditionTags, cand.EditionTags) {
		return tierNone, false
	}
	if query.NoMetaNorm != "" && query.NoMetaNorm == cand.NoMetaNorm && sequelShapeEqual(query, cand) {
		return tierNoMetaExact, true
	}
	if query.BaseNorm == "" || query.BaseNorm != cand.BaseNorm {
		return tierNone, false
	}
	if ok, exactKind := sequelCompatible(query, cand); ok {
		return tierBaseSequel, exactKind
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
	// 请求带了年份，而同名作品里已经有别的年份时，没有年份的条目不再凑数。
	rejectYearless := false
	if query.Year > 0 {
		for _, anime := range candidates {
			info := parseDanmakuTitle(anime.AnimeTitle)
			if info.BaseNorm == query.BaseNorm && info.Year > 0 && info.Year != query.Year {
				rejectYearless = true
				break
			}
		}
	}

	var scored []danmakuCandidateScore
	for _, anime := range candidates {
		candInfo := parseDanmakuTitle(anime.AnimeTitle)
		if rejectYearless && candInfo.Year == 0 {
			continue
		}
		tier, exactKind := evaluateCandidate(query, candInfo)
		if tier == tierNone {
			continue
		}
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

	if len(scored) == 0 {
		return dandanMatch{}, "没有匹配到这部片"
	}

	// 名次是 (层级, 年份精确, 编号类型精确, 版别惩罚)。只留下并列最好的一组。
	scored = bestRanked(scored)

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

	// 电影等单正片条目常无集号（如“正片”“全集”），仅在 targetEpisode==1 且唯一分集非预告/非番外且无其他集号时允许命中
	if targetEpisode == 1 {
		for _, s := range scored {
			if len(s.Anime.Episodes) != 1 {
				continue
			}
			ep := s.Anime.Episodes[0]
			if isNonFeatureEpisode(ep.EpisodeTitle) || parseEpisodeNumber(ep.EpisodeTitle) != 0 {
				continue
			}
			return dandanMatch{
				EpisodeID:    ep.EpisodeID,
				AnimeTitle:   s.Anime.AnimeTitle,
				EpisodeTitle: ep.EpisodeTitle,
				Basis:        s.Tier.String(),
			}, ""
		}
	}

	return dandanMatch{
		AnimeTitle: scored[0].Anime.AnimeTitle,
		Basis:      scored[0].Tier.String(),
	}, fmt.Sprintf("已匹配《%s》，未找到第%d集", scored[0].Anime.AnimeTitle, targetEpisode)
}

func isNonFeatureEpisode(raw string) bool {
	norm := normalizeDanmakuText(raw)
	if norm == "" {
		return false
	}
	return previewEpRe.MatchString(norm) || nonMainEpRe.MatchString(norm)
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
	return a.EdPenalty < b.EdPenalty
}

func sameRank(a, b danmakuCandidateScore) bool {
	return a.Tier == b.Tier && a.YearExact == b.YearExact && a.KindExact == b.KindExact && a.EdPenalty == b.EdPenalty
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

func parseEpisodeNumber(raw string) int {
	norm := normalizeDanmakuText(raw)
	if norm == "" {
		return 0
	}
	if extraMarkRe.MatchString(norm) || previewEpRe.MatchString(norm) || nonMainEpRe.MatchString(norm) {
		return 0
	}
	// 「第」+ 数字 + 集/话/期/回。数字解析复用续作编号的同一套，中文数字不必另写一张表。
	if n, ok := parseMarkedEpisode(norm); ok {
		return n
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

func parseMarkedEpisode(norm string) (int, bool) {
	runes := []rune(norm)
	for i, r := range runes {
		if r != '第' {
			continue
		}
		rest := runes[i+1:]
		unitAt := -1
		for idx, ch := range rest {
			if _, isUnit := episodeUnitKind[ch]; isUnit {
				unitAt = idx
				break
			}
		}
		if unitAt <= 0 {
			continue
		}
		numRaw := strings.ReplaceAll(string(rest[:unitAt]), " ", "")
		n, ok := parseChineseOrArabicInt(numRaw)
		if ok && n > 0 && n <= 2000 {
			return n, true
		}
	}
	return 0, false
}
