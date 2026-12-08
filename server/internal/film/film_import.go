package film

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"server/internal/film/catalog"
	"server/internal/film/shared"
	"server/internal/film/snapshot"
	"server/internal/film/writer"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/sourcecatalog"
)

// FilmImportOverrides 管理员在导入确认或编辑表单中允许覆盖的字段白名单。
type FilmImportOverrides struct {
	Name               *string `json:"name"`
	SubTitle           *string `json:"subTitle"`
	Year               *string `json:"year"`
	Area               *string `json:"area"`
	Language           *string `json:"language"`
	Remarks            *string `json:"remarks"`
	State              *string `json:"state"`
	DbId               *int64  `json:"dbId"`
	DbScore            *string `json:"dbScore"`
	Hits               *int64  `json:"hits"`
	ClassTag           *string `json:"classTag"`
	Director           *string `json:"director"`
	Actor              *string `json:"actor"`
	Writer             *string `json:"writer"`
	ReleaseDate        *string `json:"releaseDate"`
	Initial            *string `json:"initial"`
	Blurb              *string `json:"blurb"`
	Content            *string `json:"content"`
	Picture            *string `json:"picture"`
	PictureSlide       *string `json:"pictureSlide"`
	CustomPicture      *string `json:"customPicture"`
	CustomPictureSlide *string `json:"customPictureSlide"`
	IsCustomPicture    *bool   `json:"isCustomPicture"`
}

// FilmImportCustomLine 影片新建抽屉修改后提交的自定义播放线路。
type FilmImportCustomLine struct {
	Name  string               `json:"name"`
	Links []model.MovieUrlInfo `json:"links"`
}

// FilmImportReq 跨站导入请求体。
type FilmImportReq struct {
	ExpectedPrimaryId    string                 `json:"expectedPrimaryId"`
	SourceId             string                 `json:"sourceId"`
	SourceMid            int64                  `json:"sourceMid"`
	SelectedGroupIndices []int                  `json:"selectedGroupIndices"`
	CustomLines          []FilmImportCustomLine `json:"customLines"`
	SyncLineNames        []string               `json:"syncLineNames"`
	AutoSync             *bool                  `json:"autoSync"`
	Cid                  int64                  `json:"cid"`
	Pid                  int64                  `json:"pid"`
	CName                string                 `json:"cName"`
	Overrides            *FilmImportOverrides   `json:"overrides"`
	ForceCreate          bool                   `json:"forceCreate"`
}

// FilmImportResp 跨站导入结果。
type FilmImportResp struct {
	Imported bool  `json:"imported"`
	Mid      int64 `json:"mid"`
	Reused   bool  `json:"reused"`
}

func applyImportOverrides(detail *model.MovieDetail, ov *FilmImportOverrides) {
	if detail == nil || ov == nil {
		return
	}
	assignTrimmed := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	assignTrimmed(&detail.Name, ov.Name)
	assignTrimmed(&detail.SubTitle, ov.SubTitle)
	assignTrimmed(&detail.Year, ov.Year)
	assignTrimmed(&detail.Area, ov.Area)
	assignTrimmed(&detail.Language, ov.Language)
	assignTrimmed(&detail.Remarks, ov.Remarks)
	assignTrimmed(&detail.State, ov.State)
	if ov.DbId != nil {
		detail.DbId = *ov.DbId
	}
	assignTrimmed(&detail.DbScore, ov.DbScore)
	if ov.Hits != nil {
		detail.Hits = *ov.Hits
	}
	assignTrimmed(&detail.ClassTag, ov.ClassTag)
	assignTrimmed(&detail.Director, ov.Director)
	assignTrimmed(&detail.Actor, ov.Actor)
	assignTrimmed(&detail.Writer, ov.Writer)
	assignTrimmed(&detail.ReleaseDate, ov.ReleaseDate)
	assignTrimmed(&detail.Initial, ov.Initial)
	assignTrimmed(&detail.Blurb, ov.Blurb)
	assignTrimmed(&detail.Content, ov.Content)
	assignTrimmed(&detail.Picture, ov.Picture)
	assignTrimmed(&detail.PictureSlide, ov.PictureSlide)
	assignTrimmed(&detail.CustomPicture, ov.CustomPicture)
	assignTrimmed(&detail.CustomPictureSlide, ov.CustomPictureSlide)
	if ov.IsCustomPicture != nil {
		detail.IsCustomPicture = *ov.IsCustomPicture
		if !*ov.IsCustomPicture {
			detail.CustomPicture = ""
			detail.CustomPictureSlide = ""
		} else if detail.CustomPicture == "" {
			detail.CustomPicture = detail.Picture
		}
	}
}

