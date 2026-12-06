import { useState, useCallback, useRef, useEffect } from "react";
import { ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import type { DeletingQueueItem } from "./delete-queue-bar";
import type { SourceDeleteEvent } from "./use-collect-stream";
import type { FilmSource } from "./types";

export function useCollectDeleteQueue() {
  const [deleteQueueItems, setDeleteQueueItems] = useState<DeletingQueueItem[]>([]);
  const [stoppingDelete, setStoppingDelete] = useState(false);
  const autoDismissTimerRef = useRef<NodeJS.Timeout | null>(null);
  const { message } = useAppMessage();
  const wasRunningRef = useRef(false);

  const clearAutoDismiss = useCallback(() => {
    if (autoDismissTimerRef.current) {
      clearTimeout(autoDismissTimerRef.current);
      autoDismissTimerRef.current = null;
    }
  }, []);

  const dismissDeleteQueue = useCallback(() => {
    clearAutoDismiss();
    setDeleteQueueItems([]);
  }, [clearAutoDismiss]);

  const stopDeleteQueue = useCallback(async () => {
    setStoppingDelete(true);
    try {
      const resp = await ApiPost<{ canceled?: string[]; count?: number }>(
        "/manage/collect/delete/cancel",
        {},
      );
      if (resp.code !== 0) {
        message.error(resp.msg || "终止删除失败");
      } else if ((resp.data?.count ?? 0) === 0) {
        message.info(resp.msg || "当前无排队中的待取消站点");
      } else {
        message.info(resp.msg || "已终止排队中的站点删除");
      }
    } catch {
      message.error("终止删除请求失败");
    } finally {
      setStoppingDelete(false);
    }
  }, [message]);

  const enqueueDeletingSources = useCallback(
    (sources: { id: string; name: string }[]) => {
      clearAutoDismiss();
      setDeleteQueueItems((prev) => {
        const next = [...prev];
        for (const src of sources) {
          const idx = next.findIndex((item) => item.id === src.id);
          if (idx >= 0) {
            next[idx] = {
              ...next[idx],
              status: next[idx].status === "deleted" ? "deleted" : "pending",
            };
          } else {
            next.push({
              id: src.id,
              name: src.name,
              status: "pending",
            });
          }
        }
        return next;
      });
    },
    [clearAutoDismiss],
  );

  const handleSourceDeleteEvent = useCallback(
    (evt: SourceDeleteEvent) => {
      clearAutoDismiss();
      setDeleteQueueItems((prev) => {
        const idx = prev.findIndex((item) => item.id === evt.sourceId);
        const next = [...prev];
        const status =
          evt.status === "deleting"
            ? "deleting"
            : evt.status === "deleted"
              ? "deleted"
              : evt.status === "canceled"
                ? "canceled"
                : "failed";

        const deletedFilms = evt.deletedFilms ?? 0;

        if (idx >= 0) {
          next[idx] = {
            ...next[idx],
            name: evt.sourceName || next[idx].name,
            status,
            deletedFilms: deletedFilms || next[idx].deletedFilms,
          };
        } else if (evt.status === "deleting") {
          next.push({
            id: evt.sourceId,
            name: evt.sourceName || evt.sourceId,
            status: "deleting",
            deletedFilms,
          });
        }
        return next;
      });
    },
    [clearAutoDismiss],
  );

  const handleDeleteSnapshot = useCallback(
    (ids: string[], siteList: FilmSource[]) => {
      if (ids.length === 0) return;
      const siteMap = new Map(siteList.map((s) => [s.id, s.name]));
      setDeleteQueueItems((prev) => {
        const next = [...prev];
        for (const id of ids) {
          if (!next.some((item) => item.id === id)) {
            next.push({
              id,
              name: siteMap.get(id) || id,
              status: "deleting",
            });
          }
        }
        return next;
      });
    },
    [],
  );

  const hydrateSourceNames = useCallback((siteList: FilmSource[]) => {
    if (siteList.length === 0) return;
    const siteMap = new Map(siteList.map((s) => [s.id, s.name]));
    setDeleteQueueItems((prev) => {
      let changed = false;
      const next = prev.map((item) => {
        if (item.name === item.id && siteMap.has(item.id)) {
          changed = true;
          return { ...item, name: siteMap.get(item.id)! };
        }
        return item;
      });
      return changed ? next : prev;
    });
  }, []);

  useEffect(() => {
    if (deleteQueueItems.length === 0) {
      wasRunningRef.current = false;
      return;
    }
    const isRunning = deleteQueueItems.some(
      (item) => item.status === "pending" || item.status === "deleting",
    );
    if (isRunning) {
      wasRunningRef.current = true;
    }
    const allTerminal = deleteQueueItems.every(
      (item) => item.status === "deleted" || item.status === "failed" || item.status === "canceled",
    );
    if (allTerminal && wasRunningRef.current) {
      wasRunningRef.current = false;
      const total = deleteQueueItems.length;
      const failedCount = deleteQueueItems.filter((i) => i.status === "failed").length;
      const canceledCount = deleteQueueItems.filter((i) => i.status === "canceled").length;
      const totalDeletedFilms = deleteQueueItems.reduce((sum, i) => sum + (i.deletedFilms || 0), 0);
      const noticeKey = "collect-delete-queue-finished";
      if (failedCount > 0) {
        // 单站失败时由 useCollectSourceEvents 输出具体站点与进度错误提示，这里仅在多站批量队列结束时汇总。
        if (total > 1) {
          const progressHint =
            totalDeletedFilms > 0 ? `（已清理 ${totalDeletedFilms.toLocaleString()} 部档案）` : "";
          message.warning({
            key: noticeKey,
            content: `删除结束，其中 ${failedCount} 站失败${progressHint}`,
            duration: 3,
          });
        }
      } else if (canceledCount > 0) {
        const doneCount = total - canceledCount;
        const extraText = doneCount > 0 ? `，已清理 ${doneCount} 站` : "";
        message.info({
          key: noticeKey,
          content: `已终止删除队列（已取消 ${canceledCount} 站${extraText}）`,
          duration: 3,
        });
      } else {
        const filmText = totalDeletedFilms > 0 ? `，共清理 ${totalDeletedFilms.toLocaleString()} 部影片档案` : "";
        message.success({
          key: noticeKey,
          content: total > 1 ? `批量删除完成，已清理 ${total} 个采集站${filmText}` : "删除成功",
          duration: 3,
        });
      }
      autoDismissTimerRef.current = setTimeout(() => {
        setDeleteQueueItems([]);
      }, 5000);
      return () => {
        if (autoDismissTimerRef.current) {
          clearTimeout(autoDismissTimerRef.current);
          autoDismissTimerRef.current = null;
        }
      };
    }
  }, [deleteQueueItems, message]);

  return {
    deleteQueueItems,
    stoppingDelete,
    stopDeleteQueue,
    enqueueDeletingSources,
    handleSourceDeleteEvent,
    handleDeleteSnapshot,
    hydrateSourceNames,
    dismissDeleteQueue,
  };
}
