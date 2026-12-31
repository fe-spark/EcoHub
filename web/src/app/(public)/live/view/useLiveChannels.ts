"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import axios from "axios";
import { ApiGet } from "@/lib/client-api";
import type { LiveChannelItem, LiveChannelsData, LiveGroupItem } from "./types";
import { repairMojibake } from "./liveText";

export const ALL_LIVE_GROUP = "__all__";
// 对齐后端 maxLivePageSize=2000，常规规模单次拉全并在本地瞬时筛选
const LIVE_PAGE_SIZE = 2000;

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
  onSnapshotApplied: (data: LiveChannelsData, append: boolean, isUnfiltered: boolean) => void;
  onError: (msg: string) => void;
}

/** 直播频道列表、分组筛选与防竞态本地缓存 Hook */
export function useLiveChannels({
  onSnapshotApplied,
  onError,
}: UseLiveChannelsOptions) {
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [groups, setGroups] = useState<LiveGroupItem[]>([]);
  const [totalChannels, setTotalChannels] = useState(0);
  const [filteredTotal, setFilteredTotal] = useState(0);
  const [channels, setChannels] = useState<LiveChannelItem[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [activeGroup, setActiveGroup] = useState<string>(ALL_LIVE_GROUP);
  const [keyword, setKeyword] = useState("");
  const [debouncedKeyword, setDebouncedKeyword] = useState("");

  const pageRef = useRef(1);
  const hasMoreRef = useRef(false);
  const loadingRef = useRef(true);
  const activeGroupRef = useRef(activeGroup);
  activeGroupRef.current = activeGroup;
  const debouncedKeywordRef = useRef(debouncedKeyword);
  debouncedKeywordRef.current = debouncedKeyword;
  const requestSeqRef = useRef(0);
  const abortControllerRef = useRef<AbortController | null>(null);
  const allChannelsCacheRef = useRef<LiveChannelItem[] | null>(null);
  const onSnapshotAppliedRef = useRef(onSnapshotApplied);
  onSnapshotAppliedRef.current = onSnapshotApplied;
  const onErrorRef = useRef(onError);
  onErrorRef.current = onError;

  const applyLocalFilter = useCallback((groupFilter: string, keywordFilter: string) => {
    if (!allChannelsCacheRef.current) return false;
    const matched = filterLiveChannelsLocally(
      allChannelsCacheRef.current,
      groupFilter,
      keywordFilter,
    );
    pageRef.current = 1;
    hasMoreRef.current = false;
    loadingRef.current = false;
    setFilteredTotal(matched.length);
    setHasMore(false);
    setChannels(matched);
    setLoading(false);
    setLoadingMore(false);
    return true;
  }, []);

  useEffect(() => {
    const trimmed = keyword.trim();
    if (allChannelsCacheRef.current) {
      setDebouncedKeyword(trimmed);
      return;
    }
    const timer = window.setTimeout(() => {
      setDebouncedKeyword(trimmed);
    }, 220);
    return () => window.clearTimeout(timer);
  }, [keyword]);

  const applyChannelsSnapshot = useCallback(
    (data: LiveChannelsData, targetPage: number, append: boolean, isUnfiltered: boolean) => {
      const nextGroups = (Array.isArray(data.groups) ? data.groups : []).map((g) => ({
        ...g,
        name: repairMojibake(g.name),
      }));
      const nextChannels = (Array.isArray(data.channels) ? data.channels : []).map((ch) => ({
        ...ch,
        name: repairMojibake(ch.name),
        groupName: repairMojibake(ch.groupName),
        tvgName: ch.tvgName ? repairMojibake(ch.tvgName) : ch.tvgName,
      }));
      const nextTotalChannels =
        typeof data.totalChannels === "number" ? data.totalChannels : nextChannels.length;
      const nextTotal =
        typeof data.total === "number" ? data.total : nextChannels.length;
      const nextPage = data.page || targetPage;
      const nextHasMore = Boolean(data.hasMore);

      setGroups(nextGroups);
      setTotalChannels(nextTotalChannels);
      setFilteredTotal(nextTotal);
      setHasMore(nextHasMore);
      pageRef.current = nextPage;
      hasMoreRef.current = nextHasMore;
      setChannels((prev) => {
        if (!append) return nextChannels;
        const seen = new Set(prev.map((item) => item.key));
        return [...prev, ...nextChannels.filter((item) => !seen.has(item.key))];
      });
      onSnapshotAppliedRef.current(data, append, isUnfiltered);
    },
    [],
  );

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

      if (!append && !forceRefresh && applyLocalFilter(groupFilter, normalizedKeyword)) {
        return true;
      }

      const seq = requestSeqRef.current + 1;
      requestSeqRef.current = seq;
      loadingRef.current = true;
      if (append) {
        setLoadingMore(true);
      } else {
        abortControllerRef.current?.abort();
        pageRef.current = 1;
        hasMoreRef.current = false;
        setHasMore(false);
        setLoading(true);
      }
      const controller = new AbortController();
      if (!append) {
        abortControllerRef.current = controller;
      }

      try {
        const resp = await ApiGet<LiveChannelsData>(
          "/live/channels",
          {
            group: normalizedGroup,
            keyword: normalizedKeyword,
            page: targetPage,
            pageSize: LIVE_PAGE_SIZE,
          },
          undefined,
          { signal: controller.signal },
        );
        if (seq !== requestSeqRef.current) return false;
        if (resp.code === 0 && resp.data) {
          if (!append && !normalizedGroup && !normalizedKeyword && !resp.data.hasMore) {
            allChannelsCacheRef.current = (Array.isArray(resp.data.channels)
              ? resp.data.channels
              : []
            ).map((ch) => ({
              ...ch,
              name: repairMojibake(ch.name),
              groupName: repairMojibake(ch.groupName),
              tvgName: ch.tvgName ? repairMojibake(ch.tvgName) : ch.tvgName,
            }));
          }
          applyChannelsSnapshot(resp.data, targetPage, append, !normalizedGroup && !normalizedKeyword);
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
    [applyChannelsSnapshot, applyLocalFilter],
  );

  useEffect(() => {
    void loadChannelsPage(1, false, activeGroup, debouncedKeyword);
  }, [activeGroup, debouncedKeyword, loadChannelsPage]);

  useEffect(() => {
    return () => {
      abortControllerRef.current?.abort();
    };
  }, []);

  const selectGroup = useCallback((group: string) => {
    if (group === activeGroupRef.current) return;
    setActiveGroup(group);
  }, []);

  const handleLoadMore = useCallback(() => {
    if (!hasMoreRef.current || loadingRef.current) return;
    void loadChannelsPage(pageRef.current + 1, true, activeGroupRef.current, debouncedKeywordRef.current);
  }, [loadChannelsPage]);

  const handleRefresh = useCallback(() => {
    allChannelsCacheRef.current = null;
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
    setKeyword,
    selectGroup,
    handleLoadMore,
    handleRefresh,
  };
}
