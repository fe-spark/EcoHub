package film

import (
	"testing"

	"server/internal/film/shared"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/sourcecatalog"
	"server/internal/testutil"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestDisambiguateManualPlayNames(t *testing.T) {
	lines := []model.PlayLinkVo{
		{Id: "manual#0", SourceId: "manual", Name: "自定义线路", IsManual: true},
		{Id: "manual#1", SourceId: "manual", Name: "自定义线路", IsManual: true},
		{Id: "manual#2", SourceId: "manual", Name: "专属直连", IsManual: true},
		{Id: "src_a#0", SourceId: "src_a", Name: "自定义线路", IsManual: false},
	}

	disambiguateManualPlayNames(lines)

	if lines[0].Name != "自定义线路-1" {
		t.Fatalf("expected manual#0 to be 自定义线路-1, got %q", lines[0].Name)
	}
	if lines[1].Name != "自定义线路-2" {
		t.Fatalf("expected manual#1 to be 自定义线路-2, got %q", lines[1].Name)
	}
	if lines[2].Name != "专属直连" {
		t.Fatalf("expected unique manual line name unchanged, got %q", lines[2].Name)
	}
	if lines[3].Name != "自定义线路" {
		t.Fatalf("expected non-manual line name unchanged, got %q", lines[3].Name)
	}
}

func TestSortPlayListSources_NumericGroupIndex(t *testing.T) {
	lines := []model.PlayLinkVo{
		{Id: "src-a#10", SourceId: "src-a"},
		{Id: "src-b#0", SourceId: "src-b"},
		{Id: "src-a#2", SourceId: "src-a"},
		{Id: "manual#1", SourceId: "manual"},
		{Id: "src-a#0", SourceId: "src-a"},
	}
	orderMap := map[string]int{
		"src-a": 0,
		"src-b": 1,
	}

	sortPlayListSources(lines, orderMap)

	want := []string{"manual#1", "src-a#0", "src-a#2", "src-a#10", "src-b#0"}
	for i, w := range want {
		if lines[i].Id != w {
			t.Fatalf("index %d: got %s, want %s (full=%+v)", i, lines[i].Id, w, lines)
		}
	}
}

func TestLoadPlaySources_CrossImportAttributionAndDedup(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.FilmSource{}, &model.FilmIndex{}, &model.MovieMatchKey{}, &model.FilmSourcePlaylist{}); err != nil {
		t.Fatal(err)
	}
	prev := db.Mdb
	db.Mdb = gdb
	sourcecatalog.InvalidateCollectSourceCatalog()
	t.Cleanup(func() {
		db.Mdb = prev
		sourcecatalog.InvalidateCollectSourceCatalog()
	})

	for _, s := range []model.FilmSource{
		{Id: "src-ff", Name: "非凡(FF)", Uri: "http://ff.example", State: true, Sort: 0},
		{Id: "src-uku", Name: "U酷(UKU)", Uri: "http://uku.example", State: true, Sort: 1},
		{Id: "src-ly", Name: "LY", Uri: "http://ly.example", State: true, Sort: 2},
	} {
		if err := gdb.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}

	imported := model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{
			Mid:             1343549,
			FirstSourceId:   "src-ff",
			ImportSourceId:  "src-uku",
			ImportSourceMid: 2001,
			DbId:            36597131,
		},
		FilmIndexCategory: model.FilmIndexCategory{Pid: 4, CName: "动漫"},
		FilmIndexContent:  model.FilmIndexContent{Name: "沧元图"},
	}
	origin := model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 2001, FirstSourceId: "src-uku", DbId: 36597131},
		FilmIndexCategory: model.FilmIndexCategory{Pid: 4, CName: "动漫"},
		FilmIndexContent:  model.FilmIndexContent{Name: "沧元图"},
	}
	peer := model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 3001, FirstSourceId: "src-ly", DbId: 36597131},
		FilmIndexCategory: model.FilmIndexCategory{Pid: 4, CName: "动漫"},
		FilmIndexContent:  model.FilmIndexContent{Name: "沧元图"},
	}
	keys := shared.BuildMovieMatchKeysWithCategory(36597131, "沧元图", 4)
	for _, f := range []model.FilmIndex{imported, origin, peer} {
		if err := gdb.Create(&f).Error; err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			if err := gdb.Create(&model.MovieMatchKey{Mid: f.Mid, MatchKey: k}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	gdb.Create(&model.FilmSourcePlaylist{Mid: 1343549, SourceId: "src-ff", LineKind: "play", GroupIndex: 0, GroupName: "ukyun", Content: `[{"episode":"第31集","link":"https://ukzy.example/share/1"}]`})
	gdb.Create(&model.FilmSourcePlaylist{Mid: 1343549, SourceId: "src-ff", LineKind: "play", GroupIndex: 1, GroupName: "ukm3u8", Content: `[{"episode":"第31集","link":"https://ukzy.example/1.m3u8"}]`})
	gdb.Create(&model.FilmSourcePlaylist{Mid: 2001, SourceId: "src-uku", LineKind: "play", GroupIndex: 0, GroupName: "ukm3u8", Content: `[{"episode":"第31集","link":"https://ukzy.example/1.m3u8"}]`})
	gdb.Create(&model.FilmSourcePlaylist{Mid: 3001, SourceId: "src-ly", LineKind: "play", GroupIndex: 0, GroupName: "lym3u8", Content: `[{"episode":"第1集","link":"https://ly.example/1.m3u8"}]`})

	check := func(name string, got []model.PlayLinkVo) {
		t.Helper()
		if len(got) != 3 {
			t.Fatalf("%s: expected 3 lines (2 imported + 1 peer), got %+v", name, got)
		}
		if got[0].Name != "U酷(UKU)-ukyun" || got[0].RawName != "ukyun" || got[0].SourceId != "src-ff" {
			t.Fatalf("%s: unexpected line[0]=%+v", name, got[0])
		}
		if got[1].Name != "U酷(UKU)-ukm3u8" || got[1].RawName != "ukm3u8" || got[1].SourceId != "src-ff" {
			t.Fatalf("%s: unexpected line[1]=%+v", name, got[1])
		}
		if got[2].Name != "LY" || got[2].RawName != "lym3u8" || got[2].SourceId != "src-ly" {
			t.Fatalf("%s: unexpected line[2]=%+v", name, got[2])
		}
	}

	single, _, err := LoadPlayAndDownloadSourcesByMid(1343549)
	if err != nil {
		t.Fatal(err)
	}
	check("LoadPlayAndDownloadSourcesByMid", single)

	batch, _, err := BatchGetPlayPlaylistsByMids([]int64{1343549})
	if err != nil {
		t.Fatal(err)
	}
	check("BatchGetPlayPlaylistsByMids", batch[1343549])

	// 来源站停用时仍应保留真实来源站名，不应回退为主站名
	if err := gdb.Model(&model.FilmSource{}).Where("id = ?", "src-uku").Update("state", false).Error; err != nil {
		t.Fatal(err)
	}
	sourcecatalog.InvalidateCollectSourceCatalog()
	afterDisable, _, err := LoadPlayAndDownloadSourcesByMid(1343549)
	if err != nil {
		t.Fatal(err)
	}
	check("LoadPlayAndDownloadSourcesByMid(disabled origin)", afterDisable)
}

func TestPreviewPeerPlayLines(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.FilmSource{}, &model.FilmIndex{}, &model.MovieMatchKey{}, &model.FilmSourcePlaylist{}); err != nil {
		t.Fatal(err)
	}
	prev := db.Mdb
	db.Mdb = gdb
	sourcecatalog.InvalidateCollectSourceCatalog()
	t.Cleanup(func() {
		db.Mdb = prev
		sourcecatalog.InvalidateCollectSourceCatalog()
	})

	for _, s := range []model.FilmSource{
		{Id: "src-ff", Name: "非凡(FF)", Uri: "http://ff.example", State: true, Sort: 0},
		{Id: "src-uku", Name: "U酷(UKU)", Uri: "http://uku.example", State: true, Sort: 1},
		{Id: "src-ly", Name: "LY", Uri: "http://ly.example", State: true, Sort: 2},
	} {
		if err := gdb.Create(&s).Error; err != nil {
			t.Fatal(err)
		}
	}

	keys := shared.BuildMovieMatchKeysWithCategory(36597131, "沧元图", 4)
	for _, f := range []model.FilmIndex{
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 1001, FirstSourceId: "src-ff", DbId: 36597131},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 4, CName: "动漫"},
			FilmIndexContent:  model.FilmIndexContent{Name: "沧元图"},
		},
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 2001, FirstSourceId: "src-uku", DbId: 36597131},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 4, CName: "动漫"},
			FilmIndexContent:  model.FilmIndexContent{Name: "沧元图"},
		},
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 3001, FirstSourceId: "src-ly", DbId: 36597131},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 4, CName: "动漫"},
			FilmIndexContent:  model.FilmIndexContent{Name: "沧元图"},
		},
	} {
		if err := gdb.Create(&f).Error; err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			if err := gdb.Create(&model.MovieMatchKey{Mid: f.Mid, MatchKey: k}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	gdb.Create(&model.FilmSourcePlaylist{Mid: 1001, SourceId: "src-ff", LineKind: "play", GroupIndex: 0, GroupName: "ffm3u8", Content: `[{"episode":"第1集","link":"https://ff.example/1.m3u8"}]`})
	gdb.Create(&model.FilmSourcePlaylist{Mid: 2001, SourceId: "src-uku", LineKind: "play", GroupIndex: 0, GroupName: "ukm3u8", Content: `[{"episode":"第1集","link":"https://uku.example/1.m3u8"}]`})
	gdb.Create(&model.FilmSourcePlaylist{Mid: 3001, SourceId: "src-ly", LineKind: "play", GroupIndex: 0, GroupName: "lym3u8", Content: `[{"episode":"第1集","link":"https://ly.example/1.m3u8"}]`})

	empty, err := PreviewPeerPlayLines(PeerPlayLinesReq{SourceId: "src-ff"})
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty query should return empty slice, got %+v err=%v", empty, err)
	}

	// 新建导入预览：排除主站 src-ff 与导入来源站 src-uku，仅返回其他启用站 src-ly
	got, err := PreviewPeerPlayLines(PeerPlayLinesReq{
		SourceId:        "src-ff",
		ImportSourceId:  "src-uku",
		ImportSourceMid: 2001,
		DbId:            36597131,
		Name:            "沧元图",
		Pid:             4,
		CName:           "动漫",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SourceId != "src-ly" || got[0].Name != "LY" || got[0].RawName != "lym3u8" {
		t.Fatalf("expected only LY peer line, got %+v", got)
	}

	// 无导入来源的新建/编辑：返回除主站外的 src-uku 和 src-ly
	gotBoth, err := PreviewPeerPlayLines(PeerPlayLinesReq{
		Mid:      1001,
		SourceId: "src-ff",
		DbId:     36597131,
		Name:     "沧元图",
		Pid:      4,
		CName:    "动漫",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotBoth) != 2 || gotBoth[0].SourceId != "src-uku" || gotBoth[1].SourceId != "src-ly" {
		t.Fatalf("expected src-uku and src-ly peer lines, got %+v", gotBoth)
	}
}
