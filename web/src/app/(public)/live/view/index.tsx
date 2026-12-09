"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import axios from "axios";
import { Empty, Spin, Tag } from "antd";
import { ReloadOutlined, VideoCameraOutlined } from "@ant-design/icons";
import VideoPlayer from "@/components/public/VideoPlayer";
import { ApiGet } from "@/lib/client-api";
import { trackPageView } from "@/lib/track-page-view";
import { useAppMessage } from "@/lib/useAppMessage";
import LiveChannelGrid from "./LiveChannelGrid";
import LiveControlPanel from "./LiveControlPanel";
import { pickNextFallbackStreamIndex } from "./liveStreamSwitch";
import type { LiveChannelItem, LiveChannelsData, LiveGroupItem } from "./types";
import { isMixedHttpStream, useLiveProbe, type LiveProbeStream } from "./useLiveProbe";
import styles from "./index.module.less";

const ALL_GROUP = "__all__";
// 对齐后端 maxLivePageSize=200，中小规模频道可单次拉全并在本地瞬时过滤
const LIVE_PAGE_SIZE = 200;

function filterLiveChannelsLocally(
  allChannels: LiveChannelItem[],
  groupFilter: string,
  keywordFilter: string,
): LiveChannelItem[] {
  const grp = groupFilter === ALL_GROUP ? "" : groupFilter.trim();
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

function pickInitialStreamIndex(streams: LiveProbeStream[]): number {
  if (streams.length === 0) return 0;
  const compatIdx = streams.findIndex((s) => !isMixedHttpStream(s.url));
  return compatIdx >= 0 ? compatIdx : 0;
}

export default function LivePageView() {
  const { message } = useAppMessage();
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [groups, setGroups] = useState<LiveGroupItem[]>([]);
  const [totalChannels, setTotalChannels] = useState(0);
  const [filteredTotal, setFilteredTotal] = useState(0);
  const [channels, setChannels] = useState<LiveChannelItem[]>([]);
  const [page, setPage] = useState(1);
  const [hasMore, setHasMore] = useState(false);
  const [activeGroup, setActiveGroup] = useState<string>(ALL_GROUP);
  const [keyword, setKeyword] = useState("");
  const [debouncedKeyword, setDebouncedKeyword] = useState("");
  const [activeChannel, setActiveChannel] = useState<LiveChannelItem | null>(null);
  const [streamIndex, setStreamIndex] = useState<number>(0);
  const [playSeq, setPlaySeq] = useState<number>(0);

  const streamIndexRef = useRef(streamIndex);
  streamIndexRef.current = streamIndex;
  const activeChannelRef = useRef(activeChannel);
  activeChannelRef.current = activeChannel;
  const failedStreamsRef = useRef<Set<number>>(new Set());
  const requestSeqRef = useRef(0);
  const abortControllerRef = useRef<AbortController | null>(null);
  const allChannelsCacheRef = useRef<LiveChannelItem[] | null>(null);
  const queryCacheRef = useRef<Map<string, LiveChannelsData>>(new Map());
  const lastTrackedChannelKeyRef = useRef("");

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedKeyword(keyword.trim());
    }, 220);
    return () => window.clearTimeout(timer);
  }, [keyword]);

  const {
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
  } = useLiveProbe();

  const startChannelProbe = useCallback(
    (streams: LiveProbeStream[], forceAutoSelect = false) => {
      if (!streams.some((s) => !isMixedHttpStream(s.url))) return;
      void runProbe(streams, {
        getCurrentIndex: () => streamIndexRef.current,
        forceAutoSelect,
        onSelectBest: (nextIdx, label) => {
          if (failedStreamsRef.current.has(nextIdx)) return;
          setStreamIndex(nextIdx);
          setPlaySeq((n) => n + 1);
          message.success(label ? `已切换至线路 ${nextIdx + 1}（${label}）` : `已切换至线路 ${nextIdx + 1}`);
        },
      });
    },
    [message, runProbe],
  );

  const applyChannelsSnapshot = useCallback(
    (data: LiveChannelsData, targetPage: number, append: boolean) => {
      const nextGroups = Array.isArray(data.groups) ? data.groups : [];
      const nextChannels = Array.isArray(data.channels) ? data.channels : [];
      const nextTotalChannels =
        typeof data.totalChannels === "number" ? data.totalChannels : nextChannels.length;
      const nextTotal =
        typeof data.total === "number" ? data.total : nextChannels.length;

      setGroups(nextGroups);
      setTotalChannels(nextTotalChannels);
      setFilteredTotal(nextTotal);
      setPage(data.page || targetPage);
      setHasMore(Boolean(data.hasMore));
      setChannels((prev) => {
        if (!append) return nextChannels;
        const seen = new Set(prev.map((item) => item.key));
        return [...prev, ...nextChannels.filter((item) => !seen.has(item.key))];
      });

      if (!append) {
        const current = activeChannelRef.current;
        const matchedCurrent = current
          ? nextChannels.find((c) => c.key === current.key)
          : null;
        if (matchedCurrent) {
          setActiveChannel(matchedCurrent);
        } else if (!current && nextChannels[0]) {
          const first = nextChannels[0];
          failedStreamsRef.current.clear();
          setActiveChannel(first);
          setStreamIndex(pickInitialStreamIndex(first.streams));
        } else if (nextTotalChannels === 0) {
          setActiveChannel(null);
        }
      }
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
    ) => {
      const normalizedGroup = groupFilter === ALL_GROUP ? "" : groupFilter.trim();
      const normalizedKeyword = keywordFilter.trim();
      const cacheKey = `${normalizedGroup}::${normalizedKeyword}`;

      if (!append && !forceRefresh) {
        // 已有全量频道快照时，切分组与关键词搜索直接在本地 0ms 过滤
        if (allChannelsCacheRef.current) {
          const matched = filterLiveChannelsLocally(
            allChannelsCacheRef.current,
            groupFilter,
            normalizedKeyword,
          );
          setFilteredTotal(matched.length);
          setPage(1);
          setHasMore(false);
          setChannels(matched);
          setLoading(false);
          setLoadingMore(false);
          return;
        }
        const cached = queryCacheRef.current.get(cacheKey);
        if (cached) {
          applyChannelsSnapshot(cached, 1, false);
          setLoading(false);
          setLoadingMore(false);
          return;
        }
      }

      const seq = requestSeqRef.current + 1;
      requestSeqRef.current = seq;
      if (append) {
        setLoadingMore(true);
      } else {
        abortControllerRef.current?.abort();
        // 非追加加载立即清空旧列表，避免等待期间继续停留在上一个分组内容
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
        if (seq !== requestSeqRef.current) return;
        if (resp.code === 0 && resp.data) {
          if (!append) {
            if (!normalizedGroup && !normalizedKeyword && !resp.data.hasMore) {
              allChannelsCacheRef.current = Array.isArray(resp.data.channels)
                ? resp.data.channels
                : [];
            } else {
              queryCacheRef.current.set(cacheKey, resp.data);
            }
          }
          applyChannelsSnapshot(resp.data, targetPage, append);
        } else {
          message.error(resp.msg || "加载失败");
        }
      } catch (error) {
        if (axios.isCancel(error) || controller.signal.aborted) {
          return;
        }
        if (seq === requestSeqRef.current) {
          message.error("加载失败");
        }
      } finally {
        if (seq === requestSeqRef.current) {
          setLoading(false);
          setLoadingMore(false);
        }
      }
    },
    [applyChannelsSnapshot, message],
  );

  useEffect(() => {
    void loadChannelsPage(1, false, activeGroup, debouncedKeyword);
  }, [activeGroup, debouncedKeyword, loadChannelsPage]);

  useEffect(() => {
    return () => {
      abortControllerRef.current?.abort();
    };
  }, []);

  const activeChannelKey = activeChannel?.key ?? "";

  useEffect(() => {
    const ch = activeChannelRef.current;
    if (!preferReady || !ch) return;
    failedStreamsRef.current.clear();
    resetForChannel();
    if (preferEnabled && ch.streams.length > 0) {
      startChannelProbe(ch.streams, false);
    }
  }, [activeChannelKey, preferEnabled, preferReady, resetForChannel, startChannelProbe]);

  const currentStream = useMemo(() => {
    if (!activeChannel || activeChannel.streams.length === 0) return null;
    return activeChannel.streams[streamIndex] ?? activeChannel.streams[0];
  }, [activeChannel, streamIndex]);

  const selectChannel = useCallback((ch: LiveChannelItem, scrollToTop = false) => {
    if (ch.key !== activeChannelRef.current?.key) {
      failedStreamsRef.current.clear();
      setActiveChannel(ch);
      setStreamIndex(pickInitialStreamIndex(ch.streams));
      setPlaySeq((n) => n + 1);
    }
    if (scrollToTop && typeof window !== "undefined" && window.scrollY > 120) {
      window.scrollTo({ top: 0, behavior: "smooth" });
    }
  }, []);

  const activeListIndex = useMemo(
    () => channels.findIndex((item) => item.key === activeChannelKey),
    [channels, activeChannelKey],
  );
  const canPrevChannel = activeListIndex > 0;
  const canNextChannel =
    channels.length > 0 && (activeListIndex === -1 || activeListIndex < channels.length - 1);

  const handlePrevChannel = useCallback(() => {
    if (activeListIndex > 0) {
      selectChannel(channels[activeListIndex - 1]);
    }
  }, [activeListIndex, channels, selectChannel]);

  const handleNextChannel = useCallback(() => {
    if (channels.length === 0) return;
    if (activeListIndex === -1) {
      selectChannel(channels[0]);
    } else if (activeListIndex < channels.length - 1) {
      selectChannel(channels[activeListIndex + 1]);
    }
  }, [activeListIndex, channels, selectChannel]);

  const handleSelectStream = (idx: number) => {
    failedStreamsRef.current.delete(idx);
    markManualLock();
    setStreamIndex(idx);
    setPlaySeq((n) => n + 1);
  };

  const handleManualProbe = () => {
    if (!activeChannel) return;
    failedStreamsRef.current.clear();
    startChannelProbe(activeChannel.streams, preferEnabled);
  };

  const handleTogglePrefer = (next: boolean) => {
    togglePrefer(next);
    if (next && activeChannel && activeChannel.streams.length > 0) {
      startChannelProbe(activeChannel.streams, true);
    }
  };

  const handleReconnect = () => {
    failedStreamsRef.current.delete(streamIndexRef.current);
    setPlaySeq((n) => n + 1);
  };

  const handleStreamError = useCallback(() => {
    if (!activeChannel || activeChannel.streams.length <= 1) return;

    const currentIdx = streamIndexRef.current;
    failedStreamsRef.current.add(currentIdx);

    const nextIdx = pickNextFallbackStreamIndex({
      streams: activeChannel.streams,
      currentIndex: currentIdx,
      bestIndex,
      probeByIndex,
      failedIndexes: failedStreamsRef.current,
      isBlockedUrl: isMixedHttpStream,
    });
    if (nextIdx !== null) {
      setStreamIndex(nextIdx);
      setPlaySeq((n) => n + 1);
      message.info(`已切换至线路 ${nextIdx + 1}`);
      return;
    }

    message.warning("暂无可用线路");
  }, [activeChannel, bestIndex, message, probeByIndex]);

  const handlePlayStart = useCallback(() => {
    markPlaying();
    const ch = activeChannelRef.current;
    if (!ch || lastTrackedChannelKeyRef.current === ch.key) {
      return;
    }
    lastTrackedChannelKeyRef.current = ch.key;
    trackPageView({
      action: "live",
      resource: ch.name,
      resource_title: ch.name,
      resource_poster: ch.logo || "",
      resource_cat: ch.groupName || "",
      path: "/live",
      page: "/live",
      page_title: ch.name,
    });
  }, [markPlaying]);

  const handleLoadMore = useCallback(() => {
    if (!hasMore || loading || loadingMore) return;
    void loadChannelsPage(page + 1, true, activeGroup, debouncedKeyword);
  }, [activeGroup, debouncedKeyword, hasMore, loadChannelsPage, loading, loadingMore, page]);

  const handleRefresh = useCallback(() => {
    allChannelsCacheRef.current = null;
    queryCacheRef.current.clear();
    void loadChannelsPage(1, false, activeGroup, debouncedKeyword, true);
  }, [activeGroup, debouncedKeyword, loadChannelsPage]);

  const mixedBlocked = currentStream ? isMixedHttpStream(currentStream.url) : false;

  return (
    <div className={styles.container}>
      <div className={styles.topBar}>
        <div className={styles.titleRow}>
          <span className={styles.titleIcon}>
            <VideoCameraOutlined />
          </span>
          <h1 className={styles.title}>电视直播</h1>
          <Tag className={styles.countTag}>{totalChannels} 个频道</Tag>
        </div>
      </div>

      {loading && totalChannels === 0 ? (
        <div className={styles.emptyBox}>
          <Spin size="large" />
          <span className={styles.loadingHint}>正在加载直播频道...</span>
        </div>
      ) : totalChannels === 0 ? (
        <div className={styles.emptyBox}>
          <Empty description="暂无可用直播频道" />
          <button
            type="button"
            className={styles.refreshBtn}
            onClick={handleRefresh}
            disabled={loading}
          >
            <ReloadOutlined spin={loading} />
            <span>刷新</span>
          </button>
        </div>
      ) : (
        <>
          <div className={styles.stage}>
            <div className={styles.playerBox}>
              {currentStream && !mixedBlocked ? (
                <VideoPlayer
                  key={`${activeChannel?.key}-${streamIndex}-${playSeq}-${currentStream.url}`}
                  src={currentStream.url}
                  streamType={currentStream.isM3u8 ? "m3u8" : "auto"}
                  isLive
                  autoplay
                  onPlayStart={handlePlayStart}
                  onError={handleStreamError}
                />
              ) : (
                <div className={styles.playerFallback}>
                  <VideoCameraOutlined className={styles.fallbackIcon} />
                  <span>{mixedBlocked ? "HTTP 协议流不支持" : "未选择频道"}</span>
                </div>
              )}
            </div>

            <LiveControlPanel
              activeChannel={activeChannel}
              currentStream={currentStream}
              streamIndex={streamIndex}
              preferEnabled={preferEnabled}
              isProbing={isProbing}
              probingIndexes={probingIndexes}
              probeByIndex={probeByIndex}
              bestIndex={bestIndex}
              canPrevChannel={canPrevChannel}
              canNextChannel={canNextChannel}
              onPrevChannel={handlePrevChannel}
              onNextChannel={handleNextChannel}
              onSelectStream={handleSelectStream}
              onTogglePrefer={handleTogglePrefer}
              onManualProbe={handleManualProbe}
              onReconnect={handleReconnect}
            />
          </div>

          <LiveChannelGrid
            totalChannels={totalChannels}
            filteredTotal={filteredTotal}
            groups={groups}
            activeGroup={activeGroup}
            allGroupKey={ALL_GROUP}
            channels={channels}
            activeChannelKey={activeChannelKey}
            keyword={keyword}
            loading={loading}
            loadingMore={loadingMore}
            hasMore={hasMore}
            onSelectGroup={setActiveGroup}
            onKeywordChange={setKeyword}
            onRefresh={handleRefresh}
            onSelectChannel={(ch) => selectChannel(ch, true)}
            onLoadMore={handleLoadMore}
          />
        </>
      )}
    </div>
  );
}
