package portal

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/url"
	"server/internal/film/catalog"
	"server/internal/repobase"
	"server/internal/sourcecatalog"
	"server/internal/taxonomy"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"server/internal/config"
	filmshared "server/internal/film/shared"
	filmsnapshot "server/internal/film/snapshot"
	"server/internal/infra/db"
	"server/internal/live"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/utils"
)

type ProvideService struct{}

var (
	ProvideSvc        = new(ProvideService)
	tvboxClassSfGroup singleflight.Group
	tvboxListSfGroup  singleflight.Group
)

// GetClassList 获取当前主站的分类列表和筛选条件。
func (p *ProvideService) GetClassList() ([]model.FilmClass, map[string][]map[string]any, error) {
	sourceId := primaryProvideSourceID()
	// 1. 尝试从 Redis 获取缓存 (TVBox 配置缓存 5 分钟)
	categoryVersion := taxonomy.GetCategoryVersion()
	cacheKey := fmt.Sprintf("%s:v%s", config.TVBoxConfigCacheKey, categoryVersion)
	if sourceId != "" {
		cacheKey = fmt.Sprintf("%s:src_%s:v%s", config.TVBoxConfigCacheKey, sourceId, categoryVersion)
	}
	type classListResult struct {
		ClassList []model.FilmClass
		Filters   map[string][]map[string]any
	}
	if db.Rdb != nil {
		if data, err := db.Rdb.Get(db.Cxt, cacheKey).Result(); err == nil && data != "" {
			var res classListResult
			if json.Unmarshal([]byte(data), &res) == nil {
				return res.ClassList, res.Filters, nil
			}
		}
	}

	val, err, _ := tvboxClassSfGroup.Do(cacheKey, func() (any, error) {
		if db.Rdb != nil {
			if data, err := db.Rdb.Get(db.Cxt, cacheKey).Result(); err == nil && data != "" {
				var res classListResult
				if json.Unmarshal([]byte(data), &res) == nil {
					return res, nil
				}
			}
		}
		listGen := filmsnapshot.GetSearchCacheVersion()
		classList, filters, buildErr := p.buildClassListFresh(sourceId)
		if buildErr != nil {
			return nil, buildErr
		}
		res := classListResult{ClassList: classList, Filters: filters}
		if db.Rdb != nil {
			if data, marshalErr := json.Marshal(res); marshalErr == nil {
				jitter := time.Duration(rand.Intn(60)) * time.Second
				filmsnapshot.StoreCacheIfCurrent(cacheKey, string(data), 5*time.Minute+jitter, listGen)
			}
		}
		return res, nil
	})
	if err != nil {
		return nil, nil, err
	}
	res := val.(classListResult)
	return res.ClassList, res.Filters, nil
}

