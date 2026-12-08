package banner

import (
	"context"
	"testing"

	"server/internal/film/snapshot"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/sourcecatalog"
)

func TestSearchBannerFilmOptions_MemoryAndFallbackPaths(t *testing.T) {
	gdb := setupBannerSvcDB(t)
	if err := sourcecatalog.RefreshCollectSourceCatalog(); err != nil {
		t.Fatalf("refresh source catalog: %v", err)
	}
	t.Cleanup(func() {
		snapshot.ClearActiveFilmReadModel()
	})

	films := []model.FilmIndex{
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 101, FirstSourceId: "src1"},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 1, Cid: 11, CName: "电影"},
			FilmIndexContent:  model.FilmIndexContent{Name: "甲片", Hits: 100, Score: 8.1, Year: 2023, UpdateStamp: 200, Actor: "张三"},
		},
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 102, FirstSourceId: "src1"},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 1, Cid: 11, CName: "电影"},
			FilmIndexContent:  model.FilmIndexContent{Name: "乙片", Hits: 300, Score: 9.2, Year: 2025, UpdateStamp: 100, Director: "李四"},
		},
		{
			FilmIndexIdentity: model.FilmIndexIdentity{Mid: 103, FirstSourceId: "src1"},
			FilmIndexCategory: model.FilmIndexCategory{Pid: 1, Cid: 11, CName: "电影"},
			FilmIndexContent:  model.FilmIndexContent{Name: "丙片", Hits: 200, Score: 7.5, Year: 2024, UpdateStamp: 300},
		},
	}
	for _, f := range films {
		if err := gdb.Create(&f).Error; err != nil {
			t.Fatalf("seed film %d: %v", f.Mid, err)
		}
		if err := gdb.Create(&model.FilmSourcePlaylist{
			Mid: f.Mid, SourceId: "src1", LineKind: model.LineKindPlay, GroupIndex: 0, GroupName: "线路",
		}).Error; err != nil {
			t.Fatalf("seed line %d: %v", f.Mid, err)
		}
	}

	// 1. SQL 游标流式回退路径（未加载内存索引时）
	snapshot.ClearActiveFilmReadModel()
	p1 := &dto.Page{Current: 1, PageSize: 2}
	list1, paging1, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src1", "", 0, p1)
	if err != nil {
		t.Fatalf("sql stream page 1: %v", err)
	}
	if paging1.Mode != "stream" || !paging1.HasMore || paging1.NextCursor != 102 || p1.Total != 0 || len(list1) != 2 || list1[0].Mid != 103 || list1[1].Mid != 102 {
		t.Fatalf("sql stream page 1 mismatch: page=%+v paging=%+v list=%+v", p1, paging1, list1)
	}
	p2 := &dto.Page{Current: 2, PageSize: 2}
	list2, paging2, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src1", "", paging1.NextCursor, p2)
	if err != nil {
		t.Fatalf("sql stream page 2: %v", err)
	}
	if paging2.Mode != "stream" || paging2.HasMore || paging2.NextCursor != 0 || len(list2) != 1 || list2[0].Mid != 101 {
		t.Fatalf("sql stream page 2 mismatch: paging=%+v list=%+v", paging2, list2)
	}

	// 关键词跨字段（导演）检索走 SQL 流式回退
	kwPage := &dto.Page{Current: 1, PageSize: 10}
	kwList, kwPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src1", "李四", 0, kwPage)
	if err != nil {
		t.Fatalf("keyword search: %v", err)
	}
	if kwPaging.Mode != "stream" || kwPaging.HasMore || len(kwList) != 1 || kwList[0].Mid != 102 {
		t.Fatalf("keyword mismatch: paging=%+v list=%+v", kwPaging, kwList)
	}

	// 2. 加载主站内存索引后走内存流式游标检索
	if err := snapshot.LoadActiveFilmReadModel(snapshot.LiveReadVersion); err != nil {
		t.Fatalf("load read model: %v", err)
	}

	m1P := &dto.Page{Current: 1, PageSize: 2}
	m1, m1Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src1", "", 0, m1P)
	if err != nil {
		t.Fatalf("memory stream page 1: %v", err)
	}
	if m1Paging.Mode != "stream" || !m1Paging.HasMore || m1Paging.NextCursor != 102 || len(m1) != 2 || m1[0].Mid != 103 || m1[1].Mid != 102 {
		t.Fatalf("memory stream page 1 mismatch: paging=%+v list=%+v", m1Paging, m1)
	}

	m2P := &dto.Page{Current: 2, PageSize: 2}
	m2, m2Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src1", "", m1Paging.NextCursor, m2P)
	if err != nil {
		t.Fatalf("memory stream page 2: %v", err)
	}
	if m2Paging.Mode != "stream" || m2Paging.HasMore || len(m2) != 1 || m2[0].Mid != 101 {
		t.Fatalf("memory stream page 2 mismatch: paging=%+v list=%+v", m2Paging, m2)
	}

	// 单字符内存检索流式分页
	k1P := &dto.Page{Current: 1, PageSize: 2}
	k1, k1Paging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src1", "片", 0, k1P)
	if err != nil {
		t.Fatalf("memory 1-char stream: %v", err)
	}
	if k1Paging.Mode != "stream" || !k1Paging.HasMore || k1Paging.NextCursor != 102 || len(k1) != 2 || k1[0].Mid != 103 || k1[1].Mid != 102 {
		t.Fatalf("memory 1-char stream mismatch: paging=%+v list=%+v", k1Paging, k1)
	}

	// 边界游标 cursor=1 返回空流
	endP := &dto.Page{Current: 1, PageSize: 10}
	gotEnd, endPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src1", "", 1, endP)
	if err != nil {
		t.Fatalf("cursor tail: %v", err)
	}
	if endPaging.Mode != "stream" || endPaging.HasMore || len(gotEnd) != 0 {
		t.Fatalf("cursor tail mismatch: paging=%+v got=%+v", endPaging, gotEnd)
	}

	// 单 ASCII 字符检索不退化为前缀匹配，新入库片名末尾带 "A" 也必须立即可搜
	if err := gdb.Create(&model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{Mid: 104, FirstSourceId: "src1"},
		FilmIndexCategory: model.FilmIndexCategory{Pid: 1, Cid: 11, CName: "电影"},
		FilmIndexContent:  model.FilmIndexContent{Name: "阿凡达A", Hits: 10, Score: 8.0, Year: 2025, UpdateStamp: 400},
	}).Error; err != nil {
		t.Fatalf("seed mid 104: %v", err)
	}
	if err := gdb.Create(&model.FilmSourcePlaylist{
		Mid: 104, SourceId: "src1", LineKind: model.LineKindPlay, GroupIndex: 0, GroupName: "线路",
	}).Error; err != nil {
		t.Fatalf("seed line 104: %v", err)
	}
	if _, _, err := snapshot.UpsertActiveSnapshotsByMids(104); err != nil {
		t.Fatalf("upsert mid 104: %v", err)
	}
	asciiP := &dto.Page{Current: 1, PageSize: 10}
	asciiList, asciiPaging, err := SearchBannerFilmOptionsWithCursor(context.Background(), "src1", "a", 0, asciiP)
	if err != nil || len(asciiList) != 1 || asciiList[0].Mid != 104 || asciiPaging.HasMore {
		t.Fatalf("expected single ASCII infix/suffix match mid=104, got err=%v list=%+v paging=%+v", err, asciiList, asciiPaging)
	}
}
