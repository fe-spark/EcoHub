<div align="center">

<img src="logo.png" alt="EcoHub" width="110" />

# EcoHub

[![Release](https://img.shields.io/github/v/release/fe-spark/EcoHub)](https://github.com/fe-spark/EcoHub/releases)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Next.js](https://img.shields.io/badge/Next.js-16-black?logo=nextdotjs&logoColor=white)](https://nextjs.org/)
[![Docker](https://img.shields.io/badge/ghcr.io-fe--spark%2Fecohub-2496ED?logo=docker&logoColor=white)](https://github.com/fe-spark/EcoHub/pkgs/container/ecohub)
[![License](https://img.shields.io/badge/License-PolyForm%20Noncommercial%201.0.0-blue)](./LICENSE)

**自托管多源影视采集聚合系统，支持公开建站与私有部署，单镜像集成前端、Go 后端与多端订阅**

中文 | [English](./docs/en/README.md)

[在线演示](https://eco.fe-spark.cn) · [管理后台](https://eco.fe-spark.cn/manage) · [部署与运维](./docs/deploy.md) · [常见问题](./docs/faq.md) · [版本说明](./docs/RELEASE.md) · [交流群组](https://t.me/ecohub_club)

</div>

> [!WARNING]
> v3 与 v2 数据库不兼容且不提供数据迁移，请勿在已有 `./data/mysql` 上直接更新或使用 v2「立即升级」。升级请见 [部署与运维 → 从 v2 升级到 v3](./docs/deploy.md#从-v2-升级到-v3)。

## 在线演示

| 入口 | 地址 | 账号 |
| --- | --- | --- |
| 前台 | [https://eco.fe-spark.cn](https://eco.fe-spark.cn) | 无需登录 |
| 管理后台 | [https://eco.fe-spark.cn/manage](https://eco.fe-spark.cn/manage) | 用户名 `guest`，密码 `guest` |

## 推荐

| 类型 | 服务商 | 说明 | 链接 |
| --- | --- | --- | --- |
| 网络 | **速喵云** | 主力推荐，稳定网络服务 | [注册](https://love.meowcloud.cyou/#/register?invite_code=aPaRhav1) |
| 网络 | **轻语机场** | 主力推荐，稳定网络服务 | [注册](https://www.lajiaoyun.xyz/#/register?code=oLA3JOfG) |
| 网络 | 赔钱机场 | 备选，低至 1.5 元/月 | [注册](https://xn--mes358aby2apfg.com/register?code=FA4xlzHD&cover=sfw) |
| 网络 | 良心云 | 备选，低至 2 元/月 | [注册](https://xn--9kqz23b19z.com/#/register?code=xAmvfdic) |

## 主要功能

- **多站采集**：支持 JSON / XML 接口、全量/增量定时采集、采集记录追踪与失败页重试。
- **主站与检索**：后台指定全局主站与独立海报源，支持内存拼音/分词检索与 TMDB 刮削。
- **观影网站**：首页轮播与榜单推荐、多维筛选、观看历史、Artplayer 弹幕播放、IPTV-API 电视直播与 EPG 节目单及私有访问控制。
- **管理后台**：片库与分类规则、首页管理、访问分析、网络代理、数据备份恢复与 Telegram 通知。
- **多端订阅**：提供多端统一订阅接口：
  - `/api/provide/tvbox`：TVBox / 影视仓
  - `/api/provide/vod`：MacCMS
  - `/api/provide/live`（及 `/epg.xml`、`/epg.xml.gz`、`/epg/diyp`）：电视直播与 EPG 节目单

### 配套客户端

提供两款独立移动端原生客户端（以 git submodule 形式随主仓关联），填入站点主域名即可同步片库与播放；支持多源切换。第三方订阅在后台分为「站点共享（免密钥）」「仅账号专属（`s_` 密钥）」「关闭」三种模式。

| 客户端 | 平台与技术栈 | 子模块路径 | 安装包 |
| --- | --- | --- | --- |
| [EcoHub for Android](https://github.com/fe-spark/EcoHub-for-Android) | Android（Flutter 3.x） | `app-for-android/` | [下载 APK（v1.3.1）](https://github.com/fe-spark/EcoHub-for-Android/releases/tag/v1.3.1) |
| [EcoHub for OHOS](https://github.com/fe-spark/EcoHub-for-OHOS) | HarmonyOS / OpenHarmony（API 13+） | `app-for-ohos/` | [下载 HAP（v1.6.1）](https://github.com/fe-spark/EcoHub-for-OHOS/releases/tag/v1.6.1) |

## 快速开始

环境要求：Docker 20+、Docker Compose，建议 2 核 CPU 与 2 GB 内存及以上（配合 MySQL 8 与 Redis 7）。

```bash
curl -fsSL https://raw.githubusercontent.com/fe-spark/EcoHub/main/scripts/install-release.sh \
  | ECOHUB_IMAGE=ghcr.io/fe-spark/ecohub:latest sh
```

安装完成后，终端输出访问地址、初始账号与订阅地址。默认 Web 端口为 `3000`，安装目录为 `~/ecohub`，日常维护使用 `ecohub` 命令。

### 后台登录

打开 `http://<服务器IP>:3000/manage`。未登录时进入 `/login`。

首次启动只创建超级用户 `admin`。密码取首次启动时的 `ECOHUB_ADMIN_PASSWORD`，未设置时为 `admin`。

1. 在首次启动前设置密码：将 `ECOHUB_ADMIN_PASSWORD='请改成强密码'` 写在安装命令的 `sh` 之前。安装脚本会将该值写入安装目录的 `.env`。
2. 账号已存在后修改密码：打开「系统运维」→「用户账号」，对 `admin` 点击「编辑」，填写新密码后点击「保存」。此后修改 `ECOHUB_ADMIN_PASSWORD` 并重启不会更新已有密码。

> [!WARNING]
> 公网开放前请修改默认密码 `admin`。

1Panel、手动部署、反向代理与其余环境变量见 [部署与运维指南](./docs/deploy.md)。

## 文档

| 文档 | 内容 |
| --- | --- |
| [部署与运维指南](./docs/deploy.md) | 安装脚本、1Panel、手动部署、`ecohub` 命令、环境变量与 v2→v3 升级 |
| [常见问题与观影账号](./docs/faq.md) | 采集使用、网络代理、弹幕、角色权限、邮箱验证注册、个人专属订阅与账号 API |
| [架构与开发指南](./docs/architecture.md) | 本地开发、流式发布、跨站匹配、缓存、双端鉴权与计划任务冲突规则 |
| [服务端说明](./server/README.md) · [前端说明](./web/README.md) | Go 后端与 Next.js 前端的本地启动、接口、目录结构与常用命令 |
| [版本说明](./docs/RELEASE.md) | 当前及历史版本变更（Release 正文） |

<details>
<summary>仓库目录结构（点击展开）</summary>

```text
EcoHub/
├── server/              # Go 后端 API（Go 1.27+）
├── web/                 # Next.js 前端（Next.js 16）
├── app-for-android/     # Android 客户端（git submodule）
├── app-for-ohos/        # OHOS 客户端（git submodule）
├── deploy/release/      # 发布编排 compose.yml
├── scripts/             # 安装与管理脚本 install-release.sh（ecohub）
├── docs/                # 项目文档（deploy.md、faq.md、architecture.md、RELEASE.md、en/）
├── .github/workflows/   # GitHub Release 与 Docker 构建工作流
├── Dockerfile           # All-in-One 发布镜像
├── docker-compose.yml   # 本地开发编排
└── supervisord.conf     # 镜像内进程管理配置
```

</details>

> [!NOTE]
> EcoHub 不提供也不存储任何影视文件，全部数据来自部署者自行配置的采集接口。

## 参与贡献与许可

本项目由作者业余维护，欢迎提交 [Issues](https://github.com/fe-spark/EcoHub/issues) 与 [Pull Requests](https://github.com/fe-spark/EcoHub/pulls)。

基于 [PolyForm Noncommercial License 1.0.0](./LICENSE) 发布，仅允许非商业用途；使用时请遵守当地法律法规及采集站使用条款。
