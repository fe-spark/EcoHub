package danmaku

import (
	"net/http"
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
	res := fetchSniffedDanmaku(sniffCfg(srv), "神探狄仁杰2", 1, false)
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
	kSel1 := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{AnimeID: 1001, AnimeTitle: "神雕侠侣（1995）"})
	kSel2 := buildSniffCacheKey("https://api.example.com", "神雕侠侣", 1, danmakuSniffOptions{AnimeID: 1002, AnimeTitle: "神雕侠侣（2006）"})
	if kAuto == kHint || kAuto == kSel1 || kSel1 == kSel2 || kHint == kSel2 {
		t.Fatalf("cache keys collided: auto=%q hint=%q sel1=%q sel2=%q", kAuto, kHint, kSel1, kSel2)
	}
}
