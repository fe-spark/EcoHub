package banner

import (
	"context"
	"fmt"
	"strings"

	"server/internal/film/shared"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"

	"gorm.io/gorm"
)

const crossSearchOverflowSentinel int64 = -1

// searchNonPrimaryFilmMids 非主站分层检索：统一返回 mid 降序流式游标结果。
func searchNonPrimaryFilmMids(
	ctx context.Context,
	sourceID, keyword string,
	cursor int64,
	page *dto.Page,
) ([]int64, BannerFilmPaging, error) {
	conn := db.Mdb.WithContext(ctx)
	if cursor < 0 {
		cursor = 0
	}
	if keyword == "" {
		return streamNonPrimaryByPlaylistWindows(ctx, conn, sourceID, "", cursor, page)
	}

	sourceMids, exceeded, err := probeSmallNonPrimarySourceMids(conn, sourceID)
	if err != nil {
		return nil, BannerFilmPaging{}, err
	}
	if !exceeded {
		matched, err := filterNameMatchedMids(conn, sourceMids, keyword)
		if err != nil {
			return nil, BannerFilmPaging{}, err
		}
		allMids, err := filterActiveMidsDesc(conn, matched)
		if err != nil {
			return nil, BannerFilmPaging{}, err
		}
		mids, paging := sliceStreamMids(allMids, cursor, page)
		return mids, paging, nil
	}

	if cached, ok := readCrossSearchCachedMids(sourceID, keyword); ok {
		if len(cached) == 1 && cached[0] == crossSearchOverflowSentinel {
			return streamNonPrimaryByPlaylistWindows(ctx, conn, sourceID, keyword, cursor, page)
		}
		mids, paging := sliceStreamMids(cached, cursor, page)
		return mids, paging, nil
	}

	dialect := ""
	if conn.Dialector != nil {
		dialect = conn.Dialector.Name()
	}
	if dialect == "mysql" && shared.IsFilmNameFTSBackfillReady(conn) {
		if ftQuery, canUseFT := buildSafeBooleanFTQuery(keyword); canUseFT {
			return searchLargeSourceViaMySQLFTS(ctx, conn, sourceID, keyword, ftQuery, cursor, page)
		}
	}

	return streamNonPrimaryByPlaylistWindows(ctx, conn, sourceID, keyword, cursor, page)
}

func probeSmallNonPrimarySourceMids(conn *gorm.DB, sourceID string) ([]int64, bool, error) {
	var mids []int64
	if err := conn.Table(playlistFromWithIndex(conn)).
		Select("DISTINCT mid").
		Where("source_id = ? AND line_kind = ?", sourceID, model.LineKindPlay).
		Limit(crossSourceSmallCap + 1).
		Scan(&mids).Error; err != nil {
		return nil, false, err
	}
	if len(mids) > crossSourceSmallCap {
		return nil, true, nil
	}
	return mids, false, nil
}

func searchLargeSourceViaMySQLFTS(
	ctx context.Context,
	conn *gorm.DB,
	sourceID, keyword, ftQuery string,
	cursor int64,
	page *dto.Page,
) ([]int64, BannerFilmPaging, error) {
	if err := ctx.Err(); err != nil {
		return nil, BannerFilmPaging{}, err
	}
	needle := escapeBannerLikeNeedle(keyword)
	sfKey := fmt.Sprintf("fts-stream:%s:%s", sourceID, keyword)
	ch := crossSearchSF.DoChan(sfKey, func() (any, error) {
		if cached, ok := readCrossSearchCachedMids(sourceID, keyword); ok {
			return cached, nil
		}
		bgCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), crossSourceSingleflightWait)
		defer cancel()
		sfConn := db.Mdb.WithContext(bgCtx)

		sqlStr := "SELECT f.mid FROM " + model.TableFilmNameFTS + " AS f " +
			"WHERE MATCH(f.name) AGAINST(? IN BOOLEAN MODE) AND f.name LIKE ? ESCAPE '!' " +
			"AND EXISTS (SELECT 1 FROM " + model.TableFilmSourcePlaylist + " AS p FORCE INDEX (PRIMARY) " +
			"WHERE p.mid = f.mid AND p.source_id = ? AND p.line_kind = ?) LIMIT ?"
		var sfProbe []int64
		if err := sfConn.Raw(sqlStr, ftQuery, needle, sourceID, model.LineKindPlay, crossSourceRankedProbeLimit+1).
			Scan(&sfProbe).Error; err != nil {
			return nil, err
		}
		if len(sfProbe) > crossSourceRankedProbeLimit {
			overflow := []int64{crossSearchOverflowSentinel}
			writeCrossSearchCachedMids(sourceID, keyword, overflow)
			return overflow, nil
		}
		midsDesc, err := filterActiveMidsDesc(sfConn, sfProbe)
		if err != nil {
			return nil, err
		}
		writeCrossSearchCachedMids(sourceID, keyword, midsDesc)
		return midsDesc, nil
	})
	select {
	case <-ctx.Done():
		return nil, BannerFilmPaging{}, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, BannerFilmPaging{}, res.Err
		}
		if midsDesc, ok := res.Val.([]int64); ok && midsDesc != nil {
			if len(midsDesc) == 1 && midsDesc[0] == crossSearchOverflowSentinel {
				return streamNonPrimaryByPlaylistWindows(ctx, conn, sourceID, keyword, cursor, page)
			}
			mids, paging := sliceStreamMids(midsDesc, cursor, page)
			return mids, paging, nil
		}
	}

	return streamNonPrimaryByPlaylistWindows(ctx, conn, sourceID, keyword, cursor, page)
}