func buildImportPlayGroups(src *model.FilmSource, sourceMid int64, req FilmImportReq) ([]string, [][]model.MovieUrlInfo, []string, error) {
	if len(req.CustomLines) > 0 {
		playFrom := make([]string, 0, len(req.CustomLines))
		playList := make([][]model.MovieUrlInfo, 0, len(req.CustomLines))
		for idx, line := range req.CustomLines {
			clean := make([]model.MovieUrlInfo, 0, len(line.Links))
			for _, l := range line.Links {
				u := strings.TrimSpace(l.Link)
				if u == "" {
					continue
				}
				ep := strings.TrimSpace(l.Episode)
				if ep == "" {
					ep = fmt.Sprintf("第%d集", len(clean)+1)
				}
				clean = append(clean, model.MovieUrlInfo{Episode: ep, Link: u})
			}
			if len(clean) == 0 {
				continue
			}
			name := strings.TrimSpace(line.Name)
			if name == "" {
				name = fmt.Sprintf("线路%d", idx+1)
			}
			playFrom = append(playFrom, name)
			playList = append(playList, clean)
		}
		if len(playList) == 0 {
			return nil, nil, nil, errors.New("请至少保留一条有效播放链接")
		}
		return playFrom, playList, playFrom, nil
	}

	if len(req.SelectedGroupIndices) == 0 {
		return nil, nil, nil, errors.New("请至少选择一条播放线路")
	}
	available, err := loadSingleSourcePreviewLines(src, sourceMid)
	if err != nil {
		return nil, nil, nil, err
	}
	byIdx := make(map[int]FilmImportPreviewLine, len(available))
	for _, line := range available {
		byIdx[line.GroupIndex] = line
	}
	seenIdx := make(map[int]struct{}, len(req.SelectedGroupIndices))
	playFrom := make([]string, 0, len(req.SelectedGroupIndices))
	playList := make([][]model.MovieUrlInfo, 0, len(req.SelectedGroupIndices))
	for _, gIdx := range req.SelectedGroupIndices {
		if _, dup := seenIdx[gIdx]; dup {
			continue
		}
		seenIdx[gIdx] = struct{}{}
		line, ok := byIdx[gIdx]
		if !ok || len(line.Links) == 0 {
			return nil, nil, nil, fmt.Errorf("所选播放线路 #%d 不存在或无有效链接", gIdx)
		}
		playFrom = append(playFrom, line.GroupName)
		playList = append(playList, line.Links)
	}
	if len(playList) == 0 {
		return nil, nil, nil, errors.New("请至少选择一条有效播放线路")
	}
	return playFrom, playList, playFrom, nil
}

