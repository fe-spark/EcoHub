package collect

import (
	"context"
	"errors"
	"fmt"
	"log"
	"server/internal/collect/engine"
	"server/internal/collect/progress"
	filmcache "server/internal/film/cache"
	filmsnapshot "server/internal/film/snapshot"
	"server/internal/film/writer"
	"server/internal/infra/db"
	"server/internal/infra/syslog"
	"server/internal/model"
	"strconv"
	"strings"
	"sync"
	"time"
)

func singleFilmSourceDetail(src model.FilmSource, changed int, errMsg string) model.CollectRecordSourceDetail {
	detail := model.CollectRecordSourceDetail{
		SourceID:    src.Id,
		SourceName:  strings.TrimSpace(src.Name),
		Status:      progress.StatusDone,
		PageTotal:   1,
		PageCurrent: 1,
		SuccessCnt:  1,
		FilmsTotal:  changed,
	}
	if errMsg != "" {
		detail.Status = progress.StatusFailed
		detail.PageCurrent = 0
		detail.SuccessCnt = 0
		detail.FailedCnt = 1
		detail.FilmsTotal = 0
		detail.Error = errMsg
	}
	if detail.SourceName == "" {
		detail.SourceName = src.Id
	}
	return detail
}

func collectFilmById(ids string, s *model.FilmSource, batchCtx *collectBatchContext) (storedMids []int64, retErr error) {
	if s == nil {
		return nil, errors.New("采集站信息不存在")
	}
	if err := collectLifecycle.beginSource(s.Id); err != nil {
		log.Printf("[Spider] 站点 %s 无法启动单片采集: %v\n", s.Id, err)
		return nil, err
	}
	defer collectLifecycle.endSource(s.Id)

	written, err := collectFilmIDs(context.Background(), ids, s, batchCtx)
	if err != nil {
		return nil, err
	}
	return written.Affected, nil
}

