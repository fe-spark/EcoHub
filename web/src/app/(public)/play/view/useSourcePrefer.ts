"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { useAppMessage } from "@/lib/useAppMessage";
import { buildPlayPath } from "@/lib/playNavigation";
import { readPreferEnabled, writePreferEnabled } from "@/lib/playPreferSettings";
import {
  pickBestProbeResult,
  probePlaySources,
  type SourceProbeResult,
} from "@/lib/playSourceProbe";

interface UseSourcePreferOptions {
  filmId: string;
  currentFilm: any;
  playingSourceId: string;
  currentEpisodeIndex: number;
  playInitialTime: number;
  onApplyPlayback: (
    nextSourceId: string,
    episodeIndex: number,
    episodeItem: any,
    nextInitialTime?: number,
  ) => void;
}

/** 管理播放页多源测速优选状态与中止控制 */
export function useSourcePrefer({
  filmId,
  currentFilm,
  playingSourceId,
  currentEpisodeIndex,
  playInitialTime,
  onApplyPlayback,
}: UseSourcePreferOptions) {
  const router = useRouter();
  const { message } = useAppMessage();

  const [preferEnabled, setPreferEnabled] = useState(false);
  const [preferBootstrapped, setPreferBootstrapped] = useState(false);
  const [isProbing, setIsProbing] = useState(false);
  const [probeReady, setProbeReady] = useState(false);
  const [probeBySourceId, setProbeBySourceId] = useState<Record<string, SourceProbeResult>>({});
  const [probingSourceIds, setProbingSourceIds] = useState<string[]>([]);
  const [preferredSourceId, setPreferredSourceId] = useState("");

  const manualSourceLockRef = useRef(false);
  const preferRunIdRef = useRef(0);
  const preferAbortRef = useRef<AbortController | null>(null);
  const playingSourceIdRef = useRef(playingSourceId);
  const currentIndexRef = useRef(currentEpisodeIndex);
  const playInitialTimeRef = useRef(playInitialTime);

  useEffect(() => {
    playingSourceIdRef.current = playingSourceId;
  }, [playingSourceId]);

  useEffect(() => {
    currentIndexRef.current = currentEpisodeIndex;
  }, [currentEpisodeIndex]);

  useEffect(() => {
    playInitialTimeRef.current = playInitialTime;
  }, [playInitialTime]);

  const collectProbeTargets = useCallback(
    (episodeIndex: number) => {
      const sources = Array.isArray(currentFilm?.list) ? currentFilm.list : [];
      return sources
        .map((source: any) => {
          const link = source?.linkList?.[episodeIndex]?.link;
          if (!link) return null;
          return {
            sourceId: String(source.id),
            url: String(link),
            sourceName: String(source.name || source.id),
            episodeItem: source.linkList[episodeIndex],
          };
        })
        .filter(Boolean) as Array<{
        sourceId: string;
        url: string;
        sourceName: string;
        episodeItem: any;
      }>;
    },
    [currentFilm],
  );

  const runSourcePrefer = useCallback(
    async (options?: { force?: boolean; episodeIndex?: number }) => {
      const force = Boolean(options?.force);
      const episodeIndex =
        typeof options?.episodeIndex === "number"
          ? options.episodeIndex
          : currentIndexRef.current;

      if (!force && manualSourceLockRef.current) {
        setProbeReady(true);
        setIsProbing(false);
        return;
      }

      const targets = collectProbeTargets(episodeIndex);
      if (targets.length <= 1) {
        setProbeBySourceId({});
        setPreferredSourceId(targets[0]?.sourceId || "");
        setProbeReady(true);
        setIsProbing(false);
        return;
      }

      preferAbortRef.current?.abort();
      const controller = new AbortController();
      preferAbortRef.current = controller;
      const runId = preferRunIdRef.current + 1;
      preferRunIdRef.current = runId;

      setIsProbing(true);
      setProbeBySourceId({});
      setProbingSourceIds([]);

      try {
        const results = await probePlaySources(
          targets.map((item) => ({ sourceId: item.sourceId, url: item.url })),
          {
            signal: controller.signal,
            onStart: (sourceId) => {
              if (runId !== preferRunIdRef.current) return;
              setProbingSourceIds((prev) => (prev.includes(sourceId) ? prev : [...prev, sourceId]));
            },
            onResult: (result) => {
              if (runId !== preferRunIdRef.current) return;
              setProbingSourceIds((prev) => prev.filter((id) => id !== result.sourceId));
              setProbeBySourceId((prev) => ({ ...prev, [result.sourceId]: result }));
            },
          },
        );
        if (runId !== preferRunIdRef.current) return;

        const nextMap: Record<string, SourceProbeResult> = {};
        results.forEach((item) => {
          nextMap[item.sourceId] = item;
        });
        setProbeBySourceId(nextMap);

        const best = pickBestProbeResult(results);
        setPreferredSourceId(best?.sourceId || "");

        if (best && best.sourceId !== playingSourceIdRef.current) {
          const matched = targets.find((item) => item.sourceId === best.sourceId);
          if (matched) {
            onApplyPlayback(
              matched.sourceId,
              episodeIndex,
              matched.episodeItem,
              playInitialTimeRef.current,
            );
            router.replace(buildPlayPath(String(filmId), matched.sourceId, episodeIndex), {
              scroll: false,
            });
            message.success(`已优选：${matched.sourceName}`);
          }
        }
      } catch (error) {
        if ((error as DOMException)?.name === "AbortError") {
          return;
        }
        console.warn("Source prefer failed:", error);
      } finally {
        if (runId === preferRunIdRef.current) {
          setIsProbing(false);
          setProbeReady(true);
          setProbingSourceIds([]);
        }
      }
    },
    [collectProbeTargets, filmId, message, onApplyPlayback, router],
  );

  useEffect(() => {
    const enabled = readPreferEnabled();
    setPreferEnabled(enabled);
    setPreferBootstrapped(true);
    manualSourceLockRef.current = false;

    if (!enabled) {
      setProbeReady(true);
      setIsProbing(false);
      setPreferredSourceId("");
      setProbeBySourceId({});
      setProbingSourceIds([]);
      return;
    }

    void runSourcePrefer({ force: true });

    return () => {
      preferAbortRef.current?.abort();
    };
    // 仅在切换影片时自动测速
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [filmId]);

  const togglePrefer = useCallback(() => {
    const next = !preferEnabled;
    writePreferEnabled(next);
    setPreferEnabled(next);
    if (!next) {
      preferAbortRef.current?.abort();
      setIsProbing(false);
      setProbeReady(true);
      setPreferredSourceId("");
      setProbeBySourceId({});
      setProbingSourceIds([]);
      return;
    }
    manualSourceLockRef.current = false;
    void runSourcePrefer({ force: true });
  }, [preferEnabled, runSourcePrefer]);

  const retestPrefer = useCallback(() => {
    if (!preferEnabled || isProbing) return;
    manualSourceLockRef.current = false;
    void runSourcePrefer({ force: true });
  }, [preferEnabled, isProbing, runSourcePrefer]);

  const skipPrefer = useCallback(() => {
    manualSourceLockRef.current = true;
    preferAbortRef.current?.abort();
    setIsProbing(false);
    setProbeReady(true);
    setProbingSourceIds([]);
  }, []);

  const lockManualSource = useCallback(() => {
    manualSourceLockRef.current = true;
    preferAbortRef.current?.abort();
    setIsProbing(false);
    setProbeReady(true);
  }, []);

  return {
    preferEnabled,
    preferBootstrapped,
    isProbing,
    probeReady,
    probeBySourceId,
    probingSourceIds,
    preferredSourceId,
    holdPlayerForPrefer: preferEnabled && (!probeReady || isProbing),
    togglePrefer,
    retestPrefer,
    skipPrefer,
    lockManualSource,
  };
}
