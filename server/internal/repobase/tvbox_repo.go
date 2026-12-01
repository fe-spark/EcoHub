package repobase

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"server/internal/config"
	"server/internal/infra/db"
	"server/internal/model"

	"gorm.io/gorm"
)

func tvboxCacheKey(sourceID string) string {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return ""
	}
	return config.TVBoxConfigKey + ":" + sourceID
}

// DefaultTVBoxConfig 返回默认 TVBox 配置（未配置时全量下发且保留手动线路）。
func DefaultTVBoxConfig(sourceID string) model.TVBoxConfig {
	return model.TVBoxConfig{
		SourceID:          strings.TrimSpace(sourceID),
		IncludeManual:     true,
		AllowedSourceIDs:  []string{},
		DirectSourceIDs:   []string{},
		CustomDirectSites: []model.TVBoxDirectSite{},
	}
}

func normalizeIDList(ids []string) []string {
	if len(ids) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func normalizeCustomDirectSites(sites []model.TVBoxDirectSite) []model.TVBoxDirectSite {
	if len(sites) == 0 {
		return []model.TVBoxDirectSite{}
	}
	seenKey := make(map[string]struct{}, len(sites))
	out := make([]model.TVBoxDirectSite, 0, len(sites))
	seq := 1
	for _, site := range sites {
		name := strings.TrimSpace(site.Name)
		api := strings.TrimSpace(site.API)
		if name == "" && api == "" {
			continue
		}
		key := strings.TrimSpace(site.Key)
		if key == "" {
			for {
				candidate := "custom_" + strconv.Itoa(seq)
				seq++
				if _, exists := seenKey[candidate]; !exists {
					key = candidate
					break
				}
			}
		} else if _, exists := seenKey[key]; exists {
			suffix := 2
			for {
				candidate := key + "_" + strconv.Itoa(suffix)
				suffix++
				if _, used := seenKey[candidate]; !used {
					key = candidate
					break
				}
			}
		}
		seenKey[key] = struct{}{}
		siteType := site.Type
		if siteType != 0 {
			siteType = 1
		}
		out = append(out, model.TVBoxDirectSite{
			Key:        key,
			Name:       name,
			Type:       siteType,
			API:        api,
			Searchable: site.Searchable,
			Enabled:    site.Enabled,
		})
	}
	return out
}

// ValidateTVBoxConfig 校验 TVBox 配置（保存前调用）。
func ValidateTVBoxConfig(cfg model.TVBoxConfig) error {
	for idx, site := range cfg.CustomDirectSites {
		name := strings.TrimSpace(site.Name)
		api := strings.TrimSpace(site.API)
		if name == "" && api == "" {
			continue
		}
		if name == "" {
			return fmt.Errorf("第 %d 条自定义直连源缺少名称", idx+1)
		}
		if api == "" {
			return fmt.Errorf("自定义直连源「%s」缺少接口地址", name)
		}
	}
	return nil
}

// NormalizeTVBoxConfig 规范化 TVBox 配置字段。
func NormalizeTVBoxConfig(cfg model.TVBoxConfig) model.TVBoxConfig {
	cfg.SourceID = strings.TrimSpace(cfg.SourceID)
	cfg.AllowedSourceIDs = normalizeIDList(cfg.AllowedSourceIDs)
	cfg.DirectSourceIDs = normalizeIDList(cfg.DirectSourceIDs)
	cfg.CustomDirectSites = normalizeCustomDirectSites(cfg.CustomDirectSites)
	return cfg
}

func decodeTVBoxConfig(sourceID string, raw []byte) (model.TVBoxConfig, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return model.TVBoxConfig{}, errors.New("TVBox 配置为空")
	}
	cfg := DefaultTVBoxConfig(sourceID)
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return model.TVBoxConfig{}, fmt.Errorf("TVBox 配置无法解析: %w", err)
	}
	cfg.SourceID = strings.TrimSpace(sourceID)
	return NormalizeTVBoxConfig(cfg), nil
}

