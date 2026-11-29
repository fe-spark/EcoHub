"use client";

import React from "react";
import {
  ClearOutlined,
  CopyOutlined,
  DownloadOutlined,
  PauseCircleOutlined,
  PlayCircleOutlined,
  ReloadOutlined,
  SearchOutlined,
} from "@ant-design/icons";
import { Badge, Button, Input, Segmented, Space, Switch, Tooltip, Typography } from "antd";
import { MAX_LOG_LINES, type LogLevelFilter } from "../log-utils";
import styles from "../index.module.less";

interface LogCounts {
  total: number;
  info: number;
  warn: number;
  error: number;
}

interface LogToolbarProps {
  autoRefresh: boolean;
  alive: boolean;
  failed: boolean;
  cursorExpired: boolean;
  loading: boolean;
  cursor: number;
  lastReceivedAt: string;
  counts: LogCounts;
  filteredCount: number;
  level: LogLevelFilter;
  keyword: string;
  autoScroll: boolean;
  wrapLines: boolean;
  onToggleAutoRefresh: () => void;
  onReload: () => void;
  onCopyAll: () => void;
  onExport: () => void;
  onClearDisplay: () => void;
  onLevelChange: (next: LogLevelFilter) => void;
  onKeywordChange: (next: string) => void;
  onAutoScrollChange: (next: boolean) => void;
  onToggleWrapLines: () => void;
}

/** 渲染实时流连接状态徽标及技术参数悬停提示 */
function StreamStatusBadge({
  autoRefresh,
  alive,
  failed,
  cursorExpired,
  cursor,
  total,
  lastReceivedAt,
}: Pick<
  LogToolbarProps,
  "autoRefresh" | "alive" | "failed" | "cursorExpired" | "cursor" | "lastReceivedAt"
> & { total: number }) {
  let badgeStatus: "success" | "processing" | "warning" | "error" | "default" = "default";
  let label = "已暂停";

  if (autoRefresh) {
    if (failed) {
      badgeStatus = "error";
      label = "连接中断";
    } else if (cursorExpired) {
      badgeStatus = "warning";
      label = "游标已重置";
    } else if (alive) {
      badgeStatus = "processing";
      label = "实时推送";
    } else {
      badgeStatus = "default";
      label = "连接中";
    }
  }

  const tooltipContent = (
    <div style={{ fontSize: 12, lineHeight: 1.6 }}>
      <div>内存缓冲：{total} / {MAX_LOG_LINES} 行</div>
      <div>流游标位置：#{cursor}</div>
      {lastReceivedAt ? <div>最近接收：{lastReceivedAt}</div> : null}
    </div>
  );

  return (
    <Tooltip title={tooltipContent} placement="bottomLeft">
      <span className={styles.statusPill}>
        <Badge status={badgeStatus} text={label} />
      </span>
    </Tooltip>
  );
}

/** 系统日志顶部集成工具栏：第一行负责状态与流控操作，第二行负责级别筛选与关键词检索 */
export default function LogToolbar({
  autoRefresh,
  alive,
  failed,
  cursorExpired,
  loading,
  cursor,
  lastReceivedAt,
  counts,
  filteredCount,
  level,
  keyword,
  autoScroll,
  wrapLines,
  onToggleAutoRefresh,
  onReload,
  onCopyAll,
  onExport,
  onClearDisplay,
  onLevelChange,
  onKeywordChange,
  onAutoScrollChange,
  onToggleWrapLines,
}: LogToolbarProps) {
  const isFiltered = level !== "all" || keyword.trim() !== "";

  return (
    <div className={styles.consoleToolbar}>
      {/* 第一行：左侧状态指标，右侧视图开关 + 流控制 + 导出清理 */}
      <div className={styles.toolbarPrimaryRow}>
        <div className={styles.toolbarLeft}>
          <StreamStatusBadge
            autoRefresh={autoRefresh}
            alive={alive}
            failed={failed}
            cursorExpired={cursorExpired}
            cursor={cursor}
            total={counts.total}
            lastReceivedAt={lastReceivedAt}
          />
          <Typography.Text type="secondary" className={styles.lineSummary}>
            {isFiltered
              ? `命中 ${filteredCount} / ${counts.total} 行`
              : `${counts.total} / ${MAX_LOG_LINES} 行`}
          </Typography.Text>
        </div>

        <div className={styles.toolbarRight}>
          <div className={styles.switchGroup}>
            <label className={styles.switchItem}>
              <span>滚屏</span>
              <Switch size="small" checked={autoScroll} onChange={onAutoScrollChange} />
            </label>
            <label className={styles.switchItem}>
              <span>换行</span>
              <Switch size="small" checked={wrapLines} onChange={onToggleWrapLines} />
            </label>
          </div>

          <span className={styles.toolbarDivider} aria-hidden="true" />

          <Space size={6}>
            <Button
              size="small"
              type={autoRefresh ? "default" : "primary"}
              icon={autoRefresh ? <PauseCircleOutlined /> : <PlayCircleOutlined />}
              onClick={onToggleAutoRefresh}
            >
              {autoRefresh ? "暂停" : "恢复"}
            </Button>
            <Tooltip title="重新拉取服务端最近日志快照">
              <Button
                size="small"
                icon={<ReloadOutlined />}
                loading={loading}
                onClick={onReload}
              >
                刷新
              </Button>
            </Tooltip>
          </Space>

          <span className={styles.toolbarDivider} aria-hidden="true" />

          <Space.Compact size="small">
            <Tooltip title="复制当前展示日志">
              <Button
                icon={<CopyOutlined />}
                onClick={onCopyAll}
                disabled={filteredCount === 0}
              >
                复制
              </Button>
            </Tooltip>
            <Tooltip title="导出为 .log 文件">
              <Button
                icon={<DownloadOutlined />}
                onClick={onExport}
                disabled={filteredCount === 0}
              >
                导出
              </Button>
            </Tooltip>
            <Tooltip title="清空当前屏幕缓冲显示">
              <Button
                icon={<ClearOutlined />}
                onClick={onClearDisplay}
                disabled={counts.total === 0}
              >
                清屏
              </Button>
            </Tooltip>
          </Space.Compact>
        </div>
      </div>

      {/* 第二行：左侧级别统计分段筛选，右侧定宽实时搜索框 */}
      <div className={styles.toolbarFilterRow}>
        <Segmented
          size="small"
          value={level}
          onChange={(val) => onLevelChange(val as LogLevelFilter)}
          options={[
            { label: `全部 ${counts.total}`, value: "all" },
            { label: `INFO ${counts.info}`, value: "info" },
            {
              label: (
                <span className={counts.warn > 0 ? styles.warnCountText : undefined}>
                  WARN {counts.warn}
                </span>
              ),
              value: "warn",
            },
            {
              label: (
                <span className={counts.error > 0 ? styles.errorCountText : undefined}>
                  ERROR {counts.error}
                </span>
              ),
              value: "error",
            },
          ]}
        />

        <div className={styles.searchWrap}>
          <Input
            size="small"
            allowClear
            prefix={<SearchOutlined className={styles.searchIcon} />}
            placeholder="过滤日志关键词..."
            value={keyword}
            onChange={(e) => onKeywordChange(e.target.value)}
          />
        </div>
      </div>
    </div>
  );
}
