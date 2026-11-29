"use client";

import React, { useMemo, useRef } from "react";
import { Button, InputNumber, Switch } from "antd";
import {
  CompassOutlined,
  FieldTimeOutlined,
  FireOutlined,
  RetweetOutlined,
  StarOutlined,
} from "@ant-design/icons";
import styles from "./banner-quick.module.less";

export type QuickStrategy = "latest" | "hot" | "score" | "random" | "douban";

// 一键排片单个分类最多排几部，和后端 bannerQuotaMax 一致。
export const QUOTA_MAX = 5;

// 上次排片用的配置，按站点记在页面内存或服务端，重新打开弹窗时沿用。
export interface QuickConfigMemo {
  strategy: QuickStrategy;
  autoSync?: boolean;
  autoScrape?: boolean;
  counts: Record<number, number>;
}

export interface CategoryQuotaItem {
  id: number;
  key?: string;
  name: string;
  count: number;
}

interface BannerQuickConfigProps {
  strategy: QuickStrategy;
  onStrategyChange: (value: QuickStrategy) => void;
  categories: CategoryQuotaItem[];
  onCategoriesChange: (next: CategoryQuotaItem[]) => void;
  autoSync?: boolean;
  onAutoSyncChange?: (checked: boolean) => void;
  autoScrape?: boolean;
  onAutoScrapeChange?: (checked: boolean) => void;
  filterUnscraped?: boolean;
  onFilterUnscrapedChange?: (checked: boolean) => void;
  tmdbEnabled?: boolean;
  disabled?: boolean;
  quotaTitle?: string;
  quotaMax?: number;
  fillPresets?: { label: string; count: number }[];
}

export const STRATEGY_OPTIONS: {
  value: QuickStrategy;
  title: string;
  desc: string;
  icon: React.ReactNode;
}[] = [
  { value: "latest", title: "最近更新", desc: "刚更新的影片优先", icon: <FieldTimeOutlined /> },
  { value: "hot", title: "最热排片", desc: "播放热度高的优先", icon: <FireOutlined /> },
  { value: "score", title: "评分优先", desc: "评分高的影片优先", icon: <StarOutlined /> },
  { value: "random", title: "随机排片", desc: "按分类随机抽取影片", icon: <RetweetOutlined /> },
  { value: "douban", title: "豆瓣推荐", desc: "按豆瓣热映/热门榜单反查本地可播影片", icon: <CompassOutlined /> },
];

export const QUICK_STRATEGY_LABEL: Record<QuickStrategy, string> = Object.fromEntries(
  STRATEGY_OPTIONS.map((opt) => [opt.value, opt.title]),
) as Record<QuickStrategy, string>;

const FILL_PRESETS = [
  { label: "每类 1 部", count: 1 },
  { label: "每类 2 部", count: 2 },
  { label: "每类 3 部", count: 3 },
  { label: "清零", count: 0 },
];

