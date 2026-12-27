# EcoHub 部署与运维指南

EcoHub 以 All-in-One 镜像 `ghcr.io/fe-spark/ecohub` 发布：单容器运行 Go API（`8080`）和 Next.js 前端（`3000`），配合 MySQL 8 与 Redis 7。`:latest` 跟随最新正式版，`-beta` 为测试版。

相关文件：[deploy/release/compose.yml](../deploy/release/compose.yml) · [.env.example](../.env.example) · [版本说明](./RELEASE.md)。

## 准备条件

- Docker 20+ 与 Docker Compose（`docker run` 手动部署无需 Compose），建议 2 核 CPU / 2 GB 内存及以上。
- 可访问 `ghcr.io` 与 `docker.io`。
- 对外端口：`3000`（Web、后台与订阅地址）、`18080`（直连后端 `/api/*`，可移除）。
- 随机签名密钥：`openssl rand -hex 32`。

## 方式一：安装脚本（推荐）

```bash
curl -fsSL https://raw.githubusercontent.com/fe-spark/EcoHub/main/scripts/install-release.sh \
  | ECOHUB_IMAGE=ghcr.io/fe-spark/ecohub:latest \
    JWT_SECRET="$(openssl rand -hex 32)" \
    ECOHUB_ADMIN_PASSWORD='请改成强密码' \
    MYSQL_ROOT_PASSWORD='请改成强密码' \
    MYSQL_PASSWORD='请改成强密码' \
    REDIS_PASSWORD='请改成强密码' \
    sh
```

- 变量必须写在 `sh` 之前；可通过 `ECOHUB_INSTALL_DIR` 更换安装目录（默认 `~/ecohub`）。
- 脚本会创建 `data/mysql`、`data/redis`、`data/uploads`，下载 `docker-compose.yml` 与 `.env.example`（不覆盖已有 `.env` 与 `docker-compose.override.yml`），并将 `ecohub` 命令安装到 `/usr/local/bin`（或 `~/.local/bin`）。
- `install` 和 `update` 仅写入 `ECOHUB_IMAGE`、`WEB_PORT`、`SERVER_PORT`、`JWT_SECRET`、`ECOHUB_ADMIN_PASSWORD`、`MYSQL_ROOT_PASSWORD`、`MYSQL_PASSWORD`、`REDIS_PASSWORD` 8 个变量，其余自定义行保留。未传入密码时使用模板默认值（管理员 `admin`、数据库 `ecohub`），公网开放前务必修改。

## 方式二：1Panel

1. 新建 Compose 编排并粘贴 [deploy/release/compose.yml](../deploy/release/compose.yml)。
2. 配置 `ECOHUB_IMAGE`、`WEB_PORT`、`SERVER_PORT`、`JWT_SECRET`、`ECOHUB_ADMIN_PASSWORD`、`MYSQL_*`、`REDIS_*`。
3. 启动后确认 `Eco-hub`、`Eco-mysql`、`Eco-redis` 均在运行，将反向代理指向 `http://127.0.0.1:3000`。
4. 升级：修改 `ECOHUB_IMAGE` 后执行 `docker compose pull && docker compose up -d`。

## 方式三：手动 docker run

```bash
mkdir -p ~/ecohub/data/mysql ~/ecohub/data/redis ~/ecohub/data/uploads
docker network inspect Eco-network >/dev/null 2>&1 || docker network create Eco-network

MYSQL_ROOT_PASSWORD='请改成强密码'
MYSQL_PASSWORD='请改成强密码'
REDIS_PASSWORD='请改成强密码'
JWT_SECRET="$(openssl rand -hex 32)"

docker run -d --name Eco-mysql --restart always --network Eco-network \
  -e MYSQL_ROOT_PASSWORD="$MYSQL_ROOT_PASSWORD" \
  -e MYSQL_DATABASE=eco -e MYSQL_USER=eco -e MYSQL_PASSWORD="$MYSQL_PASSWORD" \
  -v ~/ecohub/data/mysql:/var/lib/mysql mysql:8.4 \
  --performance-schema=OFF --innodb-buffer-pool-size=1G --innodb-redo-log-capacity=512M \
  --disable-log-bin --innodb-flush-log-at-trx-commit=2

docker run -d --name Eco-redis --restart always --network Eco-network \
  -v ~/ecohub/data/redis:/data redis:7.4-alpine redis-server --requirepass "$REDIS_PASSWORD"

until docker exec Eco-mysql mysql -ueco -p"$MYSQL_PASSWORD" -e 'SELECT 1' eco >/dev/null 2>&1; do sleep 2; done

docker run -d --name Eco-hub --restart always --network Eco-network \
  --add-host=host.docker.internal:host-gateway -p 3000:3000 -p 18080:8080 \
  -e PORT=8080 -e JWT_SECRET="$JWT_SECRET" -e ECOHUB_ADMIN_PASSWORD="请改成强密码" \
  -e MYSQL_HOST=Eco-mysql -e MYSQL_PORT=3306 -e MYSQL_USER=eco -e MYSQL_PASSWORD="$MYSQL_PASSWORD" -e MYSQL_DBNAME=eco \
  -e REDIS_HOST=Eco-redis -e REDIS_PORT=6379 -e REDIS_PASSWORD="$REDIS_PASSWORD" -e REDIS_DB=0 \
  -v ~/ecohub/data/uploads:/app/static/upload \
  -v /var/run/docker.sock:/var/run/docker.sock \
  ghcr.io/fe-spark/ecohub:latest
```

