"use client";

import React, { useEffect, useRef, useState } from "react";
import { CopyOutlined, VerticalAlignBottomOutlined } from "@ant-design/icons";
import { Button, Empty, Skeleton, Tooltip } from "antd";
import { useThemeMode } from "@/components/theme/GlobalThemeProvider";
import { normalizeLevel, splitHighlightSegments, type LogLevel } from "../log-utils";
import type { LogEntry } from "../use-log-stream";
import styles from "../index.module.less";

interface LogTerminalProps {
  entries: LogEntry[];
  totalCount: number;
  loading: boolean;
  keyword: string;
  autoScroll: boolean;
  wrapLines: boolean;
  hasFilter: boolean;
  onAutoScrollChange: (next: boolean) => void;
  onClearFilter: () => void;
  onReload: () => void;
  onCopyLine: (line: string) => void;
}

const LEVEL_BADGE_MAP: Record<LogLevel, { label: string; className: string }> = {
  info: { label: "INFO", className: styles.badgeInfo },
  warn: { label: "WARN", className: styles.badgeWarn },
  error: { label: "ERROR", className: styles.badgeError },
};

const BOTTOM_THRESHOLD_PX = 36;

/** 日志终端输出区：支持主题自适应、关键词高亮、智能滚屏与单行复制 */
export default function LogTerminal({
  entries,
  totalCount,
  loading,
  keyword,
  autoScroll,
  wrapLines,
  hasFilter,
  onAutoScrollChange,
  onClearFilter,
  onReload,
  onCopyLine,
}: LogTerminalProps) {
  const { effective } = useThemeMode();
  const bodyRef = useRef<HTMLDivElement | null>(null);
  const lastScrollTopRef = useRef(0);
  const programmaticScrollRef = useRef(false);
  const prevCountRef = useRef(entries.length);
  const prevLastSeqRef = useRef(entries[entries.length - 1]?.seq ?? 0);
  const [unreadCount, setUnreadCount] = useState(0);

  // 自动滚屏开启时，新日志或换行切换后同步滚动到底部
  useEffect(() => {
    const el = bodyRef.current;
    const latestSeq = entries[entries.length - 1]?.seq ?? 0;

    if (!el) {
      prevCountRef.current = entries.length;
      prevLastSeqRef.current = latestSeq;
      return;
    }

    if (autoScroll || entries.length === 0) {
      setUnreadCount(0);
      if (autoScroll) {
        programmaticScrollRef.current = true;
        el.scrollTop = el.scrollHeight;
        lastScrollTopRef.current = el.scrollTop;
        const raf = window.requestAnimationFrame(() => {
          programmaticScrollRef.current = false;
        });
        prevCountRef.current = entries.length;
        prevLastSeqRef.current = latestSeq;
        return () => window.cancelAnimationFrame(raf);
      }
      prevCountRef.current = entries.length;
      prevLastSeqRef.current = latestSeq;
      return;
    }

    // 缓冲区满 1000 行时数组长度不变，优先用 seq 增量统计未读新日志条数
    const delta =
      latestSeq > 0 && prevLastSeqRef.current > 0 && latestSeq >= prevLastSeqRef.current
        ? latestSeq - prevLastSeqRef.current
        : Math.max(0, entries.length - prevCountRef.current);
    if (delta > 0) {
      setUnreadCount((prev) => prev + delta);
    }
    prevCountRef.current = entries.length;
    prevLastSeqRef.current = latestSeq;
  }, [autoScroll, entries, wrapLines]);

  const handleScroll = () => {
    const el = bodyRef.current;
    if (!el || programmaticScrollRef.current) return;

    const currentTop = el.scrollTop;
    const distanceToBottom = el.scrollHeight - currentTop - el.clientHeight;
    const isNearBottom = distanceToBottom <= BOTTOM_THRESHOLD_PX;
    const scrolledUp = currentTop < lastScrollTopRef.current - 2;
    lastScrollTopRef.current = currentTop;

    // 仅当用户主动向上滚离底部时暂停自动滚屏，避免内容增高误触
    if (autoScroll && scrolledUp && !isNearBottom) {
      onAutoScrollChange(false);
    } else if (!autoScroll && isNearBottom) {
      setUnreadCount(0);
      onAutoScrollChange(true);
    }
  };

  const scrollToBottom = () => {
    const el = bodyRef.current;
    if (el) {
      programmaticScrollRef.current = true;
      el.scrollTop = el.scrollHeight;
      lastScrollTopRef.current = el.scrollTop;
      window.requestAnimationFrame(() => {
        programmaticScrollRef.current = false;
      });
    }
    setUnreadCount(0);
    onAutoScrollChange(true);
  };

  const renderEmpty = () => {
    if (loading && totalCount === 0) {
      return (
        <div className={styles.loadingWrap}>
          <Skeleton active title={false} paragraph={{ rows: 8 }} />
        </div>
      );
    }

    if (totalCount === 0) {
      return (
        <div className={styles.emptyWrap}>
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description="暂无日志输出，新产生的运行日志会实时显示在这里"
          >
            <Button size="small" onClick={onReload} loading={loading}>
              拉取最近日志
            </Button>
          </Empty>
        </div>
      );
    }

    if (hasFilter) {
      return (
        <div className={styles.emptyWrap}>
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={`当前 ${totalCount} 条缓冲日志中暂无匹配项`}
          >
            <Button size="small" type="primary" ghost onClick={onClearFilter}>
              清除筛选条件
            </Button>
          </Empty>
        </div>
      );
    }

    return null;
  };

  return (
    <div className={styles.logViewport} data-console-theme={effective}>
      <div
        ref={bodyRef}
        onScroll={handleScroll}
        className={`${styles.logBody} ${wrapLines ? styles.wrapMode : styles.nowrapMode}`}
      >
        {entries.length === 0
          ? renderEmpty()
          : entries.map((entry, index) => {
              const logLevel = normalizeLevel(entry.level);
              const badge = LEVEL_BADGE_MAP[logLevel];
              const rowClass =
                logLevel === "error"
                  ? `${styles.logLine} ${styles.lineError}`
                  : logLevel === "warn"
                    ? `${styles.logLine} ${styles.lineWarn}`
                    : styles.logLine;
              const segments = splitHighlightSegments(entry.line, keyword);

              return (
                <div
                  key={entry.seq > 0 ? entry.seq : `${entry.seq}-${index}`}
                  className={rowClass}
                >
                  <span className={styles.lineSeq} title={entry.seq > 0 ? `日志序号 #${entry.seq}` : undefined}>
                    {entry.seq > 0 ? entry.seq : "—"}
                  </span>
                  <span className={`${styles.levelBadge} ${badge.className}`}>
                    {badge.label}
                  </span>
                  <span className={styles.lineMessage}>
                    {segments.map((seg, segIdx) =>
                      seg.matched ? (
                        <mark key={segIdx} className={styles.keywordMark}>
                          {seg.text}
                        </mark>
                      ) : (
                        <React.Fragment key={segIdx}>{seg.text}</React.Fragment>
                      ),
                    )}
                  </span>
                  <span className={styles.lineActions}>
                    <Tooltip title="复制此行">
                      <Button
                        type="text"
                        size="small"
                        icon={<CopyOutlined />}
                        aria-label="复制此行日志"
                        className={styles.copyLineBtn}
                        onClick={() => onCopyLine(entry.line)}
                      />
                    </Tooltip>
                  </span>
                </div>
              );
            })}
      </div>

      {!autoScroll && entries.length > 0 && (
        <Button
          type="primary"
          shape="round"
          size="small"
          icon={<VerticalAlignBottomOutlined />}
          onClick={scrollToBottom}
          className={styles.scrollBottomBtn}
        >
          回到底部{unreadCount > 0 ? ` (+${unreadCount})` : ""}
        </Button>
      )}
    </div>
  );
}
