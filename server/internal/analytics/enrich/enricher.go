package enrich

import (
	"fmt"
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
			if it.ResourceTitle != "" && !strings.HasPrefix(it.ResourceTitle, "影片 #") &&
				strings.TrimSpace(it.ResourceCat) != "" {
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

	var sourceNames map[string]string
	for i := range events {
		if strings.TrimSpace(events[i].CollectSourceId) != "" {
			if sourceNames == nil {
				sourceNames = loadCollectSourceNames()
			}
			if name := sourceNames[strings.TrimSpace(events[i].CollectSourceId)]; name != "" {
				events[i].CollectSourceName = name
			}
		}
	}

	for i := range events {
		it := &events[i]
		res := ExtractSingleResourceToken(it.Resource)
		if IsPlayEvent(it) {
			if id, ok := ParseFilmID(res); ok {
				if meta, ok := metaMap[id]; ok {
					if it.ResourceTitle == "" || strings.HasPrefix(it.ResourceTitle, "影片 #") {
						it.ResourceTitle = meta.Title
					}
					if it.ResourcePoster == "" {
						it.ResourcePoster = meta.Poster
					}
					if strings.TrimSpace(it.ResourceCat) == "" {
						it.ResourceCat = meta.Category
					}
				}
			}
			rawCat := it.ResourceCat
			if it.ResourceCat != "" {
				it.ResourceCat = navIdx.NormalizeDisplayCategory(it.ResourceCat)
			}
			if strings.TrimSpace(it.ResourceRootCat) != "" {
				if resolved := navIdx.ResolveRootCategory(it.ResourceRootCat); resolved != "" {
					it.ResourceRootCat = resolved
				}
			} else if rootCat := firstNonEmptyString(navIdx.ResolveRootCategory(rawCat), navIdx.ResolveRootCategory(it.ResourceCat)); rootCat != "" {
				it.ResourceRootCat = rootCat
			}
		} else if it.Action == types.ActionClassify {
			if id, ok := ParseFilmID(res); ok {
				if target, hit := navIdx.LookupByID(id); hit {
					if target.Name != "" {
						it.ResourceCat = target.Name
						if it.ResourceTitle == "" {
							it.ResourceTitle = target.Name
						}
					}
					it.ResourceRootCat = firstNonEmptyString(target.RootName, target.Name, it.ResourceRootCat)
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
						it.ResourceRootCat = firstNonEmptyString(target.RootName, target.Name, it.ResourceRootCat)
						it.ResourceHref = target.Href
					} else if rootCat := navIdx.ResolveRootCategory(it.ResourceCat); rootCat != "" {
						it.ResourceRootCat = rootCat
					}
					if it.ResourceTitle == "" && it.ResourceCat != "" {
						it.ResourceTitle = it.ResourceCat
					}
				}
			} else if target, hit := navIdx.LookupByNameWithRules(firstNonEmptyString(it.ResourceCat, res)); hit {
				it.ResourceCat = target.Name
				it.ResourceRootCat = firstNonEmptyString(target.RootName, target.Name, it.ResourceRootCat)
				it.ResourceHref = target.Href
				if it.ResourceTitle == "" && it.ResourceCat != "" {
					it.ResourceTitle = it.ResourceCat
				}
			} else if rootCat := navIdx.ResolveRootCategory(firstNonEmptyString(it.ResourceCat, res)); rootCat != "" {
				it.ResourceRootCat = rootCat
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

func loadCollectSourceNames() map[string]string {
	list := sourcecatalog.GetCollectSourceList()
	if len(list) == 0 {
		return nil
	}
	names := make(map[string]string, len(list))
	for _, src := range list {
		id := strings.TrimSpace(src.Id)
		name := strings.TrimSpace(src.Name)
		if id != "" && name != "" {
			names[id] = name
		}
	}
	return names
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
