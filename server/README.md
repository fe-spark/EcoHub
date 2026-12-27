# 服务端说明

`server/` 为 EcoHub 的 Go 后端，负责采集、片库、列表与缓存、订阅接口和后台鉴权。

内部机制与计划任务规则见 [架构与开发指南](../docs/architecture.md)，Docker 部署变量见 [部署与运维指南](../docs/deploy.md#自备数据库与环境变量)。

## 本地启动

环境要求：Go 1.27+、MySQL 8+、Redis 7+。

如无可用数据库，可执行根目录开发编排仅启动数据库（详情见 [架构与开发指南](../docs/architecture.md#本地开发环境)）：

```bash
docker compose up -d mysql redis
```

然后执行：

```bash
cd server
cp .env.example .env
go run ./cmd/server
```

`.env.example` 内容如下：

```env
PORT=8080
JWT_SECRET=ecohub_2026!local@dev_secret$001
ECOHUB_ADMIN_PASSWORD=admin
MYSQL_HOST=127.0.0.1
MYSQL_PORT=3306
MYSQL_USER=eco
MYSQL_PASSWORD=ecohub
MYSQL_DBNAME=eco
REDIS_HOST=127.0.0.1
REDIS_PORT=6379
REDIS_PASSWORD=ecohub
REDIS_DB=0
```

- 进程启动时读取当前目录的 `.env`，因此须在 `server/` 目录中运行。已存在的环境变量不会被 `.env` 覆盖。
- API 默认监听 `:8080`。
- 首次启动时建表，并写入网站配置、管理员 `admin`、12 个预设采集站和 5 条计划任务。
- 对外部署时须将 `JWT_SECRET` 替换为随机字符串，可通过 `openssl rand -hex 32` 生成。

### 在容器中运行后端

开发编排中的 `server` 服务使用 `server/Dockerfile` 从源码构建，仅包含 Go 后端，容器名为 `Eco-server`：

```bash
docker compose up -d --build server
```

- 在仓库根目录执行。`server` 未声明 `depends_on`，不会自动启动数据库，须先执行 `docker compose up -d mysql redis`。
- API 映射到本机 `18080`（`SERVER_PORT`），例如 `http://127.0.0.1:18080/api/health`。
- 容器内使用服务名 `mysql`、`redis` 连接数据库，变量取自仓库根目录的 `.env`（不存在时使用编排中的默认值），不读取 `server/.env`。

## 环境变量

| 变量 | 默认值 | 必填 | 说明 |
| --- | --- | --- | --- |
| `PORT` | `8080` | 否 | API 监听端口。发布镜像里固定 `8080` |
| `JWT_SECRET` | 无 | 是 | 登录签名密钥。未设置时进程 panic |
| `ECOHUB_ADMIN_PASSWORD` | `admin` | 否 | 仅在首次创建 `admin` 时写入 |
| `MYSQL_HOST` | 无 | 是 | 本机运行时为 `127.0.0.1`，Compose 中为服务名 `mysql`，容器访问宿主机时为 `host.docker.internal` |
| `MYSQL_PORT` | 无 | 是 | 通常 `3306` |
| `MYSQL_USER` | 无 | 是 | |
| `MYSQL_PASSWORD` | 空 | 否 | |
| `MYSQL_DBNAME` | 无 | 是 | |
| `REDIS_HOST` | 无 | 是 | 本机运行时为 `127.0.0.1`，Compose 中为服务名 `redis` |
| `REDIS_PORT` | 无 | 是 | 通常 `6379` |
| `REDIS_PASSWORD` | 空 | 否 | |
| `REDIS_DB` | `0` | 否 | 非数字时忽略，使用 `0` |
| `ECOHUB_LOG_DIR` | 模块根目录下的 `logs/` | 否 | 运行日志目录。向上未找到 `go.mod` 时使用当前目录下的 `logs/` |
| `NODE_NAME` | 主机名 | 否 | 数据分析中记录的服务节点名。主机名超过 12 个字符时取最后 6 个字符。用于区分多实例部署 |
| `ECOHUB_TRUSTED_PROXIES` | `127.0.0.1,::1` | 否 | 可信反向代理 IP 或 CIDR 网段（逗号分隔），仅命中时才采信 `X-Forwarded-*` 请求头 |
| `ECOHUB_UPGRADE_HELPER` | 空 | 否 | 内部升级助手模式标记（由后台在线升级拉起的临时容器使用） |
| `GIN_MODE` | `release` | 否 | 未设置时以 release 模式运行 |

以下必填项为空时进程直接 panic：`MYSQL_HOST`、`MYSQL_PORT`、`MYSQL_USER`、`MYSQL_DBNAME` 任一为空，`REDIS_HOST`、`REDIS_PORT` 任一为空，或未设置 `JWT_SECRET`。

`WEB_PORT`、`SERVER_PORT`、`MYSQL_ROOT_PASSWORD`、`ECOHUB_IMAGE` 仅供 Compose 使用，Go 进程不读取。

## 启动流程

1. 检查升级助手模式并初始化运行日志；随后依次连接 Redis 和 MySQL，各重试 30 次，间隔 2 秒，仍无法连接时退出。
2. 装配跨模块回调（含采集索引封口后自动同步推荐榜单、清理分类与搜索缓存），并启动 Redis / MySQL 健康检查。
3. 应用可信代理与请求策略中间件，标记启动中（`MarkServerStarting`）后**先监听 HTTP 端口**（未就绪前 `/api/health` 与维护态中间件返回 `503`）。
4. 在 MySQL 咨询锁保护下执行 `internal/migration/` 尚未执行的版本迁移并 `AutoMigrate` 建表对齐索引；注册直播定时同步回调（`RegisterLiveSyncHandler`），初始化默认账号 `admin`、预设采集站、分类规则、网站基本配置、默认海报源与数据分析配置，标记中断记录并注册计划任务。
5. 刷新采集站目录、等待内存搜索索引构建完毕后调用 `MarkServerReady()` 对外提供完整服务；随后启动版本检查轮询、数据分析采集器、跨站后台任务、观影账号定期清理、直播 EPG 预热（`WarmupEpgOnStartup`）及首页自动同步。收到停机信号时先停止采集并刷新未落盘访问统计，再优雅退出。

`admin` 已存在时不会修改其密码。其他账号在后台「用户账号」中创建。

## 接口

前台接口（后台开启「前台需登录访问」后仅限有效登录态访问）：

| 方法 | 路径 |
| --- | --- |
| GET | `/api/home` |
| GET | `/api/daily-updates` |
| GET | `/api/categories` |
| GET | `/api/categories/overview` |
| GET | `/api/films/play-info` |
| GET | `/api/films/related` |
| GET | `/api/films/search` |
| GET | `/api/films/filter` |
| GET | `/api/search/hot-keywords` |
| POST | `/api/stats/view` |
| GET | `/api/profile-avatar/:id/:revision` | 用户头像图片 |
| GET | `/api/live/channels` | 公共电视直播频道 |
| GET | `/api/live/epg/now` | 批量获取频道当前在播与下一节目 |
| GET | `/api/live/epg` | 单频道按日节目单 |
| GET、POST | `/api/film/danmaku` |

订阅与媒体过滤接口（独立由「第三方订阅」三态模式控制：`legacy` 站点共享免密钥、`account` 仅账号专属 `s_` 链接并停用 `app`、`disabled` 拒绝所有订阅）：

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/api/provide/app` | 已废弃，仅为旧版 EcoHub 客户端保留，后续删除 |
| GET | `/api/provide/tvbox` | TVBox / 影视仓 |
| GET | `/api/provide/vod` | MacCMS |
| GET | `/api/provide/live` | 直播源订阅 |
| GET | `/api/provide/live/epg.xml`（及 `.gz`） | XMLTV 节目单订阅（Redis 预压缩） |
| GET | `/api/provide/live/epg/diyp` | DIYP 协议 EPG JSON |
| GET | `/api/hls/clean` | HLS 广告过滤子清单（独立守卫） |
| GET | `/api/live/logo/:hash` | 白名单直播台标反代（与 `/api/hls/clean` 共用守卫） |

不受私有化访问限制的接口：

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET、HEAD | `/api/health` | 健康探针（启动中/维护态/退出中返回 503） |
| GET | `/api/config/basic` | 网站基本配置 |
| GET | `/api/register/config` | 注册模式与邮件服务就绪状态 |
| POST | `/api/register/email-code` | 发送注册邮箱验证码 |
| POST | `/api/register` | 观影账号注册 |
| POST | `/api/login` | 登录 |
| POST | `/api/logout` | 退出登录，需已登录 |
| GET | `/api/upload/pic/poster/*name` | 上传的图片 |

个人账号接口（`/api/account/*`，需有效登录态并经 `PersonalAccountAccess` 校验）清单见 [常见问题与观影账号](../docs/faq.md#账号同步-api)。后台接口均位于 `/api/manage/*` 下，完整列表见 `internal/router/router.go`。

### 鉴权

- 登录成功后，后端下发 HttpOnly cookie `ecohub_auth_token`，有效期 10 天。同时支持 `Authorization: Bearer <token>` 请求头。
- `/api/manage/*`、`/api/account/*` 和 `/api/logout` 同时校验 JWT 和 Redis ZSET 多设备会话池（上限 `32` 台设备；同设备覆写，超上限淘汰最早登录设备）。JWT 过期或被移出后须重新登录。
- 观影账号（`UserRoleViewer`）由 `ManageAccess` 拦截，仅可访问前台与 `/api/account/*`。
- 访客账号（`UserRoleVisitor`）可进入后台只读浏览，写操作由 `WriteAccess` 拒绝并返回 `403`。
- 管理员接口（网站配置、用户账号、SMTP、升级等）由 `AdminAccess` 控制。

## 目录结构

```text
server/
├── cmd/server/                 # 入口 main.go（启动装配、健康检查、优雅停机）
├── internal/analytics/         # 访问统计与数据分析（config/、enrich/、handler/、ingest/、telemetry/、types/）
├── internal/admin/             # 后台概览、SMTP 与升级（upgrade/ 为后台升级助手）
├── internal/backup/            # 数据备份与恢复
├── internal/banner/            # 首页轮播
├── internal/bootstrap/         # 启动初始化与跨模块回调装配
├── internal/collect/           # 采集调度与并发引擎（engine/、ledger/、progress/）
├── internal/collectctl/        # 采集站、采集记录与计划任务管理接口
├── internal/config/            # 环境变量、常量、可信代理与采集并发档位
├── internal/danmaku/           # 弹幕读取、发布与全网嗅探
├── internal/file/              # 本地上传与图库管理
├── internal/film/              # 影片核心模块（cache/、catalog/、converter/、query/、shared/、snapshot/、writer/）
├── internal/hlsfilter/         # HLS 广告过滤子清单处理
├── internal/hotchart/          # 豆瓣 / Bangumi 热门榜单抓取与缓存
├── internal/httpx/             # 请求基准地址解析与 UA/管理员判定
├── internal/infra/             # db（MySQL、Redis 连接）与 syslog（运行日志）
├── internal/live/              # IPTV-API 托管、EPG 解析与输出、台标反代及后台频道维护
├── internal/mailer/            # SMTP 邮件发送（支持 TLS / STARTTLS / 上下文取消）
├── internal/mapping/           # 跨站影片匹配键管理
├── internal/mediaproxy/        # 媒体播放与图片代理配置
├── internal/middleware/        # 鉴权、私有化访问、访问日志、CORS
├── internal/migration/         # 版本化结构迁移（MySQL 咨询锁，新变更只在末尾追加）
├── internal/model/             # 表结构与 DTO 数据模型（dto/）
├── internal/notify/            # Telegram 通知与交互菜单轮询
├── internal/portal/            # 前台展示与 TVBox / MacCMS / App 订阅接口
├── internal/proxy/             # 后台出站网络代理配置
├── internal/recommend/         # 首页推荐分组与榜单自动同步
├── internal/repobase/          # 跨表通用持久化、配置读写与迁移入口
├── internal/router/            # 路由、请求策略与维护态拦截中间件
├── internal/siteops/           # 站点配置与数据重置运维操作
├── internal/sourcecatalog/     # 采集站目录、主站与统计缓存
├── internal/taxonomy/          # 分类识别与映射规则引擎
├── internal/testutil/          # 测试辅助
├── internal/tmdb/              # TMDB 刮削与配置管理
├── internal/user/              # 登录、账号与权限管理
├── internal/utils/             # 通用工具
└── test/integration/           # 跨模块集成测试
```

单元测试位于 `internal/` 各包中，跨模块测试位于 `test/integration/`。

## 常用命令

```bash
cd server
go run ./cmd/server
go build ./...
go test ./internal/...
go test ./test/...
go test ./...
```

本机 Go 缓存目录不可写时：

```bash
GOCACHE=/tmp/ecohub-go-cache go test ./...
```

## 相关文档

[总览](../README.md) · [架构与开发指南](../docs/architecture.md) · [前端说明](../web/README.md) · [部署与运维指南](../docs/deploy.md)
