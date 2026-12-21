"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import axios from "axios";
import { ApiGet } from "@/lib/client-api";
import type { LiveChannelItem, LiveChannelsData, LiveGroupItem } from "./types";

export const ALL_LIVE_GROUP = "__all__";
// 对齐后端 maxLivePageSize=200，中小规模频道可单次拉全并在本地瞬时过滤
const LIVE_PAGE_SIZE = 200;
const MAX_QUERY_CACHE = 20;

function filterLiveChannelsLocally(
  allChannels: LiveChannelItem[],
  groupFilter: string,
  keywordFilter: string,
): LiveChannelItem[] {
  const grp = groupFilter === ALL_LIVE_GROUP ? "" : groupFilter.trim();
  const kw = keywordFilter.trim().toLowerCase();
  if (!grp && !kw) return allChannels;
  return allChannels.filter((ch) => {
    if (grp && ch.groupName !== grp) return false;
    if (
      kw &&
      !ch.name.toLowerCase().includes(kw) &&
      !ch.groupName.toLowerCase().includes(kw)
    ) {
      return false;
    }
    return true;
  });
}

interface UseLiveChannelsOptions {
  getActiveChannel: () => LiveChannelItem | null;
  onSnapshotApplied: (data: LiveChannelsData, append: boolean) => void;
  onError: (msg: string) => void;
}

