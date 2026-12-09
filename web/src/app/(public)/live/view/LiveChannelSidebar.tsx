"use client";

import React, { useEffect, useRef, useState } from "react";
import { Empty, Spin } from "antd";
import { PlayCircleFilled } from "@ant-design/icons";
import type { LiveProbeStream } from "./useLiveProbe";
import styles from "./index.module.less";

export interface LiveChannelItem {
  key: string;
  groupName: string;
  name: string;
  logo: string;
  tvgId: string;
  streams: LiveProbeStream[];
}

const ITEM_HEIGHT = 44;
const ITEM_GAP = 6;
const ITEM_STRIDE = ITEM_HEIGHT + ITEM_GAP;
const OVERSCAN = 6;
const LOAD_MORE_THRESHOLD = 160;

interface LiveChannelSidebarProps {
  channels: LiveChannelItem[];
  totalCount: number;
  activeChannelKey: string;
  loading: boolean;
  loadingMore: boolean;
  hasMore: boolean;
  scrollResetKey: string;
  onSelect: (ch: LiveChannelItem) => void;
  onLoadMore: () => void;
}

export default function LiveChannelSidebar({
  channels,
  totalCount,
  activeChannelKey,
  loading,
  loadingMore,
  hasMore,
  scrollResetKey,
  onSelect,
  onLoadMore,
}: LiveChannelSidebarProps) {
  const listRef = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [viewportHeight, setViewportHeight] = useState(480);

  useEffect(() => {
    const el = listRef.current;
    if (!el) return;
    const syncHeight = () => {
      if (el.clientHeight > 0) {
        setViewportHeight(el.clientHeight);
      }
    };
    syncHeight();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(syncHeight);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    const el = listRef.current;
    if (el) {
      el.scrollTop = 0;
    }
    setScrollTop(0);
  }, [scrollResetKey]);

  const handleScroll = (e: React.UIEvent<HTMLDivElement>) => {
    const el = e.currentTarget;
    setScrollTop(el.scrollTop);
    if (
      hasMore &&
      !loadingMore &&
      !loading &&
      el.scrollHeight - el.scrollTop - el.clientHeight < LOAD_MORE_THRESHOLD
    ) {
      onLoadMore();
    }
  };

  const totalHeight =
    channels.length > 0
      ? channels.length * ITEM_HEIGHT + (channels.length - 1) * ITEM_GAP
      : 0;
  const startIdx = Math.max(0, Math.floor(scrollTop / ITEM_STRIDE) - OVERSCAN);
  const endIdx = Math.min(
    channels.length,
    Math.ceil((scrollTop + viewportHeight) / ITEM_STRIDE) + OVERSCAN,
  );
  const visibleChannels = channels.slice(startIdx, endIdx);

  return (
    <aside className={styles.sidebarWrapper}>
      <div className={styles.channelSidebar}>
        <div className={styles.sidebarHeader}>
          <span>频道列表</span>
          <span>{totalCount}</span>
        </div>
        <div ref={listRef} className={styles.channelList} onScroll={handleScroll}>
          {channels.length === 0 && !loading ? (
            <div className={styles.listEmpty}>
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="无匹配频道" />
            </div>
          ) : (
            <>
              <div className={styles.virtualCanvas} style={{ height: totalHeight }}>
                {visibleChannels.map((ch, localIdx) => {
                  const index = startIdx + localIdx;
                  const isActive = ch.key === activeChannelKey;
                  return (
                    <button
                      key={ch.key}
                      type="button"
                      className={`${styles.channelItem} ${isActive ? styles.channelItemActive : ""}`}
                      style={{ top: index * ITEM_STRIDE, height: ITEM_HEIGHT }}
                      onClick={() => onSelect(ch)}
                    >
                      <div className={styles.channelItemMain}>
                        {ch.logo ? (
                          <img
                            src={ch.logo}
                            alt={ch.name}
                            className={styles.itemLogo}
                            onError={(e) => {
                              e.currentTarget.style.display = "none";
                            }}
                          />
                        ) : (
                          <PlayCircleFilled className={styles.itemPlayIcon} />
                        )}
                        <span className={styles.itemName}>{ch.name}</span>
                      </div>
                      <span className={styles.itemCount}>{ch.streams.length} 线</span>
                    </button>
                  );
                })}
              </div>
              {loadingMore && (
                <div className={styles.listFooter}>
                  <Spin size="small" />
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </aside>
  );
}