func (p *ProvideService) buildClassListFresh(sourceId string) ([]model.FilmClass, map[string][]map[string]any, error) {
	var classList []model.FilmClass
	filters := make(map[string][]map[string]any)

	tree, err := catalog.GetActiveCategoryTree(sourceId)
	if err != nil {
		return nil, nil, err
	}

	type categoryResult struct {
		index   int
		item    model.FilmClass
		filters []map[string]any
	}

	resultChan := make(chan categoryResult, len(tree.Children))
	var wg sync.WaitGroup
	var filterErr error
	var errMu sync.Mutex

	for i, c := range tree.Children {
		if !c.Show {
			continue
		}
		wg.Add(1)
		go func(index int, category *model.CategoryTree) {
			defer wg.Done()

			searchTags, tagErr := filmsnapshot.GetFilterOptionSnapshot(filmsnapshot.GetActiveReadModelVersion(), category.Id, sourceId)
			if tagErr != nil {
				errMu.Lock()
				if filterErr == nil {
					filterErr = tagErr
				}
				errMu.Unlock()
				return
			}
			tvboxFilters := make([]map[string]any, 0)

			// Robustly get metadata from searchTags
			titles := make(map[string]string)
			if tIf, ok := searchTags["titles"]; ok {
				if tMap, ok := tIf.(map[string]any); ok {
					for k, v := range tMap {
						if vStr, ok := v.(string); ok {
							titles[k] = vStr
						}
					}
				} else if tStrMap, ok := tIf.(map[string]string); ok {
					titles = tStrMap
				}
			}

			var sortList []string
			if sIf, ok := searchTags["sortList"]; ok {
				if sArr, ok := sIf.([]any); ok {
					for _, v := range sArr {
						if vStr, ok := v.(string); ok {
							sortList = append(sortList, vStr)
						}
					}
				} else if sStrArr, ok := sIf.([]string); ok {
					sortList = sStrArr
				}
			}

			var tags map[string]any
			if tMap, ok := searchTags["tags"].(map[string]any); ok {
				tags = tMap
			}

			for _, key := range sortList {
				name, ok := titles[key]
				if !ok {
					continue
				}

				var values []map[string]string
				tagDataIf := tags[key]
				if tagDataIf == nil {
					continue
				}

				switch td := tagDataIf.(type) {
				case []map[string]string:
					for _, item := range td {
						values = append(values, map[string]string{"n": item["Name"], "v": item["Value"]})
					}
				case []any:
					for _, item := range td {
						if m, ok := item.(map[string]any); ok {
							nStr, _ := m["Name"].(string)
							vStr, _ := m["Value"].(string)
							values = append(values, map[string]string{"n": nStr, "v": vStr})
						}
					}
				}

				if len(values) > 0 {
					tvboxKey := strings.ToLower(key)
					if key == "Category" {
						tvboxKey = "cid"
					}
					tvboxFilters = append(tvboxFilters, map[string]any{
						"key": tvboxKey, "name": name, "value": values,
					})
				}
			}

			resultChan <- categoryResult{
				index:   index,
				item:    model.FilmClass{ID: category.Id, Name: category.Name},
				filters: tvboxFilters,
			}
		}(i, c)
	}

	go func() {
		wg.Wait()
		close(resultChan)
	}()

	// 收集并保持顺序 (或根据分类权重排序，这里尝试保持原有 tree.Children 顺序)
	type finalItem struct {
		index   int
		item    model.FilmClass
		filters []map[string]any
	}
	var finals []finalItem
	for res := range resultChan {
		finals = append(finals, finalItem{res.index, res.item, res.filters})
	}

	// 按原始索引排序
	sort.Slice(finals, func(i, j int) bool {
		return finals[i].index < finals[j].index
	})

	for _, f := range finals {
		classList = append(classList, f.item)
		filters[strconv.FormatInt(f.item.ID, 10)] = f.filters
	}
	if filterErr != nil {
		return nil, nil, filterErr
	}
	return classList, filters, nil
}

