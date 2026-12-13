package user

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"server/internal/film/snapshot"
	"server/internal/httpx"
	"server/internal/infra/db"
	"server/internal/mediaproxy"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/taxonomy"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func positiveID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, err == nil && id > 0
}

type watchItem struct {
	Unavailable bool `json:"unavailable,omitempty"`
	model.WatchProgress
	Name    string `json:"name"`
	Picture string `json:"picture"`
}

type favoriteItem struct {
	Unavailable bool `json:"unavailable,omitempty"`
	model.Favorite
	Name    string `json:"name"`
	Picture string `json:"picture"`
}

func libraryRequest(c *gin.Context) (*gorm.DB, uint, bool) {
	claims, ok := httpx.CurrentClaims(c)
	if !ok {
		dto.CustomResult(http.StatusUnauthorized, dto.FAILED, nil, "请先登录", c)
		return nil, 0, false
	}
	return db.Mdb.WithContext(c.Request.Context()), claims.UserID, true
}

func libraryFilmMetadata(conn *gorm.DB, mids []int64) (map[int64]model.FilmIndex, error) {
	byID := make(map[int64]model.FilmIndex, len(mids))
	if len(mids) == 0 {
		return byID, nil
	}
	var rows []model.FilmIndex
	if err := conn.Select("mid", "name", "picture", "custom_picture", "is_custom_picture", "first_source_id", "category_key", "root_category_key", "cid", "pid").Where("mid IN ?", mids).Find(&rows).Error; err != nil {
		return nil, err
	}
	visibility := make(map[string]func(string, string, int64, int64) bool)
	for _, film := range rows {
		visible := visibility[film.FirstSourceId]
		if visible == nil {
			visible = snapshot.SourceCategoryVisibility(film.FirstSourceId)
			visibility[film.FirstSourceId] = visible
		}
		if !taxonomy.IsCategoryVisible(film.Cid, film.Pid) ||
			!visible(film.CategoryKey, film.RootCategoryKey, film.Cid, film.Pid) {
			continue
		}
		byID[film.Mid] = film
	}
	return byID, nil
}

func libraryPage(c *gin.Context, q *gorm.DB, table string) (*gorm.DB, int64, error) {
	page := dto.GetPageParams(c)
	size := min(100, max(1, page.PageSize))
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(keyword)
		q = q.Where(table+".mid IN (?)", q.Session(&gorm.Session{NewDB: true}).Model(&model.FilmIndex{}).Select("mid").Where("name LIKE ? ESCAPE '!'", "%"+escaped+"%"))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	return q.Offset((min(1000000, max(1, page.Current)) - 1) * size).Limit(size), total, nil
}

