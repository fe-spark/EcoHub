import type { LogEntry } from "./use-log-stream";

export const MAX_LOG_LINES = 1000;

/** 服务端写入时确定的日志级别 */
export type LogLevel = "info" | "warn" | "error";

export type LogLevelFilter = "all" | LogLevel;

export interface HighlightSegment {
  text: string;
  matched: boolean;
}

/** 归一化服务端返回的日志级别 */
export function normalizeLevel(level?: string): LogLevel {
  const v = (level || "").toLowerCase().trim();
  if (v === "error" || v === "err" || v === "fatal" || v === "panic") return "error";
  if (v === "warn" || v === "warning") return "warn";
  return "info";
}

/** 按 seq 去重追加日志并限制最大内存缓冲行数 */
export function appendBoundedEntries(prev: LogEntry[], incoming: LogEntry[]): LogEntry[] {
  if (incoming.length === 0) return prev;
  const seenSeqs = new Set(prev.map((item) => item.seq).filter((seq) => seq > 0));
  const dedupedIncoming = incoming.filter((item) => {
    if (item.seq > 0) {
      if (seenSeqs.has(item.seq)) return false;
      seenSeqs.add(item.seq);
    }
    return true;
  });
  if (dedupedIncoming.length === 0) return prev;
  const next = [...prev, ...dedupedIncoming];
  if (next.length <= MAX_LOG_LINES) return next;
  return next.slice(next.length - MAX_LOG_LINES);
}

/** 统计各日志级别条数 */
export function countEntriesByLevel(entries: LogEntry[]) {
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
}

/** 将日志文本切分为普通文本与关键词高亮片段 */
export function splitHighlightSegments(text: string, keyword: string): HighlightSegment[] {
  const needle = keyword.trim();
  if (!needle) return [{ text, matched: false }];

  const lowerText = text.toLowerCase();
  const lowerNeedle = needle.toLowerCase();
  const segments: HighlightSegment[] = [];
  let cursor = 0;

  while (cursor < text.length) {
    const idx = lowerText.indexOf(lowerNeedle, cursor);
    if (idx === -1) {
      segments.push({ text: text.slice(cursor), matched: false });
      break;
    }
    if (idx > cursor) {
      segments.push({ text: text.slice(cursor, idx), matched: false });
    }
    segments.push({ text: text.slice(idx, idx + needle.length), matched: true });
    cursor = idx + needle.length;
  }

  return segments.length > 0 ? segments : [{ text, matched: false }];
}

/** 兼容 HTTP 内网与 HTTPS 环境的剪贴板复制 */
export async function copyTextToClipboard(text: string): Promise<boolean> {
  if (!text) return false;

  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 降级使用 textarea 复制，兼容非安全上下文或权限受限环境
    }
  }

  if (typeof document === "undefined") return false;
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "true");
  textarea.style.position = "fixed";
  textarea.style.opacity = "0";
  textarea.style.pointerEvents = "none";
  document.body.appendChild(textarea);
  textarea.select();
  let ok = false;
  try {
    ok = document.execCommand("copy");
  } catch {
    ok = false;
  } finally {
    document.body.removeChild(textarea);
  }
  return ok;
}

/** 将当前展示日志导出为 .log 纯文本文件 */
export function downloadLogsAsFile(entries: LogEntry[], prefix = "system-logs"): void {
  if (entries.length === 0 || typeof document === "undefined") return;
  const now = new Date();
  const pad = (n: number) => String(n).padStart(2, "0");
  const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
  const content = entries.map((e) => e.line).join("\n");
  const blob = new Blob([content], { type: "text/plain;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `${prefix}-${stamp}.log`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
