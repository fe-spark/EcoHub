package enrich

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"server/internal/analytics/types"
	"server/internal/sourcecatalog"
	"server/internal/taxonomy"
)

func resolveCategoryNameWithPrimaryRulesMemoryOnly(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if id, found := lookupActiveNavIDByNameMemoryOnly(trimmed); found {
		return strconv.FormatInt(id, 10)
	}
	if primary := sourcecatalog.CurrentPrimarySourceMemoryOnly(); primary != nil {
		sourceID := strings.TrimSpace(primary.Id)
		if sourceID != "" {
			if normSub := strings.TrimSpace(taxonomy.NormalizeSubCategoryName(sourceID, trimmed)); normSub != "" && normSub != trimmed {
				if id, found := lookupActiveNavIDByNameMemoryOnly(normSub); found {
					return strconv.FormatInt(id, 10)
				}
				if id, found := ResolveCategoryIDByNameMemoryOnly(normSub); found {
					return strconv.FormatInt(id, 10)
				}
			}
			if normRoot := strings.TrimSpace(taxonomy.NormalizeRootCategoryName(sourceID, trimmed)); normRoot != "" && normRoot != trimmed {
				if id, found := lookupActiveNavIDByNameMemoryOnly(normRoot); found {
					return strconv.FormatInt(id, 10)
				}
				if id, found := ResolveCategoryIDByNameMemoryOnly(normRoot); found {
					return strconv.FormatInt(id, 10)
				}
			}
		}
	}
	if catID, found := ResolveCategoryIDByNameMemoryOnly(trimmed); found {
		return strconv.FormatInt(catID, 10)
	}
	return trimmed
}

// ResolveClassifyMemberMemoryOnly 在统计写入路径解析分类榜单成员 Key（零 SQL）
func ResolveClassifyMemberMemoryOnly(evt *types.Event) string {
	if evt == nil {
		return ""
	}
	if evt.Action == types.ActionClassify {
		res := strings.TrimSpace(evt.Resource)
		if res != "" && res != "list" && res != "config" {
			if _, ok := ParseFilmID(res); ok {
				return res
			}
			return resolveCategoryNameWithPrimaryRulesMemoryOnly(res)
		}
		if trimmedCat := strings.TrimSpace(evt.ResourceCat); trimmedCat != "" {
			return resolveCategoryNameWithPrimaryRulesMemoryOnly(trimmedCat)
		}
		return ""
	}

	if evt.Action == types.ActionPlay || evt.PlayMember != "" {
		cat := strings.TrimSpace(evt.ResourceCat)
		if cat == "" && evt.PlayMember != "" {
			if id, ok := ParseFilmID(evt.PlayMember); ok {
				if meta, found := GetFilmMetaFromMemory(id); found && meta.Category != "" {
					cat = strings.TrimSpace(meta.Category)
				}
			}
		}
		if cat != "" {
			return resolveCategoryNameWithPrimaryRulesMemoryOnly(cat)
		}
	}
	return ""
}

// SnapshotEvent 在写入 Redis 前尝试使用内存缓存固化影片/分类元数据快照（零 SQL）
func SnapshotEvent(evt *types.Event) {
	if evt == nil {
		return
	}
	evt.ResourcePoster = SanitizePosterURL(evt.ResourcePoster)
	res := ExtractSingleResourceToken(evt.Resource)

	if IsPlayEvent(evt) {
		id, ok := ParseFilmID(res)
		if !ok {
			return
		}
		if evt.ResourceTitle != "" && !strings.HasPrefix(evt.ResourceTitle, "影片 #") &&
			evt.ResourceCat != "" && evt.ResourcePoster != "" {
			return
		}
		m, found := GetFilmMetaFromMemory(id)
		if !found {
			return
		}
		if evt.ResourceTitle == "" || strings.HasPrefix(evt.ResourceTitle, "影片 #") {
			if !strings.HasPrefix(m.Title, "影片 #") {
				evt.ResourceTitle = m.Title
			}
		}
		if evt.ResourcePoster == "" && m.Poster != "" {
			evt.ResourcePoster = SanitizePosterURL(m.Poster)
		}
		if evt.ResourceCat == "" && m.Category != "" {
			evt.ResourceCat = m.Category
		}
		return
	}

	if evt.Action != types.ActionClassify {
		return
	}
	if evt.ResourceCat != "" && !strings.HasPrefix(evt.ResourceCat, "分类 #") {
		if evt.ResourceTitle == "" {
			evt.ResourceTitle = evt.ResourceCat
		}
		return
	}
	id, ok := ParseFilmID(res)
	if !ok {
		return
	}
	name, found := GetCategoryNameFromMemory(id)
	if !found || name == "" || strings.HasPrefix(name, "分类 #") {
		return
	}
	evt.ResourceCat = name
	if evt.ResourceTitle == "" {
		evt.ResourceTitle = name
	}
}

