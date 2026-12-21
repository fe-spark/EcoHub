"use client";

import React, { useEffect, useRef } from "react";
import { Empty, Input, Spin } from "antd";
import { ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import LiveChannelLogo from "./LiveChannelLogo";
import LiveGroupRail from "./LiveGroupRail";
import type { LiveChannelItem, LiveGroupItem } from "./types";
import styles from "./LiveChannelGrid.module.less";

interface LiveChannelGridProps {
  totalChannels: number;
  filteredTotal: number;
  groups: LiveGroupItem[];
  activeGroup: string;
  allGroupKey: string;
  channels: LiveChannelItem[];
  activeChannelKey: string;
  keyword: string;
  loading: boolean;
  loadingMore: boolean;
  hasMore: boolean;
  onSelectGroup: (group: string) => void;
  onKeywordChange: (value: string) => void;
  onRefresh: () => void;
  onSelectChannel: (ch: LiveChannelItem) => void;
  onLoadMore: () => void;
  /** 切回正在播放频道所在分组时递增，用于把该频道滚进可视区 */
  focusToken?: number;
}

export default function LiveChannelGrid({
  totalChannels,
  filteredTotal,
  groups,
  activeGroup,
  allGroupKey,
  channels,
  activeChannelKey,
  keyword,
  loading,
  loadingMore,
  hasMore,
  onSelectGroup,
  onKeywordChange,
  onRefresh,
  onSelectChannel,
  onLoadMore,
  focusToken = 0,
}: LiveChannelGridProps) {
  const sentinelRef = useRef<HTMLDivElement>(null);
  const activeCardRef = useRef<HTMLButtonElement>(null);
  const lastFocusTokenRef = useRef(0);

  useEffect(() => {
    if (focusToken <= 0 || focusToken === lastFocusTokenRef.current || loading) return;
    const card = activeCardRef.current;
    if (!card) return;
    lastFocusTokenRef.current = focusToken;
    const frame = window.requestAnimationFrame(() => {
      card.scrollIntoView({ block: "center", inline: "nearest", behavior: "smooth" });
    });
    return () => window.cancelAnimationFrame(frame);
  }, [focusToken, channels, loading]);

  useEffect(() => {
    const el = sentinelRef.current;
    if (!el || !hasMore || loading || loadingMore || typeof IntersectionObserver === "undefined") {
      return;
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          onLoadMore();
        }
      },
      { rootMargin: "220px 0px" },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [hasMore, loading, loadingMore, onLoadMore]);

  return (
    <section className={styles.section}>
      <div className={styles.toolbar}>
        <div className={styles.toolbarHeader}>
          <div className={styles.sectionTitleGroup}>
            <h2 className={styles.sectionTitle}>全部频道</h2>
            <span className={styles.sectionCount}>{filteredTotal}</span>
          </div>
          <div className={styles.filterActions}>
            <div className={styles.searchBox}>
              <Input
                allowClear
                prefix={<SearchOutlined />}
                placeholder="搜索频道名称"
                value={keyword}
                onChange={(e) => onKeywordChange(e.target.value)}
              />
            </div>
            <button
              type="button"
              className={styles.refreshBtn}
              onClick={onRefresh}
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
          allGroupKey={allGroupKey}
          onSelect={onSelectGroup}
        />
      </div>

      {loading && channels.length === 0 ? (
        <div className={styles.stateBox}>
          <Spin />
          <span className={styles.loadingText}>正在加载频道...</span>
        </div>
      ) : channels.length === 0 ? (
        <div className={styles.stateBox}>
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="无匹配频道" />
        </div>
      ) : (
        <>
          <div className={styles.grid}>
            {channels.map((ch) => {
              const isActive = ch.key === activeChannelKey;
              return (
                <button
                  key={ch.key}
                  type="button"
                  ref={isActive ? activeCardRef : undefined}
                  className={`${styles.card} ${isActive ? styles.cardActive : ""}`}
                  onClick={() => onSelectChannel(ch)}
                >
                  <div className={styles.cardLeft}>
                    <LiveChannelLogo src={ch.logo} alt={ch.name} size="sm" lazy />
                    <div className={styles.cardInfo}>
                      <span className={styles.cardName}>{ch.name}</span>
                      <span className={styles.cardGroup}>{ch.groupName || "未分组"}</span>
                    </div>
                  </div>
                  <span className={styles.cardStreams}>
                    {isActive ? "播放中" : `${ch.streams.length} 线`}
                  </span>
                </button>
              );
            })}
          </div>

          {hasMore && (
            <div ref={sentinelRef} className={styles.loadMoreBar}>
              <button
                type="button"
                className={styles.loadMoreBtn}
                onClick={onLoadMore}
                disabled={loadingMore}
              >
                {loadingMore ? <Spin size="small" /> : null}
                <span>
                  {loadingMore
                    ? "正在加载更多频道..."
                    : `加载更多频道（已加载 ${channels.length} / ${filteredTotal}）`}
                </span>
              </button>
            </div>
          )}
        </>
      )}
    </section>
  );
}
