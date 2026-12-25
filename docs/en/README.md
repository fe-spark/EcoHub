<div align="center">

<img src="../../logo.png" alt="EcoHub" width="110" />

# EcoHub

[![Release](https://img.shields.io/github/v/release/fe-spark/EcoHub)](https://github.com/fe-spark/EcoHub/releases)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Next.js](https://img.shields.io/badge/Next.js-16-black?logo=nextdotjs&logoColor=white)](https://nextjs.org/)
[![Docker](https://img.shields.io/badge/ghcr.io-fe--spark%2Fecohub-2496ED?logo=docker&logoColor=white)](https://github.com/fe-spark/EcoHub/pkgs/container/ecohub)
[![License](https://img.shields.io/badge/License-PolyForm%20Noncommercial%201.0.0-blue)](../../LICENSE)

**Self-hosted multi-source media aggregation system for public sites and private deployments, bundling the web UI, Go API, and subscription endpoints in a single image**

[中文](../../README.md) | English

[Live demo](https://eco.fe-spark.cn) · [Admin demo](https://eco.fe-spark.cn/manage) · [Deploy & Operations (ZH)](../deploy.md) · [FAQ & Accounts (ZH)](../faq.md) · [Release notes (ZH)](../RELEASE.md) · [Community](https://t.me/ecohub_club)

</div>

> [!WARNING]
> v3 is incompatible with v2 databases and provides no migration. Do not update directly over an existing `./data/mysql` or use "立即升级" in v2. See [Upgrading from v2 to v3 (ZH)](../deploy.md#从-v2-升级到-v3).

## Live demo

| Entry | URL | Account |
| --- | --- | --- |
| Site | [https://eco.fe-spark.cn](https://eco.fe-spark.cn) | No sign-in required |
| Admin | [https://eco.fe-spark.cn/manage](https://eco.fe-spark.cn/manage) | Username `guest`, password `guest` |

## Recommendations

| Kind | Provider | Notes | Link |
| --- | --- | --- | --- |
| Network | **MeowCloud** | Recommended; reliable network service | [Register](https://love.meowcloud.cyou/#/register?invite_code=aPaRhav1) |
| Network | **QingYu** | Recommended; reliable network service | [Register](https://www.lajiaoyun.xyz/#/register?code=oLA3JOfG) |
| Network | LiangXinYun | Alternative; from ¥2/mo | [Register](https://xn--9kqz23b19z.com/#/register?code=xAmvfdic) |
| Network | PeiQian | Alternative; from ¥1.5/mo | [Register](https://xn--mes358aby2apfg.com/register?code=FA4xlzHD&cover=sfw) |

## Main features

- **Multi-source collect**: JSON / XML APIs with scheduled full and incremental collects, collect record tracking, and failed-page retries.
- **Main source and search**: explicit global main source and independent poster source, in-memory pinyin/word search, and TMDB scraping.
- **Viewing site**: homepage banners and chart recommendations, multi-filter browsing, watch history, Artplayer with danmaku, IPTV-API live TV with EPG, and private access control.
- **Admin panel**: library and category rules, homepage management, analytics, outbound network proxy, backup/restore, and Telegram notifications.
- **Subscription endpoints**: exposes unified APIs for multiple clients:
  - `/api/provide/tvbox`: TVBox / 影视仓
  - `/api/provide/vod`: MacCMS
  - `/api/provide/live` (plus `/epg.xml`, `/epg.xml.gz`, `/epg/diyp`): Live TV & EPG

### Companion clients

Two standalone native mobile clients are included as git submodules. Enter the site's main domain in the app to sync the library and play with multi-source switching. Third-party subscriptions support three modes in the admin panel: "站点共享" (shared, keyless), "仅账号专属" (account-only `s_` keys), and "关闭" (disabled).

| Client | Platform & stack | Submodule path | Downloads |
| --- | --- | --- | --- |
| [EcoHub for Android](https://github.com/fe-spark/EcoHub-for-Android) | Android (Flutter 3.x) | `app-for-android/` | [Download APK (v1.3.1)](https://github.com/fe-spark/EcoHub-for-Android/releases/tag/v1.3.1) |
| [EcoHub for OHOS](https://github.com/fe-spark/EcoHub-for-OHOS) | HarmonyOS / OpenHarmony (API 13+) | `app-for-ohos/` | [Download HAP (v1.6.1)](https://github.com/fe-spark/EcoHub-for-OHOS/releases/tag/v1.6.1) |

## Quick start

Requirements: Docker 20+ and Docker Compose, with 2 CPU cores and 2 GB RAM or more recommended (running with MySQL 8 and Redis 7).

```bash
curl -fsSL https://raw.githubusercontent.com/fe-spark/EcoHub/main/scripts/install-release.sh \
  | ECOHUB_IMAGE=ghcr.io/fe-spark/ecohub:latest sh
```

After installation, the terminal prints the URLs, initial credentials, and subscription endpoints. The default web port is `3000`, the install directory is `~/ecohub`, and day-to-day maintenance uses the `ecohub` command.

### Admin sign-in

Open `http://<server-ip>:3000/manage`. An unauthenticated visit opens `/login`.

The first startup creates only the super user `admin`. The password is the value of `ECOHUB_ADMIN_PASSWORD` at that time. When the variable is unset, the password is `admin`.

1. Set the password before the first startup: place `ECOHUB_ADMIN_PASSWORD='use-a-strong-password'` before `sh` in the install command. The install script writes that value into `.env` in the install directory.
2. Change the password after the account exists: open "系统运维" (System operations) → "用户账号" (Accounts), click "编辑" (Edit) for `admin`, enter the new password, and click "保存" (Save). Changing `ECOHUB_ADMIN_PASSWORD` and restarting after that does not update the existing password.

> [!WARNING]
> Change the default password `admin` before public exposure.

For 1Panel, manual deployment, reverse proxies, and environment variables, see the [Deploy & Operations Guide (Chinese)](../deploy.md).

## Documentation

Detailed docs are maintained in Chinese to avoid duplication:

| Document | Contents |
| --- | --- |
| [Deploy & Operations](../deploy.md) | Install script, 1Panel, manual docker run, `ecohub` CLI, env vars, v2→v3 upgrade |
| [FAQ & Viewer Accounts](../faq.md) | Usage, proxy, danmaku, roles, email-code registration, subscriptions, account sync API |
| [Architecture & Development](../architecture.md) | Local setup, streaming publish, matching, caching, auth, task conflict rules |
| [Server](../../server/README.md) · [Web](../../web/README.md) | Go backend and Next.js frontend setup, APIs, and directory layout |
| [Release notes](../RELEASE.md) | Current and historical version changes |

<details>
<summary>Repository layout (click to expand)</summary>

```text
EcoHub/
├── server/              # Go backend API (Go 1.27+)
├── web/                 # Next.js frontend (Next.js 16)
├── app-for-android/     # Android client (git submodule)
├── app-for-ohos/        # OHOS client (git submodule)
├── deploy/release/      # Release compose file (compose.yml)
├── scripts/             # Install and CLI script install-release.sh (ecohub)
├── docs/                # Project documentation (deploy.md, faq.md, architecture.md, RELEASE.md, en/)
├── .github/workflows/   # GitHub Release and Docker image workflows
├── Dockerfile           # All-in-One release image
├── docker-compose.yml   # Local development compose
└── supervisord.conf     # Process manager config inside the release image
```

</details>

> [!NOTE]
> EcoHub provides and stores no media files. All metadata comes from collect APIs configured by the operator.

## Contributing and license

Maintained in spare time; [Issues](https://github.com/fe-spark/EcoHub/issues) and [Pull Requests](https://github.com/fe-spark/EcoHub/pulls) are welcome.

Licensed under the [PolyForm Noncommercial License 1.0.0](../../LICENSE) for noncommercial use only. Comply with local laws and the terms of use of each collect source.
