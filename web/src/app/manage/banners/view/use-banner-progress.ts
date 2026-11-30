import { useEffect, useRef, useState } from "react";
import { fetchEventStream } from "@/lib/sse-client";
import { BannerTaskProgress } from "./types";

interface UseBannerProgressOptions {
  sourceId: string;
  enabled: boolean;
  onRefresh: () => void;
}

/** 订阅指定采集站轮播排片与后台 TMDB 刮削的 SSE 实时进度，并在关键节点自动刷新列表。 */
export function useBannerProgress({
  sourceId,
  enabled,
  onRefresh,
}: UseBannerProgressOptions): BannerTaskProgress | null {
  const [progress, setProgress] = useState<BannerTaskProgress | null>(null);
  const onRefreshRef = useRef(onRefresh);
  onRefreshRef.current = onRefresh;

  useEffect(() => {
    if (!enabled || !sourceId) {
      setProgress(null);
      return;
    }

    let aborted = false;
    let abortController: AbortController | null = null;
    let retryTimer: ReturnType<typeof setTimeout> | null = null;
    let doneTimer: ReturnType<typeof setTimeout> | null = null;
    let hasConnectedOnce = false;
    let prevPhase: BannerTaskProgress["phase"] | null = null;
    let prevEnriched = 0;

    const clearDoneTimer = () => {
      if (doneTimer) {
        clearTimeout(doneTimer);
        doneTimer = null;
      }
    };

    const handleProgress = (next: BannerTaskProgress) => {
      if (!next || typeof next.phase !== "string") return;
      if (next.sourceId && next.sourceId !== sourceId) return;

      const enriched = (next.scraped || 0) + (next.linked || 0);
      const phaseChanged = prevPhase !== null && prevPhase !== next.phase;
      const enteredActiveOrDone =
        (prevPhase === "arranging" && (next.phase === "scraping" || next.phase === "done")) ||
        (prevPhase === "scraping" && next.phase === "done") ||
        (prevPhase === null && next.phase === "done");
      const progressedEnrich =
        next.phase === "scraping" && enriched > prevEnriched;

      if (enteredActiveOrDone || progressedEnrich || (phaseChanged && next.phase === "done")) {
        onRefreshRef.current();
      }

      prevPhase = next.phase;
      prevEnriched = enriched;

      if (next.phase === "idle") {
        clearDoneTimer();
        setProgress(null);
        return;
      }

      clearDoneTimer();
      setProgress(next);
      if (next.phase === "done") {
        doneTimer = setTimeout(() => {
          setProgress((cur) => (cur?.phase === "done" ? null : cur));
        }, 4000);
      }
    };

    async function connect() {
      if (aborted) return;
      abortController = new AbortController();
      const url = `/api/manage/banners/progress-stream?sourceId=${encodeURIComponent(sourceId)}`;
      try {
        await fetchEventStream(url, {
          method: "GET",
          signal: abortController.signal,
          onOpen: () => {
            if (hasConnectedOnce) {
              onRefreshRef.current();
            }
            hasConnectedOnce = true;
          },
          onMessage: (data: unknown, _raw: string, event?: string) => {
            if (!event || event === "progress") {
              handleProgress(data as BannerTaskProgress);
            }
          },
        });
      } catch (err: unknown) {
        const status = err && typeof err === "object" && "status" in err ? err.status : undefined;
        const msg = err instanceof Error ? err.message : "";
        if (status === 401 || status === 403 || status === 404 || /401|403|404/.test(msg)) {
          aborted = true;
          return;
        }
      } finally {
        if (!aborted) {
          retryTimer = setTimeout(connect, 3000);
        }
      }
    }

    void connect();

    return () => {
      aborted = true;
      clearDoneTimer();
      if (retryTimer) clearTimeout(retryTimer);
      abortController?.abort();
    };
  }, [enabled, sourceId]);

  return progress;
}
