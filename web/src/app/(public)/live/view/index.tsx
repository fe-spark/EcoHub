"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Empty, Input, Spin, Switch, Tag } from "antd";
import {
  ReloadOutlined,
  SearchOutlined,
  ThunderboltOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import VideoPlayer from "@/components/public/VideoPlayer";
import { ApiGet } from "@/lib/client-api";
import { formatProbeLabel } from "@/lib/playSourceProbe";
import { trackPageView } from "@/lib/track-page-view";
import { useAppMessage } from "@/lib/useAppMessage";
import LiveChannelSidebar, { type LiveChannelItem } from "./LiveChannelSidebar";
import LiveGroupRail from "./LiveGroupRail";
import { pickNextFallbackStreamIndex } from "./liveStreamSwitch";
import { isMixedHttpStream, useLiveProbe, type LiveProbeStream } from "./useLiveProbe";
import styles from "./index.module.less";

interface LiveGroupItem {
  name: string;
  count: number;
}

interface LiveChannelsData {
  groups: LiveGroupItem[];
  channels: LiveChannelItem[];
  total: number;
  totalChannels: number;
  page: number;
  pageSize: number;
  hasMore: boolean;
}

const ALL_GROUP = "__all__";
const LIVE_PAGE_SIZE = 80;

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

  const loadChannelsPage = useCallback(
    async (
      targetPage: number,
      append: boolean,
      groupFilter: string,
      keywordFilter: string,
    ) => {
      const seq = requestSeqRef.current + 1;
      requestSeqRef.current = seq;
      if (append) {
        setLoadingMore(true);
      } else {
        setLoading(true);
      }
      try {
        const httpsOnly =
          typeof window !== "undefined" && window.location.protocol === "https:" ? "1" : "0";
        const resp = await ApiGet<LiveChannelsData>("/live/channels", {
          group: groupFilter === ALL_GROUP ? "" : groupFilter,
          keyword: keywordFilter,
          page: targetPage,
          pageSize: LIVE_PAGE_SIZE,
          httpsOnly,
        });
        if (seq !== requestSeqRef.current) return;
        if (resp.code === 0 && resp.data) {
          const nextGroups = Array.isArray(resp.data.groups) ? resp.data.groups : [];
          const nextChannels = Array.isArray(resp.data.channels) ? resp.data.channels : [];
          const nextTotalChannels =
            typeof resp.data.totalChannels === "number" ? resp.data.totalChannels : nextChannels.length;
          const nextTotal =
            typeof resp.data.total === "number" ? resp.data.total : nextChannels.length;

          setGroups(nextGroups);
          setTotalChannels(nextTotalChannels);
          setFilteredTotal(nextTotal);
          setPage(resp.data.page || targetPage);
          setHasMore(Boolean(resp.data.hasMore));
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
        } else {
          message.error(resp.msg || "加载失败");
        }
      } catch {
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
    [message],
  );

  useEffect(() => {
    void loadChannelsPage(1, false, activeGroup, debouncedKeyword);
  }, [activeGroup, debouncedKeyword, loadChannelsPage]);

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

  const handleSelectChannel = (ch: LiveChannelItem) => {
    if (ch.key === activeChannel?.key) return;
    failedStreamsRef.current.clear();
    setActiveChannel(ch);
    setStreamIndex(pickInitialStreamIndex(ch.streams));
    setPlaySeq((n) => n + 1);
  };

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

  const mixedBlocked = currentStream ? isMixedHttpStream(currentStream.url) : false;

  return (
    <div className={styles.container}>
      <div className={styles.topBar}>
        <div className={styles.titleRow}>
          <span className={styles.titleIcon}>
            <VideoCameraOutlined />
          </span>
          <h1 className={styles.title}>卫视直播</h1>
          <Tag className={styles.countTag}>{totalChannels} 个频道</Tag>
        </div>
        <div className={styles.topActions}>
          <div className={styles.searchWrap}>
            <Input
              allowClear
              prefix={<SearchOutlined />}
              placeholder="搜索频道"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </div>
          <button
            type="button"
            className={styles.refreshBtn}
            onClick={() => void loadChannelsPage(1, false, activeGroup, debouncedKeyword)}
            disabled={loading}
          >
            <ReloadOutlined spin={loading} />
            <span>刷新</span>
          </button>
        </div>
      </div>

      <LiveGroupRail
        totalCount={totalChannels}
        groups={groups}
        activeGroup={activeGroup}
        allGroupKey={ALL_GROUP}
        onSelect={setActiveGroup}
      />

      <Spin spinning={loading}>
        {totalChannels === 0 && !loading ? (
          <div className={styles.emptyBox}>
            <Empty description="暂无可用直播频道" />
          </div>
        ) : (
          <div className={styles.workspace}>
            <section className={styles.playerColumn}>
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

              {activeChannel && (
                <div className={styles.controlCard}>
                  <div className={styles.controlHeader}>
                    <div className={styles.channelMeta}>
                      {activeChannel.logo ? (
                        <img
                          src={activeChannel.logo}
                          alt={activeChannel.name}
                          className={styles.channelLogo}
                          onError={(e) => {
                            e.currentTarget.style.display = "none";
                          }}
                        />
                      ) : null}
                      <div className={styles.channelText}>
                        <div className={styles.channelName}>{activeChannel.name}</div>
                        <div className={styles.channelGroup}>{activeChannel.groupName}</div>
                      </div>
                    </div>

                    <div className={styles.controlTools}>
                      <label className={styles.preferSwitchLabel}>
                        <span>自动优选</span>
                        <Switch size="small" checked={preferEnabled} onChange={handleTogglePrefer} />
                      </label>
                      {activeChannel.streams.some((s) => !isMixedHttpStream(s.url)) && (
                        <button
                          type="button"
                          className={styles.toolBtn}
                          disabled={isProbing}
                          onClick={handleManualProbe}
                        >
                          <ThunderboltOutlined spin={isProbing} />
                          <span>{isProbing ? "测速中" : "线路测速"}</span>
                        </button>
                      )}
                      {currentStream && (
                        <button
                          type="button"
                          className={styles.toolBtn}
                          onClick={handleReconnect}
                        >
                          <ReloadOutlined />
                          <span>重连</span>
                        </button>
                      )}
                    </div>
                  </div>

                  <div className={styles.streamList}>
                    {activeChannel.streams.map((st, idx) => {
                      const probe = probeByIndex[idx];
                      const testing = probingIndexes.includes(idx) && !probe;
                      const mixed = isMixedHttpStream(st.url);
                      const probeLabel = mixed ? "HTTP" : formatProbeLabel(probe, testing);
                      const isBest =
                        activeChannel.streams.length > 1 &&
                        bestIndex === idx &&
                        probe?.status === "ok";
                      const badgeToneClass = mixed
                        ? styles.badgeBad
                        : isBest
                          ? styles.badgeBest
                          : probe?.status === "ok"
                            ? styles.badgeOk
                            : probe?.status === "timeout" || probe?.status === "unreachable"
                              ? styles.badgeBad
                              : styles.badgePending;

                      return (
                        <button
                          key={`${st.sourceId}-${st.url}-${idx}`}
                          type="button"
                          className={`${styles.streamBtn} ${idx === streamIndex ? styles.streamBtnActive : ""}`}
                          onClick={() => handleSelectStream(idx)}
                          title={st.sourceName}
                        >
                          <span>线路 {idx + 1}</span>
                          {probeLabel ? (
                            <span className={`${styles.streamBadge} ${badgeToneClass}`}>
                              {probeLabel}
                            </span>
                          ) : null}
                        </button>
                      );
                    })}
                  </div>
                </div>
              )}
            </section>

            <LiveChannelSidebar
              channels={channels}
              totalCount={filteredTotal}
              activeChannelKey={activeChannelKey}
              loading={loading}
              loadingMore={loadingMore}
              hasMore={hasMore}
              scrollResetKey={`${activeGroup}::${debouncedKeyword}`}
              onSelect={handleSelectChannel}
              onLoadMore={handleLoadMore}
            />
          </div>
        )}
      </Spin>
    </div>
  );
}