// TakePlayTops 补齐热播榜片名/海报/分类，按主站分类规则规范化分类标签并截断到 limit
func TakePlayTops(items []types.TopItem, limit int) ([]types.TopItem, error) {
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		if it.Title != "" && !strings.HasPrefix(it.Title, "影片 #") {
			continue
		}
		if id, ok := ParseFilmID(it.Key); ok {
			ids = append(ids, id)
		}
	}
	metaMap, err := ResolveFilmMetas(ids)
	if err != nil {
		return nil, err
	}
	navIdx := LoadCategoryNavIndex()
	valid := make([]types.TopItem, 0, len(items))
	for _, it := range items {
		id, ok := ParseFilmID(it.Key)
		if !ok {
			continue
		}
		it.Key = strconv.FormatInt(id, 10)
		if it.Title == "" || strings.HasPrefix(it.Title, "影片 #") {
			if meta, ok := metaMap[id]; ok {
				it.Title = meta.Title
				it.Category = meta.Category
				it.Poster = meta.Poster
				it.Year = meta.Year
			}
		}
		if it.Title == "" {
			continue
		}
		if it.Category != "" {
			it.Category = navIdx.NormalizeDisplayCategory(it.Category)
		}
		valid = append(valid, it)
	}
	return LimitTopItems(valid, limit), nil
}

// TakeLiveTops 补齐直播榜频道名称、分组、台标并截断到 limit
func TakeLiveTops(items []types.TopItem, limit int) []types.TopItem {
	names := make([]string, 0, len(items))
	for _, it := range items {
		key := strings.TrimSpace(it.Key)
		if key != "" && (it.Category == "" || it.Poster == "") {
			names = append(names, key)
		}
	}
	metaMap := ResolveLiveChannelMetas(names)
	valid := make([]types.TopItem, 0, len(items))
	for _, it := range items {
		key := strings.TrimSpace(it.Key)
		if key == "" {
			continue
		}
		it.Key = key
		if strings.TrimSpace(it.Title) == "" {
			it.Title = key
		}
		if meta, ok := metaMap[key]; ok {
			if it.Category == "" && meta.GroupName != "" {
				it.Category = meta.GroupName
			}
			if it.Poster == "" && meta.Logo != "" {
				it.Poster = meta.Logo
			}
		}
		it.Poster = SanitizePosterURL(it.Poster)
		it.Href = "/live"
		valid = append(valid, it)
	}
	return LimitTopItems(valid, limit)
}

// TakeClassifyTops 按当前主站可见分类树与规则归并分类榜名称、合并条目并过滤无效分类后截断到 limit
func TakeClassifyTops(items []types.TopItem, limit int) ([]types.TopItem, error) {
	navIdx := LoadCategoryNavIndex()
	missingIDs := make([]int64, 0, len(items))
	for _, it := range items {
		trimmed := strings.TrimSpace(it.Key)
		if trimmed == "" || trimmed == "list" || trimmed == "config" {
			continue
		}
		if id, ok := ParseFilmID(trimmed); ok {
			if _, hit := navIdx.LookupByID(id); hit {
				continue
			}
			if it.Category == "" || strings.HasPrefix(it.Category, "分类 #") {
				missingIDs = append(missingIDs, id)
			}
		}
	}
	catMap, err := ResolveCategoryNames(missingIDs)
	if err != nil {
		return nil, err
	}

	valid := make([]types.TopItem, 0, len(items))
	for _, it := range items {
		trimmed := strings.TrimSpace(it.Key)
		if trimmed == "" || trimmed == "list" || trimmed == "config" {
			continue
		}
		if id, ok := ParseFilmID(trimmed); ok {
			if target, hit := navIdx.LookupByID(id); hit {
				it.Key = strconv.FormatInt(target.ID, 10)
				if target.Name != "" {
					it.Category = target.Name
					it.Title = target.Name
				}
				it.Href = target.Href
			} else {
				lookupName := strings.TrimSpace(it.Title)
				if lookupName == "" || strings.HasPrefix(lookupName, "分类 #") {
					lookupName = strings.TrimSpace(it.Category)
				}
				if lookupName == "" || strings.HasPrefix(lookupName, "分类 #") {
					lookupName = strings.TrimSpace(catMap[id])
				}
				// 非主站或旧分类 ID，按分类名及主站分类规则尝试对齐主站可见分类
				if target, hit := navIdx.LookupByNameWithRules(lookupName); hit {
					it.Key = strconv.FormatInt(target.ID, 10)
					it.Category = target.Name
					it.Title = target.Name
					it.Href = target.Href
				} else {
					it.Href = ""
				}
			}
		} else if target, hit := navIdx.LookupByNameWithRules(trimmed); hit {
			it.Key = strconv.FormatInt(target.ID, 10)
			it.Category = target.Name
			it.Title = target.Name
			it.Href = target.Href
		} else {
			it.Href = ""
		}

		// 无法归并到当前主站可见分类树（已下架/隐藏/未映射外部来源名）的不在高频分类榜透出
		if it.Href == "" {
			continue
		}
		valid = append(valid, it)
	}
	return LimitTopItems(mergeClassifyItems(valid), limit), nil
}

