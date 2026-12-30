package film

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"

	"server/internal/film/shared"
	"server/internal/film/snapshot"
	"server/internal/model"
	"server/internal/repobase"
	"server/internal/sourcecatalog"
	"server/internal/utils"
)

func skipBadPlaylist(row model.FilmSourcePlaylist, err error) {
	log.Printf("[Play] 播放线路解析失败，已跳过 mid=%d source=%s group=%d err=%v", row.Mid, row.SourceId, row.GroupIndex, err)
}

func playlistsAllBroken(mid int64, rows, failed int) error {
	if rows == 0 || failed != rows {
		return nil
	}
	log.Printf("[Play] 播放线路全部解析失败 mid=%d", mid)
	return fmt.Errorf("播放线路全部解析失败 mid=%d", mid)
}

func brokenPlaylistMids(seen, failed map[int64]int) map[int64]struct{} {
	var broken map[int64]struct{}
	for mid, n := range seen {
		if n == 0 || failed[mid] != n {
			continue
		}
		if broken == nil {
			broken = make(map[int64]struct{})
		}
		broken[mid] = struct{}{}
		log.Printf("[Play] 播放线路全部解析失败，已跳过影片 mid=%d", mid)
	}
	return broken
}

// PlayGroupsFromPlayLinkVos 将播放线路视图拆分为分组链接切片和线路名称切片。
func PlayGroupsFromPlayLinkVos(sources []model.PlayLinkVo) ([][]model.MovieUrlInfo, []string) {
	groups := make([][]model.MovieUrlInfo, 0, len(sources))
	names := make([]string, 0, len(sources))
	for _, s := range sources {
		groups = append(groups, s.LinkList)
		names = append(names, s.Name)
	}
	return groups, names
}

func peerSourceCategoryVisible() shared.PeerCategoryVisibleFunc {
	cache := make(map[string]func(categoryKey, rootKey string, cid, pid int64) bool)
	return func(sourceID, categoryKey, rootCategoryKey string, cid, pid int64) bool {
		sourceID = strings.TrimSpace(sourceID)
		fn, ok := cache[sourceID]
		if !ok {
			fn = snapshot.SourceCategoryVisibility(sourceID)
			cache[sourceID] = fn
		}
		return fn(categoryKey, rootCategoryKey, cid, pid)
	}
}

func appendPeerPlayRows(mids []int64, rows []model.FilmSourcePlaylist) ([]model.FilmSourcePlaylist, map[int64]model.FilmIndex, error) {
	if len(mids) == 0 {
		return rows, nil, nil
	}
	films, err := ListFilmIndexBrief(mids)
	if err != nil {
		return nil, nil, err
	}
	if len(films) == 0 {
		return rows, nil, nil
	}
	filmsByMid := make(map[int64]model.FilmIndex, len(films))
	for _, f := range films {
		filmsByMid[f.Mid] = f
	}
	peers, err := shared.LoadActivePeerPlaylistsWithFilter(films, peerSourceCategoryVisible())
	if err != nil {
		return nil, nil, err
	}
	if len(peers) == 0 {
		return rows, filmsByMid, nil
	}
	own := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row.LineKind == model.LineKindPlay {
			own[fmt.Sprintf("%d\x00%s", row.Mid, row.SourceId)] = struct{}{}
		}
	}
	for origin, lines := range peers {
		for _, line := range lines {
			if _, ok := own[fmt.Sprintf("%d\x00%s", origin, line.SourceId)]; ok {
				continue
			}
			rows = append(rows, line)
		}
	}
	return rows, filmsByMid, nil
}

func resolveImportSourceNames(films map[int64]model.FilmIndex, sourcesByID map[string]model.FilmSource) map[string]string {
	var missing bool
	for _, f := range films {
		impID := strings.TrimSpace(f.ImportSourceId)
		if impID == "" {
			continue
		}
		if _, ok := sourcesByID[impID]; !ok {
			missing = true
			break
		}
	}
	if !missing {
		return nil
	}
	all := sourcecatalog.GetCollectSourceList()
	names := make(map[string]string, len(all))
	for _, s := range all {
		id := strings.TrimSpace(s.Id)
		if id != "" && strings.TrimSpace(s.Name) != "" {
			names[id] = strings.TrimSpace(s.Name)
		}
	}
	return names
}