// finalizeStreamWindowPage 统一收敛流式窗口分页结果；未触发页长截断时直接推进至 scanCursor，避免下轮重复回扫已排查窗口。
func finalizeStreamWindowPage(collected []int64, exhausted bool, scanCursor int64, page *dto.Page) ([]int64, BannerFilmPaging) {
	truncated := len(collected) > page.PageSize
	hasMore := truncated || !exhausted
	mids := collected
	var nextCursor int64
	if truncated {
		mids = collected[:page.PageSize]
	}
	if hasMore {
		if truncated && len(mids) > 0 {
			nextCursor = mids[len(mids)-1]
		} else {
			nextCursor = scanCursor
		}
	}
	page.Total = 0
	page.PageCount = 0
	return mids, BannerFilmPaging{
		Page:       *page,
		Mode:       "stream",
		HasMore:    hasMore,
		NextCursor: nextCursor,
	}
}

func streamNonPrimaryByPlaylistWindows(
	ctx context.Context,
	conn *gorm.DB,
	sourceID, keyword string,
	cursor int64,
	page *dto.Page,
) ([]int64, BannerFilmPaging, error) {
	from := playlistFromWithIndex(conn)
	collected := make([]int64, 0, page.PageSize+1)
	scanCursor := cursor
	exhausted := false

	for windows := 0; windows < crossSourceStreamMaxWindows && len(collected) <= page.PageSize; windows++ {
		if ctx.Err() != nil {
			return nil, BannerFilmPaging{}, ctx.Err()
		}
		q := conn.Table(from).
			Select("DISTINCT mid").
			Where("source_id = ? AND line_kind = ?", sourceID, model.LineKindPlay)
		if scanCursor > 0 {
			q = q.Where("mid < ?", scanCursor)
		}
		var windowMids []int64
		if err := q.Order("mid DESC").Limit(crossSourceStreamWindowSize).Scan(&windowMids).Error; err != nil {
			return nil, BannerFilmPaging{}, err
		}
		if len(windowMids) == 0 {
			exhausted = true
			break
		}
		scanCursor = windowMids[len(windowMids)-1]

		candidates := windowMids
		if keyword != "" {
			var err error
			candidates, err = filterNameMatchedMids(conn, windowMids, keyword)
			if err != nil {
				return nil, BannerFilmPaging{}, err
			}
		}
		activeMids, err := filterActiveMidsDesc(conn, candidates)
		if err != nil {
			return nil, BannerFilmPaging{}, err
		}
		collected = append(collected, activeMids...)
		if len(windowMids) < crossSourceStreamWindowSize {
			exhausted = true
			break
		}
	}

	mids, paging := finalizeStreamWindowPage(collected, exhausted, scanCursor, page)
	return mids, paging, nil
}

func escapeBannerPrefixNeedle(s string) string {
	s = strings.ReplaceAll(s, "!", "!!")
	s = strings.ReplaceAll(s, "%", "!%")
	s = strings.ReplaceAll(s, "_", "!_")
	return s + "%"
}

type sourcePlaylistSummary struct {
	LineCount      int
	EpisodeSummary string
}

func loadSourcePlaylistSummaries(ctx context.Context, sourceID string, mids []int64) (map[int64]sourcePlaylistSummary, error) {
	out := make(map[int64]sourcePlaylistSummary, len(mids))
	if sourceID == "" || len(mids) == 0 || db.Mdb == nil {
		return out, nil
	}
	type plRow struct {
		Mid          int64
		GroupIndex   int
		EpisodeCount int
		LastEpisode  string
	}
	var rows []plRow
	if err := db.Mdb.WithContext(ctx).
		Table(model.TableFilmSourcePlaylist).
		Select("mid, group_index, episode_count, last_episode").
		Where("mid IN ? AND source_id = ? AND line_kind = ?", mids, sourceID, model.LineKindPlay).
		Order("mid ASC, group_index ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	bestEpCount := make(map[int64]int, len(mids))
	for _, r := range rows {
		cur := out[r.Mid]
		cur.LineCount++
		if r.EpisodeCount > bestEpCount[r.Mid] || (cur.EpisodeSummary == "" && strings.TrimSpace(r.LastEpisode) != "") {
			bestEpCount[r.Mid] = r.EpisodeCount
			ep := strings.TrimSpace(r.LastEpisode)
			if ep == "" && r.EpisodeCount > 0 {
				ep = fmt.Sprintf("%d集", r.EpisodeCount)
			}
			if ep != "" {
				cur.EpisodeSummary = ep
			}
		}
		out[r.Mid] = cur
	}
	return out, nil
}
