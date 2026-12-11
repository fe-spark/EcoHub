package model

// 统一管理所有数据表名常量
// 仅用于 db.Mdb.Exec / db.Mdb.Raw 等原生 SQL 操作，杜绝魔术字符串
const (
	TableUser               = "user"
	TableFilmIndex          = "film_index"
	TableFilmNameFTS        = "film_name_fts"
	TableFilmNameFTSState   = "fts_backfill_state"
	TableFilmSourcePlaylist = "film_source_playlists"
	TableMovieMatchKey      = "movie_match_key"
	TableMovieSourceMapping = "movie_source_mapping"
	TableCollectSourceStats = "collect_source_stats"
	TableCategory           = "film_category"
	TableCategoryMapping    = "category_mappings"
	TableSourceCategory     = "source_categories"
	TableMappingRule        = "mapping_rules"
	TableSearchTag          = "search_tag_item"
	TableCrontabRecord      = "crontab_record"
	TableSiteConfig         = "site_config_record"
	TableBannerSlot         = "banner_slot"
	TableBannerQuickConfig  = "banner_quick_config"
	TableHomeRecommendGroup = "home_recommend_group"
	TableHomeRecommendItem  = "home_recommend_item"
	TableFileInfo           = "files"
	TableAccessDailyStats   = "access_daily_stats"
	TableAccessDailyTop     = "access_daily_top"
	TableSchemaMigration    = "schema_migrations"
	TableTMDBConfig         = "tmdb_config"
	TableProxyConfig        = "proxy_config"
	TableNotifyConfig       = "notify_config"
	TableTVBoxConfig        = "tvbox_config"
	TableFilmSource         = "film_sources"
	TableFilmTMDBScrape     = "film_tmdb_scrapes"
	TableAnalyticsConfig    = "analytics_config_records"
	TableDanmakuRecord      = "danmaku_record"
	TableCollectRecord      = "collect_records"
	TablePrimaryState       = "primary_state"
	TableLiveSource         = "live_sources"
	TableLiveChannel        = "live_channels"
)

// FilmHasPlaySourceSQL 判断 film_index 当前行是否有指定采集源的播放线路。
// 探测走 film_source_playlists 主键 (mid, source_id, line_kind)。
// 占位符依次是 source_id、line_kind。不要改成 DISTINCT mid 子查询，那会先扫完整站线路。
func FilmHasPlaySourceSQL() string {
	return "EXISTS (SELECT 1 FROM " + TableFilmSourcePlaylist + " AS p WHERE p.mid = " + TableFilmIndex + ".mid AND p.source_id = ? AND p.line_kind = ?)"
}

// 后台检索与跨站导入相关的异步/伴生索引名。
const (
	PlaylistSourceKindMidIndex   = "idx_playlist_source_kind_mid"
	PlaylistSourceMidLegacyIndex = "idx_playlist_source_mid"
	FilmIndexImportOriginIndex   = "idx_film_index_import_origin"
	FilmNameFTSIndex             = "ft_name"
)

// AllModels 系统所有持久化数据模型（单一事实来源，供 AutoMigrate 按当前模型建表）
var AllModels = []any{
	&User{},
	&ViewerSettings{},
	&ViewerInvite{},
	&WatchProgress{},
	&Favorite{},
	&FilmIndex{},
	&FilmNameFTS{},
	&FilmNameFTSState{},
	&FileInfo{},
	&FilmSourcePlaylist{},
	&Category{},
	&MovieMatchKey{},
	&FilmSource{},
	&CollectSourceStats{},
	&SearchTagItem{},
	&CrontabRecord{},
	&SiteConfigRecord{},
	&PrimaryState{},
	&MovieSourceMapping{},
	&BannerSlot{},
	&BannerQuickConfig{},
	&HomeRecommendGroup{},
	&HomeRecommendItem{},
	&MappingRule{},
	&CategoryMapping{},
	&SourceCategory{},
	&AccessDailyStats{},
	&AccessDailyTop{},
	&SchemaMigration{},
	&TMDBConfigRecord{},
	&ProxyConfigRecord{},
	&NotifyConfigRecord{},
	&TVBoxConfigRecord{},
	&FilmTMDBScrape{},
	&DanmakuRecord{},
	&AnalyticsConfigRecord{},
	&CollectRecord{},
	&LiveSource{},
	&LiveChannel{},
}