// GetTVBoxConfig 读取指定主站的 TVBox 配置；无记录时返回默认配置，不写入缓存。
func GetTVBoxConfig(sourceID string) (model.TVBoxConfig, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return DefaultTVBoxConfig(""), nil
	}
	return LoadCachedConfig(
		tvboxCacheKey(sourceID),
		func(data string) (model.TVBoxConfig, error) {
			return decodeTVBoxConfig(sourceID, []byte(data))
		},
		func() (model.TVBoxConfig, string, bool, error) {
			if db.Mdb == nil {
				return model.TVBoxConfig{}, "", false, errors.New("数据库未连接")
			}
			var rec model.TVBoxConfigRecord
			if err := db.Mdb.Where("source_id = ?", sourceID).First(&rec).Error; err != nil {
				if RecordNotFound(err) {
					return DefaultTVBoxConfig(sourceID), "", false, nil
				}
				return model.TVBoxConfig{}, "", false, err
			}
			cfg, err := decodeTVBoxConfig(sourceID, []byte(rec.Payload))
			if err != nil {
				return model.TVBoxConfig{}, "", false, err
			}
			data, err := json.Marshal(cfg)
			if err != nil {
				return model.TVBoxConfig{}, "", false, err
			}
			return cfg, string(data), true, nil
		},
	)
}

func isMissingTVBoxTableErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such table") ||
		strings.Contains(msg, "doesn't exist") ||
		strings.Contains(msg, "error 1146")
}

// GetTVBoxConfigForProvide 读取提供给 TVBox 订阅/详情接口的配置。
// 仅在未初始化数据库、无主站或未迁移 tvbox_config 表时降级返回默认配置，其余故障显式返回错误避免静默回退全量下发。
func GetTVBoxConfigForProvide(sourceID string) (model.TVBoxConfig, error) {
	sourceID = strings.TrimSpace(sourceID)
	if db.Mdb == nil || sourceID == "" {
		return DefaultTVBoxConfig(sourceID), nil
	}
	cfg, err := GetTVBoxConfig(sourceID)
	if err != nil {
		if isMissingTVBoxTableErr(err) {
			return DefaultTVBoxConfig(sourceID), nil
		}
		return model.TVBoxConfig{}, err
	}
	return cfg, nil
}

// SaveTVBoxConfig 保存指定主站的 TVBox 配置并刷新缓存。
func SaveTVBoxConfig(sourceID string, cfg model.TVBoxConfig) error {
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return errors.New("当前未设置主站，无法保存 TVBox 配置")
	}
	cfg.SourceID = sourceID
	if err := ValidateTVBoxConfig(cfg); err != nil {
		return err
	}
	cfg = NormalizeTVBoxConfig(cfg)
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	rec := model.TVBoxConfigRecord{
		SourceId: sourceID,
		Payload:  string(raw),
	}
	if err := db.Mdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("source_id = ?", sourceID).Delete(&model.TVBoxConfigRecord{}).Error; err != nil {
			return err
		}
		return tx.Create(&rec).Error
	}); err != nil {
		return err
	}
	return DropTVBoxConfigCache(sourceID)
}

// DeleteTVBoxConfigBySourceTx 在指定事务或数据库连接中删除指定采集站的 TVBox 配置记录。
func DeleteTVBoxConfigBySourceTx(tx *gorm.DB, sourceID string) error {
	sourceID = strings.TrimSpace(sourceID)
	if tx == nil || sourceID == "" || !tx.Migrator().HasTable(&model.TVBoxConfigRecord{}) {
		return nil
	}
	return tx.Where("source_id = ?", sourceID).Delete(&model.TVBoxConfigRecord{}).Error
}

func filterIDsByPred(ids []string, keep func(string) bool) ([]string, bool) {
	if len(ids) == 0 {
		return []string{}, false
	}
	out := make([]string, 0, len(ids))
	changed := false
	for _, id := range ids {
		if keep(id) {
			out = append(out, id)
		} else {
			changed = true
		}
	}
	return out, changed
}

func pruneTVBoxRefsTx(tx *gorm.DB, keep func(string) bool) ([]string, error) {
	if tx == nil || !tx.Migrator().HasTable(&model.TVBoxConfigRecord{}) {
		return nil, nil
	}
	var rows []model.TVBoxConfigRecord
	if err := tx.Find(&rows).Error; err != nil {
		return nil, err
	}
	var changedIDs []string
	for _, row := range rows {
		sourceID := strings.TrimSpace(row.SourceId)
		if sourceID == "" {
			continue
		}
		cfg, err := decodeTVBoxConfig(sourceID, []byte(row.Payload))
		if err != nil {
			return nil, err
		}
		nextAllowed, changedA := filterIDsByPred(cfg.AllowedSourceIDs, keep)
		nextDirect, changedD := filterIDsByPred(cfg.DirectSourceIDs, keep)
		if !changedA && !changedD {
			continue
		}
		cfg.AllowedSourceIDs = nextAllowed
		cfg.DirectSourceIDs = nextDirect
		raw, err := json.Marshal(cfg)
		if err != nil {
			return nil, err
		}
		if err := tx.Model(&model.TVBoxConfigRecord{}).
			Where("source_id = ?", row.SourceId).
			Update("payload", string(raw)).Error; err != nil {
			return nil, err
		}
		changedIDs = append(changedIDs, sourceID)
	}
	return changedIDs, nil
}