// EnrichLogEvents 批量为访问流水补齐影片与分类元数据
func EnrichLogEvents(events []types.Event) ([]types.Event, error) {
	if len(events) == 0 {
		return events, nil
	}
	filmIDs := make([]int64, 0, len(events))
	catIDs := make([]int64, 0, len(events))

	for i := range events {
		it := &events[i]
		res := ExtractSingleResourceToken(it.Resource)
		if IsPlayEvent(it) {
			if it.ResourceTitle != "" && !strings.HasPrefix(it.ResourceTitle, "影片 #") {
				continue
			}
			if id, ok := ParseFilmID(res); ok {
				filmIDs = append(filmIDs, id)
			}
		} else if it.Action == types.ActionClassify {
			if it.ResourceCat != "" && !strings.HasPrefix(it.ResourceCat, "分类 #") {
				continue
			}
			if id, ok := ParseFilmID(res); ok {
				catIDs = append(catIDs, id)
			}
		}
	}

	metaMap, err := ResolveFilmMetas(filmIDs)
	if err != nil {
		return nil, err
	}
	catMap, err := ResolveCategoryNames(catIDs)
	if err != nil {
		return nil, err
	}
	var navIdx *CategoryNavIndex
	for i := range events {
		if events[i].Action == types.ActionClassify || IsPlayEvent(&events[i]) {
			navIdx = LoadCategoryNavIndex()
			break
		}
	}

	for i := range events {
		it := &events[i]
		res := ExtractSingleResourceToken(it.Resource)
		if IsPlayEvent(it) {
			if it.ResourceTitle == "" || strings.HasPrefix(it.ResourceTitle, "影片 #") {
				if id, ok := ParseFilmID(res); ok {
					if meta, ok := metaMap[id]; ok {
						it.ResourceTitle = meta.Title
						it.ResourcePoster = meta.Poster
						it.ResourceCat = meta.Category
					}
				}
			}
			if it.ResourceCat != "" {
				it.ResourceCat = navIdx.NormalizeDisplayCategory(it.ResourceCat)
			}
		} else if it.Action == types.ActionClassify {
			if id, ok := ParseFilmID(res); ok {
				if target, hit := navIdx.LookupByID(id); hit {
					if target.Name != "" {
						it.ResourceCat = target.Name
					}
					it.ResourceHref = target.Href
				} else {
					if it.ResourceCat == "" || strings.HasPrefix(it.ResourceCat, "分类 #") {
						if name, ok := catMap[id]; ok && name != "" {
							it.ResourceCat = name
						} else if it.ResourceCat == "" {
							it.ResourceCat = fmt.Sprintf("分类 #%d", id)
						}
					}
					if target, hit := navIdx.LookupByNameWithRules(it.ResourceCat); hit {
						if target.Name != "" {
							it.ResourceCat = target.Name
						}
						it.ResourceHref = target.Href
					}
				}
			} else if target, hit := navIdx.LookupByNameWithRules(firstNonEmptyString(it.ResourceCat, res)); hit {
				it.ResourceCat = target.Name
				it.ResourceHref = target.Href
			}
		} else if it.Action == types.ActionLive {
			if it.ResourceTitle == "" && res != "" {
				it.ResourceTitle = res
			}
			if it.ResourceHref == "" {
				it.ResourceHref = "/live"
			}
		}
	}
	return events, nil
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// LimitTopItems 截断榜单切片至上限
func LimitTopItems(items []types.TopItem, limit int) []types.TopItem {
	if limit <= 0 || len(items) <= limit {
		return items
	}
	return items[:limit]
}

func mergeClassifyItems(items []types.TopItem) []types.TopItem {
	if len(items) <= 1 {
		return items
	}
	merged := make([]types.TopItem, 0, len(items))
	idxMap := make(map[string]int, len(items))
	for _, it := range items {
		lookupKey := it.Key
		if it.Title != "" {
			lookupKey = it.Title
		}
		if idx, exists := idxMap[lookupKey]; exists {
			merged[idx].Count += it.Count
			if merged[idx].Href == "" && it.Href != "" {
				merged[idx].Href = it.Href
				merged[idx].Key = it.Key
			}
		} else {
			idxMap[lookupKey] = len(merged)
			merged = append(merged, it)
		}
	}
	sort.SliceStable(merged, func(i, j int) bool {
		return merged[i].Count > merged[j].Count
	})
	return merged
}