// ImportFilm 将指定非主站的单部影片按选定主站分类和播放线路导入当前主站。
func (s *FilmService) ImportFilm(ctx context.Context, req FilmImportReq) (FilmImportResp, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	expectedPrimary := strings.TrimSpace(req.ExpectedPrimaryId)
	if expectedPrimary == "" {
		return FilmImportResp{}, sourcecatalog.ErrPrimaryMismatch
	}
	primary := sourcecatalog.CurrentPrimarySource()
	if primary == nil {
		return FilmImportResp{}, errors.New("暂无主站，无法导入影片")
	}
	if expectedPrimary != primary.Id {
		return FilmImportResp{}, sourcecatalog.ErrPrimaryMismatch
	}

	src, err := validateImportSource(req.SourceId)
	if err != nil {
		return FilmImportResp{}, err
	}
	if src.Id == primary.Id {
		return FilmImportResp{}, errors.New("不能从当前主站导入到主站自身")
	}
	if req.SourceMid <= 0 {
		return FilmImportResp{}, errors.New("来源影片 ID 无效")
	}
	if req.Cid <= 0 || req.Cid >= catalog.SyntheticRootTypeOffset {
		return FilmImportResp{}, errors.New("请选择有效的当前主站子分类")
	}

	tree, err := catalog.GetActiveCategoryTree(primary.Id)
	if err != nil {
		return FilmImportResp{}, err
	}
	catNode, resolvedPid, ok := resolveActiveCategoryNode(&tree, req.Cid)
	if !ok {
		return FilmImportResp{}, errors.New("所选主站分类不存在或已隐藏，请重新选择")
	}

	srcRow, err := FindFilmIndex(req.SourceMid)
	if err != nil || srcRow.Mid <= 0 {
		return FilmImportResp{}, errors.New("来源影片不存在或已被删除")
	}
	detail, err := s.loadStoredMovieDetail(srcRow)
	if err != nil {
		return FilmImportResp{}, err
	}
	detail.RawCid = 0
	detail.RawPid = 0
	detail.SourceId = primary.Id
	detail.Cid = catNode.Id
	detail.Pid = resolvedPid
	detail.CName = catNode.Name
	detail.Picture = strings.TrimSpace(srcRow.DisplayPicture())
	detail.PictureSlide = strings.TrimSpace(srcRow.DisplayPictureSlide())
	detail.IsCustomPicture = false
	detail.CustomPicture = ""
	detail.CustomPictureSlide = ""

	applyImportOverrides(&detail, req.Overrides)
	if strings.TrimSpace(detail.Name) == "" {
		return FilmImportResp{}, errors.New("影片名称不能为空")
	}
	if strings.TrimSpace(detail.Blurb) == "" {
		detail.Blurb = detail.Content
	}

	playFrom, playList, defaultLineNames, err := buildImportPlayGroups(src, srcRow.Mid, req)
	if err != nil {
		return FilmImportResp{}, err
	}
	detail.PlayFrom = playFrom
	detail.PlayList = playList
	if !shared.HasPlayableLinks(detail) {
		return FilmImportResp{}, errors.New("影片必须包含至少一条有效播放链接")
	}
	autoSync := true
	if req.AutoSync != nil {
		autoSync = *req.AutoSync
	}
	syncLineNames := req.SyncLineNames
	if len(syncLineNames) == 0 {
		syncLineNames = defaultLineNames
	}
	syncLinesJSON := shared.BuildImportSyncLinesJSON(syncLineNames)
	if len([]rune(syncLinesJSON)) > shared.MaxImportSyncLinesRunes {
		return FilmImportResp{}, errors.New("所选追更线路名称过长，请减少勾选数量")
	}
	preserveRemarks := req.Overrides != nil && req.Overrides.Remarks != nil && strings.TrimSpace(*req.Overrides.Remarks) != ""

	now := time.Now()
	nowStr := now.Format(time.DateTime)
	detail.UpdateTime = nowStr
	detail.AddTime = now.Unix()

	var (
		savedMid int64
		reused   bool
	)
	err = snapshot.WithPrimaryMutation(func(_ bool) error {
		curPrimary := sourcecatalog.CurrentPrimarySource()
		if curPrimary == nil || curPrimary.Id != expectedPrimary {
			return sourcecatalog.ErrPrimaryMismatch
		}
		if !req.ForceCreate && db.Mdb != nil {
			var existing model.FilmIndex
			if findErr := db.Mdb.Where(
				"deleted_at IS NULL AND first_source_id = ? AND import_source_id = ? AND import_source_mid = ?",
				curPrimary.Id, src.Id, srcRow.Mid,
			).First(&existing).Error; findErr == nil && existing.Mid > 0 {
				savedMid = existing.Mid
				reused = true
				return nil
			}
		}

		detail.Id = nextManualSourceMid(now)
		mid, saveErr := writer.SaveDetailWithOptions(curPrimary.Id, detail, writer.SaveDetailOptions{
			PublishSnapshot: false,
			ImportSourceId:  src.Id,
			ImportSourceMid: srcRow.Mid,
			ImportAutoSync:  &autoSync,
			ImportSyncLines: syncLinesJSON,
			PreserveRemarks: preserveRemarks,
			UpdateReason:    "跨站导入",
		})
		if saveErr != nil {
			return saveErr
		}
		savedMid = mid
		return nil
	})
	if err != nil {
		return FilmImportResp{}, err
	}
	if savedMid > 0 && !reused {
		_, _, _ = snapshot.UpsertActiveSnapshotsByMids(savedMid)
	}

	return FilmImportResp{
		Imported: true,
		Mid:      savedMid,
		Reused:   reused,
	}, nil
}
