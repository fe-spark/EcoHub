import { useCallback, useEffect, useRef } from "react";
import type { MessageInstance } from "antd/es/message/interface";
import type { FilmSource } from "./types";
import type {
  CategorySyncEvent,
  SourceDeleteEvent,
} from "./use-collect-stream";

const CATEGORY_TOAST_KEY = "category-sync-error-summary";
const CATEGORY_TOAST_RESET_MS = 4000;
const CATEGORY_JUST_READY_MS = 3500;

interface CategoryToastStats {
  failed: number;
  idle: number;
}

interface UseCollectSourceEventsParams {
  setSiteList: React.Dispatch<React.SetStateAction<FilmSource[]>>;
  message: MessageInstance;
  reloadList?: () => Promise<void> | void;
}

/**
 * 采集中心采集源实时状态事件 Hook
 * 负责分类快照、分类同步状态、删除快照与异步删除状态的消费与同步
 */
export function useCollectSourceEvents({
  setSiteList,
  message,
  reloadList,
}: UseCollectSourceEventsParams) {
  const pendingCategoryStatusRef = useRef<Map<string, string>>(new Map());
  const syncingSourcesRef = useRef<Set<string>>(new Set());
  const toastStatsRef = useRef<CategoryToastStats>({ failed: 0, idle: 0 });
  const toastResetTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const justReadyTimersRef = useRef<Map<string, ReturnType<typeof setTimeout>>>(new Map());

  useEffect(() => {
    const timers = justReadyTimersRef.current;
    return () => {
      if (toastResetTimerRef.current) {
        clearTimeout(toastResetTimerRef.current);
      }
      for (const timer of timers.values()) {
        clearTimeout(timer);
      }
      timers.clear();
    };
  }, []);

  const markCategoryJustReady = useCallback(
    (sourceId: string) => {
      const existing = justReadyTimersRef.current.get(sourceId);
      if (existing) clearTimeout(existing);
      setSiteList((current) =>
        current.map((item) =>
          item.id === sourceId ? { ...item, categoryJustReady: true } : item,
        ),
      );
      const timer = setTimeout(() => {
        justReadyTimersRef.current.delete(sourceId);
        setSiteList((current) =>
          current.map((item) =>
            item.id === sourceId ? { ...item, categoryJustReady: false } : item,
          ),
        );
      }, CATEGORY_JUST_READY_MS);
      justReadyTimersRef.current.set(sourceId, timer);
    },
    [setSiteList],
  );

  // 仅聚合异常/跳过提示，成功态直接在卡片上标识，避免批量导入刷屏。
  const notifyCategorySyncIssue = useCallback(
    (status: "failed" | "idle") => {
      const stats = toastStatsRef.current;
      if (status === "failed") {
        stats.failed += 1;
      } else {
        stats.idle += 1;
      }

      if (toastResetTimerRef.current) {
        clearTimeout(toastResetTimerRef.current);
      }
      toastResetTimerRef.current = setTimeout(() => {
        if (syncingSourcesRef.current.size === 0) {
          toastStatsRef.current = { failed: 0, idle: 0 };
        }
      }, CATEGORY_TOAST_RESET_MS);

      const total = stats.failed + stats.idle;
      if (total === 1) {
        if (status === "idle") {
          message.warning({ key: CATEGORY_TOAST_KEY, content: "采集中，已跳过获取分类" });
        } else {
          message.error({ key: CATEGORY_TOAST_KEY, content: "分类获取失败" });
        }
        return;
      }

      const parts: string[] = [];
      if (stats.failed > 0) parts.push(`失败 ${stats.failed}`);
      if (stats.idle > 0) parts.push(`跳过 ${stats.idle}`);
      const content = `分类获取异常：${parts.join("，")}`;
      if (stats.failed > 0) {
        message.error({ key: CATEGORY_TOAST_KEY, content });
      } else {
        message.warning({ key: CATEGORY_TOAST_KEY, content });
      }
    },
    [message],
  );

  const handleCategorySnapshot = useCallback(
    (snapshot: Record<string, string>) => {
      if (!snapshot || typeof snapshot !== "object") return;
      setSiteList((current) =>
        current.map((item) => {
          const status = snapshot[item.id];
          if (!status) return item;
          return {
            ...item,
            categorySyncing: status === "syncing",
            categoryReady:
              status === "ready"
                ? true
                : status === "failed"
                  ? false
                  : item.categoryReady,
          };
        }),
      );
    },
    [setSiteList],
  );

  const handleCategoryStatus = useCallback(
    (evt: CategorySyncEvent) => {
      if (!evt || !evt.sourceId) return;
      pendingCategoryStatusRef.current.set(evt.sourceId, evt.status);

      if (evt.status === "syncing") {
        syncingSourcesRef.current.add(evt.sourceId);
      } else if (evt.status === "confirm") {
        syncingSourcesRef.current.delete(evt.sourceId);
      } else if (
        evt.status === "ready" ||
        evt.status === "failed" ||
        evt.status === "idle"
      ) {
        if (syncingSourcesRef.current.has(evt.sourceId)) {
          syncingSourcesRef.current.delete(evt.sourceId);
          if (evt.status === "ready") {
            markCategoryJustReady(evt.sourceId);
          } else {
            notifyCategorySyncIssue(evt.status);
          }
        }
      }

      setSiteList((current) =>
        current.map((item) =>
          item.id === evt.sourceId
            ? {
                ...item,
                categorySyncing: evt.status === "syncing",
                categoryReady:
                  evt.status === "ready"
                    ? true
                    : evt.status === "failed"
                      ? false
                      : item.categoryReady,
                sitePageTotal:
                  evt.sitePageTotal && evt.sitePageTotal > 0
                    ? evt.sitePageTotal
                    : item.sitePageTotal,
              }
            : item,
        ),
      );
    },
    [markCategoryJustReady, notifyCategorySyncIssue, setSiteList],
  );

  const handleSourceDelete = useCallback(
    (evt: SourceDeleteEvent) => {
      if (evt.status === "deleting") {
        setSiteList((prev) =>
          prev.map((s) => (s.id === evt.sourceId ? { ...s, deleting: true } : s)),
        );
      } else if (evt.status === "deleted") {
        setSiteList((prev) => prev.filter((s) => s.id !== evt.sourceId));
      } else if (evt.status === "canceled") {
        setSiteList((prev) =>
          prev.map((s) => (s.id === evt.sourceId ? { ...s, deleting: false } : s)),
        );
      } else if (evt.status === "failed") {
        setSiteList((prev) =>
          prev.map((s) => (s.id === evt.sourceId ? { ...s, deleting: false } : s)),
        );
        const prefix = evt.sourceName ? `「${evt.sourceName}」` : "";
        const detail = evt.message?.trim();
        const deletedFilms = evt.deletedFilms ?? 0;
        if (detail) {
          message.error(`${prefix}删除失败：${detail}`);
        } else if (deletedFilms > 0) {
          message.error(`${prefix}删除中断（已清理 ${deletedFilms.toLocaleString()} 部档案，可重试继续）`);
        } else {
          message.error(`${prefix}删除失败`);
        }
        void reloadList?.();
      }
    },
    [message, reloadList, setSiteList],
  );

  const handleDeleteSnapshot = useCallback(
    (ids: string[]) => {
      const idSet = new Set(ids);
      setSiteList((prev) =>
        prev.map((s) => (idSet.has(s.id) ? { ...s, deleting: true } : s)),
      );
    },
    [setSiteList],
  );

  return {
    pendingCategoryStatusRef,
    syncingSourcesRef,
    markCategoryJustReady,
    handleCategorySnapshot,
    handleCategoryStatus,
    handleSourceDelete,
    handleDeleteSnapshot,
  };
}
