Release **v3.3.4**, image `ghcr.io/fe-spark/ecohub:v3.3.4` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x / v3.3.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.3.4 changes

- **Banner scraping**: fix scraped TMDB posters and backdrops being replaced by poster-source images.

---

Release **v3.3.3**, image `ghcr.io/fe-spark/ecohub:v3.3.3` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x / v3.3.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.3.3 changes

- **Umami**: send screen size and the visitor's public IP so device and country are no longer all unknown.
- **Telemetry**: integrate Sentry and Umami reporting and remove local analytics storage.
- **Cloud ad filter**: add proxy routing support and fix incomplete probe caching and master playlist notices.
- **Playback resume**: fix resume position loss on initial load and source switches.

---

Release **v3.3.2**, image `ghcr.io/fe-spark/ecohub:v3.3.2` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x / v3.3.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.3.2 changes

- **Server-side HLS ad filtering**: add `/api/hls/clean` with multi-signal + TS header ad detection, playlist rewriting, Gzip/Deflate decompression, browser UA passthrough fallback, and 10-minute VOD caching via singleflight.
- **Web player integration**: remove legacy client-side filtering scripts, route VOD HLS streams through `/api/hls/clean` with `X-AdFilter-Removed` toast stats and instant fallback on proxy failure, and fix manifest failures hanging on `startLoad()` instead of reporting fatal errors.
- **Security & diagnostics**: improve dual-stack ULA/public IP outbound checks, expose `X-AdFilter-Removed` in CORS, and emit warn-level diagnostics on 502 failures.

---

Release **v3.3.1**, image `ghcr.io/fe-spark/ecohub:v3.3.1` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x / v3.3.0: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.3.1 changes

- **Live TV**: redesign the 16:9 player stage and channel grid with local filtering cache, loading state transitions, and fixed logo placeholders.
- **Live compatibility & admin**: filter plain HTTP streams under HTTPS, enable single-stream probing, fix toggle persistence, and refine admin containers.
- **Analytics**: isolate source distribution and device models by client/platform, fix play-source switch throttling, TVBox search deduplication and source card visibility, category rules, and stale data on filter changes.

---

Release **v3.3.0**, image `ghcr.io/fe-spark/ecohub:v3.3.0` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.3.0 changes

- **Live TV**: add live source management, multi-line playback with speed probing, and TVBox live integration.
- **Parsing & caching**: support redirect configs, fix playlist parsing, truncation, and cache races, with paginated lists.
- **Player, analytics & UI**: add live tracking and fix analytics metrics, refining player controls, admin menus, and layouts.

---

Release **v3.2.16**, image `ghcr.io/fe-spark/ecohub:v3.2.16` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.16 changes

- **Cross-source import**: search enabled peer sources, preview lines and metadata, deduplicate against the primary source, and import directly from picker rows.
- **Auto-follow & manual sync**: follow upstream updates across primary switches, auto-disable on manual line edits, sync on demand, and clean tracking fields in batches on source removal.
- **Streamed search & non-blocking DDL**: add `film_name_fts` with version-keyed cache invalidation, cursor fallback, `ALGORITHM=INSTANT`, serialized online indexing, and throttled backfill.
- **Health gate & maintenance fallback**: bind HTTP before initialization, expose 503 readiness on `/api/health` for Compose probes, and poll for recovery on 502/503/504 or network outages.
- **Player & danmaku fixes**: apply read deadlines only to body requests with `no-store` danmaku responses, and refine episode list and daily-update button layouts.

---

Release **v3.2.15**, image `ghcr.io/fe-spark/ecohub:v3.2.15` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.15 changes

- **Danmaku fallback**: fall back to the sole season-1 entry when no sequel exists, and retry across sibling mirrors.
- **Danmaku cache & refresh**: shorten empty-episode cache to 30s with `SetNX` protection, and bypass cache on manual retries.
- **Sniff timeouts & budget**: extend custom API timeouts with an overall request budget and propagate request cancellation.
- **Player action bar**: move autoplay and next-episode controls below the player to expand sidebar episode list space.

---

Release **v3.2.14**, image `ghcr.io/fe-spark/ecohub:v3.2.14` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.14 changes