func resolvePlaySiteName(film model.FilmIndex, rowSourceID, fallbackName string, sourcesByID map[string]model.FilmSource, extraNames map[string]string) string {
	impID := strings.TrimSpace(film.ImportSourceId)
	if impID != "" && rowSourceID == strings.TrimSpace(film.FirstSourceId) {
		if src, ok := sourcesByID[impID]; ok && strings.TrimSpace(src.Name) != "" {
			return strings.TrimSpace(src.Name)
		}
		if name := strings.TrimSpace(extraNames[impID]); name != "" {
			return name
		}
		return impID
	}
	if strings.TrimSpace(fallbackName) != "" {
		return strings.TrimSpace(fallbackName)
	}
	return rowSourceID
}

// LoadPlayAndDownloadSourcesByMid 加载并按站点权重聚合指定影片的播放与下载线路。
func LoadPlayAndDownloadSourcesByMid(mid int64) ([]model.PlayLinkVo, [][]model.MovieUrlInfo, error) {
	if mid <= 0 {
		return nil, nil, nil
	}
	rows, err := ListPlaylistsByMid(mid)
	if err != nil {
		return nil, nil, err
	}
	rows, filmsByMid, err := appendPeerPlayRows([]int64{mid}, rows)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return nil, nil, nil
	}

	sources, err := sourcecatalog.GetEnabledCollectSourceList()
	if err != nil {
		return nil, nil, err
	}
	sourcesByID := make(map[string]model.FilmSource, len(sources))
	sourceOrderMap := make(map[string]int, len(sources))
	for idx, s := range sources {
		sourcesByID[s.Id] = s
		sourceOrderMap[s.Id] = idx
	}
	extraSourceNames := resolveImportSourceNames(filmsByMid, sourcesByID)

	sourcePlayGroupCounts := make(map[string]int)
	for _, r := range rows {
		if r.LineKind == model.LineKindPlay {
			sourcePlayGroupCounts[r.SourceId]++
		}
	}

	var playList []model.PlayLinkVo
	var downloadList [][]model.MovieUrlInfo
	failed := 0
	for _, r := range rows {
		source, hasSource := sourcesByID[r.SourceId]
		var rules []utils.DomainReplaceRule
		if hasSource && source.DomainReplaceRules != "" {
			rules = utils.ParseDomainReplaceRules(source.DomainReplaceRules)
		}

		var links []model.MovieUrlInfo
		if err := json.Unmarshal([]byte(r.Content), &links); err != nil {
			skipBadPlaylist(r, err)
			failed++
			continue
		}
		if len(rules) > 0 {
			links = rewriteURLGroup(links, rules)
		}

		if r.SourceId == "manual" {
			if r.LineKind == model.LineKindPlay {
				siteName := strings.TrimSpace(r.GroupName)
				if siteName == "" {
					siteName = "自定义线路"
				}
				groupID := fmt.Sprintf("manual#%d", r.GroupIndex)
				playList = append(playList, model.PlayLinkVo{
					Id:       groupID,
					SourceId: "manual",
					Name:     siteName,
					IsManual: true,
					LinkList: links,
				})
			} else if r.LineKind == model.LineKindDownload {
				downloadList = append(downloadList, links)
			}
			continue
		}

		if !hasSource {
			continue
		}
		if r.LineKind == model.LineKindPlay {
			siteName := resolvePlaySiteName(filmsByMid[r.Mid], r.SourceId, source.Name, sourcesByID, extraSourceNames)
			rawName := strings.TrimSpace(r.GroupName)
			displayName := shared.BuildDisplaySourceName(siteName, r.GroupName, r.GroupIndex, sourcePlayGroupCounts[r.SourceId])
			groupID := fmt.Sprintf("%s#%d", r.SourceId, r.GroupIndex)
			playList = append(playList, model.PlayLinkVo{
				Id:       groupID,
				SourceId: r.SourceId,
				Name:     displayName,
				RawName:  rawName,
				LinkList: links,
			})
		} else if r.LineKind == model.LineKindDownload {
			downloadList = append(downloadList, links)
		}
	}

	if err := playlistsAllBroken(mid, len(rows), failed); err != nil {
		return nil, nil, err
	}
	sortPlayListSources(playList, sourceOrderMap)
	disambiguateManualPlayNames(playList)

	return playList, downloadList, nil
}

// PeerPlayLinesReq 后台编辑/新建表单实时预览聚合线路的请求参数。
type PeerPlayLinesReq struct {
	Mid             int64
	SourceId        string
	ImportSourceId  string
	ImportSourceMid int64
	DbId            int64
	Name            string
	Pid             int64
	CName           string
}

