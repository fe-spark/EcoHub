"use client";

import { useCallback, useEffect, useMemo } from "react";
import { accountRequest, AccountRequestError, useViewerAccount } from "@/lib/viewer-account";
import type { HistoryRecord } from "@/lib/historyStorage";
import { useAppMessage } from "@/lib/useAppMessage";

const SYNC_INTERVAL_MS = 10000;

export function useCloudProgress(mid: string, initialRevision?: string) {
  const account = useViewerAccount();
  const { message } = useAppMessage();
  const state = useMemo(() => ({
    revision: initialRevision,
    latest: null as HistoryRecord | null,
    saving: false,
    blocked: false,
    attemptedAt: 0,
  }), [account, mid, initialRevision]);

  const flush = useCallback(async () => {
    if (!account || !state.latest || state.revision === undefined || state.blocked || state.saving) return;
    const item = state.latest;
    state.latest = null;
    state.saving = true;
    state.attemptedAt = Date.now();
    try {
      const data = await accountRequest<{ revision: string }>(account, `/history/${encodeURIComponent(mid)}`, {
        method: "PUT",
        keepalive: true,
        body: JSON.stringify({
          baseRevision: state.revision,
          sourceId: item.sourceId,
          episodeIndex: item.episodeIndex,
          episode: item.episode,
          currentTime: item.currentTime,
          duration: item.duration,
        }),
      });
      state.revision = data.revision;
    } catch (err) {
      if (err instanceof AccountRequestError && [401, 403, 409].includes(err.status)) {
        state.blocked = true;
        message.warning(err.message);
      } else {
        state.latest ??= item;
      }
    } finally {
      state.saving = false;
    }
  }, [account, mid, message, state]);

  useEffect(() => {
    if (!account) return;
    const onLeave = () => void flush();
    window.addEventListener("pagehide", onLeave);
    const timer = window.setInterval(onLeave, SYNC_INTERVAL_MS);
    return () => {
      window.removeEventListener("pagehide", onLeave);
      window.clearInterval(timer);
      onLeave();
    };
  }, [account, flush]);

  return useCallback((item: HistoryRecord) => {
    state.latest = item;
    if (Date.now() - state.attemptedAt >= SYNC_INTERVAL_MS) void flush();
  }, [flush, state]);
}
