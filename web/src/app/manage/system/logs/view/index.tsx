"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  ClearOutlined,
  DownloadOutlined,
  PauseCircleOutlined,
  PlayCircleOutlined,
  ReloadOutlined,
  SearchOutlined,
  VerticalAlignBottomOutlined,
} from "@ant-design/icons";
import { Badge, Button, Empty, Input, Segmented, Space, Typography } from "antd";
import { useAppMessage } from "@/lib/useAppMessage";
import { useThemeMode } from "@/components/theme/GlobalThemeProvider";
import ManagePageHeader from "@/app/manage/components/page-header";
import { useSystemLogStream, type LogBatch, type LogEntry } from "./use-log-stream";
import styles from "./index.module.less";

type LogLevel = "info" | "warn" | "error";
type LogLevelFilter = "all" | LogLevel;

const MAX_LOG_LINES = 1000;
const BOTTOM_THRESHOLD_PX = 36;

const LEVEL_BADGE: Record<LogLevel, { label: string; className: string }> = {
  info: { label: "INFO", className: styles.badgeInfo },
  warn: { label: "WARN", className: styles.badgeWarn },
  error: { label: "ERROR", className: styles.badgeError },
};

function normalizeLevel(level?: string): LogLevel {
  const v = (level || "").toLowerCase().trim();
  if (v === "error" || v === "err" || v === "fatal" || v === "panic") return "error";
  if (v === "warn" || v === "warning") return "warn";
  return "info";
}

function appendBoundedEntries(prev: LogEntry[], incoming: LogEntry[]): LogEntry[] {
  if (incoming.length === 0) return prev;
  const seenSeqs = new Set(prev.map((item) => item.seq).filter((seq) => seq > 0));
  const nextIncoming = incoming.filter((item) => {
    if (item.seq > 0) {
      if (seenSeqs.has(item.seq)) return false;
      seenSeqs.add(item.seq);
    }
    return true;
  });
  if (nextIncoming.length === 0) return prev;
  const next = [...prev, ...nextIncoming];
  return next.length <= MAX_LOG_LINES ? next : next.slice(next.length - MAX_LOG_LINES);
}

