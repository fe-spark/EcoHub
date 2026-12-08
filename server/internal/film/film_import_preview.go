package film

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"server/internal/film/catalog"
	"server/internal/film/shared"
	"server/internal/film/snapshot"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/sourcecatalog"
	"server/internal/utils"
)

// FilmImportPreviewDetail 单站预览资料（不含外站分类 ID）。
type FilmImportPreviewDetail struct {
	Name               string `json:"name"`
	SubTitle           string `json:"subTitle"`
	Year               string `json:"year"`
	Area               string `json:"area"`
	Language           string `json:"language"`
	Remarks            string `json:"remarks"`
	State              string `json:"state"`
	DbId               int64  `json:"dbId"`
	DbScore            string `json:"dbScore"`
	Hits               int64  `json:"hits"`
	ClassTag           string `json:"classTag"`
	ReleaseDate        string `json:"releaseDate"`
	Initial            string `json:"initial"`
	Director           string `json:"director"`
	Actor              string `json:"actor"`
	Writer             string `json:"writer"`
	Picture            string `json:"picture"`
	PictureSlide       string `json:"pictureSlide"`
	Blurb              string `json:"blurb"`
	Content            string `json:"content"`
	SourceCategoryName string `json:"sourceCategoryName"`
}

// FilmImportPreviewLine 单站播放线路预览。
type FilmImportPreviewLine struct {
	GroupIndex   int                  `json:"groupIndex"`
	GroupName    string               `json:"groupName"`
	EpisodeCount int                  `json:"episodeCount"`
	LastEpisode  string               `json:"lastEpisode"`
	Links        []model.MovieUrlInfo `json:"links"`
}

// FilmImportDuplicate 目标站同片查重候选项。
type FilmImportDuplicate struct {
	Mid        int64  `json:"mid"`
	Name       string `json:"name"`
	Year       int64  `json:"year"`
	CName      string `json:"cName"`
	Remarks    string `json:"remarks"`
	MatchLevel string `json:"matchLevel"` // "exact" | "conflict"
	Visible    bool   `json:"visible"`
}

// FilmImportPreviewResp 跨站单站预览与目标站查重响应。
type FilmImportPreviewResp struct {
	SourceId       string                  `json:"sourceId"`
	SourceName     string                  `json:"sourceName"`
	SourceMid      int64                   `json:"sourceMid"`
	TargetSourceId string                  `json:"targetSourceId"`
	Detail         FilmImportPreviewDetail `json:"detail"`
	Lines          []FilmImportPreviewLine `json:"lines"`
	SuggestedCid   *int64                  `json:"suggestedCid,omitempty"`
	Duplicates     []FilmImportDuplicate   `json:"duplicates"`
}

func validateImportSource(sourceID string) (*model.FilmSource, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return nil, errors.New("来源采集站不能为空")
	}
	if sourcecatalog.IsSourceDeleting(sourceID) {
		return nil, errors.New("来源采集站正在删除中")
	}
	src := sourcecatalog.FindCollectSourceById(sourceID)
	if src == nil {
		return nil, errors.New("来源采集站不存在")
	}
	if !src.State {
		return nil, errors.New("来源采集站已停用")
	}
	return src, nil
}

func loadSingleSourcePreviewLines(src *model.FilmSource, mid int64) ([]FilmImportPreviewLine, error) {
	if db.Mdb == nil {
		return nil, ErrDatabaseUnavailable
	}
	var rows []model.FilmSourcePlaylist
	if err := db.Mdb.
		Where("mid = ? AND source_id = ? AND line_kind = ?", mid, src.Id, model.LineKindPlay).
		Order("group_index ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("该影片在所选采集站没有播放线路")
	}
	cleaned := shared.CleanSourcePlayRows(src, rows)
	if len(cleaned) == 0 {
		return nil, errors.New("该影片在所选采集站没有有效播放链接")
	}
	out := make([]FilmImportPreviewLine, 0, len(cleaned))
	for _, line := range cleaned {
		out = append(out, FilmImportPreviewLine{
			GroupIndex:   line.GroupIndex,
			GroupName:    line.GroupName,
			EpisodeCount: len(line.Links),
			LastEpisode:  line.LastEpisode,
			Links:        line.Links,
		})
	}
	return out, nil
}

func resolveActiveCategoryNode(tree *model.CategoryTree, cid int64) (node *model.CategoryTree, parentID int64, ok bool) {
	if tree == nil || cid <= 0 || cid >= catalog.SyntheticRootTypeOffset {
		return nil, 0, false
	}
	var walk func(children []*model.CategoryTree, pid int64) (*model.CategoryTree, int64, bool)
	walk = func(children []*model.CategoryTree, pid int64) (*model.CategoryTree, int64, bool) {
		for _, child := range children {
			if child == nil || !child.Show {
				continue
			}
			if child.Id == cid && child.Id < catalog.SyntheticRootTypeOffset {
				resolvedPid := pid
				if resolvedPid <= 0 || resolvedPid >= catalog.SyntheticRootTypeOffset {
					resolvedPid = child.Id
				}
				return child, resolvedPid, true
			}
			if len(child.Children) > 0 {
				nextPid := child.Id
				if nextPid <= 0 || nextPid >= catalog.SyntheticRootTypeOffset {
					nextPid = pid
				}
				if matched, p, found := walk(child.Children, nextPid); found {
					return matched, p, true
				}
			}
		}
		return nil, 0, false
	}
	return walk(tree.Children, 0)
}

