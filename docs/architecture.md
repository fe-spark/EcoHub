# 架构与开发指南

本文整合本地开发环境搭建、核心数据链路与计划任务并发规则。前后端详细命令与目录见 [服务端说明](../server/README.md) 和 [前端说明](../web/README.md)。

## 本地开发环境

要求：Go 1.27+、Node.js 20.9+、MySQL 8、Redis 7。根目录 `docker-compose.yml` 仅用于本地开发（映射 `127.0.0.1:3306` / `6379` 并使用命名卷），不可用于生产。

1. **仅容器运行数据库（日常开发推荐）**：

```bash
docker compose up -d mysql redis
cd server && cp .env.example .env && go run ./cmd/server
cd web && cp .env.example .env.local && npm install && npm run dev
```

前台 `http://127.0.0.1:3000`，后台 `/manage`，后端 API `http://127.0.0.1:8080`。

2. **从源码构建全部容器（联调 / 验证 Dockerfile）**：

```bash
docker compose up -d --build
```

前台 `http://127.0.0.1:3000`，后端直连 `http://127.0.0.1:18080`。注意开发编排容器名（`Eco-mysql`、`Eco-redis`）与发布编排相同，同一机器不可同时运行，且不能与宿主机 `3306`/`6379` 服务冲突。

## 采集流式发布与索引封口

在 `server/internal/collect/` 与 `server/internal/film/snapshot/` 中采用两段式发布：

1. **流式发布（`streamBuf`）**：批次写入 `film_index` 后，变更影片 ID 写入 `sync.Mutex` 保护的 `map[int64]bool` 缓冲（主站每 `300` 部或 `3` 秒、非主站每 `1000` 部或 `10` 秒刷新；积压达 `5000` 部时在入队处同步触发刷新形成背压），批量更新 `search_tag_item`、删除受影响影片 `PlayInfo` Redis 缓存，并触发约 `5` 秒防抖的列表缓存清理。
2. **搜索索引封口（`reseal`）**：所有活跃采集队列结束后统一执行；累计变更 `< 50000` 部走增量修补，`≥ 50000` 部或内存读模型不可用时执行顺序全量重建。

## 去重、跨站匹配与刮削存储

- **同站去重**：`movie_source_mapping` 按「采集站 + `vod_id`」唯一；同页重复 `vod_id` 仅留最后一条。分类键为 `source:{采集站 ID}:{采集站分类 ID}`。
- **跨站匹配**：按 `豆瓣 ID + 片名` → `片名 + 大类` → `片名` 优先级检索，无豆瓣 ID 时校验一级分类兼容性（`peerCategoryCompatible`）并过滤非主站隐藏分类；播放线路按采集站分组。
- **刮削与首页数据**：TMDB 刮削更新 `film_index` 并锁定列，映射存 `film_tmdb_scrapes`。轮播（`banner_slot`）与推荐（`home_recommend_group`、`home_recommend_item`）按采集站隔离；豆瓣/Bangumi 榜单缓存 `6` 小时，经 `RegisterCollectDoneHook` 在采集封口后自动同步。
- **采集记录与重试**：`collect_records` 追踪批次与 `target_mids`，主站影片回写 `last_record_id`；`30` 分钟内优先重跑失败页，超时降级为站点小时窗口重试；启动与每日 `03:30` 分批清理 `30` 天前已结束记录，重启时由 `MarkInterruptedCollectRecords` 标记中断任务。

## 读模型、缓存与弹幕排版

列表默认按 `film_index.update_stamp DESC, mid` 排序；仅播放线路变化或后台手动保存时刷新 `update_stamp`。主站可用时前台分类页与 TVBox 共用 `tagPageFromIndex` 内存索引：

