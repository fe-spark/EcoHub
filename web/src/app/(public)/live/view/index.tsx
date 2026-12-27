"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Empty, Spin, Tag } from "antd";
import { ReloadOutlined, VideoCameraOutlined } from "@ant-design/icons";
import VideoPlayer from "@/components/public/VideoPlayer";
import { onAnalyticsReady } from "@/lib/telemetry";
import { trackPageView } from "@/lib/track-page-view";
import { useAppMessage } from "@/lib/useAppMessage";
import LiveChannelGrid from "./LiveChannelGrid";
import LiveControlPanel from "./LiveControlPanel";
import { pickNextFallbackStreamIndex } from "./liveStreamSwitch";
import type { LiveChannelItem, LiveChannelsData } from "./types";
import { ALL_LIVE_GROUP, useLiveChannels } from "./useLiveChannels";
import { useLiveEpg } from "./useLiveEpg";
import { isMixedHttpStream, useLiveProbe, type LiveProbeStream } from "./useLiveProbe";
import styles from "./index.module.less";

const LIVE_SWITCH_MSG_KEY = "live-stream-switch";
const VISIBLE_CHANNELS_STEP = 100;

function pickInitialStreamIndex(streams: LiveProbeStream[]): number {
  if (streams.length === 0) return 0;
  const compatIdx = streams.findIndex((s) => !isMixedHttpStream(s.url));
  return compatIdx >= 0 ? compatIdx : 0;
}

function shouldIgnoreShortcutTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target.isContentEditable) {
    return true;
  }
  return Boolean(
    target.closest(
      '[role="listbox"], [role="combobox"], [role="menu"], .ant-select-dropdown, .art-video-player',
    ),
  );
}

