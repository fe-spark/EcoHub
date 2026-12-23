package danmaku

import (
	"fmt"
	"strings"
)

// dandanEpisodeTarget 可用于拉取单集弹幕的目标剧集标识。
type dandanEpisodeTarget struct {
	EpisodeID    int64
	AnimeID      int64
	AnimeTitle   string
	EpisodeTitle string
	Basis        string
}

// dandanMatch 选择结果。请求层只负责把它填进响应，不参与比较。
type dandanMatch struct {
	EpisodeID     int64
	AnimeID       int64
	AnimeTitle    string
	EpisodeTitle  string
	Basis         string
	Reason        string
	Candidates    []string
	CandidateList []DanmakuCandidate
	Fallbacks     []dandanEpisodeTarget
}

// DanmakuCandidate 供观看者手动切换的候选作品条目。
type DanmakuCandidate struct {
	AnimeID      int64  `json:"animeId,omitempty"`
	AnimeTitle   string `json:"animeTitle"`
	EpisodeID    int64  `json:"episodeId,omitempty"`
	EpisodeTitle string `json:"episodeTitle,omitempty"`
	EpisodeCount int    `json:"episodeCount"`
}

// sniffQueryHint 来自站点片库的辅助信息，仅用于并列候选消歧，不做硬过滤。
type sniffQueryHint struct {
	Year          int
	Category      string
	TotalEpisodes int
}

type dandanEpisode struct {
	EpisodeID    int64  `json:"episodeId"`
	EpisodeTitle string `json:"episodeTitle"`
}