// GetVodList 获取当前主站的视频列表。
func (p *ProvideService) GetVodList(t int, cid int64, pg int, wd string, h int, year string, area, lang, plot, sort string, limit int) (int, int, int, []model.FilmList, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if pg <= 0 {
		pg = 1
	}
	sort = utils.NormalizeSearchSortField(sort)
	if t < 0 || (cid < 0 && cid != model.TagUncategorizedValue) {
		return pg, 1, 0, []model.FilmList{}, nil
	}
	wd = strings.TrimSpace(wd)
	sourceId := primaryProvideSourceID()
	if sourceId == "" {
		return 1, 1, 0, []model.FilmList{}, nil
	}
	// 快速过滤非正常片名（例如 URL 或长度过长字符串），避免无意义全表扫描
	if len([]rune(wd)) > 64 || strings.HasPrefix(wd, "http://") || strings.HasPrefix(wd, "https://") {
		return 1, 1, 0, []model.FilmList{}, nil
	}

	version := filmsnapshot.GetActiveReadModelVersion()
	ruleVersion := taxonomy.GetRuleVersion()
	categoryVersion := taxonomy.GetCategoryVersion()

	type tvboxListResult struct {
		Current   int
		PageCount int
		Total     int
		VodList   []model.FilmList
	}

	// 1. 常规列表前 20 页尝试 Redis 缓存，防止深翻页与随机 sort 打爆键空间。
	cacheKey := ""
	if wd == "" && h == 0 && year == "" && area == "" && lang == "" && plot == "" && pg <= 20 {
		if sourceId != "" {
			cacheKey = fmt.Sprintf("%s:v%s:r%s:c%s:src_%s:T%d:C%d:P%d:S%s:L%d", config.TVBoxList, version, ruleVersion, categoryVersion, sourceId, t, cid, pg, sort, limit)
		} else {
			cacheKey = fmt.Sprintf("%s:v%s:r%s:c%s:T%d:C%d:P%d:S%s:L%d", config.TVBoxList, version, ruleVersion, categoryVersion, t, cid, pg, sort, limit)
		}
		if db.Rdb != nil {
			if data, err := db.Rdb.Get(db.Cxt, cacheKey).Result(); err == nil && data != "" {
				var res tvboxListResult
				if json.Unmarshal([]byte(data), &res) == nil {
					return res.Current, res.PageCount, res.Total, res.VodList, nil
				}
			}
		}
	}

	fetchList := func() (tvboxListResult, error) {
		listGen := filmsnapshot.GetSearchCacheVersion()
		page := dto.Page{PageSize: limit, Current: pg}
		if page.Current <= 0 {
			page.Current = 1
		}

		pid := int64(t)
		if cid == model.TagUncategorizedValue && pid <= 0 {
			return tvboxListResult{Current: 1, PageCount: 1, Total: 0, VodList: []model.FilmList{}}, nil
		}

		searchTags := model.SearchTagsVO{
			Pid:      pid,
			Cid:      cid,
			Area:     strings.TrimSpace(area),
			Language: strings.TrimSpace(lang),
			Plot:     strings.TrimSpace(plot),
			Year:     strings.TrimSpace(year),
			Sort:     strings.TrimSpace(sort),
			SourceId: strings.TrimSpace(sourceId),
		}
		if err := validateReadModelSearchTags(searchTags); err != nil {
			return tvboxListResult{Current: page.Current, PageCount: 1, Total: 0, VodList: []model.FilmList{}}, err
		}
		sl, err := filmsnapshot.ListProvideSnapshotsFast(version, searchTags, wd, h, &page)
		if err != nil {
			return tvboxListResult{}, err
		}
		sl = filmshared.ApplyPosterSourcePictures(sl)

		var vodList []model.FilmList
		for _, s := range sl {
			typeID, typeName, err := resolveProvideListedType(s, sourceId)
			if err != nil {
				return tvboxListResult{}, err
			}
			vodList = append(vodList, model.FilmList{
				VodID:       s.Mid,
				VodName:     s.Name,
				TypeID:      typeID,
				TypeName:    typeName,
				VodEn:       s.Initial,
				VodTime:     resolveProvideSnapshotVodTime(s),
				VodRemarks:  s.Remarks,
				VodPlayFrom: resolveProvideSnapshotPlayFromSummary(s),
				VodPic:      s.DisplayPicture(),
			})
		}

		res := tvboxListResult{
			Current:   page.Current,
			PageCount: page.PageCount,
			Total:     page.Total,
			VodList:   vodList,
		}

		// 2. 写入 Redis 缓存 (加随机打散防雪崩，针对空列表使用短 TTL 防长期穿透)
		if cacheKey != "" && db.Rdb != nil {
			if data, err := json.Marshal(res); err == nil {
				jitter := time.Duration(rand.Intn(900)) * time.Second
				ttl := time.Hour*12 + jitter
				if res.Total == 0 || len(res.VodList) == 0 {
					ttl = time.Minute
				}
				filmsnapshot.StoreCacheIfCurrent(cacheKey, string(data), ttl, listGen)
			}
		}

		return res, nil
	}

	if cacheKey != "" {
		val, err, _ := tvboxListSfGroup.Do(cacheKey, func() (any, error) {
			// Double check 缓存
			if db.Rdb != nil {
				if data, err := db.Rdb.Get(db.Cxt, cacheKey).Result(); err == nil && data != "" {
					var res tvboxListResult
					if json.Unmarshal([]byte(data), &res) == nil {
						return res, nil
					}
				}
			}
			return fetchList()
		})
		if err != nil {
			return pg, 1, 0, []model.FilmList{}, err
		}
		res := val.(tvboxListResult)
		return res.Current, res.PageCount, res.Total, res.VodList, nil
	}

	res, err := fetchList()
	return res.Current, res.PageCount, res.Total, res.VodList, err
}

// displaySiteName 网站设置里的名称。没填时用 EcoHub。
func displaySiteName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "EcoHub"
	}
	return name
}

var defaultTVBoxSiteHeaders = map[string]string{
	"User-Agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36",
}

func buildTVBoxSiteEntry(key, name string, siteType int, api string, searchable bool) map[string]any {
	searchVal := 0
	if searchable {
		searchVal = 1
	}
	return map[string]any{
		"key":         key,
		"name":        name,
		"type":        siteType,
		"api":         api,
		"searchable":  searchVal,
		"quickSearch": searchVal,
		"filterable":  1,
		"header":      defaultTVBoxSiteHeaders,
	}
}

func resolveAuthorizedProvideKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	privateAccess, expectedKey, _ := repobase.AccessGuardConfig()
	if !privateAccess || expectedKey == "" || subtle.ConstantTimeCompare([]byte(key), []byte(expectedKey)) != 1 {
		return ""
	}
	return key
}

func appendProvideKey(rawURL, key string) string {
	if key == "" {
		return rawURL
	}
	return rawURL + "?key=" + url.QueryEscape(key)
}