/** 直播频道列表、分组筛选、防竞态分页缓存与聚焦补拉 Hook */
export function useLiveChannels({
  getActiveChannel,
  onSnapshotApplied,
  onError,
}: UseLiveChannelsOptions) {
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [groups, setGroups] = useState<LiveGroupItem[]>([]);
  const [totalChannels, setTotalChannels] = useState(0);
  const [filteredTotal, setFilteredTotal] = useState(0);
  const [channels, setChannels] = useState<LiveChannelItem[]>([]);
  const [page, setPage] = useState(1);
  const [hasMore, setHasMore] = useState(false);
  const [activeGroup, setActiveGroup] = useState<string>(ALL_LIVE_GROUP);
  const [keyword, setKeyword] = useState("");
  const [debouncedKeyword, setDebouncedKeyword] = useState("");
  const [channelFocusToken, setChannelFocusToken] = useState(0);

  const channelsRef = useRef<LiveChannelItem[]>([]);
  const pageRef = useRef(1);
  const hasMoreRef = useRef(false);
  const loadingRef = useRef(true);
  const activeGroupRef = useRef(activeGroup);
  activeGroupRef.current = activeGroup;
  const debouncedKeywordRef = useRef(debouncedKeyword);
  debouncedKeywordRef.current = debouncedKeyword;
  const pendingFocusGroupRef = useRef<string | null>(null);
  const requestSeqRef = useRef(0);
  const abortControllerRef = useRef<AbortController | null>(null);
  const allChannelsCacheRef = useRef<LiveChannelItem[] | null>(null);
  const queryCacheRef = useRef<Map<string, LiveChannelsData>>(new Map());
  const getActiveChannelRef = useRef(getActiveChannel);
  getActiveChannelRef.current = getActiveChannel;
  const onSnapshotAppliedRef = useRef(onSnapshotApplied);
  onSnapshotAppliedRef.current = onSnapshotApplied;
  const onErrorRef = useRef(onError);
  onErrorRef.current = onError;

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedKeyword(keyword.trim());
    }, 220);
    return () => window.clearTimeout(timer);
  }, [keyword]);

  const saveQueryCache = useCallback((key: string, data: LiveChannelsData) => {
    const cache = queryCacheRef.current;
    if (!cache.has(key) && cache.size >= MAX_QUERY_CACHE) {
      const oldest = cache.keys().next();
      if (!oldest.done) cache.delete(oldest.value);
    }
    cache.set(key, data);
  }, []);

  const applyChannelsSnapshot = useCallback(
    (data: LiveChannelsData, targetPage: number, append: boolean) => {
      const nextGroups = Array.isArray(data.groups) ? data.groups : [];
      const nextChannels = Array.isArray(data.channels) ? data.channels : [];
      const nextTotalChannels =
        typeof data.totalChannels === "number" ? data.totalChannels : nextChannels.length;
      const nextTotal =
        typeof data.total === "number" ? data.total : nextChannels.length;
      const nextPage = data.page || targetPage;
      const nextHasMore = Boolean(data.hasMore);

      setGroups(nextGroups);
      setTotalChannels(nextTotalChannels);
      setFilteredTotal(nextTotal);
      setPage(nextPage);
      setHasMore(nextHasMore);
      pageRef.current = nextPage;
      hasMoreRef.current = nextHasMore;
      setChannels((prev) => {
        const next = append
          ? (() => {
              const seen = new Set(prev.map((item) => item.key));
              return [...prev, ...nextChannels.filter((item) => !seen.has(item.key))];
            })()
          : nextChannels;
        channelsRef.current = next;
        return next;
      });
      onSnapshotAppliedRef.current(data, append);
    },
    [],
  );

  /** 加载指定分页；仅在成功且未被新请求覆盖时返回 true */
  const loadChannelsPage = useCallback(
    async (
      targetPage: number,
      append: boolean,
      groupFilter: string,
      keywordFilter: string,
      forceRefresh = false,
    ): Promise<boolean> => {
      const normalizedGroup = groupFilter === ALL_LIVE_GROUP ? "" : groupFilter.trim();
      const normalizedKeyword = keywordFilter.trim();
      const cacheKey = `${normalizedGroup}::${normalizedKeyword}`;

      if (!append && !forceRefresh) {
        if (allChannelsCacheRef.current) {
          const matched = filterLiveChannelsLocally(
            allChannelsCacheRef.current,
            groupFilter,
            normalizedKeyword,
          );
          channelsRef.current = matched;
          pageRef.current = 1;
          hasMoreRef.current = false;
          loadingRef.current = false;
          setFilteredTotal(matched.length);
          setPage(1);
          setHasMore(false);
          setChannels(matched);
          setLoading(false);
          setLoadingMore(false);
          return true;
        }
        const cached = queryCacheRef.current.get(cacheKey);
        if (cached) {
          applyChannelsSnapshot(cached, 1, false);
          loadingRef.current = false;
          setLoading(false);
          setLoadingMore(false);
          return true;
        }
      }

      const seq = requestSeqRef.current + 1;
      requestSeqRef.current = seq;
      loadingRef.current = true;
      if (append) {
        setLoadingMore(true);
      } else {
        abortControllerRef.current?.abort();
        channelsRef.current = [];
        pageRef.current = 1;
        hasMoreRef.current = false;
        setChannels([]);
        setHasMore(false);
        setLoading(true);
      }
      const controller = new AbortController();
      if (!append) {
        abortControllerRef.current = controller;
      }

      try {
        const httpsOnly =
          typeof window !== "undefined" && window.location.protocol === "https:" ? "1" : "0";
        const resp = await ApiGet<LiveChannelsData>(
          "/live/channels",
          {
            group: normalizedGroup,
            keyword: normalizedKeyword,
            page: targetPage,
            pageSize: LIVE_PAGE_SIZE,
            httpsOnly,
          },
          undefined,
          { signal: controller.signal },
        );
        if (seq !== requestSeqRef.current) return false;
        if (resp.code === 0 && resp.data) {
          if (!append) {
            if (!normalizedGroup && !normalizedKeyword && !resp.data.hasMore) {
              allChannelsCacheRef.current = Array.isArray(resp.data.channels)
                ? resp.data.channels
                : [];
            } else {
              saveQueryCache(cacheKey, resp.data);
            }
          }
          applyChannelsSnapshot(resp.data, targetPage, append);
          return true;
        }
        onErrorRef.current(resp.msg || "加载失败");
        return false;
      } catch (error) {
        if (axios.isCancel(error) || controller.signal.aborted) {
          return false;
        }
        if (seq === requestSeqRef.current) {
          onErrorRef.current("加载失败");
        }
        return false;
      } finally {
        if (seq === requestSeqRef.current) {
          loadingRef.current = false;
          setLoading(false);
          setLoadingMore(false);
        }
      }
    },
    [applyChannelsSnapshot, saveQueryCache],
  );

  const ensurePlayingChannelLoaded = useCallback(
    async (group: string, kw: string) => {
      const playing = getActiveChannelRef.current();
      if (!playing) return;
      if (group !== ALL_LIVE_GROUP && (playing.groupName || "") !== group) return;
      let guard = 0;
      while (guard < 40) {
        if (activeGroupRef.current !== group || debouncedKeywordRef.current !== kw) return;
        const present = channelsRef.current.some((item) => item.key === playing.key);
        if (present || !hasMoreRef.current) break;
        guard += 1;
        const ok = await loadChannelsPage(pageRef.current + 1, true, group, kw);
        if (!ok) break;
      }
      if (activeGroupRef.current === group && debouncedKeywordRef.current === kw) {
        setChannelFocusToken((n) => n + 1);
      }
    },
    [loadChannelsPage],
  );

  useEffect(() => {
    const group = activeGroup;
    const kw = debouncedKeyword;
    void (async () => {
      const ok = await loadChannelsPage(1, false, group, kw);
      if (ok && pendingFocusGroupRef.current === group) {
        pendingFocusGroupRef.current = null;
        await ensurePlayingChannelLoaded(group, kw);
      }
    })();
  }, [activeGroup, debouncedKeyword, ensurePlayingChannelLoaded, loadChannelsPage]);

  useEffect(() => {
    return () => {
      abortControllerRef.current?.abort();
    };
  }, []);

  const selectGroup = useCallback(
    (group: string) => {
      const playing = getActiveChannelRef.current();
      const matchesPlaying =
        playing !== null && (group === ALL_LIVE_GROUP || (playing.groupName || "") === group);
      pendingFocusGroupRef.current = matchesPlaying ? group : null;
      if (group === activeGroupRef.current) {
        if (matchesPlaying) {
          void ensurePlayingChannelLoaded(group, debouncedKeywordRef.current);
        }
        return;
      }
      setActiveGroup(group);
    },
    [ensurePlayingChannelLoaded],
  );

  const handleLoadMore = useCallback(() => {
    if (!hasMoreRef.current || loadingRef.current) return;
    void loadChannelsPage(pageRef.current + 1, true, activeGroupRef.current, debouncedKeywordRef.current);
  }, [loadChannelsPage]);

  const handleRefresh = useCallback(() => {
    allChannelsCacheRef.current = null;
    queryCacheRef.current.clear();
    void loadChannelsPage(1, false, activeGroupRef.current, debouncedKeywordRef.current, true);
  }, [loadChannelsPage]);

  return {
    loading,
    loadingMore,
    groups,
    totalChannels,
    filteredTotal,
    channels,
    hasMore,
    activeGroup,
    keyword,
    channelFocusToken,
    setKeyword,
    selectGroup,
    handleLoadMore,
    handleRefresh,
  };
}
