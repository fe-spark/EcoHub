package banner

import (
	"context"
	"strings"

	filmshared "server/internal/film/shared"
	"server/internal/film/snapshot"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/sourcecatalog"
)

// BannerFilmOption 轮播选片弹窗使用的采集站影片摘要。
type BannerFilmOption struct {
	Mid            int64   `json:"id"`
	Name           string  `json:"name"`
	CName          string  `json:"cName"`
	Year           int64   `json:"year"`
	Remarks        string  `json:"remarks"`
	Picture        string  `json:"picture"`
	PictureSlide   string  `json:"pictureSlide"`
	Area           string  `json:"area"`
	Director       string  `json:"director"`
	Actor          string  `json:"actor"`
	Score          float64 `json:"score"`
	Hits           int64   `json:"hits"`
	LineCount      int     `json:"lineCount"`
	EpisodeSummary string  `json:"episodeSummary"`
}

func escapeBannerLikeNeedle(s string) string {
	s = strings.ReplaceAll(s, "!", "!!")
	s = strings.ReplaceAll(s, "%", "!%")
	s = strings.ReplaceAll(s, "_", "!_")
	return "%" + s + "%"
}

// SearchBannerFilmOptions 按指定采集站直查可供轮播选取的影片列表（需在该站有播放线路）。
func SearchBannerFilmOptions(ctx context.Context, sourceID, keyword string, page *dto.Page) ([]BannerFilmOption, error) {
	list, _, err := SearchBannerFilmOptionsWithCursor(ctx, sourceID, keyword, 0, page)
	return list, err
}

