package banner

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"server/internal/config"
	"server/internal/film/snapshot"
	"server/internal/infra/db"
	"server/internal/model"
	"server/internal/model/dto"

	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

const (
	crossSourceMaxPageSize      = 50
	crossSourceBatchChunkSize   = 1000
	crossSourceCacheTTL         = 8 * time.Minute
	crossSourceSingleflightWait = 20 * time.Second
)

var (
	crossSourceRankedProbeLimit = 5000
	crossSourceSmallCap         = 2000
	crossSourceStreamWindowSize = 2000
)

// BannerFilmPaging 跨站与轮播选片游标分页元数据（向下兼容 dto.Page 字段）。
type BannerFilmPaging struct {
	dto.Page
	Mode       string `json:"mode"`
	HasMore    bool   `json:"hasMore"`
	NextCursor int64  `json:"nextCursor,omitempty"`
}

var crossSearchSF singleflight.Group

// innodbDefaultStopwords MySQL InnoDB FULLTEXT 默认英文停用词表（命中停用词时 ngram FULLTEXT 会返回空）。
var innodbDefaultStopwords = map[string]struct{}{
	"a": {}, "about": {}, "an": {}, "are": {}, "as": {}, "at": {},
	"be": {}, "by": {}, "com": {}, "de": {}, "en": {}, "for": {},
	"from": {}, "how": {}, "i": {}, "in": {}, "is": {}, "it": {},
	"la": {}, "of": {}, "on": {}, "or": {}, "that": {}, "the": {},
	"this": {}, "to": {}, "was": {}, "what": {}, "when": {}, "where": {},
	"who": {}, "will": {}, "with": {}, "und": {}, "www": {},
}

func isFTSSearchChar(r rune) bool {
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return true
	}
	return r > 0x7f && !unicode.IsSpace(r) && !unicode.IsPunct(r) && !unicode.IsSymbol(r)
}

func isPureASCIIText(s string) bool {
	for _, r := range s {
		if r > 0x7f {
			return false
		}
	}
	return true
}

// buildSafeBooleanFTQuery 将用户输入清洗为安全的 InnoDB BOOLEAN MODE 查询串，避免操作符注入与停用词误伤。
func buildSafeBooleanFTQuery(keyword string) (string, bool) {
	keyword = strings.TrimSpace(keyword)
	if len([]rune(keyword)) < 2 {
		return "", false
	}
	tokens := strings.FieldsFunc(keyword, func(r rune) bool {
		return !isFTSSearchChar(r)
	})
	if len(tokens) == 0 {
		return "", false
	}
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if len([]rune(tok)) < 2 {
			continue
		}
		if isPureASCIIText(tok) {
			if _, stop := innodbDefaultStopwords[strings.ToLower(tok)]; stop {
				return "", false
			}
		}
		parts = append(parts, `+"`+tok+`"`)
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, " "), true
}

func crossSearchCacheKey(sourceID, keyword string) string {
	sum := sha1.Sum([]byte(keyword))
	return fmt.Sprintf("%s:%s:%s:%s", config.CrossSearchCachePrefix, sourceID, snapshot.GetSearchCacheVersion(), hex.EncodeToString(sum[:8]))
}

func readCrossSearchCachedMids(sourceID, keyword string) ([]int64, bool) {
	if db.Rdb == nil {
		return nil, false
	}
	raw, err := db.Rdb.Get(db.Cxt, crossSearchCacheKey(sourceID, keyword)).Bytes()
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	var mids []int64
	if err := json.Unmarshal(raw, &mids); err != nil || mids == nil {
		return nil, false
	}
	return mids, true
}

func writeCrossSearchCachedMids(sourceID, keyword string, mids []int64) {
	if db.Rdb == nil || mids == nil {
		return
	}
	raw, err := json.Marshal(mids)
	if err != nil {
		return
	}
	_ = db.Rdb.Set(db.Cxt, crossSearchCacheKey(sourceID, keyword), raw, crossSourceCacheTTL).Err()
}

