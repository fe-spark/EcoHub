package collectctl

import (
	"context"
	"strings"
	"testing"

	"server/internal/collect/progress"
	"server/internal/model"
	"server/internal/sourcecatalog"
)

func TestProcessAsyncDeleteSource_PartialFailureBroadcastsCount(t *testing.T) {
	gdb := setupCascadeCleanTestDB(t)
	if err := gdb.Create(&model.FilmSource{Id: "src_keep_primary", Name: "保留站", Uri: "http://keep.example/api", State: true, Sort: 0}).Error; err != nil {
		t.Fatal(err)
	}
	target := model.FilmSource{Id: "src_partial_fail", Name: "半途失败站", Uri: "http://partial.example/api", State: false, Sort: 1}
	if err := gdb.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	if err := sourcecatalog.RefreshCollectSourceCatalog(); err != nil {
		t.Fatal(err)
	}

	// 插入 205 部归属影片：第 1 批（200 部）先提交，第 2 批触碰 mid=205 触发 SQLite 报错回滚。
	films := make([]model.FilmIndex, 0, 205)
	for mid := int64(1); mid <= 205; mid++ {
		films = append(films, model.FilmIndex{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: mid, FirstSourceId: target.Id},
			FilmIndexContent:  model.FilmIndexContent{Name: "测试影片"},
		})
	}
	if err := gdb.CreateInBatches(&films, 100).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`CREATE TRIGGER trg_fail_mid_205 BEFORE DELETE ON film_index WHEN OLD.mid = 205 BEGIN SELECT RAISE(ABORT, 'disk full'); END`).Error; err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	evCh := progress.SubscribeSourceDelete(ctx)

	processAsyncDeleteSource(deleteSourceJob{id: target.Id, token: 9901})

	var failedEvt *progress.SourceDeleteEvent
	for len(evCh) > 0 {
		evt := <-evCh
		if evt.SourceID == target.Id && evt.Status == "failed" {
			copied := evt
			failedEvt = &copied
		}
	}
	if failedEvt == nil {
		t.Fatal("expected failed SourceDeleteEvent")
	}
	if failedEvt.DeletedFilms != 200 {
		t.Fatalf("failed event DeletedFilms = %d, want 200", failedEvt.DeletedFilms)
	}
	if !strings.Contains(failedEvt.Message, "已清理 200 部归属影片") {
		t.Fatalf("unexpected failed message: %q", failedEvt.Message)
	}

	var leftFilms, leftSrc int64
	gdb.Unscoped().Model(&model.FilmIndex{}).Where("first_source_id = ?", target.Id).Count(&leftFilms)
	gdb.Model(&model.FilmSource{}).Where("id = ?", target.Id).Count(&leftSrc)
	if leftFilms != 5 || leftSrc != 1 {
		t.Fatalf("leftFilms=%d leftSrc=%d, want 5 and 1", leftFilms, leftSrc)
	}

	// 清除阻断触发器后再次执行删站，剩余 5 部与站点配置应顺利完成删除。
	if err := gdb.Exec(`DROP TRIGGER trg_fail_mid_205`).Error; err != nil {
		t.Fatal(err)
	}
	processAsyncDeleteSource(deleteSourceJob{id: target.Id, token: 9902})

	gdb.Unscoped().Model(&model.FilmIndex{}).Where("first_source_id = ?", target.Id).Count(&leftFilms)
	gdb.Model(&model.FilmSource{}).Where("id = ?", target.Id).Count(&leftSrc)
	if leftFilms != 0 || leftSrc != 0 {
		t.Fatalf("after retry leftFilms=%d leftSrc=%d, want 0 and 0", leftFilms, leftSrc)
	}
}