function downloadLogs(entries: LogEntry[]) {
  if (entries.length === 0 || typeof document === "undefined") return;
  const blob = new Blob([entries.map((e) => e.line).join("\n")], {
    type: "text/plain;charset=utf-8",
  });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `system-logs-${Date.now()}.log`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

interface SystemLogsPageViewProps {
  embedded?: boolean;
}

export default function SystemLogsPageView({ embedded = false }: SystemLogsPageViewProps) {
  const { message } = useAppMessage();
  const { effective } = useThemeMode();
  const [entries, setEntries] = useState<LogEntry[]>([]);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [autoScroll, setAutoScroll] = useState(true);
  const [keyword, setKeyword] = useState("");
  const [level, setLevel] = useState<LogLevelFilter>("all");
  const bodyRef = useRef<HTMLDivElement | null>(null);
  const lastScrollTopRef = useRef(0);
  const programmaticScrollRef = useRef(false);

  const applyBatch = (batch: LogBatch) => {
    if (batch.error) {
      message.error(`日志读取失败：${batch.error}`);
    }
    const list = batch.entries || [];
    if (batch.reset || batch.expired) {
      setEntries(list.slice(-MAX_LOG_LINES));
      return;
    }
    setEntries((prev) => appendBoundedEntries(prev, list));
  };

  const { loading, alive, failed, reload } = useSystemLogStream(autoRefresh, applyBatch);

  const counts = useMemo(() => {
    let info = 0;
    let warn = 0;
    let error = 0;
    for (const entry of entries) {
      const lv = normalizeLevel(entry.level);
      if (lv === "error") error += 1;
      else if (lv === "warn") warn += 1;
      else info += 1;
    }
    return { total: entries.length, info, warn, error };
  }, [entries]);

  const filteredEntries = useMemo(() => {
    const word = keyword.trim().toLowerCase();
    return entries.filter((entry) => {
      if (level !== "all" && normalizeLevel(entry.level) !== level) return false;
      if (word && !entry.line.toLowerCase().includes(word)) return false;
      return true;
    });
  }, [entries, keyword, level]);

  useEffect(() => {
    const el = bodyRef.current;
    if (!el || !autoScroll) return;
    programmaticScrollRef.current = true;
    el.scrollTop = el.scrollHeight;
    lastScrollTopRef.current = el.scrollTop;
    const raf = window.requestAnimationFrame(() => {
      programmaticScrollRef.current = false;
    });
    return () => window.cancelAnimationFrame(raf);
  }, [autoScroll, filteredEntries]);

  const handleScroll = () => {
    const el = bodyRef.current;
    if (!el || programmaticScrollRef.current) return;
    const top = el.scrollTop;
    const nearBottom = el.scrollHeight - top - el.clientHeight <= BOTTOM_THRESHOLD_PX;
    const scrolledUp = top < lastScrollTopRef.current - 2;
    lastScrollTopRef.current = top;
    if (autoScroll && scrolledUp && !nearBottom) {
      setAutoScroll(false);
    } else if (!autoScroll && nearBottom) {
      setAutoScroll(true);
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
    setAutoScroll(true);
  };

  const statusBadge = !autoRefresh
    ? { status: "default" as const, text: "已暂停" }
    : failed
      ? { status: "error" as const, text: "已断开" }
      : alive
        ? { status: "processing" as const, text: "实时" }
        : { status: "default" as const, text: "连接中" };

  return (
    <div className={styles.pageStack}>
      {!embedded && (
        <ManagePageHeader
          className={styles.pageHeader}
          title="运行日志"
          actions={
            <Space size={8}>
              <Button
                type={autoRefresh ? "default" : "primary"}
                icon={autoRefresh ? <PauseCircleOutlined /> : <PlayCircleOutlined />}
                onClick={() => setAutoRefresh((prev) => !prev)}
              >
                {autoRefresh ? "暂停" : "继续"}
              </Button>
              <Button icon={<ReloadOutlined />} loading={loading} onClick={reload}>
                刷新
              </Button>
              <Button
                icon={<DownloadOutlined />}
                disabled={filteredEntries.length === 0}
                onClick={() => downloadLogs(filteredEntries)}
              >
                导出
              </Button>
              <Button
                icon={<ClearOutlined />}
                disabled={entries.length === 0}
                onClick={() => setEntries([])}
              >
                清空
              </Button>
            </Space>
          }
        />
      )}

      <div className={styles.consoleCard}>
        <div className={styles.toolbar}>
          <div className={styles.toolbarLeft}>
            <span className={styles.statusPill}>
              <Badge status={statusBadge.status} text={statusBadge.text} />
            </span>
            <Segmented
              size="small"
              value={level}
              onChange={(val) => setLevel(val as LogLevelFilter)}
              options={[
                { label: `全部 ${counts.total}`, value: "all" },
                { label: `INFO ${counts.info}`, value: "info" },
                { label: `WARN ${counts.warn}`, value: "warn" },
                { label: `ERROR ${counts.error}`, value: "error" },
              ]}
            />
          </div>
          <div className={styles.toolbarRight}>
            {embedded && (
              <Space size={6}>
                <Button size="small" onClick={() => setAutoRefresh((prev) => !prev)}>
                  {autoRefresh ? "暂停" : "继续"}
                </Button>
                <Button size="small" icon={<ReloadOutlined />} loading={loading} onClick={reload} />
                <Button
                  size="small"
                  icon={<ClearOutlined />}
                  disabled={entries.length === 0}
                  onClick={() => setEntries([])}
                />
              </Space>
            )}
            <Typography.Text type="secondary" className={styles.countText}>
              {filteredEntries.length} 行
            </Typography.Text>
            <div className={styles.searchWrap}>
              <Input
                size="small"
                allowClear
                prefix={<SearchOutlined />}
                placeholder="搜索关键词"
                value={keyword}
                onChange={(e) => setKeyword(e.target.value)}
              />
            </div>
          </div>
        </div>

        <div className={styles.logViewport} data-console-theme={effective}>
          <div ref={bodyRef} onScroll={handleScroll} className={styles.logBody}>
            {filteredEntries.length === 0 ? (
              <div className={styles.emptyWrap}>
                <Empty
                  image={Empty.PRESENTED_IMAGE_SIMPLE}
                  description={entries.length === 0 ? "暂无日志" : "无匹配日志"}
                />
              </div>
            ) : (
              filteredEntries.map((entry, idx) => {
                const lv = normalizeLevel(entry.level);
                const badge = LEVEL_BADGE[lv];
                const rowClass =
                  lv === "error"
                    ? `${styles.logLine} ${styles.lineError}`
                    : lv === "warn"
                      ? `${styles.logLine} ${styles.lineWarn}`
                      : styles.logLine;
                return (
                  <div key={entry.seq > 0 ? entry.seq : `row-${idx}`} className={rowClass}>
                    <span className={styles.lineSeq}>{entry.seq > 0 ? entry.seq : "—"}</span>
                    <span className={`${styles.levelBadge} ${badge.className}`}>{badge.label}</span>
                    <span className={styles.lineMessage}>{entry.line}</span>
                  </div>
                );
              })
            )}
          </div>

          {!autoScroll && filteredEntries.length > 0 && (
            <Button
              type="primary"
              shape="round"
              size="small"
              icon={<VerticalAlignBottomOutlined />}
              onClick={scrollToBottom}
              className={styles.scrollBottomBtn}
            >
              回到底部
            </Button>
          )}
        </div>
      </div>
    </div>
  );
}