// GetTVBoxConfig 获取 TVBox 订阅：主站（支持自定义站点名称）+ 配置的直连采集站与自定义直连源站。
func (p *ProvideService) GetTVBoxConfig(baseURL, key string) (map[string]any, error) {
	baseURL = strings.TrimRight(baseURL, "/")
	basic, err := repobase.GetSiteBasic()
	if err != nil {
		return nil, err
	}
	primary := sourcecatalog.CurrentPrimarySource()
	primaryID := ""
	if primary != nil {
		primaryID = primary.Id
	}
	tvboxCfg, err := repobase.GetTVBoxConfigForProvide(primaryID)
	if err != nil {
		return nil, err
	}

	key = resolveAuthorizedProvideKey(key)
	siteName := displaySiteName(basic.SiteName)
	apiPath := baseURL + "/api/provide/vod"
	sites := make([]map[string]any, 0, 1+len(tvboxCfg.DirectSourceIDs)+len(tvboxCfg.CustomDirectSites))
	usedKeys := make(map[string]struct{}, 4)

	if primary != nil {
		sourceApi := appendProvideKey(apiPath, key)
		primaryKey := "source_" + primary.Id
		usedKeys[primaryKey] = struct{}{}
		sites = append(sites, buildTVBoxSiteEntry(primaryKey, siteName, 1, sourceApi, true))
	}

	if len(tvboxCfg.DirectSourceIDs) > 0 {
		directSet := make(map[string]struct{}, len(tvboxCfg.DirectSourceIDs))
		for _, id := range tvboxCfg.DirectSourceIDs {
			directSet[id] = struct{}{}
		}
		enabledSources, listErr := sourcecatalog.GetEnabledCollectSourceList()
		if listErr != nil {
			return nil, listErr
		}
		for _, src := range enabledSources {
			if _, ok := directSet[src.Id]; !ok || strings.TrimSpace(src.Uri) == "" {
				continue
			}
			siteKey := "direct_" + src.Id
			if _, dup := usedKeys[siteKey]; dup {
				continue
			}
			usedKeys[siteKey] = struct{}{}
			name := strings.TrimSpace(src.Name)
			if name == "" {
				name = src.Id
			}
			siteType := 1
			if src.ResolveFormat() == model.SourceFormatXML {
				siteType = 0
			}
			sites = append(sites, buildTVBoxSiteEntry(siteKey, name, siteType, src.Uri, true))
		}
	}

	for _, custom := range tvboxCfg.CustomDirectSites {
		if !custom.Enabled || strings.TrimSpace(custom.API) == "" {
			continue
		}
		siteKey := strings.TrimSpace(custom.Key)
		if siteKey == "" {
			continue
		}
		if _, dup := usedKeys[siteKey]; dup {
			continue
		}
		usedKeys[siteKey] = struct{}{}
		name := strings.TrimSpace(custom.Name)
		if name == "" {
			name = siteKey
		}
		sites = append(sites, buildTVBoxSiteEntry(siteKey, name, custom.Type, custom.API, custom.Searchable))
	}

	result := map[string]any{
		"spider":    "",
		"wallpaper": "",
		"logo":      "",
		"sites":     sites,
	}
	if live.LiveSvc.HasEnabledChannels() {
		result["lives"] = []map[string]any{
			{
				"name":       siteName + " 直播",
				"type":       0,
				"url":        appendProvideKey(baseURL+"/api/provide/live", key),
				"playerType": 1,
			},
		}
	}
	return result, nil
}

// GetAppSourceConfig 提供给 EcoHub 官方原生客户端（OHOS / Android）的软件源描述配置
func (p *ProvideService) GetAppSourceConfig(baseURL, key string) (map[string]any, error) {
	baseURL = strings.TrimRight(baseURL, "/")
	basic, err := repobase.GetSiteBasic()
	if err != nil {
		return nil, err
	}
	siteName := displaySiteName(basic.SiteName)
	hasLive := live.LiveSvc.HasEnabledChannels()
	authorizedKey := resolveAuthorizedProvideKey(key)

	return map[string]any{
		"code": 1,
		"msg":  "EcoHub 客户端软件源在线",
		"data": map[string]any{
			"site_name":      siteName,
			"site_url":       baseURL,
			"api_base":       baseURL + "/api",
			"version":        config.Version,
			"private_access": basic.PrivateAccess,
			"live_enabled":   hasLive,
			"live_url":       appendProvideKey(baseURL+"/api/provide/live", authorizedKey),
			"status":         "online",
		},
	}, nil
}