func suggestCategoryIDByName(tree *model.CategoryTree, names ...string) *int64 {
	if tree == nil {
		return nil
	}
	targets := make([]string, 0, len(names))
	for _, n := range names {
		if trimmed := strings.TrimSpace(n); trimmed != "" {
			targets = append(targets, trimmed)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	var flat []*model.CategoryTree
	var collect func([]*model.CategoryTree)
	collect = func(nodes []*model.CategoryTree) {
		for _, n := range nodes {
			if n == nil || !n.Show {
				continue
			}
			if n.Id > 0 && n.Id < catalog.SyntheticRootTypeOffset {
				flat = append(flat, n)
			}
			if len(n.Children) > 0 {
				collect(n.Children)
			}
		}
	}
	collect(tree.Children)
	for _, want := range targets {
		for _, n := range flat {
			if strings.EqualFold(strings.TrimSpace(n.Name), want) {
				id := n.Id
				return &id
			}
		}
	}
	normCat := func(s string) string {
		trimmed := strings.TrimSpace(s)
		trimmed = strings.TrimSuffix(trimmed, "片")
		return strings.ToLower(strings.TrimSpace(trimmed))
	}
	for _, want := range targets {
		wNorm := normCat(want)
		if wNorm == "" {
			continue
		}
		var matchedID int64
		matchedCount := 0
		for _, n := range flat {
			if normCat(n.Name) == wNorm {
				matchedID = n.Id
				matchedCount++
			}
		}
		if matchedCount == 1 {
			return &matchedID
		}
	}
	return nil
}

func findTargetDuplicates(ctx context.Context, targetSourceID, originSourceID string, originMid int64, srcFilm model.FilmIndex) ([]FilmImportDuplicate, error) {
	if db.Mdb == nil || targetSourceID == "" {
		return []FilmImportDuplicate{}, nil
	}
	candSet := make(map[int64]bool)

	var originRows []model.FilmIndex
	if err := db.Mdb.WithContext(ctx).
		Select("mid").
		Where("deleted_at IS NULL AND first_source_id = ? AND import_source_id = ? AND import_source_mid = ?",
			targetSourceID, originSourceID, originMid).
		Limit(5).
		Find(&originRows).Error; err != nil {
		return nil, err
	}
	for _, r := range originRows {
		if r.Mid > 0 {
			candSet[r.Mid] = true
		}
	}

	matchKeys := shared.BuildMovieMatchKeysWithCategory(srcFilm.DbId, srcFilm.Name, 0)
	if len(matchKeys) > 0 {
		var matchedMids []int64
		if err := db.Mdb.WithContext(ctx).
			Model(&model.MovieMatchKey{}).
			Distinct("mid").
			Where("match_key IN ?", matchKeys).
			Limit(50).
			Pluck("mid", &matchedMids).Error; err != nil {
			return nil, err
		}
		for _, mid := range matchedMids {
			if mid > 0 {
				if _, exists := candSet[mid]; !exists {
					candSet[mid] = false
				}
			}
		}
	}

	if _, exists := candSet[originMid]; !exists && originMid > 0 {
		candSet[originMid] = false
	}

	allCands := make([]int64, 0, len(candSet))
	for mid := range candSet {
		allCands = append(allCands, mid)
	}
	if len(allCands) == 0 {
		return []FilmImportDuplicate{}, nil
	}

	var ownedRows []model.FilmIndex
	if err := db.Mdb.WithContext(ctx).
		Select("mid, first_source_id, import_source_id, import_source_mid, db_id, name, year, c_name, remarks").
		Where("deleted_at IS NULL AND mid IN ?", allCands).
		Where(model.FilmHasPlaySourceSQL(), targetSourceID, model.LineKindPlay).
		Find(&ownedRows).Error; err != nil {
		return nil, err
	}
	if len(ownedRows) == 0 {
		return []FilmImportDuplicate{}, nil
	}

	checkMids := make([]int64, 0, len(ownedRows))
	for _, r := range ownedRows {
		checkMids = append(checkMids, r.Mid)
	}
	visibleMap, err := snapshot.VisiblePlayableMIDs(ctx, targetSourceID, checkMids)
	if err != nil {
		return nil, err
	}

	srcNormName := utils.NormalizeIdentityTitle(srcFilm.Name)
	dups := make([]FilmImportDuplicate, 0, len(ownedRows))
	for _, r := range ownedRows {
		isOrigin := candSet[r.Mid] || (r.Mid == originMid && targetSourceID == originSourceID) ||
			(r.ImportSourceId == originSourceID && r.ImportSourceMid == originMid && r.ImportSourceId != "")
		normName := utils.NormalizeIdentityTitle(r.Name)
		level := "conflict"
		if isOrigin {
			level = "exact"
		} else if srcFilm.DbId > 0 && r.DbId > 0 && r.DbId == srcFilm.DbId && (srcNormName == "" || srcNormName == normName) {
			level = "exact"
		} else if srcNormName != "" && srcNormName == normName && srcFilm.Year > 0 && r.Year > 0 && srcFilm.Year == r.Year {
			level = "exact"
		}
		dups = append(dups, FilmImportDuplicate{
			Mid:        r.Mid,
			Name:       strings.TrimSpace(r.Name),
			Year:       r.Year,
			CName:      strings.TrimSpace(r.CName),
			Remarks:    strings.TrimSpace(r.Remarks),
			MatchLevel: level,
			Visible:    visibleMap[r.Mid],
		})
	}
	sort.Slice(dups, func(i, j int) bool {
		if dups[i].MatchLevel != dups[j].MatchLevel {
			return dups[i].MatchLevel == "exact"
		}
		if dups[i].Visible != dups[j].Visible {
			return dups[i].Visible
		}
		return dups[i].Mid > dups[j].Mid
	})
	return dups, nil
}

// PreviewFilmImport 单站只读预览影片资料、专属播放线路与目标站同片查重（不调用 appendPeerPlayRows）。
func (s *FilmService) PreviewFilmImport(ctx context.Context, sourceID string, sourceMid int64, targetSourceID string) (FilmImportPreviewResp, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sourceMid <= 0 {
		return FilmImportPreviewResp{}, errors.New("来源影片 ID 无效")
	}
	src, err := validateImportSource(sourceID)
	if err != nil {
		return FilmImportPreviewResp{}, err
	}

	targetSourceID = strings.TrimSpace(targetSourceID)
	if targetSourceID == "" {
		primary := sourcecatalog.CurrentPrimarySource()
		if primary == nil {
			return FilmImportPreviewResp{}, errors.New("暂无主站，无法进行目标站查重")
		}
		targetSourceID = primary.Id
	} else {
		if sourcecatalog.IsSourceDeleting(targetSourceID) {
			return FilmImportPreviewResp{}, errors.New("目标采集站正在删除中")
		}
		if sourcecatalog.FindCollectSourceById(targetSourceID) == nil {
			return FilmImportPreviewResp{}, errors.New("目标采集站不存在")
		}
	}
	if targetSourceID == src.Id {
		return FilmImportPreviewResp{}, errors.New("来源采集站与目标采集站不能相同")
	}

	srcRow, err := FindFilmIndex(sourceMid)
	if err != nil || srcRow.Mid <= 0 {
		return FilmImportPreviewResp{}, errors.New("来源影片不存在或已被删除")
	}
	lines, err := loadSingleSourcePreviewLines(src, srcRow.Mid)
	if err != nil {
		return FilmImportPreviewResp{}, err
	}
	dups, err := findTargetDuplicates(ctx, targetSourceID, src.Id, srcRow.Mid, srcRow)
	if err != nil {
		return FilmImportPreviewResp{}, err
	}

	var suggestedCid *int64
	if tree, treeErr := catalog.GetActiveCategoryTree(targetSourceID); treeErr == nil {
		suggestedCid = suggestCategoryIDByName(&tree, srcRow.CName, srcRow.OriginalCategory)
	}

	yearStr := ""
	if srcRow.Year > 0 {
		yearStr = fmt.Sprintf("%d", srcRow.Year)
	}
	scoreStr := ""
	if srcRow.Score > 0 {
		scoreStr = fmt.Sprintf("%g", srcRow.Score)
	}

	return FilmImportPreviewResp{
		SourceId:       src.Id,
		SourceName:     src.Name,
		SourceMid:      srcRow.Mid,
		TargetSourceId: targetSourceID,
		Detail: FilmImportPreviewDetail{
			Name:               strings.TrimSpace(srcRow.Name),
			SubTitle:           strings.TrimSpace(srcRow.SubTitle),
			Year:               yearStr,
			Area:               strings.TrimSpace(srcRow.Area),
			Language:           strings.TrimSpace(srcRow.Language),
			Remarks:            strings.TrimSpace(srcRow.Remarks),
			State:              strings.TrimSpace(srcRow.State),
			DbId:               srcRow.DbId,
			DbScore:            scoreStr,
			Hits:               srcRow.Hits,
			ClassTag:           strings.TrimSpace(srcRow.ClassTag),
			ReleaseDate:        strings.TrimSpace(srcRow.ReleaseDate),
			Initial:            strings.TrimSpace(srcRow.Initial),
			Director:           strings.TrimSpace(srcRow.Director),
			Actor:              strings.TrimSpace(srcRow.Actor),
			Writer:             strings.TrimSpace(srcRow.Writer),
			Picture:            strings.TrimSpace(srcRow.DisplayPicture()),
			PictureSlide:       strings.TrimSpace(srcRow.DisplayPictureSlide()),
			Blurb:              strings.TrimSpace(srcRow.Blurb),
			Content:            strings.TrimSpace(srcRow.Content),
			SourceCategoryName: strings.TrimSpace(srcRow.CName),
		},
		Lines:        lines,
		SuggestedCid: suggestedCid,
		Duplicates:   dups,
	}, nil
}
