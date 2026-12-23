package enrich

import (
	"testing"

	"server/internal/analytics/types"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/taxonomy"
	"server/internal/testutil"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func sampleActiveCategoryTree() model.CategoryTree {
	return model.CategoryTree{
		Id:   0,
		Pid:  -1,
		Name: "root",
		Show: true,
		Children: []*model.CategoryTree{
			{
				Id:        10,
				Pid:       0,
				Name:      "短剧",
				Show:      true,
				MemberIds: []int64{10, 910},
				Children: []*model.CategoryTree{
					{
						Id:        101,
						Pid:       10,
						Name:      "现代都市",
						Show:      true,
						MemberIds: []int64{101, 9101},
					},
					{
						Id:   103,
						Pid:  10,
						Name: "其他",
						Show: true,
					},
					{
						Id:   102,
						Pid:  10,
						Name: "隐藏子类",
						Show: false,
					},
				},
			},
			{
				Id:   20,
				Pid:  0,
				Name: "综艺",
				Show: true,
				Children: []*model.CategoryTree{
					{
						Id:   201,
						Pid:  20,
						Name: "其他",
						Show: true,
					},
				},
			},
			{
				Id:   100000001,
				Pid:  0,
				Name: "18+",
				Show: true,
				Children: []*model.CategoryTree{
					{
						Id:   401,
						Pid:  100000001,
						Name: "海外抖音",
						Show: true,
					},
				},
			},
			{
				Id:   30,
				Pid:  0,
				Name: "隐藏大类",
				Show: false,
				Children: []*model.CategoryTree{
					{
						Id:   301,
						Pid:  30,
						Name: "隐藏大类下的子类",
						Show: true,
					},
				},
			},
		},
	}
}

func TestBuildCategoryNavIndex(t *testing.T) {
	idx := BuildCategoryNavIndex(sampleActiveCategoryTree())

	// 一级可见大类 -> /category?pid=10
	got, ok := idx.LookupByID(10)
	if !ok || got.Href != "/category?pid=10" || got.Name != "短剧" || got.RootName != "短剧" {
		t.Fatalf("一级大类映射异常: ok=%v got=%+v", ok, got)
	}

	// 一级大类合并成员 ID -> 归一化到展示节点
	got, ok = idx.LookupByID(910)
	if !ok || got.ID != 10 || got.Href != "/category?pid=10" || got.RootName != "短剧" {
		t.Fatalf("一级合并成员映射异常: ok=%v got=%+v", ok, got)
	}

	// 二级可见子分类 -> /category/filter?pid=10&category=101
	got, ok = idx.LookupByID(101)
	if !ok || got.Href != "/category/filter?pid=10&category=101" || got.Name != "现代都市" || got.RootName != "短剧" {
		t.Fatalf("二级子分类映射异常: ok=%v got=%+v", ok, got)
	}

	// 二级子分类合并成员 ID
	got, ok = idx.LookupByID(9101)
	if !ok || got.ID != 101 || got.Href != "/category/filter?pid=10&category=101" {
		t.Fatalf("二级合并成员映射异常: ok=%v got=%+v", ok, got)
	}

	// 按名称命中二级子分类
	got, ok = idx.LookupByName("现代都市")
	if !ok || got.Href != "/category/filter?pid=10&category=101" {
		t.Fatalf("按名称查找二级子分类异常: ok=%v got=%+v", ok, got)
	}

	// 已隐藏子类或隐藏大类及其下子类不应生成跳转链接
	if _, ok := idx.LookupByID(102); ok {
		t.Fatalf("隐藏子类不应命中导航索引")
	}
	if _, ok := idx.LookupByID(30); ok {
		t.Fatalf("隐藏大类不应命中导航索引")
	}
	if _, ok := idx.LookupByID(301); ok {
		t.Fatalf("隐藏大类下的子类不应命中导航索引")
	}
}

func TestTakeClassifyTopsAndEnrichLogHref(t *testing.T) {
	dsn := testutil.MemDSN(t)
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.Category{}, &model.MappingRule{}, &model.CategoryMapping{}, &model.SourceCategory{}); err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.MappingRule{
		SourceId:  "src_primary",
		Group:     "CategorySub",
		Raw:       "内地剧",
		Target:    "现代都市",
		MatchType: "exact",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.MappingRule{
		SourceId:  "src_primary",
		Group:     "CategoryRoot",
		Raw:       "网红主播|福利视频|海外抖音",
		Target:    "18+",
		MatchType: "regex",
	}).Error; err != nil {
		t.Fatal(err)
	}

	prevDB := db.Mdb
	db.Mdb = gdb
	prevSnap := taxonomy.CurrentMappingSnapshotForTest()
	if err := taxonomy.ReloadMappingRules(); err != nil {
		t.Fatalf("ReloadMappingRules 失败: %v", err)
	}

	origLoader := loadActiveCategoryTree
	origPrimaryLoader := loadPrimarySourceID
	treeLoadCount := 0
	loadActiveCategoryTree = func() (model.CategoryTree, error) {
		treeLoadCount++
		return sampleActiveCategoryTree(), nil
	}
	loadPrimarySourceID = func() string {
		return "src_primary"
	}
	t.Cleanup(func() {
		loadActiveCategoryTree = origLoader
		loadPrimarySourceID = origPrimaryLoader
		taxonomy.StoreMappingSnapshotForTest(prevSnap)
		db.Mdb = prevDB
		ResetCachesForTest()
	})
	ResetCachesForTest()

	events, err := EnrichLogEvents([]types.Event{
		{Action: types.ActionClassify, Resource: "101"},
		{Action: types.ActionClassify, Resource: "20"},
		{Action: types.ActionClassify, Resource: "内地剧"},
		{Action: types.ActionClassify, Resource: "99999", ResourceCat: "已下架分类"},
	})
	if err != nil {
		t.Fatalf("EnrichLogEvents 失败: %v", err)
	}
	if events[0].ResourceHref != "/category/filter?pid=10&category=101" || events[0].ResourceCat != "现代都市" || events[0].ResourceRootCat != "短剧" || events[0].ResourceTitle != "现代都市" {
		t.Fatalf("流水二级分类补全异常: %+v", events[0])
	}
	if events[1].ResourceHref != "/category?pid=20" || events[1].ResourceCat != "综艺" || events[1].ResourceRootCat != "综艺" || events[1].ResourceTitle != "综艺" {
		t.Fatalf("流水一级分类补全异常: %+v", events[1])
	}
	if events[2].ResourceHref != "/category/filter?pid=10&category=101" || events[2].ResourceCat != "现代都市" || events[2].ResourceRootCat != "短剧" || events[2].ResourceTitle != "现代都市" {
		t.Fatalf("流水规则归并分类补全异常: %+v", events[2])
	}
	if events[3].ResourceHref != "" {
		t.Fatalf("无效流水分类不应生成链接: %+v", events[3])
	}

	playEvents, err := EnrichLogEvents([]types.Event{
		{Action: types.ActionPlay, Resource: "501", ResourceTitle: "热播测试剧", ResourceCat: "内地剧"},
		{Action: types.ActionPlay, Resource: "502", ResourceTitle: "海外视频", ResourceCat: "海外抖音"},
		{Action: types.ActionPlay, Resource: "503", ResourceTitle: "主播视频", ResourceCat: "网红主播"},
		{Action: types.ActionPlay, Resource: "504", ResourceTitle: "跨大类同名子类", ResourceCat: "其他", ResourceRootCat: "综艺"},
	})
	if err != nil || len(playEvents) != 4 {
		t.Fatalf("点播元数据富化失败: len=%d err=%v", len(playEvents), err)
	}
	if playEvents[0].ResourceCat != "现代都市" || playEvents[0].ResourceRootCat != "短剧" {
		t.Fatalf("二级规则规整后应保留子类并补齐一级大类，实际=%+v", playEvents[0])
	}
	if playEvents[1].ResourceCat != "海外抖音" || playEvents[1].ResourceRootCat != "18+" {
		t.Fatalf("一级规则聚合后应保留子类 海外抖音 且一级大类为 18+，实际=%+v", playEvents[1])
	}
	if playEvents[2].ResourceRootCat != "18+" {
		t.Fatalf("不在可见分类树但命中一级正则规则的分类应解析一级大类为 18+，实际=%+v", playEvents[2])
	}
	if playEvents[3].ResourceCat != "其他" || playEvents[3].ResourceRootCat != "综艺" {
		t.Fatalf("已精确上报的一级大类不得被同名子类反查覆盖，实际=%+v", playEvents[3])
	}
	if treeLoadCount != 1 {
		t.Fatalf("expected LoadCategoryNavIndex cached within 30s without Redis, loaded %d times", treeLoadCount)
	}
}
