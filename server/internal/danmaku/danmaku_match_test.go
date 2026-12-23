package danmaku

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func ep(id int64, title string) dandanEpisode {
	return dandanEpisode{EpisodeID: id, EpisodeTitle: title}
}

func anime(title string, eps ...dandanEpisode) dandanAnime {
	return dandanAnime{AnimeTitle: title, Episodes: eps}
}

func TestSelectDandanplayEpisode_Issue123AndEdges(t *testing.T) {
	reproCandidates := []dandanAnime{
		anime("少年神探狄仁杰（2015）", ep(101, "第1集"), ep(102, "第2集")),
		anime("少年神探狄仁杰 DVD版（2013）", ep(201, "第1集")),
		anime("神探狄仁杰前传（2009）", ep(301, "第1集")),
		anime("神探狄仁杰第三部（2008）", ep(401, "第1集")),
		anime("神探狄仁杰第二部（2006）", ep(501, "第1集"), ep(502, "第2集")),
		anime("神探狄仁杰第一部（2004）", ep(601, "第1集")),
		anime("神探狄仁杰第一部 TV版（2004）", ep(701, "第1集")),
	}

	cases := []struct {
		name           string
		title          string
		targetEpisode  int
		candidates     []dandanAnime
		wantEpisodeID  int64
		wantAnimeTitle string
		wantReasonSub  string
	}{
		{
			name:          "different categories are not mirrors",
			title:         "初恋",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("初恋【电影】from qq", ep(1, "第1集")),
				anime("初恋【电视剧】from youku", ep(2, "第1集")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "多个同名候选",
		},
		{
			name:           "spaced sequel beats glued title",
			title:          "Love 2",
			targetEpisode:  1,
			candidates: []dandanAnime{
				anime("Love2", ep(1, "第1集")),
				anime("Love Part 2", ep(2, "第1集")),
			},
			wantEpisodeID:  2,
			wantAnimeTitle: "Love Part 2",
		},
		{
			name:           "trailing punct still sees sequel number",
			title:          "神探狄仁杰2.",
			targetEpisode:  1,
			candidates:     reproCandidates,
			wantEpisodeID:  501,
			wantAnimeTitle: "神探狄仁杰第二部（2006）",
		},
		{
			name:           "issue123 repro selects 5th candidate",
			title:          "神探狄仁杰2",
			targetEpisode:  1,
			candidates:     reproCandidates,
			wantEpisodeID:  501,
			wantAnimeTitle: "神探狄仁杰第二部（2006）",
		},
		{
			name:          "no fallback when target work absent",
			title:         "神探狄仁杰第四部",
			targetEpisode: 1,
			candidates:    reproCandidates,
			wantEpisodeID: 0,
			wantReasonSub: "没有匹配到这部片",
		},
		{
			name:          "season vs part not unconditionally equal",
			title:         "神探狄仁杰第二季",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("神探狄仁杰第二部（2006）", ep(501, "第1集")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "没有匹配到这部片",
		},
		{
			name:           "metadata suffix with source and category",
			title:          "神探狄仁杰2",
			targetEpisode:  2,
			candidates:     []dandanAnime{anime("神探狄仁杰第二部(2006)【电视剧】from 360", ep(801, "第1集"), ep(802, "第2集"))},
			wantEpisodeID:  802,
			wantAnimeTitle: "神探狄仁杰第二部(2006)【电视剧】from 360",
		},
		{
			name:          "different prequel rejected",
			title:         "神探狄仁杰",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("少年神探狄仁杰（2015）", ep(101, "第1集")),
				anime("神探狄仁杰前传（2009）", ep(301, "第1集")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "没有匹配到这部片",
		},
		{
			name:          "standard edition beats tv edition",
			title:         "神探狄仁杰1",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("神探狄仁杰第一部 TV版（2004）", ep(701, "第1集")),
				anime("神探狄仁杰第一部（2004）", ep(601, "第1集")),
			},
			wantEpisodeID:  601,
			wantAnimeTitle: "神探狄仁杰第一部（2004）",
		},
		{
			name:          "ambiguous different years rejected",
			title:         "神雕侠侣",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("神雕侠侣（1995）", ep(1, "第1集")),
				anime("神雕侠侣（2006）", ep(2, "第1集")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "存在多个同名候选",
		},
		{
			name:          "yearless entry rejected when another year exists",
			title:         "神雕侠侣 (2006)",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("神雕侠侣", ep(9, "第1集")),
				anime("神雕侠侣（1995）", ep(1, "第1集")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "没有匹配到这部片",
		},
		{
			name:          "year disambiguates homonymous works",
			title:         "神雕侠侣 (2006)",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("神雕侠侣（1995）", ep(1, "第1集")),
				anime("神雕侠侣（2006）", ep(2, "第1集")),
			},
			wantEpisodeID:  2,
			wantAnimeTitle: "神雕侠侣（2006）",
		},
		{
			name:          "ambiguous duplicate titles without source rejected",
			title:         "初恋",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("初恋", ep(1, "第1集")),
				anime("初恋", ep(2, "第1集")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "存在多个同名候选",
		},
		{
			name:          "same work cross platform mirrors allowed",
			title:         "庆余年2",
			targetEpisode: 2,
			candidates: []dandanAnime{
				anime("庆余年第二季(2024)【电视剧】from qq", ep(11, "第1集")),
				anime("庆余年第二季(2024)【电视剧】from youku", ep(21, "第1集"), ep(22, "第2集")),
			},
			wantEpisodeID:  22,
			wantAnimeTitle: "庆余年第二季(2024)【电视剧】from youku",
		},
		{
			name:          "title containing inherent numbers not stripped",
			title:         "2012",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("2012世界末日", ep(10, "第1集")),
				anime("2012（2009）", ep(20, "第1集")),
			},
			wantEpisodeID:  20,
			wantAnimeTitle: "2012（2009）",
		},
		{
			name:          "title with trailing 2049 not treated as sequel 49",
			title:         "银翼杀手2049",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("银翼杀手（1982）", ep(1, "第1集")),
				anime("银翼杀手2049（2017）", ep(2, "第1集")),
			},
			wantEpisodeID:  2,
			wantAnimeTitle: "银翼杀手2049（2017）",
		},
		{
			name:           "english title with from not corrupted and movie single item allowed",
			title:          "The Man from Earth",
			targetEpisode:  1,
			candidates:     []dandanAnime{anime("The Man from Earth (2007)", ep(99, "正片"))},
			wantEpisodeID:  99,
			wantAnimeTitle: "The Man from Earth (2007)",
		},
		{
			name:          "movie single item with preview title rejected",
			title:         "The Man from Earth",
			targetEpisode: 1,
			candidates:    []dandanAnime{anime("The Man from Earth (2007)", ep(98, "预告片"))},
			wantEpisodeID: 0,
			wantReasonSub: "未找到第1集",
		},
		{
			name:           "year before edition tag stripped cleanly",
			title:          "神探狄仁杰1",
			targetEpisode:  1,
			candidates:     []dandanAnime{anime("神探狄仁杰第一部 (2004) TV版", ep(702, "第1集"))},
			wantEpisodeID:  702,
			wantAnimeTitle: "神探狄仁杰第一部 (2004) TV版",
		},
		{
			name:          "english title ending with s not split as short season",
			title:         "Avengers 2",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("Avenger Season 2", ep(303, "第1集")),
				anime("Avengers Part 2", ep(302, "第1集")),
			},
			wantEpisodeID:  302,
			wantAnimeTitle: "Avengers Part 2",
		},
		{
			name:          "inherent numeral before 部 stays in the title",
			title:         "天龙八部",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("天龙第8部", ep(1, "第1集")),
				anime("天龙8", ep(3, "第1集")),
				anime("天龙八部（1997）", ep(2, "第1集")),
			},
			wantEpisodeID:  2,
			wantAnimeTitle: "天龙八部（1997）",
		},
		{
			name:          "inherent numeral does not select another work",
			title:         "天龙八部",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("天龙第8部", ep(1, "第1集")),
				anime("天龙8", ep(3, "第1集")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "没有匹配到这部片",
		},
		{
			name:          "unnumbered title does not assume the first season",
			title:         "神探狄仁杰",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("神探狄仁杰第一部（2004）", ep(4, "第1集")),
				anime("神探狄仁杰第二部（2006）", ep(5, "第1集")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "没有匹配到这部片",
		},
		{
			name:           "unnumbered title still matches itself",
			title:          "流浪地球",
			targetEpisode:  1,
			candidates:     []dandanAnime{anime("流浪地球 第一季", ep(10, "第1集")), anime("流浪地球", ep(11, "正片"))},
			wantEpisodeID:  11,
			wantAnimeTitle: "流浪地球",
		},
		{
			name:          "chinese episode ordinal among several episodes",
			title:         "测试剧",
			targetEpisode: 12,
			candidates:    []dandanAnime{anime("测试剧", ep(8, "第一集"), ep(9, "第十二集"))},
			wantEpisodeID: 9,
		},
		{
			name:          "four digit title 2001 not split as 200 plus 1",
			title:         "2001",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("200", ep(401, "第1集")),
				anime("2001 (1968)", ep(402, "第1集")),
			},
			wantEpisodeID:  402,
			wantAnimeTitle: "2001 (1968)",
		},
		{
			name:          "subscore cascade does not panic when candidates win different dimensions",
			title:         "神探狄仁杰 1 (2004)",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("神探狄仁杰第一部 TV版 (2004)", ep(801, "第1集")),
				anime("神探狄仁杰第一部", ep(802, "第1集")),
			},
			wantEpisodeID:  801,
			wantAnimeTitle: "神探狄仁杰第一部 TV版 (2004)",
		},
		{
			name:          "traditional simplified and roman sequel match",
			title:         "慶餘年 II",
			targetEpisode: 3,
			candidates: []dandanAnime{
				anime("庆余年 第一季", ep(1, "第3集")),
				anime("庆余年 第二季", ep(23, "第3集")),
			},
			wantEpisodeID:  23,
			wantAnimeTitle: "庆余年 第二季",
		},
		{
			name:          "target episode missing does not fallback to index or other anime",
			title:         "测试动画",
			targetEpisode: 99,
			candidates: []dandanAnime{
				anime("测试动画", ep(101, "第1话"), ep(102, "第2话")),
				anime("测试动画外传", ep(299, "第99话")),
			},
			wantEpisodeID: 0,
			wantReasonSub: "未找到第99集",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := selectDandanplayEpisode(tc.title, tc.targetEpisode, tc.candidates)
			if got.EpisodeID != tc.wantEpisodeID {
				t.Fatalf("episodeID = %d (anime=%q, reason=%q), want %d", got.EpisodeID, got.AnimeTitle, reason, tc.wantEpisodeID)
			}
			if tc.wantAnimeTitle != "" && got.AnimeTitle != tc.wantAnimeTitle {
				t.Fatalf("animeTitle = %q, want %q", got.AnimeTitle, tc.wantAnimeTitle)
			}
			if tc.wantReasonSub != "" && !strings.Contains(reason, tc.wantReasonSub) {
				t.Fatalf("reason = %q, want contains %q", reason, tc.wantReasonSub)
			}
		})
	}
}