func (h *UserHandler) RemoveLibraryItems(c *gin.Context) {
	conn, uid, ok := libraryRequest(c)
	if !ok {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if c.ShouldBindJSON(&req) != nil || len(req.IDs) > 100 || req.All == (len(req.IDs) > 0) {
		dto.Failed("请选择要移除的记录", c)
		return
	}
	q := conn.Where("user_id = ?", uid)
	if !req.All {
		ids := make([]int64, 0, len(req.IDs))
		for _, raw := range req.IDs {
			id, valid := positiveID(raw)
			if !valid {
				dto.Failed("影片编号无效", c)
				return
			}
			ids = append(ids, id)
		}
		q = q.Where("mid IN ?", ids)
	}
	var target any = &model.WatchProgress{}
	if strings.HasSuffix(c.FullPath(), "/favorites/remove") {
		target = &model.Favorite{}
	}
	if err := q.Delete(target).Error; err != nil {
		dto.Failed("移除失败", c)
		return
	}
	dto.SuccessOnlyMsg("已移除", c)
}

func (h *UserHandler) WatchHistory(c *gin.Context) {
	conn, uid, ok := libraryRequest(c)
	if !ok {
		return
	}
	q := conn.Where("user_id = ?", uid)
	if raw := c.Query("mid"); raw != "" {
		mid, valid := positiveID(raw)
		if !valid {
			dto.Failed("影片编号无效", c)
			return
		}
		q = q.Where("mid = ?", mid)
	}
	var rows []model.WatchProgress
	var total int64
	paged := c.Query("current") != ""
	if paged {
		var err error
		q, total, err = libraryPage(c, q.Model(&model.WatchProgress{}), model.TableWatchProgress)
		if err != nil {
			dto.Failed("无法读取观看历史", c)
			return
		}
	} else {
		q = q.Limit(200)
	}
	if err := q.Order("updated_at DESC, mid DESC").Find(&rows).Error; err != nil {
		dto.Failed("无法读取观看历史", c)
		return
	}
	mids := make([]int64, 0, len(rows))
	for _, row := range rows {
		mids = append(mids, row.Mid)
	}
	films, err := libraryFilmMetadata(conn, mids)
	if err != nil {
		dto.Failed("无法读取影片信息", c)
		return
	}
	out := make([]watchItem, 0, len(rows))
	for _, row := range rows {
		if film, exists := films[row.Mid]; exists {
			out = append(out, watchItem{false, row, film.Name, mediaproxy.WrapMediaURL(film.DisplayPicture())})
		} else if paged {
			out = append(out, watchItem{Unavailable: true, Name: "影片已下架", WatchProgress: model.WatchProgress{Mid: row.Mid, UpdatedAt: row.UpdatedAt}})
		}
	}
	if paged {
		dto.Success(gin.H{"list": out, "total": total}, "获取成功", c)
		return
	}
	dto.Success(out, "获取成功", c)
}

var errProgressConflict = errors.New("观看进度已在其他设备更新")

func updateWatchProgress(conn *gorm.DB, progress *model.WatchProgress, base string) error {
	if base == "" {
		result := conn.Clauses(clause.OnConflict{DoNothing: true}).Create(progress)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errProgressConflict
		}
		return nil
	}
	result := conn.Model(&model.WatchProgress{}).
		Where("user_id = ? AND mid = ? AND revision = ?", progress.UserID, progress.Mid, base).
		Updates(map[string]any{
			"source_id": progress.SourceID, "episode_index": progress.EpisodeIndex,
			"episode": progress.Episode, "current_time": progress.CurrentTime,
			"duration": progress.Duration, "revision": progress.Revision, "updated_at": progress.UpdatedAt,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errProgressConflict
	}
	return nil
}

func withLibraryPolicy(conn *gorm.DB, uid uint, fn func(*gorm.DB, retentionPolicy) error) error {
	return conn.Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, uid).Error; err != nil {
			return err
		}
		settings, err := getViewerSettings(tx)
		if err != nil {
			return err
		}
		p, err := policyFor(settings)
		if err != nil {
			return err
		}
		if settings.Retention == "" {
			p.HistoryLimit = 0
		}
		return fn(tx, p)
	})
}

func saveProgress(conn *gorm.DB, progress *model.WatchProgress, base string) error {
	if base != "" {
		return updateWatchProgress(conn, progress, base)
	}
	return withLibraryPolicy(conn, progress.UserID, func(tx *gorm.DB, p retentionPolicy) error {
		if err := updateWatchProgress(tx, progress, ""); err != nil {
			return err
		}
		_, err := trimHistory(tx, progress.UserID, p.HistoryLimit, time.Time{})
		return err
	})
}

func (h *UserHandler) SaveWatchProgress(c *gin.Context) {
	conn, uid, ok := libraryRequest(c)
	if !ok {
		return
	}
	mid, valid := positiveID(c.Param("mid"))
	var req struct {
		model.WatchProgress
		BaseRevision string `json:"baseRevision"`
	}
	if !valid || c.ShouldBindJSON(&req) != nil || req.EpisodeIndex < 0 || req.EpisodeIndex > 100000 ||
		len(req.SourceID) > 96 || utf8.RuneCountInString(req.Episode) > 128 || len(req.BaseRevision) > 64 ||
		req.CurrentTime < 0 || req.Duration < 0 || req.CurrentTime > 864000 || req.Duration > 864000 ||
		math.IsNaN(req.CurrentTime) || math.IsNaN(req.Duration) {
		dto.Failed("播放进度参数无效", c)
		return
	}
	progress := req.WatchProgress
	progress.UserID, progress.Mid, progress.UpdatedAt = uid, mid, time.Now()
	revision, err := utils.RandomString(32)
	if err != nil {
		dto.Failed("无法保存观看进度", c)
		return
	}
	progress.Revision = revision
	if req.BaseRevision == "" {
		films, err := libraryFilmMetadata(conn, []int64{mid})
		if err != nil || len(films) == 0 {
			dto.Failed("无法读取影片信息", c)
			return
		}
	}
	if err := saveProgress(conn, &progress, req.BaseRevision); err != nil {
		if errors.Is(err, errProgressConflict) {
			dto.CustomResult(http.StatusConflict, http.StatusConflict, nil, err.Error(), c)
			return
		}
		dto.Failed("无法保存观看进度", c)
		return
	}
	dto.Success(progress, "已保存", c)
}