// SearchBannerFilmOptionsWithCursor 按指定采集站以游标流式检索影片（全站点统一返回 stream 模式）。
func SearchBannerFilmOptionsWithCursor(
	ctx context.Context,
	sourceID, keyword string,
	cursor int64,
	page *dto.Page,
) ([]BannerFilmOption, BannerFilmPaging, error) {
	sourceID = strings.TrimSpace(sourceID)
	keyword = strings.TrimSpace(keyword)
	if cursor < 0 {
		cursor = 0
	}
	if page == nil {
		page = &dto.Page{Current: 1, PageSize: 10}
	}
	if page.Current <= 0 {
		page.Current = 1
	}
	if page.PageSize <= 0 {
		page.PageSize = 10
	}

	primary := sourcecatalog.CurrentPrimarySource()
	isPrimarySource := primary != nil && strings.TrimSpace(primary.Id) == sourceID
	maxSize := 50
	if !isPrimarySource {
		maxSize = crossSourceMaxPageSize
	}
	if page.PageSize > maxSize {
		page.PageSize = maxSize
	}

	if sourceID == "" || db.Mdb == nil {
		page.Total = 0
		page.PageCount = 0
		return []BannerFilmOption{}, BannerFilmPaging{Page: *page, Mode: "stream", HasMore: false}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var (
		mids   []int64
		paging = BannerFilmPaging{Page: *page, Mode: "stream"}
	)
	handled := false
	if isPrimarySource {
		if fastMids, hasMore, nextCursor, ok := snapshot.StreamPrimarySourceFilmMids(sourceID, keyword, cursor, page.PageSize); ok {
			handled = true
			page.Total = 0
			page.PageCount = 0
			mids = fastMids
			paging = BannerFilmPaging{
				Page:       *page,
				Mode:       "stream",
				HasMore:    hasMore,
				NextCursor: nextCursor,
			}
		}
	} else {
		var err error
		mids, paging, err = searchNonPrimaryFilmMids(ctx, sourceID, keyword, cursor, page)
		if err != nil {
			return nil, BannerFilmPaging{}, err
		}
		handled = true
	}

	const selectCols = "mid, first_source_id, db_id, pid, name, c_name, year, remarks, picture, picture_slide, custom_picture, custom_picture_slide, is_custom_picture, area, director, actor, score, hits"
	type row struct {
		Mid                int64
		FirstSourceId      string
		DbId               int64
		Pid                int64
		Name               string
		CName              string
		Year               int64
		Remarks            string
		Picture            string
		PictureSlide       string
		CustomPicture      string
		CustomPictureSlide string
		IsCustomPicture    bool
		Area               string
		Director           string
		Actor              string
		Score              float64
		Hits               int64
	}
	var rows []row

	if !handled {
		query := db.Mdb.WithContext(ctx).Model(&model.FilmIndex{}).
			Where(model.FilmHasPlaySourceSQL(), sourceID, model.LineKindPlay)
		if keyword != "" {
			if len([]rune(keyword)) < 2 {
				prefix := escapeBannerPrefixNeedle(keyword)
				query = query.Where("name LIKE ? ESCAPE '!'", prefix)
			} else {
				needle := escapeBannerLikeNeedle(keyword)
				query = query.Where(
					"(name LIKE ? ESCAPE '!' OR sub_title LIKE ? ESCAPE '!' OR actor LIKE ? ESCAPE '!' OR director LIKE ? ESCAPE '!')",
					needle, needle, needle, needle,
				)
			}
		}
		if cursor > 0 {
			query = query.Where("mid < ?", cursor)
		}
		var probed []int64
		if err := query.
			Select("mid").
			Order("mid DESC").
			Limit(page.PageSize + 1).
			Pluck("mid", &probed).Error; err != nil {
			return nil, BannerFilmPaging{}, err
		}
		hasMore := len(probed) > page.PageSize
		if hasMore {
			mids = probed[:page.PageSize]
		} else {
			mids = probed
		}
		var nextCursor int64
		if hasMore && len(mids) > 0 {
			nextCursor = mids[len(mids)-1]
		}
		page.Total = 0
		page.PageCount = 0
		paging = BannerFilmPaging{
			Page:       *page,
			Mode:       "stream",
			HasMore:    hasMore,
			NextCursor: nextCursor,
		}
	}
	if len(mids) == 0 {
		return []BannerFilmOption{}, paging, nil
	}
	if err := db.Mdb.WithContext(ctx).Model(&model.FilmIndex{}).
		Select(selectCols).
		Where("mid IN ?", mids).
		Find(&rows).Error; err != nil {
		return nil, BannerFilmPaging{}, err
	}
	byMid := make(map[int64]row, len(rows))
	for _, r := range rows {
		byMid[r.Mid] = r
	}
	orderedRows := make([]row, 0, len(mids))
	for _, id := range mids {
		if r, ok := byMid[id]; ok {
			orderedRows = append(orderedRows, r)
		}
	}
	rows = orderedRows

	summaryByMid, err := loadSourcePlaylistSummaries(ctx, sourceID, mids)
	if err != nil {
		return nil, BannerFilmPaging{}, err
	}

	posters := make([]model.FilmListSnapshot, 0, len(rows))
	for _, r := range rows {
		pic := strings.TrimSpace(r.Picture)
		if r.IsCustomPicture && strings.TrimSpace(r.CustomPicture) != "" {
			pic = strings.TrimSpace(r.CustomPicture)
		}
		slide := strings.TrimSpace(r.PictureSlide)
		if r.IsCustomPicture && strings.TrimSpace(r.CustomPictureSlide) != "" {
			slide = strings.TrimSpace(r.CustomPictureSlide)
		}
		posters = append(posters, model.FilmListSnapshot{
			Mid:             r.Mid,
			SourceId:        r.FirstSourceId,
			DbId:            r.DbId,
			Name:            r.Name,
			Pid:             r.Pid,
			Picture:         pic,
			PictureSlide:    slide,
			IsCustomPicture: r.IsCustomPicture,
		})
	}

	posterByMid := make(map[int64]model.FilmListSnapshot, len(posters))
	for _, snap := range filmshared.ApplyPosterSourcePictures(posters) {
		posterByMid[snap.Mid] = snap
	}

	out := make([]BannerFilmOption, 0, len(rows))
	for _, r := range rows {
		pic := strings.TrimSpace(r.Picture)
		if r.IsCustomPicture && strings.TrimSpace(r.CustomPicture) != "" {
			pic = strings.TrimSpace(r.CustomPicture)
		}
		slide := strings.TrimSpace(r.PictureSlide)
		if r.IsCustomPicture && strings.TrimSpace(r.CustomPictureSlide) != "" {
			slide = strings.TrimSpace(r.CustomPictureSlide)
		}
		if snap, ok := posterByMid[r.Mid]; ok {
			pic = strings.TrimSpace(snap.DisplayPicture())
			slide = strings.TrimSpace(snap.DisplayPictureSlide())
		}
		if slide == pic {
			slide = ""
		}
		plSummary := summaryByMid[r.Mid]
		out = append(out, BannerFilmOption{
			Mid:            r.Mid,
			Name:           strings.TrimSpace(r.Name),
			CName:          strings.TrimSpace(r.CName),
			Year:           r.Year,
			Remarks:        strings.TrimSpace(r.Remarks),
			Picture:        pic,
			PictureSlide:   slide,
			Area:           strings.TrimSpace(r.Area),
			Director:       strings.TrimSpace(r.Director),
			Actor:          strings.TrimSpace(r.Actor),
			Score:          r.Score,
			Hits:           r.Hits,
			LineCount:      plSummary.LineCount,
			EpisodeSummary: plSummary.EpisodeSummary,
		})
	}
	return out, paging, nil
}
