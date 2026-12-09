"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  formatProbeLabel,
  pickBestProbeResult,
  probePlaySources,
  type SourceProbeResult,
} from "@/lib/playSourceProbe";

const LIVE_PREFER_STORAGE_KEY = "ecohub_live_prefer_enabled";

export interface LiveProbeStream {
  sourceId: number;
  sourceName: string;
  url: string;
  isM3u8: boolean;
}

export function isMixedHttpStream(url: string): boolean {
  if (typeof window === "undefined") return false;
  return window.location.protocol === "https:" && url.toLowerCase().startsWith("http://");
}

function readLivePreferEnabled(): boolean {
  if (typeof window === "undefined") return true;
  try {
    const raw = window.localStorage.getItem(LIVE_PREFER_STORAGE_KEY);
    return raw === null ? true : raw === "1";
  } catch {
    return true;
  }
}

function writeLivePreferEnabled(enabled: boolean) {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(LIVE_PREFER_STORAGE_KEY, enabled ? "1" : "0");
  } catch {}
}

export function useLiveProbe() {
  const [preferEnabled, setPreferEnabled] = useState<boolean>(true);
  const [preferReady, setPreferReady] = useState(false);
  const [isProbing, setIsProbing] = useState(false);
  const [probingIndexes, setProbingIndexes] = useState<number[]>([]);
  const [probeByIndex, setProbeByIndex] = useState<Record<number, SourceProbeResult>>({});
  const [bestIndex, setBestIndex] = useState<number | null>(null);

  const runIdRef = useRef(0);
  const abortRef = useRef<AbortController | null>(null);
  const manualLockRef = useRef(false);
  const playingRef = useRef(false);

  useEffect(() => {
    setPreferEnabled(readLivePreferEnabled());
    setPreferReady(true);
  }, []);

  const abortProbe = useCallback(() => {
    runIdRef.current += 1;
    abortRef.current?.abort();
    abortRef.current = null;
    setIsProbing(false);
    setProbingIndexes([]);
  }, []);

  const resetForChannel = useCallback(() => {
    abortProbe();
    manualLockRef.current = false;
    playingRef.current = false;
    setProbeByIndex({});
    setBestIndex(null);
  }, [abortProbe]);

  const markManualLock = useCallback(() => {
    manualLockRef.current = true;
  }, []);

  const markPlaying = useCallback(() => {
    playingRef.current = true;
  }, []);

  const togglePrefer = useCallback((next: boolean) => {
    setPreferEnabled(next);
    writeLivePreferEnabled(next);
  }, []);

  const runProbe = useCallback(
    async (
      streams: LiveProbeStream[],
      options: {
        getCurrentIndex: () => number;
        forceAutoSelect?: boolean;
        onSelectBest?: (nextIndex: number, label: string) => void;
      },
    ) => {
      if (streams.length === 0) return;
      abortProbe();

      const controller = new AbortController();
      abortRef.current = controller;
      const runId = runIdRef.current + 1;
      runIdRef.current = runId;

      setIsProbing(true);
      setProbeByIndex({});
      setProbingIndexes([]);
      setBestIndex(null);

      const targets = streams.map((st, idx) => ({
        sourceId: String(idx),
        url: isMixedHttpStream(st.url) ? "" : st.url,
      }));

      try {
        const results = await probePlaySources(targets, {
          timeoutMs: 3200,
          concurrency: 6,
          signal: controller.signal,
          onStart: (sourceId) => {
            if (runId !== runIdRef.current) return;
            const idx = Number(sourceId);
            setProbingIndexes((prev) => (prev.includes(idx) ? prev : [...prev, idx]));
          },
          onResult: (result) => {
            if (runId !== runIdRef.current) return;
            const idx = Number(result.sourceId);
            setProbingIndexes((prev) => prev.filter((item) => item !== idx));
            setProbeByIndex((prev) => ({ ...prev, [idx]: result }));
          },
        });
        if (runId !== runIdRef.current) return;

        const best = pickBestProbeResult(results);
        if (!best) {
          setBestIndex(null);
          return;
        }
        const nextBestIdx = Number(best.sourceId);
        setBestIndex(nextBestIdx);

        const activeIndex = options.getCurrentIndex();
        const shouldAutoSelect = options.forceAutoSelect || !manualLockRef.current;
        if (!shouldAutoSelect || nextBestIdx === activeIndex) {
          return;
        }
        const currentResult = results[activeIndex];
        const currentOk = currentResult?.status === "ok";
        if (!playingRef.current || !currentOk || best.score > (currentResult?.score ?? -1)) {
          options.onSelectBest?.(nextBestIdx, formatProbeLabel(best));
        }
      } catch {
        // 请求已中止或网络异常时静默收尾
      } finally {
        if (runId === runIdRef.current) {
          setIsProbing(false);
          setProbingIndexes([]);
        }
      }
    },
    [abortProbe],
  );

  useEffect(() => abortProbe, [abortProbe]);

  return {
    preferEnabled,
    preferReady,
    isProbing,
    probingIndexes,
    probeByIndex,
    bestIndex,
    togglePrefer,
    runProbe,
    resetForChannel,
    markManualLock,
    markPlaying,
  };
}