func playlistFromWithIndex(conn *gorm.DB) string {
	from := model.TableFilmSourcePlaylist
	if conn != nil && conn.Dialector != nil && conn.Dialector.Name() == "mysql" &&
		snapshot.TableIndexReady(conn, model.TableFilmSourcePlaylist, model.PlaylistSourceKindMidIndex) {
		return from + " USE INDEX (`" + model.PlaylistSourceKindMidIndex + "`)"
	}
	return from
}

// sliceStreamMids 按 mid 降序对全量候选切片，统一返回流式游标分页结构。
func sliceStreamMids(allMidsDesc []int64, cursor int64, page *dto.Page) ([]int64, BannerFilmPaging) {
	page.Total = 0
	page.PageCount = 0
	total := len(allMidsDesc)
	if total == 0 {
		return []int64{}, BannerFilmPaging{Page: *page, Mode: "stream", HasMore: false}
	}
	start := 0
	if cursor > 0 {
		start = sort.Search(total, func(i int) bool {
			return allMidsDesc[i] < cursor
		})
	}
	if start >= total {
		return []int64{}, BannerFilmPaging{Page: *page, Mode: "stream", HasMore: false}
	}
	end := min(start+page.PageSize, total)
	out := allMidsDesc[start:end]
	hasMore := end < total
	var nextCursor int64
	if hasMore && len(out) > 0 {
		nextCursor = out[len(out)-1]
	}
	return out, BannerFilmPaging{
		Page:       *page,
		Mode:       "stream",
		HasMore:    hasMore,
		NextCursor: nextCursor,
	}
}

func dedupeMidsDesc(mids []int64) []int64 {
	if len(mids) == 0 {
		return []int64{}
	}
	out := make([]int64, 0, len(mids))
	seen := make(map[int64]struct{}, len(mids))
	for _, id := range mids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i] > out[j]
	})
	return out
}

// matchActiveMidsByNameDesc 在候选 mid 中按片名过滤并校验未软删，按 mid 降序去重返回。
func matchActiveMidsByNameDesc(conn *gorm.DB, candidateMids []int64, keyword string, useFTS bool) ([]int64, error) {
	if len(candidateMids) == 0 {
		return []int64{}, nil
	}
	needle := escapeBannerLikeNeedle(keyword)
	matched := make([]int64, 0, len(candidateMids))
	for start := 0; start < len(candidateMids); start += crossSourceBatchChunkSize {
		end := min(start+crossSourceBatchChunkSize, len(candidateMids))
		var chunkHits []int64
		if useFTS {
			if err := conn.Table(model.TableFilmNameFTS).
				Where("mid IN ? AND name LIKE ? ESCAPE '!'", candidateMids[start:end], needle).
				Pluck("mid", &chunkHits).Error; err != nil {
				return nil, err
			}
		} else {
			if err := conn.Table(model.TableFilmIndex).
				Where("deleted_at IS NULL AND mid IN ? AND name LIKE ? ESCAPE '!'", candidateMids[start:end], needle).
				Pluck("mid", &chunkHits).Error; err != nil {
				return nil, err
			}
		}
		matched = append(matched, chunkHits...)
	}
	if useFTS {
		return filterActiveMidsDesc(conn, matched)
	}
	return dedupeMidsDesc(matched), nil
}

// filterActiveMidsDesc 过滤未软删的影片 mid 并按 mid 降序去重返回。
func filterActiveMidsDesc(conn *gorm.DB, mids []int64) ([]int64, error) {
	if len(mids) == 0 {
		return []int64{}, nil
	}
	raw := make([]int64, 0, len(mids))
	for start := 0; start < len(mids); start += crossSourceBatchChunkSize {
		end := min(start+crossSourceBatchChunkSize, len(mids))
		var chunk []int64
		if err := conn.Table(model.TableFilmIndex).
			Where("deleted_at IS NULL AND mid IN ?", mids[start:end]).
			Pluck("mid", &chunk).Error; err != nil {
			return nil, err
		}
		raw = append(raw, chunk...)
	}
	return dedupeMidsDesc(raw), nil
}
