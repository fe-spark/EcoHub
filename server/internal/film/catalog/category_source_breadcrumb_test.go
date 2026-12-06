package catalog

import (
	"testing"

	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/taxonomy"
)

func TestResolvePublicBreadcrumb_AppliesRootAndSubRules(t *testing.T) {
	origRdb := db.Rdb
	db.Rdb = nil
	prev := taxonomy.CurrentMappingSnapshotForTest()
	t.Cleanup(func() {
		db.Rdb = origRdb
		taxonomy.StoreMappingSnapshotForTest(prev)
	})

	gdb := setupCategoryActiveTreeTestDB(t)
	if err := gdb.AutoMigrate(&model.SourceCategory{}, &model.MappingRule{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := gdb.Create(&[]model.Category{
		{Id: 10, Pid: 0, Name: "电影", Show: true, Sort: 1, StableKey: "src1:1"},
		{Id: 11, Pid: 10, Name: "动作片", Show: true, Sort: 1, StableKey: "src1:101"},
		{Id: 12, Pid: 10, Name: "喜剧片", Show: false, Sort: 2, StableKey: "src1:102"},
		{Id: 20, Pid: 0, Name: "福利视频", Show: true, Sort: 2, StableKey: "src1:5"},
		{Id: 30, Pid: 0, Name: "短剧", Show: true, Sort: 3, StableKey: "src1:6"},
	}).Error; err != nil {
		t.Fatalf("create categories: %v", err)
	}
	if err := gdb.Model(&model.Category{}).Where("id = ?", 12).Update("show", false).Error; err != nil {
		t.Fatalf("hide child: %v", err)
	}
	if err := gdb.Create(&[]model.CategoryMapping{
		{SourceId: "src1", SourceTypeId: 1, CategoryId: 10},
		{SourceId: "src1", SourceTypeId: 101, CategoryId: 11},
		{SourceId: "src1", SourceTypeId: 102, CategoryId: 12},
		{SourceId: "src1", SourceTypeId: 5, CategoryId: 20},
		{SourceId: "src1", SourceTypeId: 6, CategoryId: 30},
		{SourceId: "src2", SourceTypeId: 99, CategoryId: 11},
	}).Error; err != nil {
		t.Fatalf("create mappings: %v", err)
	}
	if err := gdb.Create(&[]model.SourceCategory{
		{SourceId: "src1", SourceTypeId: 1, ParentSourceTypeId: 0, RawName: "电影", Sort: 1, Depth: 0},
		{SourceId: "src1", SourceTypeId: 101, ParentSourceTypeId: 1, RawName: "动作片", Sort: 1, Depth: 1},
		{SourceId: "src1", SourceTypeId: 102, ParentSourceTypeId: 1, RawName: "喜剧片", Sort: 2, Depth: 1},
		{SourceId: "src1", SourceTypeId: 5, ParentSourceTypeId: 0, RawName: "福利视频", Sort: 2, Depth: 0},
		{SourceId: "src1", SourceTypeId: 6, ParentSourceTypeId: 0, RawName: "短剧", Sort: 3, Depth: 0},
	}).Error; err != nil {
		t.Fatalf("create source categories: %v", err)
	}
	if err := gdb.Create(&[]model.MappingRule{
		{SourceId: "src1", Group: "CategoryRoot", Raw: "福利视频", Target: "男人帮", MatchType: "exact"},
		{SourceId: "src1", Group: "CategorySub", Raw: "动作片", Target: "超燃动作", MatchType: "exact"},
	}).Error; err != nil {
		t.Fatalf("create rules: %v", err)
	}
	taxonomy.ReloadMappingRules()

	// 先触发合成根分类写库
	EnsureSyntheticRootGroupsForSource("src1")
	InvalidatePublicSourceCache("src1")

	tree, err := GetActiveCategoryTree("src1")
	if err != nil {
		t.Fatal(err)
	}
	var mergedRootID int64
	for _, node := range tree.Children {
		if node != nil && node.Name == "男人帮" {
			mergedRootID = node.Id
			break
		}
	}
	if mergedRootID < SyntheticRootTypeOffset {
		t.Fatalf("expected synthetic root id >= %d, got %d", SyntheticRootTypeOffset, mergedRootID)
	}

	// 1. 一级改名合成组：rawPid=5 应解析到合成一级“男人帮”，原类“福利视频”作为二级
	merged := ResolvePublicBreadcrumb("src1", "src1", 5, 5, 20, 20, "福利视频")
	if merged.RootID != mergedRootID || merged.RootName != "男人帮" || merged.SubID != 5 || merged.SubName != "福利视频" {
		t.Fatalf("merged breadcrumb mismatch: %+v", merged)
	}

	// 2. 二级改名：rawCid=101 原始名“动作片”应展示规则后的“超燃动作”
	subRenamed := ResolvePublicBreadcrumb("src1", "src1", 1, 101, 10, 11, "动作片")
	if subRenamed.RootID != 1 || subRenamed.RootName != "电影" || subRenamed.SubID != 101 || subRenamed.SubName != "超燃动作" {
		t.Fatalf("sub renamed breadcrumb mismatch: %+v", subRenamed)
	}

	// 3. 隐藏二级：仅返回可见一级，不展示隐藏二级
	hiddenChild := ResolvePublicBreadcrumb("src1", "src1", 1, 102, 10, 12, "喜剧片")
	if hiddenChild.RootID != 1 || hiddenChild.RootName != "电影" || hiddenChild.SubID != 0 || hiddenChild.SubName != "" {
		t.Fatalf("hidden child breadcrumb mismatch: %+v", hiddenChild)
	}

	// 4. 跨站聚合影片：次站使用异名 "动作专区"，仅靠 CategoryMapping 反查主站节点并套用规则
	cross := ResolvePublicBreadcrumb("src1", "src2", 88, 99, 0, 0, "动作专区")
	if cross.RootID != 1 || cross.RootName != "电影" || cross.SubID != 101 || cross.SubName != "超燃动作" {
		t.Fatalf("cross source breadcrumb mismatch: %+v", cross)
	}

	// 5. 未映射的跨站根分类影片：按名称兜底匹配主站无子类的一级大类
	unmappedRoot := ResolvePublicBreadcrumb("src1", "src2", 77, 78, 0, 0, "短剧")
	if unmappedRoot.RootID != 6 || unmappedRoot.RootName != "短剧" || unmappedRoot.SubID != 0 || unmappedRoot.SubName != "" {
		t.Fatalf("unmapped root breadcrumb mismatch: %+v", unmappedRoot)
	}
}