func TestCacheTitleKey_SeparatesSequelShape(t *testing.T) {
	a := cacheTitleKey("神探狄仁杰2")
	b := cacheTitleKey("神探狄仁杰2.")
	c := cacheTitleKey("Love 2")
	d := cacheTitleKey("Love2")
	if a == "" || a != b {
		t.Fatalf("punctuated sequel should share key, got %q %q", a, b)
	}
	if c == d {
		t.Fatalf("Love 2 and Love2 must not share cache key, got %q", c)
	}
}

func TestParseEpisodeNumber_Accuracy(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"第1集 1999往事", 1},
		{"第一集", 1},
		{"第十二话", 12},
		{"第2季第3集", 3},
		{"第05话 2024特别纪念", 5},
		{"HD1080P第12话4K", 12},
		{"【qq】 庆余年第二季_05", 5},
		{"S02E08 4K", 8},
		{"EP15", 15},
		{"第1集 预告", 0},
		{"第1集预告", 0},
		{"第5集花絮", 0},
		{"SP1", 0},
		{"OVA02", 0},
		{"OVA第1集", 0},
		{"第1话(OVA)", 0},
		{"第1集正式预告", 0},
		{"花絮 01", 0},
	}
	for _, tc := range cases {
		if got := parseEpisodeNumber(tc.raw); got != tc.want {
			t.Fatalf("parseEpisodeNumber(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

func TestFetchSniffedDanmaku_Issue123EndToEnd(t *testing.T) {
	setupDanmakuProxyDB(t, nil)
	searchBody := `{"success":true,"animes":[
		{"animeTitle":"少年神探狄仁杰（2015）","episodes":[{"episodeId":101,"episodeTitle":"第1集"}]},
		{"animeTitle":"神探狄仁杰第二部（2006）","episodes":[{"episodeId":501,"episodeTitle":"第1集"}]}
	]}`
	srv := newFakeDanmuAPI(t,
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(searchBody))
		},
		func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"count":1,"comments":[{"p":"1,1,16777215,u","m":"狄大人"}]}`))
		},
	)
	res := FetchSniffedDanmaku(sniffCfg(srv), "神探狄仁杰2", 1, false)
	if res.Status != networkOK || res.AnimeTitle != "神探狄仁杰第二部（2006）" || len(res.Items) != 1 {
		t.Fatalf("unexpected res: %+v", res)
	}
	if res.MatchBasis == "" || len(res.Candidates) != 2 {
		t.Fatalf("expected diagnostics, got basis=%q candidates=%v", res.MatchBasis, res.Candidates)
	}
}

func TestSelectDandanplayEpisode_HintAndCandidateChoice(t *testing.T) {
	c1 := dandanAnime{AnimeID: 1001, AnimeTitle: "神雕侠侣（1995）", Episodes: []dandanEpisode{ep(11, "第1集"), ep(12, "第2集")}}
	c2 := dandanAnime{AnimeID: 1002, AnimeTitle: "神雕侠侣（2006）", Episodes: []dandanEpisode{ep(21, "第1集"), ep(22, "第2集")}}
	c3 := dandanAnime{AnimeID: 1003, AnimeTitle: "初恋【电影】from qq", Episodes: []dandanEpisode{ep(31, "正片")}}
	c4 := dandanAnime{AnimeID: 1004, AnimeTitle: "初恋【电视剧】from youku", Episodes: []dandanEpisode{ep(41, "第1集"), ep(42, "第2集")}}

	// 1. 没给提示时，年份歧义返回候选列表供人工确认
	ambig, reason := selectDandanplayEpisodeWithHint("神雕侠侣", 1, []dandanAnime{c1, c2}, sniffQueryHint{})
	if ambig.EpisodeID != 0 || !strings.Contains(reason, "多个同名候选") {
		t.Fatalf("expected ambiguity, got ep=%d reason=%q", ambig.EpisodeID, reason)
	}
	if len(ambig.CandidateList) != 2 || ambig.CandidateList[0].AnimeID != 1001 || ambig.CandidateList[1].EpisodeID != 21 {
		t.Fatalf("unexpected CandidateList: %+v", ambig.CandidateList)
	}

	// 2. 片库年份提示消除同名不同年份歧义
	hinted, reason := selectDandanplayEpisodeWithHint("神雕侠侣", 2, []dandanAnime{c1, c2}, sniffQueryHint{Year: 2006})
	if hinted.EpisodeID != 22 || reason != "" || hinted.AnimeID != 1002 {
		t.Fatalf("expected 2006 ep 22, got %+v reason=%q", hinted, reason)
	}

	// 3. 片库分类提示消除同名不同品类歧义（国产剧归并到电视剧）
	catHinted, reason := selectDandanplayEpisodeWithHint("初恋", 1, []dandanAnime{c3, c4}, sniffQueryHint{Category: "国产剧"})
	if catHinted.EpisodeID != 41 || reason != "" {
		t.Fatalf("expected tv ep 41, got %+v reason=%q", catHinted, reason)
	}

	// 4. 仅存在单候选且片库年份偏差时，提示不做硬过滤，仍能命中唯一候选
	sole, reason := selectDandanplayEpisodeWithHint("神雕侠侣", 1, []dandanAnime{c2}, sniffQueryHint{Year: 2005})
	if sole.EpisodeID != 21 || reason != "" {
		t.Fatalf("expected sole candidate fallback ep 21, got %+v reason=%q", sole, reason)
	}

	// 5. 未匹配到作品时，仍返回原始候选供手动兜底切换
	noMatch, _ := selectDandanplayEpisodeWithHint("神探狄仁杰", 1, []dandanAnime{
		anime("神探狄仁杰第一部（2004）", ep(51, "第1集")),
		anime("神探狄仁杰第二部（2006）", ep(61, "第1集")),
	}, sniffQueryHint{})
	if len(noMatch.CandidateList) != 2 {
		t.Fatalf("expected fallback candidates on no-match, got %+v", noMatch.CandidateList)
	}

	// 6. 手动按 animeId 跨集选片 & 按 animeTitle 兜底
	byID, reason := selectDandanplayCandidateByChoice("神雕侠侣", []dandanAnime{c1, c2}, 2, 1001, "")
	if byID.EpisodeID != 12 || byID.AnimeTitle != "神雕侠侣（1995）" || reason != "" {
		t.Fatalf("manual by animeId failed: %+v reason=%q", byID, reason)
	}
	byTitle, reason := selectDandanplayCandidateByChoice("初恋", []dandanAnime{c3, c4}, 1, 0, "初恋【电影】from qq")
	if byTitle.EpisodeID != 31 || reason != "" {
		t.Fatalf("manual by animeTitle failed: %+v reason=%q", byTitle, reason)
	}
	missEp, reason := selectDandanplayCandidateByChoice("初恋", []dandanAnime{c3, c4}, 5, 1003, "")
	if missEp.EpisodeID != 0 || !strings.Contains(reason, "未找到第5集") {
		t.Fatalf("expected missing episode reason, got %+v reason=%q", missEp, reason)
	}

	// 7. 缺失当前目标集号的候选作品不得出现在 CandidateList 中
	fullWork := dandanAnime{AnimeID: 2001, AnimeTitle: "仙逆(2023)", Episodes: []dandanEpisode{ep(201, "第1集"), ep(202, "第2集"), ep(203, "第3集")}}
	movieSpinOff := dandanAnime{AnimeID: 2002, AnimeTitle: "仙逆剧场版(2025)", Episodes: []dandanEpisode{ep(211, "正片")}}
	ep3Res, _ := selectDandanplayEpisodeWithHint("仙逆", 3, []dandanAnime{movieSpinOff, fullWork}, sniffQueryHint{})
	if len(ep3Res.CandidateList) != 1 || ep3Res.CandidateList[0].AnimeID != 2001 {
		t.Fatalf("expected only candidates having ep 3, got %+v", ep3Res.CandidateList)
	}
}

func TestBuildSniffCacheKey_SeparatesChoiceAndHint(t *testing.T) {
	kAuto := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{})
	kHint := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{Hint: sniffQueryHint{Year: 2006}})
	kSingle := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{Hint: sniffQueryHint{TotalEpisodes: 1}})
	kMulti172 := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{Hint: sniffQueryHint{TotalEpisodes: 172}})
	kMulti173 := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{Hint: sniffQueryHint{TotalEpisodes: 173}})
	kSel1 := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{AnimeID: 1001, AnimeTitle: "神雕侠侣（1995）"})
	kSel2 := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{AnimeID: 1002, AnimeTitle: "神雕侠侣（2006）"})
	if kAuto == kHint || kAuto == kSingle || kAuto == kMulti172 || kSingle == kMulti172 || kAuto == kSel1 || kSel1 == kSel2 || kHint == kSel2 {
		t.Fatalf("cache keys collided: auto=%q hint=%q single=%q multi=%q sel1=%q sel2=%q", kAuto, kHint, kSingle, kMulti172, kSel1, kSel2)
	}
	if kMulti172 != kMulti173 {
		t.Fatalf("ongoing series episode updates must share cache key: %q vs %q", kMulti172, kMulti173)
	}
}

func TestSplitTrailingBareYear(t *testing.T) {
	cases := []struct {
		raw      string
		wantBase string
		wantYear int
		wantOK   bool
	}{
		{"神话2010", "神话", 2010, true},
		{"平凡的世界2015", "平凡的世界", 2015, true},
		{"神话 2010", "神话", 2010, true},
		{"神话2010 [1080P]", "神话", 2010, true},
		{"神话(2010)", "", 0, false},
		{"2012", "", 0, false},
		{"银翼杀手2049", "", 0, false},
		{"测试12010", "", 0, false},
	}
	for _, tc := range cases {
		base, year, ok := splitTrailingBareYear(tc.raw)
		if ok != tc.wantOK || base != tc.wantBase || year != tc.wantYear {
			t.Fatalf("splitTrailingBareYear(%q) = (%q, %d, %v), want (%q, %d, %v)", tc.raw, base, year, ok, tc.wantBase, tc.wantYear, tc.wantOK)
		}
	}
}

func TestFetchSniffedDanmaku_Issue147TrailingBareYear(t *testing.T) {
	setupDanmakuProxyDB(t, nil)

	var queries []string
	mux := http.NewServeMux()
	mux.HandleFunc("/secret-token/api/v2/search/episodes", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("anime")
		queries = append(queries, q)
		w.Header().Set("Content-Type", "application/json")
		switch q {
		case "神话":
			_, _ = w.Write([]byte(`{"success":true,"animes":[
				{"animeId":10,"animeTitle":"神话(2005)【电影】from qq","episodes":[{"episodeId":1001,"episodeTitle":"正片"}]},
				{"animeId":20,"animeTitle":"神话(2010)【国产剧】from youku","episodes":[{"episodeId":2001,"episodeTitle":"第1集"}]},
				{"animeId":21,"animeTitle":"神话(2010)【电视剧】from 360","episodes":[{"episodeId":2101,"episodeTitle":"第1集"}]}
			]}`))
		case "平凡的世界":
			_, _ = w.Write([]byte(`{"success":true,"animes":[
				{"animeId":30,"animeTitle":"平凡的世界(2015)【国产剧】from iqiyi","episodes":[{"episodeId":3001,"episodeTitle":"第1集"}]}
			]}`))
		case "唐探1900":
			_, _ = w.Write([]byte(`{"success":true,"animes":[
				{"animeId":40,"animeTitle":"唐探1900(2025)【电影】from qq","episodes":[{"episodeId":4001,"episodeTitle":"正片"}]}
			]}`))
		case "潜伏2009":
			_, _ = w.Write([]byte(`{"success":true,"animes":[
				{"animeId":50,"animeTitle":"潜伏(2009)【国产剧】from youku","episodes":[{"episodeId":5001,"episodeTitle":"第1集"}]}
			]}`))
		case "初恋2010":
			_, _ = w.Write([]byte(`{"success":true,"animes":[
				{"animeId":60,"animeTitle":"初恋2010花絮","episodes":[{"episodeId":6001,"episodeTitle":"第1集"}]}
			]}`))
		case "初恋":
			_, _ = w.Write([]byte(`{"success":true,"animes":[
				{"animeId":61,"animeTitle":"初恋(2010)【电影】from qq","episodes":[{"episodeId":6101,"episodeTitle":"正片"}]},
				{"animeId":62,"animeTitle":"初恋(2010)【电视剧】from youku","episodes":[{"episodeId":6201,"episodeTitle":"第1集"}]}
			]}`))
		default:
			_, _ = w.Write([]byte(`{"success":true,"animes":[]}`))
		}
	})
	mux.HandleFunc("/secret-token/api/v2/comment/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"count":1,"comments":[{"p":"1,1,16777215,u","m":"经典好剧"}]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	cfg := sniffCfg(srv)

	// 1. 「神话2010」原词搜不到 -> 去尾年重搜「神话」并按 2010 精确过滤掉 2005 版，且将 国产剧/电视剧 识别为同作品镜像
	res1 := FetchSniffedDanmaku(cfg, "神话2010", 1, false)
	if res1.Status != networkOK || res1.AnimeID != 20 || len(res1.Items) != 1 {
		t.Fatalf("神话2010 match failed: %+v queries=%v", res1, queries)
	}

	// 2. 「平凡的世界2015」自动去尾年重搜并命中
	res2 := FetchSniffedDanmaku(cfg, "平凡的世界2015", 1, false)
	if res2.Status != networkOK || res2.AnimeID != 30 || len(res2.Items) != 1 {
		t.Fatalf("平凡的世界2015 match failed: %+v", res2)
	}

	// 3. 固有年份片名「唐探1900」第一轮直接命中，不触发降级重搜
	queries = nil
	res3 := FetchSniffedDanmaku(cfg, "唐探1900", 1, false)
	if res3.Status != networkOK || res3.AnimeID != 40 || len(queries) != 1 || queries[0] != "唐探1900" {
		t.Fatalf("唐探1900 should hit directly without fallback: res=%+v queries=%v", res3, queries)
	}

	// 4. 模糊上游首轮已返回目标作品时，先在本地候选集按去尾年重算命中，避免发起多余二次搜索
	queries = nil
	res4 := FetchSniffedDanmaku(cfg, "潜伏2009", 1, false)
	if res4.Status != networkOK || res4.AnimeID != 50 || len(queries) != 1 || queries[0] != "潜伏2009" {
		t.Fatalf("潜伏2009 should match within first-round candidates without second search: res=%+v queries=%v", res4, queries)
	}

	// 5. 首轮仅返回无关花絮、二次搜索命中同年多品类歧义时，应保留二次搜索的歧义候选列表供手动切换
	queries = nil
	res5 := FetchSniffedDanmaku(cfg, "初恋2010", 1, false)
	if res5.Status != networkEmpty || !strings.Contains(res5.Reason, "多个同名候选") || len(res5.CandidateList) != 2 {
		t.Fatalf("初恋2010 should preserve fallback ambiguity candidates: res=%+v queries=%v", res5, queries)
	}
}

func TestFilterCandidatesByTotalEpisodes(t *testing.T) {
	list := []DanmakuCandidate{
		{AnimeID: 1, AnimeTitle: "仙逆(2023)【动漫】from 360", EpisodeCount: 129},
		{AnimeID: 2, AnimeTitle: "仙逆 第一季(2023)【国漫】from tencent", EpisodeCount: 172},
		{AnimeID: 3, AnimeTitle: "仙逆剧场版 弑仙之战(2026)", EpisodeCount: 1},
		{AnimeID: 4, AnimeTitle: "仙逆合集篇(2025)", EpisodeCount: 12},
		{AnimeID: 5, AnimeTitle: "仙逆速览版(2023)", EpisodeCount: 6},
	}

	// 172 集年番应过滤 1/6/12 集剧场版/速览版/合集篇，仅保留 129 与 172 集正片
	gotSeries := filterCandidatesByTotalEpisodes(list, 172, 2, "")
	if len(gotSeries) != 2 || gotSeries[0].AnimeID != 1 || gotSeries[1].AnimeID != 2 {
		t.Fatalf("172-ep series filter mismatch: %+v", gotSeries)
	}

	// 1 集电影应过滤 6/12/129/172 集多集条目，仅保留 1 集电影
	gotMovie := filterCandidatesByTotalEpisodes(list, 1, 0, "")
	if len(gotMovie) != 1 || gotMovie[0].AnimeID != 3 {
		t.Fatalf("1-ep movie filter mismatch: %+v", gotMovie)
	}

	// 全部不满足阈值时兜底保留原列表，避免面板空白
	shortOnly := []DanmakuCandidate{{AnimeID: 4, AnimeTitle: "仙逆合集篇(2025)", EpisodeCount: 12}}
	gotFallback := filterCandidatesByTotalEpisodes(shortOnly, 172, 0, "")
	if len(gotFallback) != 1 {
		t.Fatalf("expected fallback to keep original list when all filtered out, got %+v", gotFallback)
	}
}

func TestSelectDandanplayEpisode_RegionalMovieCategoryAndHardConflict(t *testing.T) {
	tvEps := make([]dandanEpisode, 50)
	for i := range tvEps {
		tvEps[i] = ep(int64(462080+i), fmt.Sprintf("【youku】 第%d集", i+1))
	}

	candidates := []dandanAnime{
		{AnimeID: 511, AnimeTitle: "神话(2010)【电视剧】from 360", Episodes: tvEps},
		{AnimeID: 6824769, AnimeTitle: "神话(2005)【华语电影】from tencent", Episodes: []dandanEpisode{ep(462407, "【qq】 神话")}},
		{AnimeID: 499375, AnimeTitle: "神话(2005)【华语电影】from migu", Episodes: []dandanEpisode{ep(462573, "【migu】 神话")}},
		{AnimeID: 8627489, AnimeTitle: "神话(2005)【华语电影】from iqiyi", Episodes: []dandanEpisode{ep(462575, "【qiyi】 第1集 正片")}},
		{AnimeID: 1324030, AnimeTitle: "神话(2005)【华语电影】from youku", Episodes: []dandanEpisode{ep(462576, "【youku】 神话")}},
		{AnimeID: 19870, AnimeTitle: "要听神明的话(2014)【电影】from renren", Episodes: []dandanEpisode{ep(462574, "【renren】 正片")}},
		{AnimeID: 47379, AnimeTitle: "神话的森林(2009)【纪录片】from renren", Episodes: []dandanEpisode{ep(462152, "【renren】 第01集")}},
		{AnimeID: 15267, AnimeTitle: "时尚大帝(2007)【纪录片】from renren", Episodes: []dandanEpisode{ep(464778, "【renren】 第01集")}},
	}

	// 1. 2005 电影《神话》应识别「【华语电影】」后缀与跨平台镜像，精准命中 2005 电影且不混入「时尚大帝」等模糊噪声候选
	got, reason := selectDandanplayEpisodeWithHint("神话", 1, candidates, sniffQueryHint{
		Year:          2005,
		Category:      "爱情片",
		TotalEpisodes: 1,
	})
	if reason != "" || got.AnimeID != 6824769 || got.EpisodeID != 462407 {
		t.Fatalf("expected 2005 movie 神话, got %+v reason=%q", got, reason)
	}
	if len(got.Fallbacks) != 2 {
		t.Fatalf("expected 2 cross-platform mirror fallbacks, got %+v", got.Fallbacks)
	}
	if len(got.CandidateList) != 4 {
		t.Fatalf("expected only 4 exact 神话(2005) candidates without unrelated noise, got %+v", got.CandidateList)
	}
	// 手动切换源时同样不得混入「时尚大帝」「要听神明的话」「神话的森林」等无关候选
	manualGot, manualReason := selectDandanplayCandidateByChoice("神话", candidates, 1, 8627489, "神话(2005)【华语电影】from iqiyi")
	if manualReason != "" || manualGot.AnimeID != 8627489 {
		t.Fatalf("manual choice failed: %+v reason=%q", manualGot, manualReason)
	}
	for _, c := range manualGot.CandidateList {
		if c.AnimeID == 19870 || c.AnimeID == 47379 || c.AnimeID == 15267 {
			t.Fatalf("manual candidate list should exclude unrelated noise %+v", c)
		}
	}

	// 2. 即使搜索结果中只有 50 集电视剧，单集电影也不得自动错配为电视剧弹幕
	noMovie, reason := selectDandanplayEpisodeWithHint("神话", 1, candidates[:1], sniffQueryHint{
		Year:          2005,
		Category:      "爱情片",
		TotalEpisodes: 1,
	})
	if noMovie.EpisodeID != 0 || !strings.Contains(reason, "没有匹配到") {
		t.Fatalf("single-episode movie must not auto-match 50-ep TV series, got %+v reason=%q", noMovie, reason)
	}

	// 3. 即使搜索结果中只有单集电影，多集电视剧也不得自动错配为电影弹幕
	noTV, reason := selectDandanplayEpisodeWithHint("神话", 1, candidates[1:], sniffQueryHint{
		Year:          2010,
		Category:      "国产剧",
		TotalEpisodes: 50,
	})
	if noTV.EpisodeID != 0 || !strings.Contains(reason, "没有匹配到") {
		t.Fatalf("50-ep TV series must not auto-match 1-ep movie, got %+v reason=%q", noTV, reason)
	}

	// 4. 连载电视剧刚更第 1 集（或上游仅收录第 1 集）不应因集数差异被误杀
	ongoingEp1, reason := selectDandanplayEpisodeWithHint("神话", 1, candidates[:1], sniffQueryHint{
		Year:          2010,
		Category:      "国产剧",
		TotalEpisodes: 1,
	})
	if reason != "" || ongoingEp1.AnimeID != 511 {
		t.Fatalf("ongoing TV series with 1 local episode should still match TV candidate, got %+v reason=%q", ongoingEp1, reason)
	}
	upstreamEp1Only := []dandanAnime{
		{AnimeID: 512, AnimeTitle: "新播热剧(2026)【电视剧】from qq", Episodes: []dandanEpisode{ep(51201, "第1集")}},
	}
	gotUpstreamEp1, reason := selectDandanplayEpisodeWithHint("新播热剧", 1, upstreamEp1Only, sniffQueryHint{
		Year:          2026,
		Category:      "国产剧",
		TotalEpisodes: 8,
	})
	if reason != "" || gotUpstreamEp1.AnimeID != 512 {
		t.Fatalf("TV candidate with only 1 upstream episode should not be rejected, got %+v reason=%q", gotUpstreamEp1, reason)
	}

	// 5. 站点分类「剧场版」应归类为电影而非电视剧，能正常命中电影弹幕源
	theaterGot, reason := selectDandanplayEpisodeWithHint("神话", 1, candidates, sniffQueryHint{
		Year:          2005,
		Category:      "剧场版",
		TotalEpisodes: 1,
	})
	if reason != "" || theaterGot.AnimeID != 6824769 {
		t.Fatalf("剧场版 category should match movie candidate, got %+v reason=%q", theaterGot, reason)
	}

	// 6. 「动画电影」与「电影」应归一化为同大类，跨平台镜像不误判歧义
	animMovieMirrors := []dandanAnime{
		{AnimeID: 701, AnimeTitle: "哪吒之魔童降世(2019)【动画电影】from tencent", Episodes: []dandanEpisode{ep(70101, "正片")}},
		{AnimeID: 702, AnimeTitle: "哪吒之魔童降世(2019)【电影】from 360", Episodes: []dandanEpisode{ep(70201, "正片")}},
	}
	gotAnimMovie, reason := selectDandanplayEpisode("哪吒之魔童降世", 1, animMovieMirrors)
	if reason != "" || gotAnimMovie.AnimeID != 701 {
		t.Fatalf("动画电影 and 电影 mirrors should merge, got %+v reason=%q", gotAnimMovie, reason)
	}

	// 7. 品类剥离边界：PLAYLET 正常剥离，(大电影)/(Short) 等片名副标不得误剥
	playletInfo := parseDanmakuTitle("神话御兽师(2026)【PLAYLET】from renren")
	if playletInfo.BaseNorm != "神话御兽师" || playletInfo.Year != 2026 || normalizeHintCategory(playletInfo.Category) != "电视剧" {
		t.Fatalf("unexpected playlet parse: %+v", playletInfo)
	}
	if bigMovie := parseDanmakuTitle("猫和老鼠(大电影)"); bigMovie.BaseNorm == "猫和老鼠" || bigMovie.Category != "" {
		t.Fatalf("(大电影) must not be stripped as category: %+v", bigMovie)
	}
	if shortFilm := parseDanmakuTitle("Bao (Short)"); shortFilm.BaseNorm == "bao" || shortFilm.Category != "" {
		t.Fatalf("(Short) must not be stripped as category: %+v", shortFilm)
	}

	// 8. 验证站点导航与上游常见品类标签归一化
	catCases := map[string]string{
		"华语电影":    "电影",
		"动画电影":    "电影",
		"剧场版":     "电影",
		"爱情片":     "电影",
		"动漫片":     "动漫",
		"动画片":     "动漫",
		"综艺片":     "综艺",
		"纪录片":     "纪录片",
		"国产剧":     "电视剧",
		"PLAYLET": "电视剧",
	}
	for raw, want := range catCases {
		if gotCat := normalizeHintCategory(raw); gotCat != want {
			t.Fatalf("normalizeHintCategory(%q) = %q, want %q", raw, gotCat, want)
		}
	}
}