| 场景 | 缓存介质与 TTL | 失效 / 穿透 |
| --- | --- | --- |
| 前台筛选页 | Redis `2h`（空 `1m`），前 `20` 页 | 流式发布 `5s` 防抖清理；`> 20` 页直查 |
| TVBox 分类元数据 | Redis `5m`（+`60s` 抖动） | 采集封口清理 |
| TVBox 常规列表 | Redis `12h`（+`15m` 抖动，空 `1m`），前 `20` 页 | 搜索/筛选/`> 20` 页直查；`5s` 防抖清理 |
| 全网弹幕嗅探 | 按接口+片名+集数缓存 `7d` | 未匹配与失败不缓存 |

弹幕字号以 `BASE_WIDTH = 960`（`danmakuLayout.ts`）为 `1x` 基准，按容器等效宽度缩放（范围 `0.5x–1.2x`、最终 `12–120px`）并反算回基准值存入 `localStorage`；自研 Canvas 引擎 `danmakuEngine.ts` 使用 `[topMargin, bottomMargin]`（默认 `[10, "50%"]`）。

## 双端鉴权链路

1. `web/src/proxy.ts` 在边缘层检查 `ecohub_auth_token` Cookie 是否存在（缺失跳转 `/login`）。
2. `web/src/app/manage/layout.tsx` 调用 `/api/manage/user/info`，Go 后端校验 JWT 签名（`10` 天有效）与 Redis ZSET 多设备会话池（上限 `32` 台，超限淘汰最早登录设备）。
3. 路由层由 `ManageAccess`（拦截 `UserRoleViewer` 访问 `/api/manage/*`）、`WriteAccess`（拦截 `UserRoleVisitor` 写入，返回 `403`）与 `AdminAccess`（管理员专用接口）分层控制。

## 计划任务运行冲突规则

默认 5 条任务（北京时间 `Asia/Shanghai`）：

| 任务 ID | 名称 | 类型 | 默认时间 |
| --- | --- | --- | --- |
| `sys_cron_auto_collect` | 采集已启用站点的更新 | 采集 | 每小时整点（最近 24 小时） |
| `sys_cron_orphan_clean` | 清理片库冗余和孤儿数据 | 维护 | 每天 02:00 |
| `sys_cron_log_clean` | 清理过期运行日志 | 维护 | 每天 03:00 |
| `sys_cron_collect_clean` | 定期清理超过 30 天的采集运行记录与快照 | 维护 | 每天 03:30 |
| `sys_cron_live_sync` | 同步直播频道与节目单 | 独立 | 每 6 小时整点（`0 0 */6 * * *`） |

核心裁决：**同一时段存在维护任务时，优先执行维护任务，采集任务跳过；多条维护任务按顺序排队执行。**直播同步为独立任务，不抢片库维护闸门，照常执行（同任务运行中则跳过）。

- **维护优先**：`1` 秒内触发合并裁决；同批含维护任务或已有维护任务在排队/执行中时跳过采集（不排队、不记失败、不计熔断、不更新上次运行时间；下次定时采集按上次成功时间补齐最多 `7` 天）。
- **串行排队与去重**：内存 FIFO 队列单协程顺序执行，同任务不重复入队，轮到执行前重读启用状态（手动执行不受开关限制），单条失败或 panic 不影响后续任务。
- **维护闸门**：开始清理前调用 `StopAllCollect` 停止采集并等待在途写事务退出（上限 `3` 分钟 `deleteStopTimeout`；超时则放弃清理并告警）。闸门被其他独占操作占用时最多等待 `10` 分钟。
- **实现文件**（`server/internal/collect/`）：`spider_cron_dispatch.go`（1 秒合并裁决）、`maintenance_queue.go`（串行队列）、`spider_cron.go`（执行入口）、`collect_lifecycle.go`（维护闸门）、`collect_control.go`（停止与 3 分钟退出上限）。

## 相关文档

[总览](../README.md) · [服务端说明](../server/README.md) · [前端说明](../web/README.md) · [部署与运维指南](./deploy.md) · [常见问题与观影账号](./faq.md)