func collectFilmIDs(ctx context.Context, ids string, s *model.FilmSource, batchCtx *collectBatchContext) (model.Mids, error) {
	if s == nil {
		return model.Mids{}, errors.New("采集站信息不存在")
	}
	ids = strings.TrimSpace(ids)
	if ids == "" {
		return model.Mids{}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r, err := requestForSource(s)
	if err != nil {
		return model.Mids{}, err
	}
	r.Params.Set("pg", "1")
	r.Params.Set("ids", ids)
	list, err := engine.GetFilmDetailWithRetry(ctx, s, r, nil, nil)
	if err != nil {
		return model.Mids{}, fmt.Errorf("get movie detail failed: %w", err)
	}
	if len(list) <= 0 {
		return model.Mids{}, errors.New("get movie detail failed: film not found or unplayable")
	}

	writeCtx, cancelWrite := context.WithTimeout(ctx, 30*time.Second)
	if batchCtx != nil {
		writeCtx = batchCtx.WriteContext(writeCtx, s)
	}
	written, err := saveCollectedFilmForCollect(writeCtx, s, 1, list)
	cancelWrite()
	if err != nil {
		return model.Mids{}, err
	}
	if batchCtx != nil {
		batchCtx.markSourceFinished(*s)
		batchCtx.addAffectedMIDs(s, 1, written.Affected)
		batchCtx.AddSyncedPrimaryMIDs(written.SyncedPrimary)
		batchCtx.releaseSourceFilmSet(s.Id)
	}
	return written, nil
}

func CollectFilms(mids []int64) {
	valid := make([]string, 0, len(mids))
	for _, id := range mids {
		if id > 0 {
			valid = append(valid, strconv.FormatInt(id, 10))
		}
	}
	if len(valid) == 0 {
		return
	}
	if _, err := tryBeginCollectQueue(); err != nil {
		log.Printf("[Spider] 批量单片采集跳过：%s", err.Error())
		return
	}
	queueReleased := false
	defer func() {
		if !queueReleased {
			endCollectQueue()
		}
	}()
	for _, id := range valid {
		collectSingleFilm(id)
	}
	endCollectQueue()
	queueReleased = true
	triggerCollectDoneHooks()
}

func collectSingleFilm(ids string) {
	globalMid, err := strconv.ParseInt(strings.TrimSpace(ids), 10, 64)
	if err != nil || globalMid <= 0 {
		log.Printf("[Spider] CollectSingleFilm: 非法影片 ID %q\n", ids)
		return
	}

	sources, err := GetCollectSourceList()
	if err != nil {
		log.Printf("[Spider] CollectSingleFilm 读取采集站失败: %v", err)
		return
	}
	enabled := filterEnabledSources(sources)
	if len(enabled) == 0 {
		log.Println("[Spider] CollectSingleFilm: 未找到任何启用的站点")
		return
	}

	targets := make([]model.FilmSource, 0, len(enabled))
	sourceMids := make(map[string]string, len(enabled))
	for _, source := range enabled {
		requestID := resolveSingleCollectSourceMid(globalMid, source)
		if requestID == "" {
			continue
		}
		targets = append(targets, source)
		sourceMids[source.Id] = requestID
	}
	if len(targets) == 0 {
		var imp struct {
			ImportSourceId  string
			ImportSourceMid int64
		}
		if err := db.Mdb.Model(&model.FilmIndex{}).
			Select("import_source_id, import_source_mid").
			Where("deleted_at IS NULL AND mid = ?", globalMid).
			First(&imp).Error; err == nil && strings.TrimSpace(imp.ImportSourceId) != "" && imp.ImportSourceMid > 0 {
			for _, source := range enabled {
				if source.Id == strings.TrimSpace(imp.ImportSourceId) {
					if requestID := resolveSingleCollectSourceMid(imp.ImportSourceMid, source); requestID != "" {
						targets = append(targets, source)
						sourceMids[source.Id] = requestID
					}
					break
				}
			}
		}
	}
	if len(targets) == 0 {
		log.Printf("[Spider] CollectSingleFilm: 未找到可用的源站映射 mid=%d，跳过", globalMid)
		return
	}
	// 令牌在占用那一刻拿到并交给批次，不在建批次时再现读。
	targets, tokens := occupyCollectSourcesWithTokens(targets, "单片更新")
	if len(targets) == 0 {
		log.Println("[Spider] CollectSingleFilm: 匹配站点均已在正采集队列中，跳过")
		return
	}

	startedAt := time.Now()
	batchCtx := newCollectBatchContext(model.CollectTriggerSingleUpdate, model.CollectTagSingleUpdate, targets, startedAt).
		withClaim(CollectClaim{Sources: targets, tokens: tokens}).
		withReplayFilmIDs([]int64{globalMid})
	defer batchCtx.close()

	if err := batchCtx.recordStart(); err != nil {
		log.Printf("[CollectSingleFilm] 初始采集记录写入失败，采集继续 batchID=%s: %v", batchCtx.batchID, err)
	}

	var wg sync.WaitGroup
	for _, source := range targets {
		requestID := sourceMids[source.Id]
		if requestID == "" {
			continue
		}

		wg.Add(1)
		go func(src model.FilmSource, sourceMid string) {
			defer wg.Done()
			defer batchCtx.releaseSourceOccupy(src.Id)
			defer func() {
				if r := recover(); r != nil {
					reason := reportSourcePanic("CollectSingleFilm", src, batchCtx, r)
					batchCtx.recordSourceSnapshot(singleFilmSourceDetail(src, 0, reason))
					// 站点已被新的采集重新占用时不告警。
					if batchCtx.ownsOccupy(src.Id) {
						emitSourceFailedNotify(src.Id, src.Name, reason)
					}
				}
			}()
			stored, err := collectFilmById(sourceMid, &src, batchCtx)
			if errors.Is(err, errCollectDuringMaintenance) {
				log.Printf("[Spider] 站点 %s 停止采集：维护任务执行中（%s）", src.Name, maintenanceRunningDetail())
				detail := singleFilmSourceDetail(src, 0, "")
				detail.Status = progress.StatusStopped
				detail.PageCurrent = 0
				detail.SuccessCnt = 0
				batchCtx.recordSourceSnapshot(detail)
				return
			}
			if err != nil {
				batchCtx.recordSourceSnapshot(singleFilmSourceDetail(src, 0, err.Error()))
				batchCtx.RecordSourceError(src.Id, err.Error())
				syslog.Errorf("[Spider] CollectSingleFilm 站点 %s 更新失败: %v", src.Name, err)
				return
			}
			batchCtx.recordSourceSnapshot(singleFilmSourceDetail(src, len(stored), ""))
			if err := batchCtx.sealFinishedSource(src); err != nil {
				syslog.Errorf("[CollectSingleFilm] 站点 %s 封口入队失败: %v", src.Name, err)
			}
		}(source, requestID)
	}
	wg.Wait()

	if err := batchCtx.flushAndFinalize(); err != nil {
		syslog.Errorf("[CollectSingleFilm] 缓存刷新失败: %v", err)
	}
	triggerCollectDoneHooks()
	batchCtx.emitSummary()
}

func resolveSingleCollectSourceMid(globalMid int64, source model.FilmSource) string {
	if globalMid <= 0 {
		return ""
	}
	var sourceMid int64
	if err := db.Mdb.Model(&model.MovieSourceMapping{}).
		Where("global_mid = ? AND source_id = ?", globalMid, source.Id).
		Select("source_mid").
		First(&sourceMid).Error; err == nil && sourceMid > 0 {
		return strconv.FormatInt(sourceMid, 10)
	}
	return ""
}

func saveCollectedFilmForCollect(ctx context.Context, s *model.FilmSource, page int, list []model.MovieDetail) (model.Mids, error) {
	return writer.SaveCollectedPeerDetails(ctx, s, page, list)
}

// RefreshOriginSourceFilm 从指定来源站上游实时拉取单片最新详情并入库（供跨站导入手动同步复用）。
func RefreshOriginSourceFilm(ctx context.Context, sourceID string, upstreamSourceMid int64) error {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" || upstreamSourceMid <= 0 {
		return errors.New("来源站参数无效")
	}
	sources, err := GetCollectSourceList()
	if err != nil {
		return err
	}
	var target *model.FilmSource
	for i := range sources {
		if sources[i].Id == sourceID {
			target = &sources[i]
			break
		}
	}
	if target == nil || !target.State {
		return errors.New("来源采集站不存在或已停用")
	}
	if err := collectLifecycle.beginSource(target.Id); err != nil {
		return fmt.Errorf("来源站当前正在采集中: %w", err)
	}
	defer collectLifecycle.endSource(target.Id)

	written, err := collectFilmIDs(ctx, strconv.FormatInt(upstreamSourceMid, 10), target, nil)
	if err != nil {
		return err
	}
	if len(written.SyncedPrimary) > 0 {
		_, _, _ = filmsnapshot.UpsertActiveSnapshotsByMids(written.SyncedPrimary...)
		filmsnapshot.FlushSnapshotCacheInvalidation()
		filmcache.ClearAllSearchTagsCache()
	} else {
		filmsnapshot.BumpSearchCacheVersion()
	}
	return nil
}