挂载 `/var/run/docker.sock` 仅用于后台「立即升级并重启」，不用该功能可移除。

## 访问地址与反向代理

| 地址 | 用途 |
| --- | --- |
| `http://<服务器IP>:3000` | 前台（EcoHub 客户端直接填写此主域名） |
| `http://<服务器IP>:3000/manage` | 管理后台（初始账号 `admin`） |
| `http://<服务器IP>:3000/api/provide/tvbox` | TVBox / 影视仓订阅 |
| `http://<服务器IP>:3000/api/provide/vod` | MacCMS 订阅 |
| `http://<服务器IP>:3000/api/provide/live` | 直播源订阅（`format=m3u` 或 TXT） |
| `http://<服务器IP>:3000/api/provide/live/epg.xml`（及 `.gz`） | XMLTV 节目单订阅 |
| `http://<服务器IP>:3000/api/provide/live/epg/diyp` | TVBox / 影视仓 DIYP 节目单接口 |

- 反向代理直接将整站指向 `127.0.0.1:3000` 并开启 HTTPS，`/api/*` 无需单独转发至 `18080`；安全组仅放行 `80`/`443`。
- 仅支持根路径部署（独立域名或独立端口），不支持挂载到子路径（如 `/ecohub`）。使用非标准端口对外反代时，转发 `Host` / `X-Forwarded-Host` 需保留外部端口（如 Nginx 使用 `$http_host`），并建议在后台填写带端口的「网站访问地址」。
- 订阅接口也可使用 `18080` 直连端口；前台与后台页面仅通过 `3000` 提供。
- 首次启动前台为空，在后台「数据采集 → 采集站点」核对 12 个预设采集站并执行一次全量采集。
- 前台登录与第三方订阅模式说明见 [常见问题与观影账号](./faq.md#前台需登录访问和第三方订阅有什么区别)。

## `ecohub` 常用命令

| 命令 | 说明 |
| --- | --- |
| `ecohub status` | 查看访问地址与容器状态 |
| `ecohub logs [-f] [ecohub]` | 查看最近 100 行日志 / 持续跟踪 / 仅看应用日志 |
| `ecohub start` / `stop` / `restart` | 启动 / 停止（保留数据） / 重建容器使 `.env` 生效 |
| `ecohub update` | 覆盖 `docker-compose.yml`、拉取 `.env` 中 `ECOHUB_IMAGE` 并重建容器 |
| `ecohub uninstall [--purge]` | 删除容器；加 `--purge` 额外删除 `data/`（均保留 `.env` 与 `ecohub`） |

- 后台「立即升级并重启」拉取 `<当前镜像仓库>:<最新 Release tag>`（不读取 `.env` 中固定的 tag；仅兜底分支回退 `:latest`）。
- 需保留自定义编排（如仅监听本机或移除 `18080`）时，在安装目录新建 `docker-compose.override.yml`（需 Compose v2.24.4+ 才支持 `!override`）：

```yaml
services:
  ecohub:
    ports: !override
      - "127.0.0.1:${WEB_PORT:-3000}:3000"
```

## 密码与端口生效规则

`ecohub start` / `restart` 只读取 `.env`，不读取终端临时变量：

| 变量 | 修改 `.env` 后 `ecohub restart` | 说明 |
| --- | --- | --- |
| `WEB_PORT`、`SERVER_PORT` | 生效 | |
| `REDIS_PASSWORD` | 生效 | Redis 每次启动按此值设置密码 |
| `JWT_SECRET` | 生效 | 已登录用户需重新登录 |
| `ECOHUB_ADMIN_PASSWORD` | 不生效 | 仅首次创建 `admin` 时写入，之后请在后台修改 |
| `MYSQL_PASSWORD`、`MYSQL_ROOT_PASSWORD` | 不生效且会导致连接失败 | MySQL 仅在 `data/mysql` 首次初始化时设置密码 |

## 自备数据库与环境变量

使用外置 MySQL / Redis 时，删除编排中内置的 `mysql`、`redis` 服务与 `depends_on`，将 `MYSQL_*`、`REDIS_*` 指向自备空库（容器访问宿主机请用 `host.docker.internal`，不要用 `127.0.0.1`）。

| 变量 | 默认值 | 读取方 | 说明 |
| --- | --- | --- | --- |
| `ECOHUB_IMAGE` | `ghcr.io/fe-spark/ecohub:latest` | Compose | 镜像 tag |
| `WEB_PORT` / `SERVER_PORT` | `3000` / `18080` | Compose | 宿主机 Web / API 直连端口 |
| `JWT_SECRET` | 无（模板提供示例值） | 应用 | 登录签名密钥，缺失时启动失败，必须改为随机串 |
| `ECOHUB_ADMIN_PASSWORD` | `admin` | 应用 | 仅首次创建 `admin` 时写入 |
| `MYSQL_ROOT_PASSWORD` | `ecohub`（模板注入） | 内置 MySQL | 仅首次初始化生效 |
| `MYSQL_HOST` / `PORT` / `USER` / `DBNAME` | `mysql` / `3306` / `eco` / `eco` | 应用 / MySQL | 数据库连接参数 |
| `MYSQL_PASSWORD` | 空串（模板注入 `ecohub`） | 应用 / MySQL | 内置 MySQL 仅首次初始化设置 |
| `MYSQL_INNODB_BUFFER_POOL_SIZE` / `REDO_LOG_CAPACITY` | `1G` / `512M` | 内置 MySQL | InnoDB 缓冲池与重做日志（面向 10w+ 默认数据量；内置 MySQL 默认关闭 `performance_schema` 与 `binlog`；低内存机器可在 `.env` 调至 `256M` / `128M` 或 `128M` / `64M`） |
| `REDIS_HOST` / `PORT` / `DB` | `redis` / `6379` / `0` | 应用 | Redis 连接参数 |
| `REDIS_PASSWORD` | 空串（模板注入 `ecohub`） | 应用 / Redis | 重启生效 |

- 出站网络代理统一在后台「网络代理」（`/manage/system/proxy`）配置，容器代理环境变量不生效。
- `NODE_NAME`、`ECOHUB_LOG_DIR`、`ECOHUB_TRUSTED_PROXIES` 等 Go 专用变量需手动写入编排 `environment`，详见 [服务端说明](../server/README.md#环境变量)。
- 发布镜像构建时已固定前端 `API_URL=http://127.0.0.1:8080`，部署时无需设置。
- 数据目录位于安装目录下 `data/mysql`、`data/redis`、`data/uploads`（挂载 `/app/static/upload`）；容器内日志文件 `/app/server/logs` 未挂载宿主机。

## 从 v2 升级到 v3

v3 与 v2 数据库不兼容且不提供迁移。请勿在已有 `./data/mysql` 上直接 `pull && up -d`、在 v2 后台点击「立即升级」或复用旧 `data/` 目录。

1. 删除旧容器（不影响宿主机 `data/`）：`docker rm -f Eco-hub Eco-mysql Eco-redis`。
2. **推荐**：使用 `ECOHUB_INSTALL_DIR=~/ecohub-v3` 全新安装到新目录（或新建 1Panel 编排、使用新空库）；若确认丢弃旧数据，也可清空原目录 `data/mysql`、`data/redis`、`data/uploads` 后重装。
3. 验证：`ecohub status` 显示三个容器正常运行，`/api/health` 返回 200，后台执行一次全量采集后前台出现影片。

## 故障排查

- **健康检查**：访问 `http://<服务器IP>:3000/api/health`（或 `18080`），就绪返回 200，启动中/维护态/退出中返回 503；也可访问 `/api/config/basic` 确认业务配置响应。
- **反复重启**：查看 `ecohub logs`。常见原因为数据库密码与首次初始化不一致或端口被占用；后端启动时等待 Redis 与 MySQL 各重试 30 次（间隔 2 秒）。
- **页面可开但接口报错**：检查反向代理是否将整站指向 Web 端口 `3000`。
- **端口被占用**：用 `docker ps -a` 查找并清理旧容器。

## 相关文档

[总览](../README.md) · [常见问题与观影账号](./faq.md) · [架构与开发指南](./architecture.md) · [版本说明](./RELEASE.md)
