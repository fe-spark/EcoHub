package collect

import (
	"fmt"
	"log"
	"runtime/debug"
	"server/internal/infra/syslog"
	"server/internal/model"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// cronCoalesceWaitNs 同一秒到点的任务合并等待时长。用原子量存，测试可以改短而不和派发协程竞争。
var cronCoalesceWaitNs atomic.Int64

func init() { cronCoalesceWaitNs.Store(int64(time.Second)) }

func cronCoalesceWait() time.Duration { return time.Duration(cronCoalesceWaitNs.Load()) }

var (
	cronDispatchOnce sync.Once
	cronFlushCh      chan struct{}
	cronMu           sync.Mutex
	cronPending      []model.FilmCollectTask
)

func enqueueCronTask(ft model.FilmCollectTask) {
	if !ft.State || IsSiteResetRunning() {
		return
	}
	cronDispatchOnce.Do(func() {
		cronFlushCh = make(chan struct{}, 1)
		go cronDispatchLoop()
	})
	cronMu.Lock()
	cronPending = append(cronPending, ft)
	cronMu.Unlock()
	select {
	case cronFlushCh <- struct{}{}:
	default:
	}
}

func clearPendingCronDispatch() {
	cronMu.Lock()
	cronPending = nil
	cronMu.Unlock()
}

func cronDispatchLoop() {
	for range cronFlushCh {
		time.Sleep(cronCoalesceWait())
		flushCronQueue()
	}
}

func flushCronQueue() {
	cronMu.Lock()
	batch := cronPending
	cronPending = nil
	cronMu.Unlock()
	if len(batch) == 0 || IsSiteResetRunning() {
		return
	}
	busy := isMaintenanceRunning()
	collects, maintenance, skippedCollect := planCronBatch(batch, busy)
	due := make([]string, 0, len(maintenance))
	for _, ft := range maintenance {
		due = append(due, ft.Id)
	}
	// 先把维护按到点顺序入队，再裁决采集，保证采集跳过时维护已经占住“维护中”状态。
	for _, ft := range maintenance {
		enqueueMaintenance(ft)
	}
	for _, id := range skippedCollect {
		if len(due) > 0 {
			log.Printf("[Spider] 定时自动采集跳过：同一时段有维护任务（%s），Task[%s]", strings.Join(due, "，"), id)
			continue
		}
		log.Printf("[Spider] 定时自动采集跳过：维护任务执行中（%s），Task[%s]", maintenanceRunningDetail(), id)
	}
	for _, ft := range collects {
		go runCronTaskSafely(ft, false)
	}
}

// planCronBatch 裁决同一时段（1 秒合并窗口）内到点的计划任务。
// 维护优先：本批有维护，或已有维护在执行/排队时，本批自动采集全部跳过（不排队、不补跑）。
// 非维护且非自动采集的独立任务（如直播同步）不抢片库维护闸门，照常执行。
// 本批所有维护按到点顺序返回，由调用方依次加入维护串行队列，一条都不丢。
func planCronBatch(batch []model.FilmCollectTask, maintenanceBusy bool) (collects, maintenance []model.FilmCollectTask, skippedCollect []string) {
	seen := make(map[string]struct{}, len(batch))
	var autoCollects []model.FilmCollectTask
	var independent []model.FilmCollectTask
	for _, ft := range batch {
		if ft.Id != "" {
			if _, ok := seen[ft.Id]; ok {
				continue
			}
			seen[ft.Id] = struct{}{}
		}
		if isMaintenanceModel(ft.Model) {
			maintenance = append(maintenance, ft)
			continue
		}
		if ft.Model == model.TaskModelAutoCollect {
			autoCollects = append(autoCollects, ft)
			continue
		}
		independent = append(independent, ft)
	}
	if maintenanceBusy || len(maintenance) > 0 {
		for _, ft := range autoCollects {
			skippedCollect = append(skippedCollect, ft.Id)
		}
		return independent, maintenance, skippedCollect
	}
	return append(autoCollects, independent...), maintenance, nil
}

// reportCronPanic 记录定时任务 panic 的堆栈并发送失败告警。必须在 defer 的 recover 之后调用。
func reportCronPanic(ft model.FilmCollectTask, r any) {
	remark := strings.TrimSpace(ft.Remark)
	if remark == "" {
		remark = ft.Id
	}
	syslog.Errorf("[Spider] 定时任务 panic: task=%s err=%v\n%s", ft.Id, r, debug.Stack())
	emitCronFailedNotify(ft.Id, remark, fmt.Sprintf("panic: %v", r))
}

// withCronRecover 执行 fn 并兜住 panic：打印堆栈并发送定时任务失败告警。
func withCronRecover(ft model.FilmCollectTask, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			reportCronPanic(ft, r)
		}
	}()
	fn()
}

// runCronTaskSafely 执行定时任务并兜住 panic，避免一条任务把整个进程带崩。
func runCronTaskSafely(ft model.FilmCollectTask, manual bool) {
	withCronRecover(ft, func() { executeTask(ft, manual) })
}

// reportSourcePanic 记录单站采集协程 panic 的堆栈，并写进本批次的采集记录，返回失败原因。
// 不发通知：进度可能已被新的采集接手，是否告警由调用方按进度归属决定。
func reportSourcePanic(tag string, fs model.FilmSource, batchCtx *collectBatchContext, r any) string {
	reason := fmt.Sprintf("panic: %v", r)
	syslog.Errorf("[%s] 站点 %s 采集 panic: %v\n%s", tag, fs.Name, r, debug.Stack())
	if batchCtx != nil {
		batchCtx.RecordSourceError(fs.Id, reason)
	}
	return reason
}
