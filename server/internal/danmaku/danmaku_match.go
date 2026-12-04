package danmaku

import (
	"fmt"
	"strings"
)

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
	Year     int
	Category string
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
	var allScored []danmakuCandidateScore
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
		hintScore := 0
		if query.Year == 0 && hint.Year > 0 && candInfo.Year == hint.Year {
			hintScore += 2
		}
		if query.Category == "" && hintCat != "" && normalizeHintCategory(candInfo.Category) == hintCat {
			hintScore++
		}
		allScored = append(allScored, danmakuCandidateScore{
			Anime:     anime,
			Info:      candInfo,
			Tier:      tier,
			YearExact: query.Year > 0 && candInfo.Year == query.Year,
			KindExact: exactKind,
			HintScore: hintScore,
			EdPenalty: edPenalty,
		})
	}

	if len(allScored) == 0 {
		return dandanMatch{
			CandidateList: buildOrderedCandidates(candidates, nil, targetEpisode),
		}, "没有匹配到这部片"
	}

	// 名次是 (层级, 年份精确, 编号类型精确, 片库提示, 版别惩罚)。只留下并列最好的一组。
	scored := bestRanked(allScored)
	preferred := make([]danmakuCandidateScore, 0, len(scored)+len(allScored))
	preferred = append(preferred, scored...)
	preferred = append(preferred, allScored...)
	ordered := buildOrderedCandidates(candidates, preferred, targetEpisode)

	// 判断是否存在跨作品歧义：多个候选且非同一作品的跨平台镜像时，拒选
	if len(scored) > 1 && !allSameWorkMirrors(scored) {
		return dandanMatch{CandidateList: ordered}, "存在多个同名候选，未能确定作品"
	}

	// 仅在已确认作品（及其同作品多平台镜像）内严格查找目标集号
	for _, s := range scored {
		if ep, ok := findEpisodeInAnime(s.Anime, targetEpisode); ok {
			return dandanMatch{
				EpisodeID:     ep.EpisodeID,
				AnimeID:       s.Anime.AnimeID,
				AnimeTitle:    s.Anime.AnimeTitle,
				EpisodeTitle:  ep.EpisodeTitle,
				Basis:         s.Tier.String(),
				CandidateList: ordered,
			}, ""
		}
	}

	return dandanMatch{
		AnimeID:       scored[0].Anime.AnimeID,
		AnimeTitle:    scored[0].Anime.AnimeTitle,
		Basis:         scored[0].Tier.String(),
		CandidateList: ordered,
	}, fmt.Sprintf("已匹配《%s》，未找到第%d集", scored[0].Anime.AnimeTitle, targetEpisode)
}

func selectDandanplayCandidateByChoice(rawTitle string, candidates []dandanAnime, targetEpisode int, animeID int64, animeTitle string) (dandanMatch, string) {
	if targetEpisode <= 0 {
		targetEpisode = 1
	}
	ordered := buildOrderedCandidates(candidates, nil, targetEpisode)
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
	if len(matched) == 0 {
		// 指定作品不在当前搜索结果中（如片名更改或上游下线），回退到自动匹配前先保留候选列表
		label := wantTitle
		if label == "" {
			label = rawTitle
		}
		return dandanMatch{CandidateList: ordered}, fmt.Sprintf("未在候选中找到《%s》", label)
	}

	for _, c := range matched {
		if ep, ok := findEpisodeInAnime(c, targetEpisode); ok {
			return dandanMatch{
				EpisodeID:     ep.EpisodeID,
				AnimeID:       c.AnimeID,
				AnimeTitle:    c.AnimeTitle,
				EpisodeTitle:  ep.EpisodeTitle,
				Basis:         "manual",
				CandidateList: ordered,
			}, ""
		}
	}
	return dandanMatch{
		AnimeID:       matched[0].AnimeID,
		AnimeTitle:    matched[0].AnimeTitle,
		Basis:         "manual",
		CandidateList: ordered,
	}, fmt.Sprintf("已选《%s》，未找到第%d集", matched[0].AnimeTitle, targetEpisode)
}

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

func normalizeHintCategory(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "电影") || strings.Contains(s, "片") && !strings.Contains(s, "纪录片") && !strings.Contains(s, "动画"):
		return "电影"
	case strings.Contains(s, "动漫") || strings.Contains(s, "动画") || strings.Contains(s, "番剧") || strings.Contains(s, "国漫") || strings.Contains(s, "日漫"):
		return "动漫"
	case strings.Contains(s, "综艺"):
		return "综艺"
	case strings.Contains(s, "纪录"):
		return "纪录片"
	case strings.Contains(s, "剧"):
		return "电视剧"
	default:
		return ""
	}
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
