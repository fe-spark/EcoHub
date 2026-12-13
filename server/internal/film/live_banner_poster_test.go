package film

import (
	"context"
	"testing"

	filmshared "server/internal/film/shared"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/testutil"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 轮播影片自身已 TMDB 刮削时，应展示本片的刮削图，而不是被海报源未刮削的原图覆盖。
func TestLiveBannerSnapshotsByMIDs_KeepsOwnScrapedPictures(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(testutil.MemDSN(t)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.FilmSource{}, &model.FilmIndex{}, &model.MovieMatchKey{}); err != nil {
		t.Fatal(err)
	}
	prev := db.Mdb
	db.Mdb = gdb
	t.Cleanup(func() { db.Mdb = prev })

	gdb.Create(&model.FilmSource{Id: "main", Name: "主站", Uri: "http://a", State: true, Sort: 0})
	gdb.Create(&model.FilmSource{Id: "poster", Name: "海报站", Uri: "http://b", State: true, Sort: 1, IsPosterSource: true})
	seed := func(mid int64, sourceID string, dbID int64, name string, content model.FilmIndexContent) {
		content.Name = name
		gdb.Create(&model.FilmIndex{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: mid, FirstSourceId: sourceID, DbId: dbID},
			FilmIndexContent:  content,
			FilmIndexCategory: model.FilmIndexCategory{Pid: 1},
		})
		for _, key := range filmshared.BuildMovieMatchKeysWithCategory(dbID, name, 1) {
			gdb.Create(&model.MovieMatchKey{Mid: mid, MatchKey: key})
		}
	}
	// 本片已刮削：自定义图来自 TMDB。
	seed(1, "main", 88, "目击者约瑟芬", model.FilmIndexContent{
		Picture: "https://a/raw.jpg", CustomPicture: "https://tmdb/p.jpg", CustomPictureSlide: "https://tmdb/b.jpg", IsCustomPicture: true,
	})
	seed(2, "poster", 88, "目击者约瑟芬", model.FilmIndexContent{Picture: "https://b/raw.jpg"})
	// 本片未刮削：仍沿用海报源的图。
	seed(3, "main", 89, "流浪地球", model.FilmIndexContent{Picture: "https://a/own.jpg"})
	seed(4, "poster", 89, "流浪地球", model.FilmIndexContent{Picture: "https://b/poster.jpg", PictureSlide: "https://b/slide.jpg"})

	got, err := LiveBannerSnapshotsByMIDs(context.Background(), "", []int64{1, 3})
	if err != nil {
		t.Fatal(err)
	}
	if got[1].DisplayPicture() != "https://tmdb/p.jpg" || got[1].DisplayPictureSlide() != "https://tmdb/b.jpg" {
		t.Fatalf("已刮削影片应展示本片 TMDB 图, poster=%s slide=%s", got[1].DisplayPicture(), got[1].DisplayPictureSlide())
	}
	if got[3].DisplayPicture() != "https://b/poster.jpg" || got[3].DisplayPictureSlide() != "https://b/slide.jpg" {
		t.Fatalf("未刮削影片应沿用海报源图, poster=%s slide=%s", got[3].DisplayPicture(), got[3].DisplayPictureSlide())
	}
}