export default function LivePageView() {
  const { message } = useAppMessage();
  const [activeChannel, setActiveChannel] = useState<LiveChannelItem | null>(null);
  const [streamIndex, setStreamIndex] = useState<number>(0);
  const [playSeq, setPlaySeq] = useState<number>(0);
  const [searchFocusToken, setSearchFocusToken] = useState<number>(0);
  const [visibleLimit, setVisibleLimit] = useState<number>(VISIBLE_CHANNELS_STEP);
  const [epgRefreshToken, setEpgRefreshToken] = useState<number>(0);
  const [epgFocusToken, setEpgFocusToken] = useState<number>(0);

  const streamIndexRef = useRef(streamIndex);
  streamIndexRef.current = streamIndex;
  const activeChannelRef = useRef(activeChannel);
  activeChannelRef.current = activeChannel;
  const failedStreamsRef = useRef<Set<number>>(new Set());
  const lastTrackedChannelKeyRef = useRef("");
  const lastFocusedPlayKeyRef = useRef("");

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
          message.success({
            key: LIVE_SWITCH_MSG_KEY,
            content: label ? `已切换至线路 ${nextIdx + 1}（${label}）` : `已切换至线路 ${nextIdx + 1}`,
          });
        },
      });
    },
    [message, runProbe],
  );

  const handleSnapshotApplied = useCallback((data: LiveChannelsData, append: boolean, isUnfiltered: boolean) => {
    if (append) return;
    const nextChannels = Array.isArray(data.channels) ? data.channels : [];
    const nextTotalChannels =
      typeof data.totalChannels === "number" ? data.totalChannels : nextChannels.length;
    const current = activeChannelRef.current;
    const matchedCurrent = current ? nextChannels.find((c) => c.key === current.key) : null;
    if (matchedCurrent) {
      setActiveChannel(matchedCurrent);
    } else if (nextChannels[0] && (!current || (isUnfiltered && nextTotalChannels > 0))) {
      const first = nextChannels[0];
      failedStreamsRef.current.clear();
      setActiveChannel(first);
      setStreamIndex(pickInitialStreamIndex(first.streams));
    } else if (nextTotalChannels === 0) {
      setActiveChannel(null);
    }
  }, []);

  const handleChannelError = useCallback((msg: string) => {
    message.error(msg);
  }, [message]);

  const {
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
  } = useLiveChannels({
    onSnapshotApplied: handleSnapshotApplied,
    onError: handleChannelError,
  });

  const activeChannelKey = activeChannel?.key ?? "";

  useEffect(() => {
    setVisibleLimit(VISIBLE_CHANNELS_STEP);
  }, [activeGroup, keyword]);

  const renderedChannels = useMemo(
    () => (channels.length > visibleLimit ? channels.slice(0, visibleLimit) : channels),
    [channels, visibleLimit],
  );
  const hasMoreVisible = channels.length > visibleLimit || hasMore;

  const epgTargetChannels = useMemo(() => {
    if (!activeChannel || renderedChannels.some((ch) => ch.key === activeChannel.key)) {
      return renderedChannels;
    }
    return [...renderedChannels, activeChannel];
  }, [activeChannel, renderedChannels]);

  const { epgNowMap, activeEpgNow, programs, epgLoading } = useLiveEpg(
    epgTargetChannels,
    activeChannelKey,
    epgRefreshToken,
  );

  const handleRefreshAll = useCallback(() => {
    handleRefresh();
    setEpgRefreshToken((n) => n + 1);
  }, [handleRefresh]);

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

  const selectChannel = useCallback((ch: LiveChannelItem) => {
    if (ch.key !== activeChannelRef.current?.key) {
      failedStreamsRef.current.clear();
      setActiveChannel(ch);
      setStreamIndex(pickInitialStreamIndex(ch.streams));
      setPlaySeq((n) => n + 1);
    }
  }, []);

  const activeListIndex = useMemo(
    () => channels.findIndex((item) => item.key === activeChannelKey),
    [channels, activeChannelKey],
  );
  const canPrevChannel = activeListIndex > 0;
  const canNextChannel =
    channels.length > 0 && (activeListIndex === -1 || activeListIndex < channels.length - 1);

  const handleLoadMoreCombined = useCallback(() => {
    if (channels.length > visibleLimit) {
      setVisibleLimit((prev) => prev + VISIBLE_CHANNELS_STEP);
      return;
    }
    handleLoadMore();
  }, [channels.length, handleLoadMore, visibleLimit]);

  const ensureChannelVisible = useCallback((idx: number) => {
    if (idx >= visibleLimit) {
      setVisibleLimit(Math.ceil((idx + 1) / VISIBLE_CHANNELS_STEP) * VISIBLE_CHANNELS_STEP);
    }
  }, [visibleLimit]);

  const handlePrevChannel = useCallback(() => {
    if (activeListIndex > 0) {
      const nextIdx = activeListIndex - 1;
      ensureChannelVisible(nextIdx);
      selectChannel(channels[nextIdx]);
    }
  }, [activeListIndex, channels, ensureChannelVisible, selectChannel]);

  const handleNextChannel = useCallback(() => {
    if (channels.length === 0) return;
    if (activeListIndex === -1) {
      selectChannel(channels[0]);
    } else if (activeListIndex < channels.length - 1) {
      const nextIdx = activeListIndex + 1;
      ensureChannelVisible(nextIdx);
      selectChannel(channels[nextIdx]);
    }
  }, [activeListIndex, channels, ensureChannelVisible, selectChannel]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey || shouldIgnoreShortcutTarget(e.target)) return;
      if (e.key === "/") {
        e.preventDefault();
        setSearchFocusToken((n) => n + 1);
        return;
      }
      // 仅桌面端页面无纵向滚动溢出时响应上下键切台，避免劫持页面滚动
      const isScrollable = document.documentElement.scrollHeight > window.innerHeight + 1;
      if (window.innerWidth < 1025 || isScrollable) return;
      if (e.key === "ArrowUp") {
        e.preventDefault();
        handlePrevChannel();
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        handleNextChannel();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [handleNextChannel, handlePrevChannel]);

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
      message.info({ key: LIVE_SWITCH_MSG_KEY, content: `已切换至线路 ${nextIdx + 1}` });
      return;
    }

    message.warning({ key: LIVE_SWITCH_MSG_KEY, content: "暂无可用线路" });
  }, [activeChannel, bestIndex, message, probeByIndex]);

  const handlePlayStart = useCallback(() => {
    markPlaying();
    const ch = activeChannelRef.current;
    if (!ch) return;
    const playKey = `${ch.key}-${streamIndexRef.current}-${playSeq}`;
    if (lastFocusedPlayKeyRef.current !== playKey) {
      lastFocusedPlayKeyRef.current = playKey;
      setEpgFocusToken((n) => n + 1);
    }
    if (lastTrackedChannelKeyRef.current === ch.key) return;
    lastTrackedChannelKeyRef.current = ch.key;
    onAnalyticsReady(() => {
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
    });
  }, [markPlaying, playSeq]);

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
          <span className={styles.loadingHint}>加载中...</span>
        </div>
      ) : totalChannels === 0 ? (
        <div className={styles.emptyBox}>
          <Empty description="暂无可用直播频道" />
          <button
            type="button"
            className={styles.refreshBtn}
            onClick={handleRefreshAll}
            disabled={loading}
          >
            <ReloadOutlined spin={loading} />
            <span>刷新</span>
          </button>
        </div>
      ) : (
        <div className={styles.workspace}>
          <div className={styles.channelCol}>
            <div className={styles.channelInner}>
              <LiveChannelGrid
                totalChannels={totalChannels}
                filteredTotal={filteredTotal}
                groups={groups}
                activeGroup={activeGroup}
                allGroupKey={ALL_LIVE_GROUP}
                channels={renderedChannels}
                activeChannelKey={activeChannelKey}
                epgNowMap={epgNowMap}
                keyword={keyword}
                loading={loading}
                loadingMore={loadingMore}
                hasMore={hasMoreVisible}
                searchFocusToken={searchFocusToken}
                onSelectGroup={selectGroup}
                onKeywordChange={setKeyword}
                onRefresh={handleRefreshAll}
                onSelectChannel={selectChannel}
                onLoadMore={handleLoadMoreCombined}
              />
            </div>
          </div>

          <div className={styles.mainCol}>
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
                  <span>
                    {mixedBlocked ? "浏览器不支持此协议" : "未选择频道"}
                  </span>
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
              epgNow={activeEpgNow}
              programs={programs}
              epgLoading={epgLoading}
              epgFocusToken={epgFocusToken}
              onPrevChannel={handlePrevChannel}
              onNextChannel={handleNextChannel}
              onSelectStream={handleSelectStream}
              onTogglePrefer={handleTogglePrefer}
              onManualProbe={handleManualProbe}
              onReconnect={handleReconnect}
            />
          </div>
        </div>
      )}
    </div>
  );
}
