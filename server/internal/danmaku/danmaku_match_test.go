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
			name:          "english title with from not corrupted",
			title:         "The Man from Earth",
			targetEpisode: 1,
			candidates: []dandanAnime{
				anime("The Man from Earth (2007)", ep(99, "正片")),
			},
			// 无集号标识的电影单条不按 1 强匹配？等等：看 parseEpisodeNumber("正片") == 0
			wantEpisodeID: 0,
			wantReasonSub: "未找到第1集",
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

func TestParseEpisodeNumber_Accuracy(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"第1集 1999往事", 1},
		{"第05话 2024特别纪念", 5},
		{"HD1080P第12话4K", 12},
		{"【qq】 庆余年第二季_05", 5},
		{"S02E08 4K", 8},
		{"EP15", 15},
		{"第1集 预告", 0},
		{"SP1", 0},
		{"OVA02", 0},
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