// RemoveTVBoxSourceRefsTx 从所有现存 TVBox 配置的过滤白名单与直连列表中剔除已删除的站点 ID，返回受影响的主站 ID。
func RemoveTVBoxSourceRefsTx(tx *gorm.DB, removedSourceID string) ([]string, error) {
	removedSourceID = strings.TrimSpace(removedSourceID)
	if removedSourceID == "" {
		return nil, nil
	}
	return pruneTVBoxRefsTx(tx, func(id string) bool {
		return id != removedSourceID
	})
}

// CleanupTVBoxConfigsExceptTx 清理不在 keepIDs 集合内的 TVBox 配置及其失效站点引用（keepIDs 为空时清空全部）。
func CleanupTVBoxConfigsExceptTx(tx *gorm.DB, keepIDs []string) error {
	if tx == nil || !tx.Migrator().HasTable(&model.TVBoxConfigRecord{}) {
		return nil
	}
	if len(keepIDs) == 0 {
		return tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.TVBoxConfigRecord{}).Error
	}
	if err := tx.Where("source_id NOT IN ?", keepIDs).Delete(&model.TVBoxConfigRecord{}).Error; err != nil {
		return err
	}
	keepSet := make(map[string]struct{}, len(keepIDs))
	for _, id := range keepIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			keepSet[trimmed] = struct{}{}
		}
	}
	_, err := pruneTVBoxRefsTx(tx, func(id string) bool {
		_, ok := keepSet[id]
		return ok
	})
	return err
}

// DropTVBoxConfigCache 删除指定主站的 TVBox 配置缓存。
func DropTVBoxConfigCache(sourceID string) error {
	key := tvboxCacheKey(sourceID)
	if key == "" {
		return nil
	}
	return DropConfigCache(key)
}

// DropAllTVBoxConfigCaches 清空所有主站的 TVBox 配置缓存。
func DropAllTVBoxConfigCaches() {
	ResetConfigCacheGens()
	unlinkKeysByPattern(config.TVBoxConfigKey + ":*")
}

// ListAllTVBoxConfigs 读取全部主站的 TVBox 配置（用于配置备份导出）。
func ListAllTVBoxConfigs() ([]model.TVBoxConfig, error) {
	if db.Mdb == nil {
		return nil, errors.New("数据库未连接")
	}
	var rows []model.TVBoxConfigRecord
	if err := db.Mdb.Order("source_id asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]model.TVBoxConfig, 0, len(rows))
	for _, row := range rows {
		sourceID := strings.TrimSpace(row.SourceId)
		if sourceID == "" {
			continue
		}
		cfg, err := decodeTVBoxConfig(sourceID, []byte(row.Payload))
		if err != nil {
			return nil, err
		}
		out = append(out, cfg)
	}
	return out, nil
}

// ReplaceAllTVBoxConfigs 替换全部主站的 TVBox 配置（用于配置备份导入）。
func ReplaceAllTVBoxConfigs(items []model.TVBoxConfig) error {
	if db.Mdb == nil {
		return errors.New("数据库未连接")
	}
	records := make([]model.TVBoxConfigRecord, 0, len(items))
	for _, item := range items {
		item = NormalizeTVBoxConfig(item)
		if item.SourceID == "" {
			return errors.New("TVBox 配置缺少主站 sourceId")
		}
		if err := ValidateTVBoxConfig(item); err != nil {
			return err
		}
		raw, err := json.Marshal(item)
		if err != nil {
			return err
		}
		records = append(records, model.TVBoxConfigRecord{
			SourceId: item.SourceID,
			Payload:  string(raw),
		})
	}
	if err := db.Mdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.TVBoxConfigRecord{}).Error; err != nil {
			return err
		}
		if len(records) == 0 {
			return nil
		}
		return tx.Create(&records).Error
	}); err != nil {
		return err
	}
	DropAllTVBoxConfigCaches()
	return nil
}