func (h *UserHandler) ClearWatchHistory(c *gin.Context) {
	h.deleteWatchProgress(c, false)
}

func (h *UserHandler) RemoveWatchProgress(c *gin.Context) {
	h.deleteWatchProgress(c, true)
}

func (h *UserHandler) deleteWatchProgress(c *gin.Context, single bool) {
	conn, uid, ok := libraryRequest(c)
	if !ok {
		return
	}
	q := conn.Where("user_id = ?", uid)
	if single {
		mid, valid := positiveID(c.Param("mid"))
		if !valid {
			dto.Failed("影片编号无效", c)
			return
		}
		q = q.Where("mid = ?", mid)
	}
	if err := q.Delete(&model.WatchProgress{}).Error; err != nil {
		dto.Failed("无法删除观看历史", c)
		return
	}
	dto.SuccessOnlyMsg("已删除", c)
}

func (h *UserHandler) Favorites(c *gin.Context) {
	conn, uid, ok := libraryRequest(c)
	if !ok {
		return
	}
	q := conn.Model(&model.Favorite{}).Where("user_id = ?", uid)
	if raw := c.Query("mid"); raw != "" {
		mid, valid := positiveID(raw)
		if !valid {
			dto.Failed("影片编号无效", c)
			return
		}
		q = q.Where("mid = ?", mid)
		if c.Query("statusOnly") == "1" {
			var id int64
			if err := q.Limit(1).Pluck("mid", &id).Error; err != nil {
				dto.Failed("无法读取收藏", c)
				return
			}
			dto.Success(gin.H{"saved": id == mid}, "获取成功", c)
			return
		}
	}
	q, total, err := libraryPage(c, q, model.TableFavorite)
	var rows []model.Favorite
	if err != nil || q.Order("created_at DESC, mid DESC").Find(&rows).Error != nil {
		dto.Failed("无法读取收藏", c)
		return
	}
	mids := make([]int64, 0, len(rows))
	for _, row := range rows {
		mids = append(mids, row.Mid)
	}
	films, err := libraryFilmMetadata(conn, mids)
	if err != nil {
		dto.Failed("无法读取影片信息", c)
		return
	}
	out := make([]favoriteItem, 0, len(rows))
	for _, row := range rows {
		film, exists := films[row.Mid]
		if !exists {
			out = append(out, favoriteItem{Favorite: row, Unavailable: true, Name: "影片已下架"})
			continue
		}
		out = append(out, favoriteItem{false, row, film.Name, mediaproxy.WrapMediaURL(film.DisplayPicture())})
	}
	dto.Success(gin.H{"list": out, "total": total}, "获取成功", c)
}

var errFavoriteLimit = errors.New("收藏已达上限，请先移除部分收藏")

func addFavorite(conn *gorm.DB, uid uint, mid int64) error {
	return withLibraryPolicy(conn, uid, func(tx *gorm.DB, p retentionPolicy) error {
		if p.FavoriteLimit > 0 {
			var count int64
			q := tx.Model(&model.Favorite{}).Where("user_id = ?", uid)
			if err := q.Count(&count).Error; err != nil {
				return err
			}
			if count >= int64(p.FavoriteLimit) {
				if err := q.Where("mid = ?", mid).Count(&count).Error; err != nil {
					return err
				}
				if count > 0 {
					return nil
				}
				return errFavoriteLimit
			}
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Favorite{UserID: uid, Mid: mid}).Error
	})
}

func (h *UserHandler) AddFavorite(c *gin.Context) {
	h.changeFavorite(c, true)
}

func (h *UserHandler) RemoveFavorite(c *gin.Context) {
	h.changeFavorite(c, false)
}

func (h *UserHandler) changeFavorite(c *gin.Context, add bool) {
	conn, uid, ok := libraryRequest(c)
	if !ok {
		return
	}
	mid, valid := positiveID(c.Param("mid"))
	if !valid {
		dto.Failed("影片编号无效", c)
		return
	}
	var err error
	if add {
		films, lookupErr := libraryFilmMetadata(conn, []int64{mid})
		if lookupErr != nil || len(films) == 0 {
			dto.Failed("无法读取影片信息", c)
			return
		}
		err = addFavorite(conn, uid, mid)
		if errors.Is(err, errFavoriteLimit) {
			dto.Failed(err.Error(), c)
			return
		}
	} else {
		err = conn.Where("user_id = ? AND mid = ?", uid, mid).Delete(&model.Favorite{}).Error
	}
	if err != nil {
		dto.Failed("无法更新收藏", c)
		return
	}
	dto.SuccessOnlyMsg("已更新", c)
}