export default function BannerQuickConfig({
  strategy,
  onStrategyChange,
  categories,
  onCategoriesChange,
  autoSync,
  onAutoSyncChange,
  autoScrape,
  onAutoScrapeChange,
  filterUnscraped,
  onFilterUnscrapedChange,
  tmdbEnabled = false,
  disabled = false,
  quotaTitle = "分类数量配额",
  quotaMax = QUOTA_MAX,
  fillPresets = FILL_PRESETS,
}: BannerQuickConfigProps) {
  const totalPlannedCount = useMemo(
    () => categories.reduce((sum, item) => sum + (item.count || 0), 0),
    [categories],
  );

  const optionRefs = useRef<(HTMLButtonElement | null)[]>([]);

  const handleStrategyKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const step =
      e.key === "ArrowRight" || e.key === "ArrowDown"
        ? 1
        : e.key === "ArrowLeft" || e.key === "ArrowUp"
          ? -1
          : 0;
    if (!step || disabled) return;
    e.preventDefault();
    const current = STRATEGY_OPTIONS.findIndex((opt) => opt.value === strategy);
    const next = (current + step + STRATEGY_OPTIONS.length) % STRATEGY_OPTIONS.length;
    onStrategyChange(STRATEGY_OPTIONS[next].value);
    optionRefs.current[next]?.focus();
  };

  const handleFillAll = (count: number) => {
    onCategoriesChange(categories.map((cat) => ({ ...cat, count })));
  };

  return (
    <div className={styles.stack}>
      {/* 1. 排序策略：三张单选卡片，方向键切换 */}
      <div className={styles.configGroup}>
        <div className={styles.configGroupHeader}>
          <span className={styles.configGroupTitle} id="banner-quick-strategy-label">
            排序策略
          </span>
        </div>
        <div
          role="radiogroup"
          aria-labelledby="banner-quick-strategy-label"
          className={styles.strategyGrid}
          onKeyDown={handleStrategyKeyDown}
        >
          {STRATEGY_OPTIONS.map((opt, idx) => {
            const checked = opt.value === strategy;
            return (
              <button
                key={opt.value}
                ref={(el) => {
                  optionRefs.current[idx] = el;
                }}
                type="button"
                role="radio"
                aria-checked={checked}
                tabIndex={checked ? 0 : -1}
                disabled={disabled}
                className={`${styles.strategyCard} ${checked ? styles.strategyCardActive : ""}`}
                onClick={() => onStrategyChange(opt.value)}
              >
                <span className={styles.strategyIcon}>{opt.icon}</span>
                <span className={styles.strategyText}>
                  <span className={styles.strategyTitle}>{opt.title}</span>
                  <span className={styles.strategyDesc}>{opt.desc}</span>
                </span>
              </button>
            );
          })}
        </div>
      </div>

      {onAutoSyncChange ? (
        <div className={styles.autoSyncBar}>
          <div className={styles.autoSyncText}>
            <span className={styles.autoSyncTitle}>采集完成后自动重新排片</span>
            <span className={styles.autoSyncDesc}>
              开启后，每次采集完成（含定时采集）将按所选排序策略与分类配额自动重排
            </span>
          </div>
          <Switch
            checked={Boolean(autoSync)}
            disabled={disabled}
            checkedChildren="自动"
            unCheckedChildren="仅手动"
            onChange={onAutoSyncChange}
          />
        </div>
      ) : null}

      {onAutoScrapeChange ? (
        <div className={styles.autoSyncBar}>
          <div className={styles.autoSyncText}>
            <span className={styles.autoSyncTitle}>
              排片后自动 TMDB 刮削{tmdbEnabled ? "" : "（需先启用全局 TMDB）"}
            </span>
            <span className={styles.autoSyncDesc}>
              开启后，一键排片发布、添加换片及采集自动重排均会为未刮削影片补全 TMDB 数据与横图
            </span>
          </div>
          <Switch
            checked={Boolean(autoScrape)}
            disabled={disabled}
            checkedChildren="开启"
            unCheckedChildren="关闭"
            onChange={onAutoScrapeChange}
          />
        </div>
      ) : null}

      {onAutoScrapeChange && Boolean(autoScrape) && onFilterUnscrapedChange ? (
        <div className={styles.autoSyncBar}>
          <div className={styles.autoSyncText}>
            <span className={styles.autoSyncTitle}>过滤未刮削影片</span>
            <span className={styles.autoSyncDesc}>
              开启后，一键排片、自动重排及首页展示将仅保留并展示刮削成功的影片
            </span>
          </div>
          <Switch
            checked={Boolean(filterUnscraped)}
            disabled={disabled}
            checkedChildren="仅已刮削"
            unCheckedChildren="全部展示"
            onChange={onFilterUnscrapedChange}
          />
        </div>
      ) : null}

      {/* 2. 分类数量配额网格 */}
      <div className={styles.configGroup}>
        <div className={styles.configGroupHeader}>
          <span className={styles.configGroupTitle}>
            {quotaTitle}（共 {totalPlannedCount} 部）
          </span>
          {categories.length > 0 && (
            <div className={styles.quickActions}>
              {fillPresets.map((preset) => (
                <Button
                  key={preset.count}
                  size="small"
                  danger={preset.count === 0}
                  disabled={disabled}
                  onClick={() => handleFillAll(preset.count)}
                >
                  {preset.label}
                </Button>
              ))}
            </div>
          )}
        </div>

        <div className={styles.quotaGrid}>
          {categories.map((cat) => {
            const active = (cat.count || 0) > 0;
            const itemKey = cat.key ?? cat.id;
            return (
              <div
                key={itemKey}
                className={`${styles.quotaItem} ${active ? styles.quotaItemActive : ""}`}
              >
                <span className={`${styles.quotaName} ${active ? styles.quotaNameActive : ""}`}>
                  {cat.name}
                </span>
                <InputNumber
                  min={0}
                  max={quotaMax}
                  size="small"
                  value={cat.count}
                  disabled={disabled}
                  className={styles.quotaInput}
                  onChange={(val) => {
                    const nextCount = Math.max(0, Number(val) || 0);
                    onCategoriesChange(
                      categories.map((item) =>
                        (item.key ?? item.id) === itemKey ? { ...item, count: nextCount } : item,
                      ),
                    );
                  }}
                />
              </div>
            );
          })}
        </div>
      </div>
    </div>
  );
}