// PreviewPeerPlayLines 按表单当前字段只读计算会命中的跨站聚合线路（不含主站与导入来源站自身）。
func PreviewPeerPlayLines(req PeerPlayLinesReq) ([]model.PlayLinkVo, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" && req.DbId <= 0 {
		return []model.PlayLinkVo{}, nil
	}
	originMid := req.Mid
	if originMid <= 0 {
		originMid = math.MaxInt64
	}
	probe := model.FilmIndex{
		FilmIndexIdentity: model.FilmIndexIdentity{
			Mid:             originMid,
			FirstSourceId:   strings.TrimSpace(req.SourceId),
			ImportSourceId:  strings.TrimSpace(req.ImportSourceId),
			ImportSourceMid: req.ImportSourceMid,
			DbId:            req.DbId,
		},
		FilmIndexCategory: model.FilmIndexCategory{
			Pid:              req.Pid,
			OriginalCategory: strings.TrimSpace(req.CName),
			CName:            strings.TrimSpace(req.CName),
		},
		FilmIndexContent: model.FilmIndexContent{
			Name: name,
		},
	}
	peers, err := shared.LoadActivePeerPlaylistsWithFilter([]model.FilmIndex{probe}, peerSourceCategoryVisible())
	if err != nil {
		return nil, err
	}
	rows := peers[originMid]
	if len(rows) == 0 {
		return []model.PlayLinkVo{}, nil
	}

	sources, err := sourcecatalog.GetEnabledCollectSourceList()
	if err != nil {
		return nil, err
	}
	sourcesByID := make(map[string]model.FilmSource, len(sources))
	sourceOrderMap := make(map[string]int, len(sources))
	for idx, s := range sources {
		sourcesByID[s.Id] = s
		sourceOrderMap[s.Id] = idx
	}
	sourcePlayGroupCounts := make(map[string]int)
	for _, r := range rows {
		if r.LineKind == model.LineKindPlay {
			sourcePlayGroupCounts[r.SourceId]++
		}
	}

	playList := make([]model.PlayLinkVo, 0, len(rows))
	for _, r := range rows {
		if r.LineKind != model.LineKindPlay {
			continue
		}
		source, hasSource := sourcesByID[r.SourceId]
		if !hasSource {
			continue
		}
		var links []model.MovieUrlInfo
		if err := json.Unmarshal([]byte(r.Content), &links); err != nil {
			skipBadPlaylist(r, err)
			continue
		}
		if source.DomainReplaceRules != "" {
			if rules := utils.ParseDomainReplaceRules(source.DomainReplaceRules); len(rules) > 0 {
				links = rewriteURLGroup(links, rules)
			}
		}
		siteName := source.Name
		if strings.TrimSpace(siteName) == "" {
			siteName = r.SourceId
		}
		rawName := strings.TrimSpace(r.GroupName)
		playList = append(playList, model.PlayLinkVo{
			Id:       fmt.Sprintf("%s#%d", r.SourceId, r.GroupIndex),
			SourceId: r.SourceId,
			Name:     shared.BuildDisplaySourceName(siteName, r.GroupName, r.GroupIndex, sourcePlayGroupCounts[r.SourceId]),
			RawName:  rawName,
			LinkList: links,
		})
	}
	sortPlayListSources(playList, sourceOrderMap)
	primaryID := strings.TrimSpace(req.SourceId)
	if cfg, cfgErr := repobase.GetTVBoxConfigForProvide(primaryID); cfgErr == nil {
		shared.MarkWebPlayableFlags(playList, primaryID, cfg)
	}
	return playList, nil
}

