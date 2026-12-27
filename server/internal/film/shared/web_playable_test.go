package shared

import (
	"testing"

	"server/internal/model"
)

func TestMarkWebPlayableFlags(t *testing.T) {
	lines := []model.PlayLinkVo{
		{
			Id:       "src-ff#0",
			SourceId: "src-ff",
			Name:     "U酷(UKU)-ukyun",
			LinkList: []model.MovieUrlInfo{{Episode: "第31集", Link: "https://ukzy.example/share/abc"}},
		},
		{
			Id:       "src-ff#1",
			SourceId: "src-ff",
			Name:     "U酷(UKU)-ukm3u8",
			LinkList: []model.MovieUrlInfo{{Episode: "第31集", Link: "https://ukzy.example/31.m3u8"}},
		},
		{
			Id:       "src-blocked#0",
			SourceId: "src-blocked",
			Name:     "屏蔽站",
			LinkList: []model.MovieUrlInfo{{Episode: "第1集", Link: "https://blocked.example/1.m3u8"}},
		},
	}

	MarkWebPlayableFlags(lines, "src-ff", model.TVBoxConfig{
		FilterSources:    true,
		AllowedSourceIDs: []string{"src-ff"},
	})

	if lines[0].WebPlayable == nil || *lines[0].WebPlayable {
		t.Fatalf("share link should be marked webPlayable=false, got %v", lines[0].WebPlayable)
	}
	if lines[1].WebPlayable == nil || !*lines[1].WebPlayable {
		t.Fatalf("m3u8 link on primary should be marked webPlayable=true, got %v", lines[1].WebPlayable)
	}
	if lines[2].WebPlayable == nil || *lines[2].WebPlayable {
		t.Fatalf("filtered-out source should be marked webPlayable=false, got %v", lines[2].WebPlayable)
	}
}
