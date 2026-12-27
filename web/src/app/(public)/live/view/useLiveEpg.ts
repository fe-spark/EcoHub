"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { ApiGet } from "@/lib/client-api";
import type { LiveChannelItem, LiveEpgChannelData, LiveEpgNow, LiveEpgProgram } from "./types";

const EPG_NOW_REFRESH_MS = 60_000;
const EPG_NOW_BATCH_SIZE = 50;
const EMPTY_PROGRAMS: LiveEpgProgram[] = [];

export function useLiveEpg(channels: LiveChannelItem[], activeChannelKey: string, refreshToken = 0) {
  const [epgNowMap, setEpgNowMap] = useState<Record<string, LiveEpgNow>>({});
  const [programsState, setProgramsState] = useState<{ key: string; list: LiveEpgProgram[] }>({
    key: "",
    list: EMPTY_PROGRAMS,
  });
  const [epgLoading, setEpgLoading] = useState(false);
  const requestedKeysRef = useRef<Set<string>>(new Set());
  const channelKeysRef = useRef<string[]>([]);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const loadEpgNow = useCallback(async (keys: string[], force = false) => {
    const unique = Array.from(new Set(keys.filter(Boolean)));
    if (unique.length === 0) return;
    const target = force
      ? unique
      : unique.filter((k) => !requestedKeysRef.current.has(k));
    if (target.length === 0) return;
    for (const k of target) {
      requestedKeysRef.current.add(k);
    }
    for (let i = 0; i < target.length; i += EPG_NOW_BATCH_SIZE) {
      if (!mountedRef.current) return;
      const chunk = target.slice(i, i + EPG_NOW_BATCH_SIZE);
      try {
        const resp = await ApiGet<Record<string, LiveEpgNow>>("/live/epg/now", {
          keys: chunk.join(","),
        });
        if (!mountedRef.current) return;
        if (resp.code === 0 && resp.data) {
          const fetched = resp.data;
          setEpgNowMap((prev) => {
            const next = { ...prev };
            for (const k of chunk) {
              if (fetched[k]) {
                next[k] = fetched[k];
              } else if (force) {
                delete next[k];
              }
            }
            return next;
          });
        }
      } catch {
        if (!force) {
          for (const k of chunk) {
            requestedKeysRef.current.delete(k);
          }
        }
      }
    }
  }, []);

  useEffect(() => {
    const keys = channels.map((ch) => ch.key).filter(Boolean);
    channelKeysRef.current = keys;
    if (keys.length === 0) return;
    void loadEpgNow(keys, false);
  }, [channels, loadEpgNow]);

  useEffect(() => {
    if (refreshToken <= 0) return;
    requestedKeysRef.current.clear();
    if (channelKeysRef.current.length > 0) {
      void loadEpgNow(channelKeysRef.current, true);
    }
  }, [refreshToken, loadEpgNow]);

  useEffect(() => {
    const timer = window.setInterval(() => {
      if (typeof document !== "undefined" && document.visibilityState === "hidden") {
        return;
      }
      if (channelKeysRef.current.length > 0) {
        void loadEpgNow(channelKeysRef.current, true);
      }
    }, EPG_NOW_REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [loadEpgNow]);

  useEffect(() => {
    if (!activeChannelKey) {
      setProgramsState({ key: "", list: EMPTY_PROGRAMS });
      return;
    }
    let cancelled = false;
    setEpgLoading(true);
    void (async () => {
      try {
        const resp = await ApiGet<LiveEpgChannelData>("/live/epg", {
          key: activeChannelKey,
        });
        if (!cancelled && resp.code === 0 && resp.data) {
          setProgramsState({
            key: activeChannelKey,
            list: Array.isArray(resp.data.programs) ? resp.data.programs : EMPTY_PROGRAMS,
          });
        } else if (!cancelled) {
          setProgramsState({ key: activeChannelKey, list: EMPTY_PROGRAMS });
        }
      } catch {
        if (!cancelled) {
          setProgramsState({ key: activeChannelKey, list: EMPTY_PROGRAMS });
        }
      } finally {
        if (!cancelled) {
          setEpgLoading(false);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [activeChannelKey, refreshToken]);

  const programs = programsState.key === activeChannelKey ? programsState.list : EMPTY_PROGRAMS;
  const effectiveEpgLoading =
    Boolean(activeChannelKey) && (epgLoading || programsState.key !== activeChannelKey);

  return {
    epgNowMap,
    activeEpgNow: activeChannelKey ? epgNowMap[activeChannelKey] : undefined,
    programs,
    epgLoading: effectiveEpgLoading,
  };
}
