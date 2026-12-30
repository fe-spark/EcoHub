正式版 **v3.4.7**，镜像 `ghcr.io/fe-spark/ecohub:v3.4.7`（`:latest` 同步指向此版本）。部署步骤见 [部署与运维指南](https://github.com/fe-spark/EcoHub/blob/v3.4.7/docs/deploy.md)。

### 配套客户端

- Android：[v1.4.0](https://github.com/fe-spark/EcoHub-for-Android/releases/tag/v1.4.0)
- OHOS：[v1.7.1](https://github.com/fe-spark/EcoHub-for-OHOS/releases/tag/v1.7.1)

### 升级说明

- v3.x：通过 `ecohub` 安装的，执行 `ecohub update` 或将 `.env` 中 `ECOHUB_IMAGE` 改为 `ghcr.io/fe-spark/ecohub:v3.4.7` 后更新。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/v3.4.7/docs/deploy.md#从-v2-升级到-v3)。

### v3.4.7 更新内容

- **TVBox 订阅导入**：支持从网址或 JSON 提取 `type: 0/1` 标准站点，接入采集站与自定义直连源导入。
- **自动测速与重测**：解析后自动并发测活，拆分可用/失败列表并支持单条或批量重测与代理开关。
- **播放线路排序**：保持播放线路按采集中心顺序展示，修正同站分组数值排序。
- **分类同步提示**：聚合分类同步异常提示，并在卡片短暂标识获取成功。

---

正式版 **v3.4.6**，镜像 `ghcr.io/fe-spark/ecohub:v3.4.6`（`:latest` 同步指向此版本）。部署步骤见 [部署与运维指南](https://github.com/fe-spark/EcoHub/blob/v3.4.6/docs/deploy.md)。

### 配套客户端

- Android：[v1.4.0](https://github.com/fe-spark/EcoHub-for-Android/releases/tag/v1.4.0)
- OHOS：[v1.7.0](https://github.com/fe-spark/EcoHub-for-OHOS/releases/tag/v1.7.0)

### 升级说明

- v3.x：通过 `ecohub` 安装的，执行 `ecohub update` 或将 `.env` 中 `ECOHUB_IMAGE` 改为 `ghcr.io/fe-spark/ecohub:v3.4.6` 后更新。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/v3.4.6/docs/deploy.md#从-v2-升级到-v3)。

### v3.4.6 更新内容

新增节目单当前节目自动聚焦。  
修复切换标签视频窗口跳动。  
修复直播列表滚动边界卡住。  
修复切台旧节目单残留问题。  
优化直播页布局与固定比例。  

---

正式版 **v3.4.5**，镜像 `ghcr.io/fe-spark/ecohub:v3.4.5`（`:latest` 同步指向此版本）。部署步骤见 [部署与运维指南](https://github.com/fe-spark/EcoHub/blob/v3.4.5/docs/deploy.md)。

### 配套客户端

- Android：[v1.4.0](https://github.com/fe-spark/EcoHub-for-Android/releases/tag/v1.4.0)
- OHOS：[v1.7.0](https://github.com/fe-spark/EcoHub-for-OHOS/releases/tag/v1.7.0)

### 升级说明

- v3.x：通过 `ecohub` 安装的，执行 `ecohub update` 或将 `.env` 中 `ECOHUB_IMAGE` 改为 `ghcr.io/fe-spark/ecohub:v3.4.5` 后更新；从 v3.4.4 升级会重建直播表且不保留旧直播数据。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/v3.4.5/docs/deploy.md#从-v2-升级到-v3)。

### v3.4.5 更新内容

新增 IPTV-API 托管直播。  
新增 EPG 节目单与台标反代。  
新增弹幕配置页与代理开关。  
新增影片聚合线路预览。  
修复跨站导入归因与去重。  
修复直播同步锁与权限判定。  
优化内网直连与数据库参数。  

---

正式版 **v3.4.4**，镜像 `ghcr.io/fe-spark/ecohub:v3.4.4`（`:latest` 同步指向此版本）。部署步骤见 [部署与运维指南](https://github.com/fe-spark/EcoHub/blob/v3.4.4/docs/deploy.md)。

### 升级说明

- v3.x：通过 `ecohub` 安装的，执行 `ecohub update` 或将 `.env` 中 `ECOHUB_IMAGE` 改为 `ghcr.io/fe-spark/ecohub:v3.4.4` 后更新。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/v3.4.4/docs/deploy.md#从-v2-升级到-v3)。

### v3.4.4 更新内容

- **非标准端口兼容**：订阅接口优先使用后台站点地址并收敛为 `origin`，修复非标准端口下订阅丢端口问题（#148）。
- **图片代理兼容**：默认 `wp.com` 图片代理跳过非 80/443 端口及含认证信息地址，修复带端口台标 400 失效问题（#148）。
- **电视直播展示**：移除后端 HTTPS 协议过滤与前端 `httpsOnly` 参数，保留全部频道与线路，不支持播放时提示移步设备端 App 观看。
- **文档更新**：部署文档补充仅支持根路径部署及非标准端口反代说明，更新 README 推荐信息。

---

正式版 **v3.4.3**，镜像 `ghcr.io/fe-spark/ecohub:v3.4.3`（`:latest` 同步指向此版本）。部署步骤见 [部署与运维指南](https://github.com/fe-spark/EcoHub/blob/v3.4.3/docs/deploy.md)。

### 升级说明

- v3.x：通过 `ecohub` 安装的，执行 `ecohub update` 或将 `.env` 中 `ECOHUB_IMAGE` 改为 `ghcr.io/fe-spark/ecohub:v3.4.3` 后更新。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/v3.4.3/docs/deploy.md#从-v2-升级到-v3)。

### v3.4.3 更新内容

- **弹幕匹配优化**：修复带年份片名匹配失败（#147）与电影/剧集跨类错配，按集数过滤无关候选。
- **弹幕渲染优化**：改为多层视差滚动渲染，优化字重、描边与通透度。
- **网站配置拆分**：后台网站配置拆分为 6 个独立选项卡（#146）。
- **观看进度同步**：修复多设备冲突误报，支持弱网手动重试。
- **统计维度增强**：Umami 新增聚合一级大类 `resource_root_cat` 上报。

---

正式版 **v3.4.2**，镜像 `ghcr.io/fe-spark/ecohub:v3.4.2`（`:latest` 同步指向此版本）。部署步骤见 [部署与运维指南](https://github.com/fe-spark/EcoHub/blob/v3.4.2/docs/deploy.md)。

### 升级说明

- v3.x：通过 `ecohub` 安装的，执行 `ecohub update` 或将 `.env` 中 `ECOHUB_IMAGE` 改为 `ghcr.io/fe-spark/ecohub:v3.4.2` 后更新。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/v3.4.2/docs/deploy.md#从-v2-升级到-v3)。

### v3.4.2 更新内容

- **统一入口网关**：容器内由 Go 接管 `:3000` 入口，`/api/*` 直达后端、前端页面反代至内部 Next.js，保留真实客户端 IP 与 Host。
- **Umami 统计修复**：埋点与可信反代统一读取 `X-Forwarded-Host`，修复经 `:3000` 访问时事件被误判为回环地址丢弃的问题。
- **网关安全与停机**：可信代理白名单统一校验 `X-Forwarded-Proto`，停机时并发排空双端口连接。

---

正式版 **v3.4.1**，镜像 `ghcr.io/fe-spark/ecohub:v3.4.1`（`:latest` 同步指向此版本）。部署步骤见 [部署与运维指南](https://github.com/fe-spark/EcoHub/blob/v3.4.1/docs/deploy.md)。

### 配套客户端

- Android：[v1.3.1](https://github.com/fe-spark/EcoHub-for-Android/releases/tag/v1.3.1)
- OHOS：[v1.6.1](https://github.com/fe-spark/EcoHub-for-OHOS/releases/tag/v1.6.1)

### 升级说明

- v3.x：通过 `ecohub` 安装的，执行 `ecohub update` 或将 `.env` 中 `ECOHUB_IMAGE` 改为 `ghcr.io/fe-spark/ecohub:v3.4.1` 后更新。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/v3.4.1/docs/deploy.md#从-v2-升级到-v3)。

### v3.4.1 更新内容

- **Umami 上报优化与安全加固**：过滤 4xx/5xx、爬虫、SSR、本机回环及 TVBox 异常搜索噪声事件；补充批次与单请求超时、队列满限频告警与 5s 退出排水；直连拨号阶段拦截 link-local/未指定地址并禁止重定向，完善上游错误提示。
- **埋点归一化与去重**：统一 Web 与 App 页面路径体系并按白名单裁剪 query 及锚点（剥离动态与敏感参数）；播放事件统一 30s 去重窗口，修复 2s/30s 混用淘汰误删问题；补充播放分类、采集站名称与分类导航标题富化。
- **配置一致性与缓存性能**：`analytics_config_records` 读写统一按 `id ASC` 首行操作并改为事务内原子更新（空表单例占位、校验移出事务）；新增影片元数据 1 分钟负缓存与分类导航 30s 进程内缓存。
- **前端与客户端遥测对齐**：默认关闭遥测直至配置同步完成，新增 `onAnalyticsReady` 回调避免首屏浏览/播放/直播事件丢失，同时关闭状态下不堆积监听器；放开播放/直播/搜索/分类页标准 PV 上报并同步更新 Android（v1.3.1）与 OHOS（v1.6.1）客户端。

---

正式版 **v3.4.0**，镜像 `ghcr.io/fe-spark/ecohub:v3.4.0`（`:latest` 同步指向此版本）。部署步骤见 [部署与运维指南](https://github.com/fe-spark/EcoHub/blob/v3.4.0/docs/deploy.md)。

### 配套客户端

- Android：[v1.3.0](https://github.com/fe-spark/EcoHub-for-Android/releases/tag/v1.3.0)
- OHOS：[v1.6.0](https://github.com/fe-spark/EcoHub-for-OHOS/releases/tag/v1.6.0)

### 升级说明

- v3.x：通过 `ecohub` 安装的，执行 `ecohub update` 或将 `.env` 中 `ECOHUB_IMAGE` 改为 `ghcr.io/fe-spark/ecohub:v3.4.0` 后更新。
- 升级后默认关闭注册；启用公开或邀请码注册前需先配置并启用 SMTP 邮件服务。
- 已移除全站共享订阅密钥，需在「网站配置 → 运行与访问控制 → 第三方订阅」选择「站点共享」「仅账号专属」或「关闭」。
- 新版客户端直接填写站点主域名；`/api/provide/app` 仅为旧版客户端保留，后续版本移除。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/v3.4.0/docs/deploy.md#从-v2-升级到-v3)。

### v3.4.0 更新内容

- **观影账号**：新增独立观影账号、头像裁剪上传、观看历史与收藏云端同步及多设备登录管理（上限 32 台）。
- **角色权限**：保留管理员、访客（后台只读）与普通用户（仅前台）三类角色，内置超级管理员可管理其他管理员。
- **SMTP 邮件服务**：后台「服务集成 → 邮件服务」支持 TLS / STARTTLS / 无加密配置与测试发信，密码不回显且变更主机时清空旧密码。
- **注册邮箱验证**：公开与邀请码注册均需 6 位邮箱验证码（Redis 10 分钟有效，含频控与错误次数原子作废），独立「我的邀请」支持管理 8 位邀请码。
- **个人专属订阅**：移除全站共享密钥，支持三态订阅模式、账号专属 `s_` 链接签发与续期、前台申请说明与后台审批工作台角标。
- **审批邮件通知**：管理员通过订阅申请（含续期）后，异步发送不含明文密钥的通知邮件并引导用户登录获取链接。
- **电视直播**：客户端请求直播频道接口时不再按 HTTPS 过滤明文 HTTP 线路，修复频道列表重复请求与分页竞态，测速中改为加载图标，取消直播播放按钮限制。
- **订阅弹窗**：后台订阅弹窗不再展示 App 源，用户与工作台订阅弹窗统一为单列布局并将时效置于二维码下方。
- **文档精简**：合并冗余与失效文档，保留 8 份核心文件并更新 README 与客户端下载地址。

---

正式版 **v3.3.4**，镜像 `ghcr.io/fe-spark/ecohub:v3.3.4`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x / v3.3.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.3.4 更新内容

- **轮播刮削**：修复已刮削影片的 TMDB 海报与横图被海报源原图覆盖的问题。

---

正式版 **v3.3.3**，镜像 `ghcr.io/fe-spark/ecohub:v3.3.3`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x / v3.3.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.3.3 更新内容

- **Umami 统计**：上报屏幕尺寸与访客公网 IP，设备和国家不再全部显示为未知。
- **遥测集成**：接入 Sentry 与 Umami 上报，移除本地统计存储。
- **云端广告过滤**：支持网络代理出站，修复超时缓存与主清单提示问题。
- **播放续播**：修复起播重置与切源场景下的进度丢失问题。

---

正式版 **v3.3.2**，镜像 `ghcr.io/fe-spark/ecohub:v3.3.2`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x / v3.3.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.3.2 更新内容

- **云端 HLS 广告过滤**：新增 `/api/hls/clean` 服务端 M3U8 去广接口，支持多信号与 TS 探测、子清单地址重写、Gzip/Deflate 解压、浏览器 UA 透传兜底及 10 分钟点播缓存去重。
- **Web 播放器接入**：移除前端本地重切片探测脚本并接入服务端清洗流，支持过滤统计提示（暴露 `X-AdFilter-Removed` 响应头）、清洗异常立即切回原流，并修复清单失败时误触发 `startLoad` 导致持续 loading 的问题。
- **安全与网络兼容**：完善出网地址与代理双栈 ULA 校验，补充 `502` 告警级诊断日志。

---

正式版 **v3.3.1**，镜像 `ghcr.io/fe-spark/ecohub:v3.3.1`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x / v3.3.0：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.3.1 更新内容

- **电视直播**：重构 16:9 播放舞台与多列频道网格，增加本地分组过滤缓存、加载态切换与固定尺寸台标占位。
- **直播兼容与管理**：自动过滤 HTTPS 下明文 HTTP 流、放开单线路测速并修正启用状态持久化，优化管理页容器布局。
- **数据分析**：按终端与平台隔离片源分布及设备机型，修复切源防抖、TVBox 搜索去重与分线展示、分类规则归并与切换维度时旧数据残留。

---

正式版 **v3.3.0**，镜像 `ghcr.io/fe-spark/ecohub:v3.3.0`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.3.0 更新内容

- **电视直播**：新增直播源管理、前台多线路观看、自动测速优选及 TVBox 直播接入。
- **解析与聚合**：兼容重定向配置，修复直播解析、超长字段入库与缓存边界，支持分页渲染。
- **播放、统计与界面**：接入直播埋点并修正访问分析口径，优化播放控件、管理菜单与多端布局。

---

正式版 **v3.2.16**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.16`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.16 更新内容

- **跨站选片导入**：支持搜索启用采集站并单站预览、查重导入，点击行直达建档并保留搜索状态。
- **自动追更同步**：支持随原站及切主站持续追更与编辑页手动同步，手工改线自动停追并支持删站/清库分批解绑。
- **流式检索与防阻塞**：新增 `film_name_fts` 与游标流式检索，串行异步建索引、限流回填及按写入版本实时失效缓存。
- **健康门控与维护态**：先监听再初始化并新增 `/api/health` 503 就绪探针，前端拦截 502/503/504 与断网态并轮询恢复。
- **播放与弹幕修复**：仅对带请求体请求设读截止时间并禁止缓存弹幕响应，优化选集布局与每日更新按钮。

---

正式版 **v3.2.15**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.15`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.15 更新内容

- **弹幕兜底匹配**：无第 2 季续作且主候选缺集时自动兜底唯一第一季，并支持同类镜像降级重试。
- **弹幕缓存与刷新**：缩短空集负缓存至 30 秒且不覆盖正缓存，重试与切源请求支持绕过缓存刷新。
- **嗅探超时与并发**：放宽自建弹幕接口超时并限制整轮请求预算，透传请求取消信号防止并发槽位阻塞。
- **播放底部动作条**：将连播与下一集操作下移至播放器底部动作栏，释放右侧选集区域高度。

---

正式版 **v3.2.14**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.14`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.14 更新内容

- **频道导航**：重设计频道页头与横向子分类轨道。
- **片库筛选**：整合筛片控制台并自动展开已选长行。
- **推荐同步**：一级分类合并规则同步归并首页推荐分组。
- **播放层级**：按分类规则回显大类路径并联动高亮顶栏。
- **宽屏选集**：释放剧场模式选集区高度限制并支持多列列表。
- **大站删站**：采用长超时独立会话与降批重试清理，并实时回传已删进度。
- **浏览修复**：清理实体转义并补齐破图与同链重播处理。

---

正式版 **v3.2.13**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.13`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.13 更新内容

- **采集写库背压**：为写库池增加待写队列上限约束，防止全量采集抓取快于入库时页面对象在内存中持续积压。
- **并发门闩调度**：将并发门闩重构为 FIFO 等待队列，取消 20ms 周期唤醒并避免队列饥饿。
- **容器内存保护**：在 Docker Compose 编排模板中为服务端与前端补充默认内存软上限环境变量配置。

---

正式版 **v3.2.12**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.12`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.12 更新内容

- **Canvas 弹幕引擎**：替换弹幕插件为自研离屏精灵池与四层视差渲染引擎，支持停滞补发、重排裁剪与控制栏设置面板（#133）。
- **TS 探测广告过滤**：新增基于 MPEG-TS 头部 PTS/SPS 指纹的分治探测以识别碎片化插播广告，并将广告过滤开关移入播放器设置且默认关闭。
- **弹幕缓存与本地拉取**：全网嗅探空结果写入 10 分钟短时负缓存并过滤无效候选剧集，本地弹幕改为按最新 2000 条拉取后按播放时间升序展示。

---

正式版 **v3.2.11**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.11`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.11 更新内容

- **弹幕候选作品切换**：全网弹幕支持通过播放器内嵌浮层手动选择或切换候选作品，按影片本地记忆并跨集自动沿用（#131）。
- **片库元数据消歧**：自动嗅探结合站内片库年份与分类辅助消歧，减少同名作品匹配失败，并将弹幕正文请求超时放宽至 18 秒。
- **弹幕状态与交互优化**：将弹幕源切换按钮整合进播放器弹幕控件组，精简状态提示文案并支持失败重试。

---

正式版 **v3.2.10**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.10`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.10 更新内容

- **M3U8 广告过滤**：播放器接入 HLS 清单广告切片过滤与异常自动回退原流，并在设置面板提供默认开启的切换开关。
- **过滤结果提示**：命中过滤后在视频首帧起播时于播放器顶部居中展示提示条，兼容常规窗口、网页全屏与原生全屏。
- **分类规则入口**：将管理端分类规则配置收拢至分类管理页并支持当前主站参数透传，移除独立侧边栏菜单项。

---

正式版 **v3.2.9**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.9`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- 首次启动自动按 `source_id` 主键重建 `tvbox_config` 表以支持按主站独立保存配置，无需停服手动处理。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.9 更新内容

- **订阅管理页**：在内容管理下新增仅超级管理员可见的 `/manage/subscribe` 页面，支持按当前主站独立配置播放源过滤与 TVBox 直连源。
- **全端播放源过滤**：支持开启过滤附加源、保留自建线路与附加采集站白名单，统一接入 `/api/provide/vod` 与 `/api/films/play-info` 且不污染详情缓存。
- **TVBox 直连源**：`/api/provide/tvbox` 支持勾选已启用采集站为直连站点，并支持新增、编辑与启停自定义 JSON / XML 直连源。
- **配置联动与备份**：补齐删站清理、换源清库、全站重置清空与多主站配置备份导入导出闭环。

---

正式版 **v3.2.8**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.8`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- 弹幕缓存键仍是 `Danmaku:v2`，内容已带上续作、年份和品类。升级后清一次 Redis 的 `EcoHub:Danmaku:*`，否则会继续用旧列表。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.8 更新内容

- **整秒弹幕摊开**：同一时刻的全网弹幕在一秒内匀开，不再排成一竖条。
- **播放跟随画面**：按时间取弹幕；缩放时不把正在飞的弹幕拉回右边缘。全网弹幕按档位跟随全局字号，并恢复描边。
- **作品匹配收紧**：续作结构、品类或年份对不上时不再选错作品。番外和预告不当成正片。
- **公网弹幕接口防重绑定**：只有内网或环回字面量才允许拨私网。主机名仍校验最终地址。

---

正式版 **v3.2.7**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.7`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- 弹幕缓存键保持 `Danmaku:v2`，不另起版本。升级后清一次 Redis 的 `EcoHub:Danmaku:*`，否则仍会命中摊开前的列表。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.7 更新内容

- **全网弹幕按作品匹配**：先校验作品名、季度与续作编号，再匹配集数；无可靠候选或存在歧义时返回未匹配，不再按下标或取最后一集兜底。
- **自建弹幕接口支持内网**：自定义弹幕地址允许局域网与 Docker 内网直连，仅校验 `http`/`https` 格式；采集等其他外呼仍拒绝内网地址。

---

正式版 **v3.2.6**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.6`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- 首次启动自动补充 `banner_quick_config` 表的 `manual_mode`、`auto_scrape`、`filter_unscraped` 字段及 `banner_slot.tmdb_id` 列，无需停服锁表。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.6 更新内容

- **独立轮播设置与手动模式隔离**：将排片策略、分类配额、自动重排（`autoSync`）、排片后自动 TMDB 刮削（`autoScrape`）与过滤未刮削影片（`filterUnscraped`）收口至轮播设置并支持配置备份导入导出；新增手动排片开关（`manualMode`），开启后仅允许手动排片与手动刮削，隔离自动重排、后台刮削与全局 TMDB 配置变更。
- **按需 TMDB 刮削与实时进度**：新增高置信度 TMDB 自动匹配（支持片名/副标题精确匹配、类型一致与年份 ±1 容差），一键排片、换片与采集自动重排按需补全，并通过 `/api/manage/banners/progress-stream` SSE 实时推送排片与刮削进度。
- **槽位独立判定与清空重排**：轮播“已刮削”状态与前台过滤严格按轮播槽位自身 `tmdb_id` 独立判定，不再继承片库历史刮削状态；弹窗确认“清空重排”支持全量重置旧槽位覆盖项与 `tmdb_id` 后再重排，并强化单站/批量排片串行互斥与后台刮削开关即时中止。

---

正式版 **v3.2.5**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.5`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- 首次启动自动创建 `banner_quick_config` 表并为主站空轮播初始化默认 `douban` 排片配置。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.5 更新内容

- **轮播排片配置**：持久化保存各源站一键排片策略与分类配额，支持随系统配置备份导出恢复，并优化后台轮播管理页与自动同步开关交互。
- **自动重排与初始化**：首次启动为主站自动生成默认 `douban` 排片配置，每次采集及检索索引完成后按当前配置策略自动重排轮播并记录系统日志。
- **并发安全性**：新增 `ConfigVersion` 乐观锁守卫拦截过时自动排片覆盖，并移除检索完成监听器中的跨模块同步锁检查以消除锁序死锁风险。

---

正式版 **v3.2.4**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.4`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.4 更新内容

- **首页与移动端**：拆分轮播与今日更新卡片模块以消除初始化前闪现，触控端禁用桌面粒子特效，精选推荐新增横向滑轨与翻页控制，分类片单支持移动端横向滑动与 10 条热播侧栏。
- **数据分析**：历史日看板 `rank` 排序改用 `clause.OrderByColumn` 引号转义并补充单测，看板与实时流水非静默请求失败时提示具体错误信息；图表组件保留轮询与手动刷新时的图例筛选状态。
- **系统日志**：重构为单卡片紧凑控制台，支持等级计数分段筛选、关键词实时过滤高亮、换行切换、兼容复制与导出，并修复首次进入未展示加载骨架与桌面端滚动高度问题。
- **文档**：补齐中英文总览中的后台初始密码与演示站 `guest` 账号说明，并将演示站说明移至独立在线演示小节。

---

正式版 **v3.2.3**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.3`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- 数据分析已重构为独立统计结构与接口契约，旧版统计缓存不再兼容，首次启动自动同步新增字段。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.3 更新内容

- **权限隔离**：数据分析菜单、页面及管理端接口收紧为仅超级管理员可访问，屏蔽访客与普通用户。
- **访客多点登录**：访客账号支持多设备并发登录且互不顶替，单端退出不影响其他设备，改密、禁用、改角色或删号仍全量失效。
- **数据分析模块**：抽离独立 `analytics` 服务与 `/api/manage/analytics/*` 接口，改用单日 96 槽位 Hash 存储与写路径无库查询。
- **看板重构**：基于 ECharts 重构数据分析页面，采用吸顶控制栏、常驻 KPI 及「流量与终端 / 内容与片源 / 实时流水」三视角布局。
- **并发与稳定性**：补全归档停机等待、汇总并发开关校验、批量 `IN` 查询分块及前端流水竞态防护。

---

正式版 **v3.2.2**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.2`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x / v3.2.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- 首次启动自动在线加列与索引并移除 `collect_record_films` 账本表，无需锁表。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.2 更新内容

- **采集记录精简**：移除 `collect_record_films` 账本表及历史片单弹窗，单片更新改由 `target_mids` 维护。
- **Telegram 通知**：主站更新片单改为 `film_index.last_record_id` 单表查询，交互精简为两级。
- **线路与内存**：重名手动线路自动追加序号后缀，单站采集完成后释放去重集合。
- **管理端优化**：采集记录重构为 7 列，增加非主站预配置提示并统一网站配置加载锁定。

---

正式版 **v3.2.1**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.1`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.1 更新内容

- **独立采集引擎**：抽离独立 `engine` 采集核心，移除固定 `200ms` 间隔、旧版调度队列与配置项并复用探页第 1 页明细。
- **自适应防 429**：支持按 `Retry-After`、同波次 Epoch 去重降并发与二级动态请求间隔自适应限流，限流解除后逐步恢复并发。
- **并发写库优化**：按 `(source_id, source_mid)` 分片加锁支持同站多页并行写入，配合无锁只读预检与批量 `CASE WHEN` 更新减少无效事务与 SQL 往返。
- **编排与并发修复**：解耦采集完成页副作用异步投递，修复预取消分支协程泄露并保留 `FOR UPDATE` 行锁拦截删写穿插。

---

正式版 **v3.2.0**，镜像 `ghcr.io/fe-spark/ecohub:v3.2.0`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.2.0 更新内容

- **首页管理与榜单自动同步**：原「首页轮播」升级为包含「首页轮播」与「首页推荐」的「首页管理」，支持统一编排内置板块与自定义推荐分组的顺序和显隐；新增豆瓣与 Bangumi 推荐及随机/豆瓣一键排片策略，支持首次启动自动导入站点一级分类、每 6 小时及采集完成后自动同步榜单，补齐大站兜底索引提示与相关片单缓存，并将前台分类访问链路收口为严格只读（含规则根分类保护与推荐候选源校验）。
- **采集调度、账本与写入稳定性**：重构采集并发控制、失权退出代次校验与流式聚簇主键账本，恢复 16 路并发写槽并消除跨站 `matchKey` 锁阻塞；写库统一 `mid` 行锁序并清理孤儿风险，修复空页乱序截断、检索封口重试收尾、进程状态/占坑令牌竞态及配置导入分类同步锁边界，新增 `partial_stopped` 部分停止批次状态。
- **安全加固、代理防护与私有化治理**：密码存储升级 `bcrypt`（登录兼容平滑升级历史 MD5）并修复空白字符改密绕过，登录改为 IP / IP+账号双维度限流，完善 SSRF/CORS 跨协议同源校验、图片上传魔数/MIME 防护、Telegram/TMDB/代理脱敏、私有化前后台及 `/provide` 接口可见性与参数范围校验，新增管理端订阅二维码。
- **HTTP 策略、迁移锁定与架构重构**：按业务域重组服务端包结构并显式装配跨包钩子，拆分采集汇总账本统计与并发处理 TG 回调；修复 MySQL 迁移咨询锁与 GORM 会话污染问题，补齐 SSE/大文件超时策略、维护停机门控、前端交互细节修复与全量并发/安全回归测试。

---

正式版 **v3.1.6**，镜像 `ghcr.io/fe-spark/ecohub:v3.1.6`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.1.6 更新内容

- **采集通知**：采集汇总前台可见统计与分类归桶对齐当前主站，支持多站交互片单与账本分页查询。
- **播放页测速**：改为 2 路并发采样最高码率变体，修复 `AVERAGE-BANDWIDTH` 干扰，放宽超时并在部分分片已读时按实测字节计算速度。

---

正式版 **v3.1.5**，镜像 `ghcr.io/fe-spark/ecohub:v3.1.5`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.1.5 更新内容

- **分类影片数**：分类管理按站点显示影片数，统计失败直接返回错误。
- **映射规则预览**：预览改到浏览器本地计算，同名精确规则只认最后一条。
- **采集通知**：采集一页都没入库时立刻发 Telegram。抓取曾经成功但入库全失败后被中断，也会通知。
- **播放页**：选集和换源拆开；超过 100 集时倒序跳到最后一段，连播不会把这段丢掉；测速改为串行。

---

正式版 **v3.1.4**，镜像 `ghcr.io/fe-spark/ecohub:v3.1.4`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.1.4 更新内容

- **私有访问鉴权（#111）**：前台残留失效登录 Cookie 时清理失效凭证并保留回跳地址跳转登录页；将鉴权失败、网络异常与空片库分别展示，不再将异常页面显示为空片库。

---

正式版 **v3.1.3**，镜像 `ghcr.io/fe-spark/ecohub:v3.1.3`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.1.3 更新内容

- **空库与分类引导（#112）**：分类已同步但片库尚未采集时，首页及有效分类、筛选页展示「前往采集中心」引导；仅分类不存在或隐藏时提示分类失效。

---

正式版 **v3.1.2**，镜像 `ghcr.io/fe-spark/ecohub:v3.1.2`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.1.2 更新内容

- **配置导入（#109）**：替换采集站时，本库已有同 ID 站点保留实时影片数，新站记为 0；导入拒绝重复采集站地址（忽略主机大小写和结尾斜杠）；备份里没有的模块不可勾选。主站 ID 未变时仍失效搜索与首页缓存。
- **片库规模（#108、#109）**：工作台顶部影片、分类与当天失败页改为汇总全部采集站；移除增量计数缓存，采集结束后异步查库重算，前台展示「数据入库中」「计算中」。采集中跳过的统计记脏，单片采集结束也会刷新。
- **跨源线路匹配（#110）**：跨源补全线路与海报时比对归一化一级大类，不再用各站本地 Pid；分类名缺失不合并，「剧」「片」结尾不再自动归成电视剧或电影。
- **采集停止**：探页可即时取消，已抓取但未入队的页面在取消后丢弃；已停站点跳过同步发布锁。停止时先标停止再取消探页。
- **管理端交互**：顶栏主站选择器标明当前主站并修正对齐；管理密码确认弹窗支持回车提交（#108）。

---

正式版 **v3.1.1**，镜像 `ghcr.io/fe-spark/ecohub:v3.1.1`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x / v3.1.0：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.1.1 更新内容

- **分类与轮播支持按采集站切换（#107）**：分类管理与轮播管理默认选中当前主站，支持切换管理任意采集站的分类排序、显隐及轮播排片。
- **隐藏分类不补充播放源**：非主站隐藏分类下的影片不再补充进主站影片与 TVBox 详情的播放源；保存分类或分类规则变更时同步清理播放详情缓存。
- **检索封口优化**：大批量采集封口复用已校验主站归属，达到阈值后改走整站顺序重建以降低内存峰值。
- **TMDB、素材与系统优化**：精简 TMDB 匹配流程并移除自动匹配后台任务；统一图片素材删除校验（先删磁盘再删记录）；重构代理、通知轮询、统一鉴权及管理端内容区布局。

---

正式版 **v3.1.0**，镜像 `ghcr.io/fe-spark/ecohub:v3.1.0`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- **第一次启动会建立排片评分索引** `idx_film_index_cat_score`。还没有影片列表索引 `idx_film_index_source_updated` 时，同一次启动也会建它，并按采集站重算片库影片数。片库很大时这些步骤会久一些。统计失败时原来的影片数保持不变。影片数据不改，不删采集记录。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.1.0 更新内容

- **全局主站与检索索引**：内存索引仅常驻当前主站，切主站立即切换并丢弃旧索引；完善全局主站切换、停用/删站交接校验、管理员权限隔离、批量删除排队撤回与删除期间顶栏状态提示，修复全选批量删除触发整页闪烁的问题（#98）。
- **分类规则与隐藏过滤（#106）**：一级分类规则合并出的新父组改用独立分类行与公开 ID；支持分类规则「全部分组」筛选、一级降级后二级二次合并，以及部分成员隐藏时保持合并组可见；修复首页推荐、大类三路榜单及轮播候选透出隐藏子分类的问题。
- **开放接口、TVBox 与工作台**：开放接口、分类列表与 TVBox 订阅仅提供当前主站并优化线路清洗排序；工作台展示当前主站及各站片库、分类与当天失败页统计。
- **搜索、筛选与排片**：支持非主站简繁/全半角匹配与字面量通配符转义；优化排片候选索引查询并过滤无播放线路影片。
- **数据重置与服务端加固**：优化百万级数据重置与初始化重建；统一加固弹幕限流与入参校验、SSRF 与解压体积上限防护、敏感配置脱敏及多处并发缓存安全。

---

正式版 **v3.0.6**，镜像 `ghcr.io/fe-spark/ecohub:v3.0.6`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- **从 v3.0.5 升级时，启动会清空采集记录**：删除 `collect_records`、`collect_record_films` 后按新结构重建。影片库不在这两张表里，不受影响。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.0.6 更新内容

- **限流**：连续 20 页失败后取消在途请求，暂停约 2 分钟再继续未完成的页。已失败的页不重抓。暂停结束后重新计数，再失败 20 页才中断。
- **采集记录**：按时间、方式、范围、耗时、更新影片、页数、站点、状态分列，可自动刷新。进行中与采集中心一致。结束后保存本轮影片编号。
- **上次采集页**：开始采集时先归零，再跟着本轮成功页增加。结束后保留这次的页数。
- **探总页**：失败后再试 2 次，三次都失败才记为采集失败。

---

正式版 **v3.0.5**，镜像 `ghcr.io/fe-spark/ecohub:v3.0.5`（`:latest` 同步指向此版本）。部署步骤见 [部署指南](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/deploy.md)。

中文 | [English](https://github.com/fe-spark/EcoHub/blob/main/docs/en/RELEASE.md)

### 升级说明

- v3.0.x：通过 `ecohub` 安装的，执行 `ecohub update`；使用 1Panel 或自行维护 compose 的，在安装目录执行 `docker compose pull && docker compose up -d`。
- **v3.0.3 不再读取 `HTTPS_PROXY`、`HTTP_PROXY`、`ALL_PROXY`**：编排文件和 `.env.example` 已移除这三个变量，旧 `.env` 中保留的值不再生效。此前依赖这些变量使弹幕或 Telegram 通过代理访问的，升级后须在后台「网络代理」开启全局代理，并开启「弹幕抓取」或「Telegram 机器人」模块，否则相关请求将直连。
- v2.x：不兼容，不提供迁移。见 [从 v2 升级到 v3](https://github.com/fe-spark/EcoHub/blob/main/docs/guide/v2-to-v3.md)。

### v3.0.5 更新内容

- **播放页**：未指定片源时播放主站。可开启测速优选，对当前集各线路按持续速度自动选择；侧栏显示测速结果，支持重新测速，手动选择不会被自动结果覆盖。测速默认关闭。播放失败时只提示错误，不再自动切换线路（#87，#91）。
- **采集加入未封口的一轮**：封口周期已经打开、仍有采集队列在跑时，新的定时或手动采集加入这一轮，全部队列结束后再封口。当前没有队列时拒绝新开。同一批次里尚未开跑的站，不会因为前面的站已经进入待检索而被标成失败。自动采集重叠到点时，当前队列结束后再补采一轮当时空闲的站。不能新开时写明是检索索引正在更新，或这一轮检索即将入库，正在进行的采集会继续跑完。入队被拒绝时立刻放开已经占住的站（#92）。
- **检索索引封口**：全部采集队列结束后只封一次。仅当内存索引不可用、条目为 0 或读库失败时整表顺序加载，其余按变动编号增量打补丁。采集记录落库不挡住封口。只有本轮更新成功才结束采集（#92）。
- **写并发**：同时写库从 16 路满速起步，按最近几页耗时加减，最低 2，硬顶 16。耗时翻倍或遇到锁等待就减 1 路，变快再加回。同站仍然串行。页并发和取数跟着当前路数走。
- **临时断连**：已有成功页的站点连续遇到 EOF、连接重置或单页超时，先暂停约 15 秒再补抓这些页，不立刻记成部分失败。每页最多补两轮，整站最多短暂停 3 次；仍失败时再按连续失败页和 5 分钟长暂停处理（#92）。
- **工作台失败页**：工作台「采集失败页数」为北京时间当天的失败页合计，各站可以展开。批次明细里的错误可打开弹窗，分开显示原因、请求地址和失败页。新采集的错误原因保留到 2000 字（#95）。
