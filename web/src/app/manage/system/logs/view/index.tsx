"use client";

import React, { useMemo, useState } from "react";
import { useAppMessage } from "@/lib/useAppMessage";
import ManagePageHeader from "@/app/manage/components/page-header";
import LogTerminal from "./components/LogTerminal";
import LogToolbar from "./components/LogToolbar";
import {
  MAX_LOG_LINES,
  appendBoundedEntries,
  copyTextToClipboard,
  countEntriesByLevel,
  downloadLogsAsFile,
  normalizeLevel,
  type LogLevelFilter,
} from "./log-utils";
import { useSystemLogStream, type LogBatch, type LogEntry } from "./use-log-stream";
import styles from "./index.module.less";

interface SystemLogsPageViewProps {
  /** 嵌入系统设置 Tabs 时隐藏独立页头 */
  embedded?: boolean;
}

export default function SystemLogsPageView({ embedded = false }: SystemLogsPageViewProps) {
  const [entries, setEntries] = useState<LogEntry[]>([]);
  const [autoRefresh, setAutoRefresh] = useState(true);
  const [cursorExpired, setCursorExpired] = useState(false);
  const [lastReceivedAt, setLastReceivedAt] = useState("");
  const [autoScroll, setAutoScroll] = useState(true);
  const [wrapLines, setWrapLines] = useState(true);
  const [keyword, setKeyword] = useState("");
  const [level, setLevel] = useState<LogLevelFilter>("all");
  const { message } = useAppMessage();

  const applyBatch = (batch: LogBatch) => {
    if (batch.error) {
      message.error(`系统日志读取失败：${batch.error}`);
    }
    const list = batch.entries || [];
    const touched = list.length > 0 || batch.reset || batch.expired;
    if (touched) {
      setLastReceivedAt(new Date().toLocaleTimeString());
    }
    if (batch.expired) {
      const minSeq = batch.minSeq ?? 0;
      const notice: LogEntry = {
        seq: -1,
        level: "warn",
        line: `[SystemLog] 日志游标已过期，已从当前缓冲区最早序号 ${minSeq} 重新加载，过期窗口内日志可能已被截断`,
      };
      setCursorExpired(true);
      setEntries([notice, ...list].slice(-MAX_LOG_LINES));
      return;
    }
    setCursorExpired(false);
    if (batch.reset) {
      setEntries(list.slice(-MAX_LOG_LINES));
      return;
    }
    setEntries((prev) => appendBoundedEntries(prev, list));
  };

  const { cursor, loading, alive, failed, reload } = useSystemLogStream(autoRefresh, applyBatch);

  const counts = useMemo(() => countEntriesByLevel(entries), [entries]);

  const filteredEntries = useMemo(() => {
    const word = keyword.trim().toLowerCase();
    return entries.filter((entry) => {
      if (level !== "all" && normalizeLevel(entry.level) !== level) return false;
      if (word && !entry.line.toLowerCase().includes(word)) return false;
      return true;
    });
  }, [keyword, level, entries]);

  const hasFilter = level !== "all" || keyword.trim() !== "";

  const handleCopyAll = async () => {
    const ok = await copyTextToClipboard(filteredEntries.map((e) => e.line).join("\n"));
    if (ok) {
      message.success(`已复制 ${filteredEntries.length} 行日志`);
    } else {
      message.error("复制失败，请手动选中日志内容复制");
    }
  };

  const handleCopyLine = async (line: string) => {
    const ok = await copyTextToClipboard(line);
    if (ok) {
      message.success("已复制该行日志");
    } else {
      message.error("复制失败，请手动选中复制");
    }
  };

  const handleExport = () => {
    downloadLogsAsFile(filteredEntries);
    message.success(`已导出 ${filteredEntries.length} 行日志`);
  };

  const handleClearFilter = () => {
    setLevel("all");
    setKeyword("");
  };

  return (
    <div className={styles.pageStack}>
      {!embedded && (
        <ManagePageHeader
          className={styles.pageHeader}
          title="系统日志"
          description="实时查看服务端运行日志、级别统计筛选与关键词定位。"
        />
      )}

      <div className={styles.consoleCard}>
        <LogToolbar
          autoRefresh={autoRefresh}
          alive={alive}
          failed={failed}
          cursorExpired={cursorExpired}
          loading={loading}
          cursor={cursor}
          lastReceivedAt={lastReceivedAt}
          counts={counts}
          filteredCount={filteredEntries.length}
          level={level}
          keyword={keyword}
          autoScroll={autoScroll}
          wrapLines={wrapLines}
          onToggleAutoRefresh={() => setAutoRefresh((prev) => !prev)}
          onReload={reload}
          onCopyAll={() => void handleCopyAll()}
          onExport={handleExport}
          onClearDisplay={() => setEntries([])}
          onLevelChange={setLevel}
          onKeywordChange={setKeyword}
          onAutoScrollChange={setAutoScroll}
          onToggleWrapLines={() => setWrapLines((prev) => !prev)}
        />

        <LogTerminal
          entries={filteredEntries}
          totalCount={entries.length}
          loading={loading}
          keyword={keyword}
          autoScroll={autoScroll}
          wrapLines={wrapLines}
          hasFilter={hasFilter}
          onAutoScrollChange={setAutoScroll}
          onClearFilter={handleClearFilter}
          onReload={reload}
          onCopyLine={(line) => void handleCopyLine(line)}
        />
      </div>
    </div>
  );
}
