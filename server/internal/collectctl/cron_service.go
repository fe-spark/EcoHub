package collectctl

import (
	"fmt"
	"time"

	"server/internal/collect"
	"server/internal/live"
	"server/internal/model"
)

type CronService struct{}

var CronSvc = new(CronService)

func liveSyncDisabledReason(t model.FilmCollectTask) string {
	if t.Model == model.TaskModelLiveSync && !live.LiveSvc.IsIPTVApiEnabled() {
		return "未启用 IPTV-API"
	}
	return ""
}

// GetFilmCrontab 获取所有定时任务信息
func (s *CronService) GetFilmCrontab() ([]model.CronTaskVo, error) {
	var l []model.CronTaskVo
	tl, err := collect.GetAllFilmTask()
	if err != nil {
		return nil, err
	}

	for _, t := range tl {
		// 直播同步任务默认保持 State=true，以便启用 IPTV-API 后自动生效；未启用时通过 disabledReason 在前端禁用并跳过调度
		disabledReason := liveSyncDisabledReason(t)
		e := collect.GetEntryByTaskId(t.Id)
		var preV, nextV string
		// 只有任务开启且未被业务锁定时，Next 才有意义
		if t.State && disabledReason == "" && !e.Next.IsZero() {
			nextV = e.Next.In(time.Local).Format(time.DateTime)
		}
		// 上次执行时间是任务真正开工的时间（入队、让行和跳过不算）；直播同步同时对齐持久化的 last_sync_at
		prev := collect.TaskPrev(t.Id)
		if t.Model == model.TaskModelLiveSync {
			if ts := live.LiveSvc.GetIPTVApiLastSyncAt(); ts > 0 {
				if syncedAt := time.Unix(ts, 0); syncedAt.After(prev) {
					prev = syncedAt
				}
			}
		}
		if !prev.IsZero() {
			preV = prev.In(time.Local).Format(time.DateTime)
		}
		taskVo := model.CronTaskVo{
			FilmCollectTask: t,
			PreV:            preV,
			Next:            nextV,
			Running:         collect.IsCronTaskRunning(t.Id),
			Queued:          collect.IsCronTaskQueued(t.Id),
			DisabledReason:  disabledReason,
		}

		l = append(l, taskVo)
	}
	return l, nil
}

// GetFilmCrontabById 通过ID获取对应的定时任务信息
func (s *CronService) GetFilmCrontabById(id string) (model.FilmCollectTask, error) {
	t, err := collect.GetFilmTaskById(id)
	return t, err
}

// ChangeFilmCrontab 改变定时任务的状态 开启 | 停止
func (s *CronService) ChangeFilmCrontab(id string, state bool) error {
	ft, err := collect.GetFilmTaskById(id)
	if err != nil {
		return fmt.Errorf("定时任务状态切换失败: %w", err)
	}
	if reason := liveSyncDisabledReason(ft); reason != "" {
		return fmt.Errorf("%s", reason)
	}
	prevState := ft.State
	ft.State = state
	if err := collect.UpdateFilmTask(ft); err != nil {
		return fmt.Errorf("定时任务状态保存失败: %w", err)
	}
	// 同步重载运行时引擎，失败时回滚数据库状态
	if err := collect.ReloadCronTask(id); err != nil {
		ft.State = prevState
		_ = collect.UpdateFilmTask(ft)
		return fmt.Errorf("定时任务重载失败: %w", err)
	}
	return nil
}

// UpdateFilmCron 更新定时任务的状态信息
func (s *CronService) UpdateFilmCron(t model.FilmCollectTask) error {
	if !collect.ValidTaskModel(t.Model) {
		return fmt.Errorf("不支持的定时任务类型: %d", t.Model)
	}
	if t.Model == model.TaskModelAutoCollect && t.Time != -1 && t.Time <= 0 {
		return fmt.Errorf("自动采集时长必须大于 0 或为 -1（全量）")
	}
	prev, prevErr := collect.GetFilmTaskById(t.Id)
	if err := collect.UpdateFilmTask(t); err != nil {
		return fmt.Errorf("定时任务保存失败: %w", err)
	}
	// 同步重载运行时引擎，失败时回滚旧配置
	if err := collect.ReloadCronTask(t.Id); err != nil {
		if prevErr == nil {
			_ = collect.UpdateFilmTask(prev)
		}
		return fmt.Errorf("定时任务重载失败: %w", err)
	}
	return nil
}

// RunFilmCronTaskOnce 立即手动执行一次定时任务。返回给用户的提示：已触发，或维护任务已排队。
func (s *CronService) RunFilmCronTaskOnce(id string) (string, error) {
	ft, err := collect.GetFilmTaskById(id)
	if err != nil {
		return "", err
	}
	if reason := liveSyncDisabledReason(ft); reason != "" {
		return "", fmt.Errorf("%s", reason)
	}
	return collect.RunTaskOnceWithTask(ft)
}
