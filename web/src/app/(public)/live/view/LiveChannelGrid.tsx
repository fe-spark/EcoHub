"use client";

import React, { useCallback, useEffect, useMemo, useRef } from "react";
import { Empty, Input, Select, Spin, type InputRef } from "antd";
import { AimOutlined, ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import LiveChannelLogo from "./LiveChannelLogo";
import LiveGroupRail from "./LiveGroupRail";
import type { LiveChannelItem, LiveEpgNow, LiveGroupItem } from "./types";
import styles from "./LiveChannelGrid.module.less";

interface LiveChannelGridProps {
  totalChannels: number;
  filteredTotal: number;
  groups: LiveGroupItem[];
  activeGroup: string;
  allGroupKey: string;
  channels: LiveChannelItem[];
  activeChannelKey: string;
  epgNowMap: Record<string, LiveEpgNow>;
  keyword: string;
  loading: boolean;
  loadingMore: boolean;
  hasMore: boolean;
  searchFocusToken?: number;
  onSelectGroup: (group: string) => void;
  onKeywordChange: (value: string) => void;
  onRefresh: () => void;
  onSelectChannel: (ch: LiveChannelItem) => void;
  onLoadMore: () => void;
}

interface GroupSelectOption {
  value: string;
  label: string;
  count: number;
}

export default function LiveChannelGrid({
  totalChannels,
  filteredTotal,
  groups,
  activeGroup,
  allGroupKey,
  channels,
  activeChannelKey,
  epgNowMap,
  keyword,
  loading,
  loadingMore,
  hasMore,
  searchFocusToken = 0,
  onSelectGroup,
  onKeywordChange,
  onRefresh,
  onSelectChannel,
  onLoadMore,
}: LiveChannelGridProps) {
  const listRef = useRef<HTMLDivElement>(null);
  const activeCardRef = useRef<HTMLButtonElement>(null);
  const searchInputRef = useRef<InputRef>(null);

  const hasActiveInList = Boolean(
    activeChannelKey && channels.some((item) => item.key === activeChannelKey),
  );
  const hasKeyword = keyword.trim().length > 0;

  const groupOptions = useMemo<GroupSelectOption[]>(() => {
    return [
      { value: allGroupKey, label: "全部分组", count: totalChannels },
      ...groups.map((grp) => ({ value: grp.name, label: grp.name, count: grp.count })),
    ];
  }, [allGroupKey, groups, totalChannels]);

  useEffect(() => {
    if (searchFocusToken <= 0) return;
    searchInputRef.current?.focus();
  }, [searchFocusToken]);

  useEffect(() => {
    if (listRef.current) {
      listRef.current.scrollTop = 0;
    }
  }, [activeGroup, keyword]);

  const handleLocateActive = useCallback(() => {
    const container = listRef.current;
    const card = activeCardRef.current;
    if (!container || !card) return;
    if (container.scrollHeight > container.clientHeight + 2) {
      const containerRect = container.getBoundingClientRect();
      const cardRect = card.getBoundingClientRect();
      const delta = cardRect.top - containerRect.top - (containerRect.height - cardRect.height) / 2;
      container.scrollTo({ top: container.scrollTop + delta, behavior: "smooth" });
      return;
    }
    card.scrollIntoView({ block: "center", inline: "nearest", behavior: "smooth" });
  }, []);

  return (
    <section className={styles.section} aria-label="频道列表">
      <div className={styles.toolbar}>
        <Input
          ref={searchInputRef}
          allowClear
          prefix={<SearchOutlined />}
          placeholder="搜索频道 (/)"
          value={keyword}
          onChange={(e) => onKeywordChange(e.target.value)}
          className={styles.searchInput}
        />

        <div className={styles.desktopGroupSelect}>
          <Select<string, GroupSelectOption>
            className={styles.groupSelect}
            value={activeGroup}
            options={groupOptions}
            onChange={onSelectGroup}
            showSearch={{ optionFilterProp: "label" }}
            popupMatchSelectWidth={false}
            placeholder="选择分组"
            labelRender={(item) => {
              const matched = groupOptions.find((opt) => opt.value === item.value);
              return (
                <span className={styles.selectOption}>
                  <span className={styles.selectOptionLabel}>{matched?.label ?? item.label}</span>
                  {matched ? <span className={styles.selectOptionCount}>{matched.count}</span> : null}
                </span>
              );
            }}
            optionRender={(option) => (
              <span className={styles.selectOption}>
                <span className={styles.selectOptionLabel}>{option.data.label}</span>
                <span className={styles.selectOptionCount}>{option.data.count}</span>
              </span>
            )}
          />
        </div>

        <div className={styles.actions}>
          <button
            type="button"
            className={styles.iconBtn}
            onClick={handleLocateActive}
            disabled={!hasActiveInList}
            title="定位当前频道"
            aria-label="定位当前频道"
          >
            <AimOutlined />
          </button>
          <button
            type="button"
            className={styles.iconBtn}
            onClick={onRefresh}
            disabled={loading}
            title="刷新频道"
            aria-label="刷新频道"
          >
            <ReloadOutlined spin={loading} />
          </button>
        </div>

        <div className={styles.mobileGroupRail}>
          <LiveGroupRail
            totalCount={totalChannels}
            groups={groups}
            activeGroup={activeGroup}
            allGroupKey={allGroupKey}
            onSelect={onSelectGroup}
          />
        </div>

        {hasKeyword && (
          <div className={styles.matchRow}>
            <span>匹配</span>
            <span className={styles.countBadge}>{filteredTotal}</span>
          </div>
        )}
      </div>

      {loading && channels.length === 0 ? (
        <div className={styles.stateBox}>
          <Spin />
          <span className={styles.loadingText}>加载中...</span>
        </div>
      ) : channels.length === 0 ? (
        <div className={styles.stateBox}>
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="无匹配频道" />
        </div>
      ) : (
        <div ref={listRef} className={styles.listScroll}>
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
                      <span className={styles.cardGroup}>
                        {epgNowMap[ch.key]?.current?.title || ch.groupName || "未分组"}
                      </span>
                    </div>
                  </div>
                  <span className={styles.cardStreams}>
                    {isActive ? `播放中 · ${ch.streams.length} 线` : `${ch.streams.length} 线`}
                  </span>
                </button>
              );
            })}
          </div>

          {hasMore && (
            <div className={styles.loadMoreBar}>
              <button
                type="button"
                className={styles.loadMoreBtn}
                onClick={onLoadMore}
                disabled={loadingMore}
              >
                {loadingMore ? <Spin size="small" /> : null}
                <span>
                  {loadingMore ? "加载中..." : `加载更多 (${channels.length}/${filteredTotal})`}
                </span>
              </button>
            </div>
          )}
        </div>
      )}
    </section>
  );
}