// BatchGetPlayPlaylistsByMids 批量加载影片播放列表（TVBox 批量组装，无 N+1）。
func BatchGetPlayPlaylistsByMids(mids []int64) (map[int64][]model.PlayLinkVo, map[int64]struct{}, error) {
	result := make(map[int64][]model.PlayLinkVo, len(mids))
	if len(mids) == 0 {
		return result, nil, nil
	}
	rows, err := ListPlayPlaylistsByMids(mids)
	if err != nil {
		return nil, nil, err
	}
	rows, filmsByMid, err := appendPeerPlayRows(mids, rows)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return result, nil, nil
	}

	sources, err := sourcecatalog.GetEnabledCollectSourceList()
	if err != nil {
		return nil, nil, err
	}
	sourcesByID := make(map[string]model.FilmSource, len(sources))
	sourceOrderMap := make(map[string]int, len(sources))
	for idx, s := range sources {
		sourcesByID[s.Id] = s
		sourceOrderMap[s.Id] = idx
	}
	extraSourceNames := resolveImportSourceNames(filmsByMid, sourcesByID)

	sourcePlayGroupCounts := make(map[string]int)
	seen := make(map[int64]int)
	failedN := make(map[int64]int)
	for _, r := range rows {
		key := fmt.Sprintf("%d#%s", r.Mid, r.SourceId)
		sourcePlayGroupCounts[key]++
	}

	for _, r := range rows {
		source, hasSource := sourcesByID[r.SourceId]
		var rules []utils.DomainReplaceRule
		if hasSource && source.DomainReplaceRules != "" {
			rules = utils.ParseDomainReplaceRules(source.DomainReplaceRules)
		}

		seen[r.Mid]++
		var links []model.MovieUrlInfo
		if err := json.Unmarshal([]byte(r.Content), &links); err != nil {
			skipBadPlaylist(r, err)
			failedN[r.Mid]++
			continue
		}
		if len(rules) > 0 {
			links = rewriteURLGroup(links, rules)
		}

		if r.SourceId == "manual" {
			siteName := strings.TrimSpace(r.GroupName)
			if siteName == "" {
				siteName = "自定义线路"
			}
			groupID := fmt.Sprintf("manual#%d", r.GroupIndex)
			result[r.Mid] = append(result[r.Mid], model.PlayLinkVo{
				Id:       groupID,
				SourceId: "manual",
				Name:     siteName,
				IsManual: true,
				LinkList: links,
			})
			continue
		}

		if !hasSource {
			continue
		}
		siteName := resolvePlaySiteName(filmsByMid[r.Mid], r.SourceId, source.Name, sourcesByID, extraSourceNames)
		rawName := strings.TrimSpace(r.GroupName)
		key := fmt.Sprintf("%d#%s", r.Mid, r.SourceId)
		displayName := shared.BuildDisplaySourceName(siteName, r.GroupName, r.GroupIndex, sourcePlayGroupCounts[key])
		groupID := fmt.Sprintf("%s#%d", r.SourceId, r.GroupIndex)

		result[r.Mid] = append(result[r.Mid], model.PlayLinkVo{
			Id:       groupID,
			SourceId: r.SourceId,
			Name:     displayName,
			RawName:  rawName,
			LinkList: links,
		})
	}

	for mid := range result {
		lines := result[mid]
		sortPlayListSources(lines, sourceOrderMap)
		disambiguateManualPlayNames(lines)
		result[mid] = lines
	}

	return result, brokenPlaylistMids(seen, failedN), nil
}

// disambiguateManualPlayNames 为同一影片下重名的手动线路追加序号后缀，避免 TVBox 等客户端出现同名线路标签。
func disambiguateManualPlayNames(lines []model.PlayLinkVo) {
	counts := make(map[string]int)
	for _, line := range lines {
		if line.IsManual || line.SourceId == "manual" {
			counts[line.Name]++
		}
	}
	seen := make(map[string]int)
	for i := range lines {
		if !(lines[i].IsManual || lines[i].SourceId == "manual") {
			continue
		}
		name := lines[i].Name
		if counts[name] <= 1 {
			continue
		}
		seen[name]++
		lines[i].Name = fmt.Sprintf("%s-%d", name, seen[name])
	}
}

func parseGroupIndex(groupID string) (int, bool) {
	at := strings.LastIndex(groupID, "#")
	if at < 0 || at+1 >= len(groupID) {
		return 0, false
	}
	idx, err := strconv.Atoi(groupID[at+1:])
	if err != nil {
		return 0, false
	}
	return idx, true
}

func sortPlayListSources(lines []model.PlayLinkVo, orderMap map[string]int) {
	getOrder := func(s string) int {
		if s == "manual" {
			return -1
		}
		if idx, ok := orderMap[s]; ok {
			return idx
		}
		return 999999
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if oi, oj := getOrder(lines[i].SourceId), getOrder(lines[j].SourceId); oi != oj {
			return oi < oj
		}
		gi, okI := parseGroupIndex(lines[i].Id)
		gj, okJ := parseGroupIndex(lines[j].Id)
		if okI && okJ && gi != gj {
			return gi < gj
		}
		return lines[i].Id < lines[j].Id
	})
}

func rewriteURLGroup(links []model.MovieUrlInfo, rules []utils.DomainReplaceRule) []model.MovieUrlInfo {
	if len(rules) == 0 || links == nil {
		return links
	}
	out := make([]model.MovieUrlInfo, len(links))
	for i, link := range links {
		out[i] = model.MovieUrlInfo{
			Episode:    link.Episode,
			Link:       utils.ApplyDomainReplaceRules(link.Link, rules),
			SourceId:   link.SourceId,
			SourceName: link.SourceName,
		}
	}
	return out
}