- **Channel header**: redesign channel titles with a scrollable subcategory rail.
- **Library filter**: unify the filter console and auto-expand rows with active items.
- **Recommend sync**: merge home recommend groups automatically when root category rules apply.
- **Play breadcrumbs**: resolve rule-mapped categories for breadcrumbs and header highlight.
- **Theater episodes**: remove sidebar height cap and add multi-column list grid.
- **Source deletion**: use dedicated long-timeout sessions, adaptive batch shrinking, and progress reporting.
- **Browsing fixes**: strip HTML entities, add fallbacks, and support stream replay.

---

Release **v3.2.13**, image `ghcr.io/fe-spark/ecohub:v3.2.13` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.13 changes

- **Write-pool backpressure**: bound pending page writes in the collect write pool to prevent memory accumulation when HTTP fetching outpaces database writes.
- **FIFO concurrency gate**: replace periodic `sync.Cond` polling with a FIFO waiter queue to avoid thundering-herd wakeups and page starvation.
- **Container memory defaults**: add default `GOMEMLIMIT` and `NODE_OPTIONS` environment configurations to `docker-compose.yml`.

---

Release **v3.2.12**, image `ghcr.io/fe-spark/ecohub:v3.2.12` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.12 changes

- **Canvas danmaku engine**: replace the third-party danmaku plugin with a custom offscreen-sprite engine featuring 4-layer parallax depth, stalled refill, and an integrated control-bar settings UI (#133).
- **TS-probe ad filter**: add divide-and-conquer MPEG-TS header PTS/SPS probing for fragmented streams, move the toggle into player settings (off by default), and isolate algorithms under `VideoPlayer/algorithms/`.
- **Danmaku cache and local query**: add a 10-minute negative cache for deterministic empty sniff results, filter unplayable candidates, and fetch the latest 2,000 local danmakus sorted by playback time.

---

Release **v3.2.11**, image `ghcr.io/fe-spark/ecohub:v3.2.11` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.11 changes

- **Danmaku candidate switcher**: allow viewers to pick or switch external danmaku candidate works from an in-player panel, persisted locally per film and carried across episodes (#131).
- **Library metadata disambiguation**: use film year and category metadata from the local library as soft disambiguation hints and raise the comment fetch timeout to 18s.
- **Player danmaku UX**: integrate the source switch button into the player danmaku control group, simplify status prompts, and support retry on failure.

---

Release **v3.2.10**, image `ghcr.io/fe-spark/ecohub:v3.2.10` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.10 changes

- **M3U8 ad filtering**: filter ad segments in HLS playlists with automatic fallback to the original stream on fatal errors, controlled by a default-on toggle in player settings.
- **Filter toast notification**: display a centered top toast inside the player after the first frame starts playing, supporting normal, web-fullscreen, and native-fullscreen modes.
- **Category rule entry**: consolidate category rule configuration into the Category Management page with primary-source parameter pass-through and remove the standalone sidebar entry.

---

Release **v3.2.9**, image `ghcr.io/fe-spark/ecohub:v3.2.9` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- First startup automatically recreates `tvbox_config` keyed by `source_id` so settings are stored per primary source without manual intervention.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.9 changes

- **Subscribe management page**: add a super-admin `/manage/subscribe` page under Content Management to configure source filtering and TVBox direct sites per primary source.
- **Cross-client source filtering**: allow filtering secondary collect sources with manual-source toggle and source allowlist across `/api/provide/vod` and `/api/films/play-info` without polluting detail caches.
- **TVBox direct sources**: allow `/api/provide/tvbox` to include enabled collect sites as direct entries alongside custom JSON/XML direct sites.
- **Lifecycle & backup integration**: cascade clean TVBox configs on source removal, source replacement, and full site reset, and include per-source configs in backup export/import.

---

Release **v3.2.8**, image `ghcr.io/fe-spark/ecohub:v3.2.8` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- Danmaku cache keys stay `Danmaku:v2`, but now include sequel, year, and category. After upgrading, delete Redis keys `EcoHub:Danmaku:*` once, or the previous lists keep being served.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.8 changes

- **Spread same-second danmaku**: comments that share one timestamp are spaced across that second, instead of launching as one column.
- **Playback stays aligned**: comments are picked by time. Resizing no longer snaps flying comments back to the right edge. Network comments scale with the global font size and keep a stroke.
- **Stricter work matching**: a candidate is rejected when sequel shape, category, or year does not agree. Extras and previews are not treated as regular episodes.
- **Public danmaku hosts stay checked**: private dialing is allowed only for private or loopback literals. Hostnames are still checked at connect time.

---

Release **v3.2.7**, image `ghcr.io/fe-spark/ecohub:v3.2.7` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- Danmaku cache keys stay `Danmaku:v2`; the version is not bumped. After upgrading, delete Redis keys `EcoHub:Danmaku:*` once, or the pre-spread lists keep being served.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.7 changes

- **Match danmaku by work identity**: verify the title, season, and sequel number before matching an episode. Return unmatched when no candidate is reliable or several remain ambiguous, instead of falling back to list position.
- **Private danmaku API URLs**: custom danmaku endpoints may use LAN or Docker-internal addresses. Only `http`/`https` format is checked. Other outbound requests still reject private addresses.

---

Release **v3.2.6**, image `ghcr.io/fe-spark/ecohub:v3.2.6` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- First startup automatically adds `manual_mode`, `auto_scrape`, and `filter_unscraped` to `banner_quick_configs` along with `banner_slots.tmdb_id`.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.6 changes

- **Unified banner settings & manual mode isolation**: consolidate strategy, category quotas, `autoSync`, `autoScrape`, and `filterUnscraped` into Banner Settings with backup export/import support; add `manualMode` to restrict sites to manual arrangement/scraping and isolate them from auto-rearrange and global TMDB config updates.
- **On-demand TMDB scraping & live SSE progress**: add high-confidence TMDB auto-matching (normalized title/subtitle match, media-type check, and ±1 year tolerance) across quick-generate, slot film replacement, and auto-rearrange, with live SSE progress streaming via `/api/manage/banners/progress-stream`.
- **Per-slot scrape state & full reset rearrange**: determine banner scraped status and filtering strictly from each slot's own `tmdb_id` without inheriting library-wide scrape history, add full slot reset when confirming clear-and-rearrange, and serialize per-source sync workers with immediate stop checks when `manualMode` or `autoScrape` changes.

---

Release **v3.2.5**, image `ghcr.io/fe-spark/ecohub:v3.2.5` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- First startup automatically creates the `banner_quick_config` table and initializes a default `douban` quick-arrange config when the primary source has no banners.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.5 changes

- **Banner arrangement persistence**: persist per-source quick-arrange strategies and category quotas with backup export/restore support and an auto-sync toggle in the banner workspace.
- **Auto-rearrange & startup init**: initialize a default `douban` arrangement config for empty primary sources on startup, automatically rearrange banners after collection or search-index completion across all strategies, and emit system logs.
- **Concurrency safety**: add optimistic `ConfigVersion` guards on auto-rearrange writes and remove synchronous cross-module lock checks from search-index completion listeners.

---

Release **v3.2.4**, image `ghcr.io/fe-spark/ecohub:v3.2.4` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.4 changes

- **Homepage & mobile layout**: split out `HomeHeroDeck` and `DailyUpdatesCards` to prevent pre-init card flash, disable desktop particle effects on touch screens, add horizontal scroll controls for recommendations, and support mobile horizontal category scrolling with a 10-item hot sidebar.
- **Analytics**: quote the `rank` column in historical dashboard queries via `clause.OrderByColumn` with unit tests, display error messages when non-silent dashboard or log requests fail, and preserve chart legend selections across data refreshes.
- **System logs**: refactor into a unified single-card console with level count filters, live keyword filtering and highlighting, line-wrap toggle, clipboard fallback and `.log` export, initial skeleton loading, and fixed-height desktop scrolling.
- **Documentation**: add initial admin password and `guest` demo account instructions across Chinese and English overview READMEs, and move demo site details into a dedicated section.

---

Release **v3.2.3**, image `ghcr.io/fe-spark/ecohub:v3.2.3` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- Analytics has been refactored with new Redis keys and API routes; legacy analytics cache keys are not compatible, and new columns are applied on startup.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.3 changes

- **Access control**: restrict analytics menu, page, and admin endpoints strictly to super admins, blocking visitors and normal users.
- **Visitor multi-login**: allow concurrent logins on visitor accounts without session kickout; single-device logout preserves other sessions while password, role, disable, or delete changes revoke all.
- **Analytics module**: extract standalone `analytics` package and `/api/manage/analytics/*` routes with daily 96-slot Redis hashes and memory-only write enrichment.
- **Dashboard UI**: rebuild analytics views with ECharts, sticky filter bar, persistent KPI row, and Traffic / Content / Logs workspace tabs.
- **Concurrency & reliability**: wait for rollup shutdown cleanly, guard rollup enablement under lock, chunk batched `IN` queries, and drop stale log responses.

---

Release **v3.2.2**, image `ghcr.io/fe-spark/ecohub:v3.2.2` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x / v3.2.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- First startup runs an online migration to add `last_record_id` with its index and drop `collect_record_films`.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.2 changes

- **Collect records**: drop `collect_record_films` and the batch-films modal; store single-update IDs in `target_mids`.
- **Telegram notify**: query primary updates directly via `film_index.last_record_id` with a two-level flow.
- **Playlists & memory**: append suffixes to duplicate manual lines and free per-source dedup sets once finished.
- **Admin UI**: streamline collect records to 7 columns, add non-primary alerts, and unify config load locks.

---

Release **v3.2.1**, image `ghcr.io/fe-spark/ecohub:v3.2.1` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.1 changes

- **Standalone collect engine**: extract the `engine` core package, remove the fixed `200ms` interval, legacy write scheduler, and related config fields, and reuse probed page-1 items.
- **Adaptive 429 throttling**: honor `Retry-After` headers, deduplicate per-burst window halving by epoch, and apply two-stage dynamic request pacing with gradual recovery.
- **Concurrent write path**: shard page write locks by `(source_id, source_mid)` for same-source parallel writes, skip unchanged pages via lock-free preflight reads, and batch `CASE WHEN` / tuple updates.
- **Orchestration & concurrency fixes**: offload post-write affected-MID fan-out, prevent pre-canceled seed goroutine leaks, and retain `FOR UPDATE` row locks against concurrent film deletion.

---

Release **v3.2.0**, image `ghcr.io/fe-spark/ecohub:v3.2.0` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.2.0 changes

- **Home management & hot-chart sync**: upgrade the banner admin menu into a unified "Home Management" view ("Banners" and "Recommendations") to reorder and toggle built-in sections and custom groups; add Douban & Bangumi ranking charts with random/Douban quick-banner strategies, 6-hour and post-collect chart syncing, first-setup category-group import, fallback `cid` index alignment, and strictly read-only public category reads (protecting rule-root categories and related-movie source filtering).
- **Collect scheduling, ledger & write stability**: overhaul collect concurrency boundaries, epoch validation on displaced exits, and streaming clustered ledger cleanup; restore 16 concurrent write slots without cross-source `matchKey` lock contention; enforce ordered row locking during film writes and orphan cleanup, fix out-of-order empty-page truncation, reseal retry convergence, progress/lock token races, and config-import sync locking, and add the `partial_stopped` batch status.
- **Security hardening, SSRF & private mode**: upgrade passwords to `bcrypt` with transparent MD5 migration and reject whitespace password-change bypasses, replace global username login lockouts with IP / IP+account limiters, tighten SSRF/cross-scheme CORS checks, upload magic-byte/`nosniff` guards, and credential redaction, and enforce private-mode and `/provide` visibility/bounds checks plus subscription QR code support.
- **HTTP policy, MySQL migration lock & server refactor**: reorganize internal server packages by domain with explicit hook wiring, isolate per-source Telegram ledger stats and process callbacks concurrently, isolate MySQL advisory migration lock connections cleanly, and enforce SSE/upload timeouts, maintenance shutdown gates, web UX fixes, and full concurrency/security regression coverage.

---

Release **v3.1.6**, image `ghcr.io/fe-spark/ecohub:v3.1.6` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.1.6 changes

- **Collect notification**: align public-visible summary counts and category buckets with the current primary source, and add multi-source interactive title lists and paginated ledger queries.
- **Play page speed probe**: switch to 2-way concurrent probing of the highest-bandwidth variant, ignore `AVERAGE-BANDWIDTH` interference, widen timeouts, and compute speed from read bytes when partial segments are fetched before timeout.

---

Release **v3.1.5**, image `ghcr.io/fe-spark/ecohub:v3.1.5` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.1.5 changes

- **Category film counts**: category management shows film counts per source. A failed count returns an error instead of a fallback number.
- **Mapping rule preview**: preview now runs in the browser. When several exact-name rules match, only the last one applies.
- **Collect notification**: Telegram is sent immediately when a collect run stores no pages, including when pages were fetched but every save failed and the run was then stopped.
- **Play page**: episode list and source switching are split apart. With more than 100 episodes, reverse order stays on the last group while playback continues. Speed tests run one source at a time.

---

Release **v3.1.4**, image `ghcr.io/fe-spark/ecohub:v3.1.4` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.1.4 changes

- **Private access auth (#111)**: clear stale auth cookies and redirect to the login page with the original return path when an expired or invalid cookie remains; separate auth failures, network errors, and genuine empty libraries in public pages.

---

Release **v3.1.3**, image `ghcr.io/fe-spark/ecohub:v3.1.3` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.1.3 changes

- **Empty library & category guide (#112)**: show the collect-center guide on the homepage and valid category/filter pages when the search index is not ready yet; only report invalid category when the category does not exist or is hidden.

---

Release **v3.1.2**, image `ghcr.io/fe-spark/ecohub:v3.1.2` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.1.2 changes

- **Config import (#109)**: replacing collect sources keeps the live film count for sources that already exist with the same ID; new sources start at 0. Import rejects duplicate source addresses, ignoring host case and a trailing slash. Modules absent from a backup cannot be selected. Search and homepage caches are cleared even when the primary source ID stays the same.
- **Library size (#108, #109)**: workbench totals for films, categories, and today's failed pages now sum every collect source. Incremental count caches are gone; stats recompute asynchronously after collection, with ingesting and computing states in the UI. Refreshes skipped during collection are marked dirty, and single-film collection also refreshes stats.
- **Cross-source matching (#110)**: peer playlists and posters compare normalized root categories instead of each site's local Pid. Missing category names do not match. Names ending in 剧 or 片 are no longer folded into TV or movie automatically.
- **Collection stop**: in-flight probes cancel immediately, fetched pages dropped before queueing are discarded, and stopped sources skip the synchronous publish lock. Tasks are marked stopped before probes are canceled.
- **Admin UI**: the header primary-source selector labels the current primary and fixes alignment; the admin password confirm dialog submits on Enter (#108).

---

Release **v3.1.1**, image `ghcr.io/fe-spark/ecohub:v3.1.1` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x / v3.1.0: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.1.1 changes

- **Per-source category and banner management (#107)**: category and banner management default to the current primary source and support switching to manage any collect source's category order, visibility, and banners.
- **Hidden categories excluded from peer playback supplement**: films under hidden categories on non-primary sources are no longer attached as peer playback sources in primary film or TVBox details; dynamic playback caches are invalidated on category or rule changes.
- **Search reseal optimization**: large batch reseals reuse verified primary ownership and fall back to sequential full-site rebuild above the threshold to reduce peak memory usage.
- **TMDB, gallery & management refinements**: streamlined TMDB matching by removing background auto-match jobs, unified gallery file deletion checks (delete disk files before DB records), and refactored proxy, notification polling, auth helpers, and admin page shells.

---

Release **v3.1.0**, image `ghcr.io/fe-spark/ecohub:v3.1.0` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- **The first startup builds the banner score index** `idx_film_index_cat_score`. If the film-list index `idx_film_index_source_updated` is missing, the same startup builds it and recounts each source's film total. A large catalog can make these steps slow. If the recount fails, the previous totals stay. Film rows and collect records are left unchanged. Instances already running `v3.1.0-beta.x` upgrade smoothly.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.1.0 changes

- **Global primary source & search index**: in-memory search index keeps only the current primary source and drops the previous index on switch; completed global primary switching, disable/delete handover validation, admin access enforcement, batch-delete queue cancellation, primary deleting indicator in header selector, and fixed full-page remount flicker on batch delete (#98).
- **Category rules & hidden-category filtering (#106)**: synthetic root groups created by `CategoryRoot` rules use dedicated `film_category` rows and non-colliding public IDs; added "All Groups" rule filter, cascading `CategorySub` merging on demoted root categories, and visible representative selection for partially hidden merged groups; filtered hidden subcategories out of homepage recommendations, category rank pools, and banner candidates.
- **Provide API, TVBox & workbench**: public APIs, lists, and TVBox subscriptions expose only the current primary source with cleaner line sorting; workbench shows primary and per-source film, category, and today's failed page stats.
- **Search, filters & banners**: added simplified/traditional and fullwidth/halfwidth matching plus literal `%`/`_` escaping on non-primary queries; optimized banner candidate queries and skipped films without play lines.
- **Reset & server hardening**: improved large-catalog reset/seed rebuild; added danmaku validation and IP rate limits, SSRF and bounded decompression guards, config redaction, and concurrency/cache safety fixes.

---

Release **v3.0.6**, image `ghcr.io/fe-spark/ecohub:v3.0.6` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- **Upgrading from v3.0.5 clears collect records on startup**: `collect_records` and `collect_record_films` are dropped and recreated. A database that already ran v3.0.6-beta.2 or later is not cleared again. The film catalog is not stored in these tables and is left unchanged.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.0.6 changes

- **Rate limit**: after 20 page failures in a row, in-flight requests are cancelled and the source pauses for about 2 minutes, then continues the unfinished pages. Pages that already failed are not retried. The count starts over after the pause, and another 20 failures interrupt the round.
- **Collect records**: columns are time, trigger, window, duration, updated films, pages, sources, and status, with auto-refresh. A running round matches the collect center. Film ids updated in the round are saved when it ends.
- **Last collect pages**: the count resets to 0 when a collect starts, then follows this round's successful pages, and stays at the finished count.
- **Page-count probe**: a failure is retried twice. The source is marked failed only after all three attempts fail.

---

Release **v3.0.5**, image `ghcr.io/fe-spark/ecohub:v3.0.5` (`:latest` also points to this release). For deployment steps, see the [Deploy guide](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/deploy.md).

[中文](https://github.com/fe-spark/EcoHub/blob/main/docs/RELEASE.md) | English

### Upgrade notes

- v3.0.x: for installations managed by `ecohub`, run `ecohub update`. For 1Panel or self-managed compose files, run `docker compose pull && docker compose up -d` in the install directory.
- **v3.0.3 no longer reads `HTTPS_PROXY`, `HTTP_PROXY`, or `ALL_PROXY`**: the three variables have been removed from the compose files and `.env.example`, and values left in an existing `.env` no longer take effect. Deployments that relied on these variables to route danmaku or Telegram traffic through a proxy must, after upgrading, enable the global proxy in "网络代理" (Network proxy) in the admin panel and enable the "弹幕抓取" (Danmaku fetching) or "Telegram 机器人" (Telegram bot) module; otherwise these requests connect directly.
- v2.x: not compatible; no migration is provided. See [Upgrading from v2 to v3](https://github.com/fe-spark/EcoHub/blob/main/docs/en/guide/v2-to-v3.md).

### v3.0.5 changes

- **Play page**: when no play source is specified, playback starts on the main source. Speed-based source selection can be turned on to pick a line for the current episode by sustained transfer speed. The sidebar shows the results, a retest is available, and a manual choice is not overwritten. Selection is off by default. A playback failure only reports the error and no longer switches lines automatically (#87, #91).
- **Collect joins an open round**: while a seal is open and a collect queue is still running, a new scheduled or manual collect joins that round and sealing waits until every queue has finished. A new collect is refused when no queue is running. Sources in the same batch that have not started are no longer marked failed just because an earlier source has reached indexing. When a scheduled run overlaps the next tick, one extra round collects the sources that were idle, after the current queue finishes. The refusal states whether the search index is updating or this round is about to be stored, and says that collects already running will finish. A rejected enqueue releases sources it had already reserved (#92).
- **Search index seal**: sealing runs once, only after every collect queue has finished. A full sequential rebuild runs only when the in-memory index is unavailable, empty, or fails to read; all other cases patch incrementally by changed ID. Saving the collect record does not block sealing. A collect round ends only after this round's update succeeds (#92).
- **Write concurrency**: concurrent writes start at 16 and move with recent page latency, down to 2 and capped at 16. A doubled latency or a lock wait removes one writer; a faster window adds one back. One source still writes serially. Page workers and in-flight fetches follow the current writer count.
- **Transient disconnects**: a source that already has successful pages, and then hits consecutive EOF, connection reset, or per-page timeout errors, pauses for about 15 seconds and retries those pages instead of recording a partial failure immediately. Each page is retried at most twice more, and the source takes at most 3 short pauses. Pages that still fail follow the existing consecutive-failure and 5-minute pause rules (#92).
- **Failed pages on the dashboard**: "采集失败页数" (failed collect pages) is the total of pages that failed during the current day in Beijing time, and each source can be expanded. An error in the batch detail can be opened in a dialog that separates the reason, the request URL, and the failed pages. Newly stored errors keep up to 2000 characters of the reason (#95).