type dandanAnime struct {
	AnimeID    int64           `json:"animeId"`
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
	HintScore int
	EdPenalty int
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
	if query.Category != "" && cand.Category != "" && canonicalDanmakuCategory(query.Category) != canonicalDanmakuCategory(cand.Category) {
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
	return selectDandanplayEpisodeWithHint(rawTitle, targetEpisode, candidates, sniffQueryHint{})
}

func selectDandanplayEpisodeWithHint(rawTitle string, targetEpisode int, candidates []dandanAnime, hint sniffQueryHint) (dandanMatch, string) {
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

	hintCat := normalizeHintCategory(hint.Category)
	allScored := scoreCandidates(query, candidates, hintCat, hint, rejectYearless, false)
	s1Scored := scoreSeasonOneCandidates(query, candidates, hintCat, hint, rejectYearless)

	if len(allScored) == 0 {
		if len(s1Scored) > 0 {
			s1Best := bestRanked(s1Scored)
			ordered := buildOrderedCandidates(query, candidates, s1Scored, targetEpisode)
			if len(s1Best) > 1 && !allSameWorkMirrors(s1Best) {
				return dandanMatch{CandidateList: ordered}, "存在多个同名候选，未能确定作品"
			}
			if targets := collectScoredTargets(s1Scored, targetEpisode, 3); len(targets) > 0 {
				return matchFromTargets(targets, ordered), ""
			}
			return dandanMatch{
				AnimeID:       s1Best[0].Anime.AnimeID,
				AnimeTitle:    s1Best[0].Anime.AnimeTitle,
				Basis:         s1Best[0].Tier.String(),
				CandidateList: ordered,
			}, fmt.Sprintf("已匹配《%s》，未找到第%d集", s1Best[0].Anime.AnimeTitle, targetEpisode)
		}
		return dandanMatch{
			CandidateList: buildOrderedCandidates(query, candidates, nil, targetEpisode),
		}, "没有匹配到这部片"
	}

	// 名次是 (层级, 年份精确, 编号类型精确, 片库提示, 版别惩罚)。只留下并列最好的一组。
	scored := bestRanked(allScored)
	preferred := make([]danmakuCandidateScore, 0, len(scored)+len(allScored)+len(s1Scored))
	preferred = append(preferred, scored...)
	preferred = append(preferred, allScored...)
	preferred = append(preferred, s1Scored...)
	ordered := buildOrderedCandidates(query, candidates, preferred, targetEpisode)

	// 判断是否存在跨作品歧义：多个候选且非同一作品的跨平台镜像时，拒选
	if len(scored) > 1 && !allSameWorkMirrors(scored) {
		return dandanMatch{CandidateList: ordered}, "存在多个同名候选，未能确定作品"
	}

	// 仅在已确认作品（及其同类已匹配候选）内严格查找目标集号，并收集备用镜像供空弹幕/失败时降级重试
	targets := collectScoredTargets(allScored, targetEpisode, 3)

	// 若主候选未包含目标集（如无季号源只更到 129 集，而 170 集在唯一的「第一季」源中）或需补充备用源，
	// 且确认全库不存在第 2 季及以上续作时，允许用唯一第一季候选兜底。
	if len(s1Scored) > 0 {
		s1Best := bestRanked(s1Scored)
		if len(s1Best) == 1 || allSameWorkMirrors(s1Best) {
			s1Targets := collectScoredTargets(s1Scored, targetEpisode, 3)
			targets = mergeUniqueTargets(targets, s1Targets, 3)
		}
	}

	if len(targets) > 0 {
		return matchFromTargets(targets, ordered), ""
	}

	return dandanMatch{
		AnimeID:       scored[0].Anime.AnimeID,
		AnimeTitle:    scored[0].Anime.AnimeTitle,
		Basis:         scored[0].Tier.String(),
		CandidateList: ordered,
	}, fmt.Sprintf("已匹配《%s》，未找到第%d集", scored[0].Anime.AnimeTitle, targetEpisode)
}

func scoreCandidates(query danmakuTitleInfo, candidates []dandanAnime, hintCat string, hint sniffQueryHint, rejectYearless, seasonOneOnly bool) []danmakuCandidateScore {
	var out []danmakuCandidateScore
	for _, anime := range candidates {
		candInfo := parseDanmakuTitle(anime.AnimeTitle)
		if rejectYearless && candInfo.Year == 0 {
			continue
		}
		evalQuery := query
		if seasonOneOnly {
			if candInfo.SequelNum != 1 || (candInfo.SequelKind != sequelSeason && candInfo.SequelKind != sequelPart) {
				continue
			}
			evalQuery.SequelNum = 1
			evalQuery.SequelKind = candInfo.SequelKind
		}
		tier, exactKind := evaluateCandidate(evalQuery, candInfo)
		if tier == tierNone {
			continue
		}
		if hintConflictsWithCandidate(query, hint, hintCat, anime, candInfo) {
			continue
		}
		edPenalty := 0
		if len(query.EditionTags) == 0 && len(candInfo.EditionTags) > 0 {
			edPenalty = len(candInfo.EditionTags)
		}
		hintScore := 0
		if query.Year == 0 && hint.Year > 0 && candInfo.Year == hint.Year {
			hintScore += 2
		}
		if query.Category == "" && hintCat != "" && normalizeHintCategory(candInfo.Category) == hintCat {
			hintScore++
		}
		if hint.TotalEpisodes > 0 && candidateEpisodeCountCompatible(len(anime.Episodes), hint.TotalEpisodes) {
			hintScore++
		}
		out = append(out, danmakuCandidateScore{
			Anime:     anime,
			Info:      candInfo,
			Tier:      tier,
			YearExact: query.Year > 0 && candInfo.Year == query.Year,
			KindExact: exactKind,
			HintScore: hintScore,
			EdPenalty: edPenalty,
		})
	}
	return out
}

func matchFromTargets(targets []dandanEpisodeTarget, ordered []DanmakuCandidate) dandanMatch {
	primary := targets[0]
	return dandanMatch{
		EpisodeID:     primary.EpisodeID,
		AnimeID:       primary.AnimeID,
		AnimeTitle:    primary.AnimeTitle,
		EpisodeTitle:  primary.EpisodeTitle,
		Basis:         primary.Basis,
		CandidateList: ordered,
		Fallbacks:     targets[1:],
	}
}

func scoreSeasonOneCandidates(query danmakuTitleInfo, candidates []dandanAnime, hintCat string, hint sniffQueryHint, rejectYearless bool) []danmakuCandidateScore {
	if query.SequelNum != 0 || query.BaseNorm == "" {
		return nil
	}
	for _, anime := range candidates {
		info := parseDanmakuTitle(anime.AnimeTitle)
		if info.BaseNorm == query.BaseNorm && info.SequelNum >= 2 {
			return nil
		}
	}
	return scoreCandidates(query, candidates, hintCat, hint, rejectYearless, true)
}

func mergeUniqueTargets(primary, extra []dandanEpisodeTarget, limit int) []dandanEpisodeTarget {
	if len(extra) == 0 || len(primary) >= limit {
		return primary
	}
	out := make([]dandanEpisodeTarget, 0, min(len(primary)+len(extra), limit))
	seenEp := make(map[int64]struct{}, limit)
	for _, list := range [][]dandanEpisodeTarget{primary, extra} {
		for _, t := range list {
			if len(out) >= limit {
				return out
			}
			if t.EpisodeID <= 0 {
				continue
			}
			if _, dup := seenEp[t.EpisodeID]; dup {
				continue
			}
			seenEp[t.EpisodeID] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}

func selectDandanplayCandidateByChoice(rawTitle string, candidates []dandanAnime, targetEpisode int, animeID int64, animeTitle string) (dandanMatch, string) {
	if targetEpisode <= 0 {
		targetEpisode = 1
	}
	query := parseDanmakuTitle(rawTitle)
	if len(candidates) == 0 {
		return dandanMatch{}, "没有匹配到这部片"
	}

	wantTitle := strings.TrimSpace(animeTitle)
	var matched []dandanAnime
	if animeID > 0 {
		for _, c := range candidates {
			if c.AnimeID == animeID {
				matched = append(matched, c)
			}
		}
	}
	if len(matched) == 0 && wantTitle != "" {
		for _, c := range candidates {
			if strings.TrimSpace(c.AnimeTitle) == wantTitle {
				matched = append(matched, c)
			}
		}
	}
	ordered := buildOrderedCandidates(query, candidates, nil, targetEpisode, matched...)
	if len(matched) == 0 {
		// 指定作品不在当前搜索结果中（如片名更改或上游下线），回退到自动匹配前先保留候选列表
		label := wantTitle
		if label == "" {
			label = rawTitle
		}
		return dandanMatch{CandidateList: ordered}, fmt.Sprintf("未在候选中找到《%s》", label)
	}

	targets := collectMatchedChoiceTargets(matched, targetEpisode, 3)
	if len(targets) > 0 {
		return matchFromTargets(targets, ordered), ""
	}
	return dandanMatch{
		AnimeID:       matched[0].AnimeID,
		AnimeTitle:    matched[0].AnimeTitle,
		Basis:         "manual",
		CandidateList: ordered,
	}, fmt.Sprintf("已选《%s》，未找到第%d集", matched[0].AnimeTitle, targetEpisode)
}

// hintConflictsWithCandidate 拦截单集电影与多集电视剧/综艺之间的硬形态冲突，避免无真身时跨形态错配弹幕。
// 连载剧/动漫/综艺刚更第 1 集或上游仅录首集时不因集数硬拦截；动漫与电影/电视剧、纪录片与电影/电视剧不作品类互斥。
func hintConflictsWithCandidate(query danmakuTitleInfo, hint sniffQueryHint, hintCat string, anime dandanAnime, candInfo danmakuTitleInfo) bool {
	isSeriesCat := func(cat string) bool {
		return cat == "电视剧" || cat == "综艺" || cat == "动漫"
	}
	candCat := normalizeHintCategory(candInfo.Category)
	epCount := len(anime.Episodes)
	if hint.TotalEpisodes == 1 && epCount > 3 && !isSeriesCat(hintCat) {
		return true
	}
	if hint.TotalEpisodes >= 6 && epCount == 1 && !isSeriesCat(candCat) {
		return true
	}
	if query.Category == "" && hintCat != "" && candCat != "" {
		if (hintCat == "电影" && (candCat == "电视剧" || candCat == "综艺")) ||
			((hintCat == "电视剧" || hintCat == "综艺") && candCat == "电影") {
			return true
		}
	}
	return false
}

func canonicalDanmakuCategory(raw string) string {
	if norm := normalizeHintCategory(raw); norm != "" {
		return norm
	}
	return strings.ToLower(strings.TrimSpace(raw))
}

func normalizeHintCategory(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "纪录") || strings.Contains(s, "documentary"):
		return "纪录片"
	case strings.Contains(s, "电影") || strings.Contains(s, "剧场版") || strings.Contains(s, "movie") || strings.Contains(s, "film"):
		return "电影"
	case strings.Contains(s, "动漫") || strings.Contains(s, "动画") || strings.Contains(s, "番剧") || strings.Contains(s, "国漫") || strings.Contains(s, "日漫") || strings.Contains(s, "少儿") || strings.Contains(s, "anime") || strings.Contains(s, "cartoon"):
		return "动漫"
	case strings.Contains(s, "综艺") || strings.Contains(s, "variety"):
		return "综艺"
	case strings.Contains(s, "剧") || strings.Contains(s, "playlet") || strings.Contains(s, "drama") || strings.Contains(s, "tv"):
		return "电视剧"
	case strings.Contains(s, "片"):
		return "电影"
	default:
		return ""
	}
}
