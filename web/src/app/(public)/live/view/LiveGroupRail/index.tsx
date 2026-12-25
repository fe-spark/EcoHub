"use client";

import React from "react";
import { LeftOutlined, RightOutlined } from "@ant-design/icons";
import { useHorizontalRail } from "@/lib/use-horizontal-rail";
import styles from "./index.module.less";

export interface LiveGroupTabItem {
  name: string;
  count: number;
}

interface LiveGroupRailProps {
  totalCount: number;
  groups: LiveGroupTabItem[];
  activeGroup: string;
  allGroupKey: string;
  onSelect: (group: string) => void;
}

/** 直播分组导航：移动端可横向滚动分组轨道。 */
export default function LiveGroupRail({
  totalCount,
  groups,
  activeGroup,
  allGroupKey,
  onSelect,
}: LiveGroupRailProps) {
  const { scrollerRef, canLeft, canRight, scrollByStep } = useHorizontalRail({
    activeSelector: '[aria-pressed="true"]',
    activeKey: activeGroup,
    itemCount: groups.length,
  });

  if (groups.length === 0) return null;

  const maskClass =
    canLeft && canRight
      ? styles.maskBoth
      : canRight
        ? styles.maskRight
        : canLeft
          ? styles.maskLeft
          : "";

  return (
    <nav className={styles.railWrap} aria-label="频道分组">
      {canLeft && (
        <button
          type="button"
          className={styles.arrowBtn}
          aria-label="向左滚动分组"
          onClick={() => scrollByStep(-1)}
        >
          <LeftOutlined />
        </button>
      )}

      <div ref={scrollerRef} className={`${styles.groupBar} ${maskClass}`}>
        <button
          type="button"
          aria-pressed={activeGroup === allGroupKey}
          className={`${styles.groupChip} ${activeGroup === allGroupKey ? styles.groupChipActive : ""}`}
          onClick={() => onSelect(allGroupKey)}
        >
          <span className={styles.groupName}>全部</span>
          <span className={styles.groupCount}>{totalCount}</span>
        </button>
        {groups.map((grp) => {
          const isActive = activeGroup === grp.name;
          return (
            <button
              key={grp.name}
              type="button"
              aria-pressed={isActive}
              title={`${grp.name} (${grp.count})`}
              className={`${styles.groupChip} ${isActive ? styles.groupChipActive : ""}`}
              onClick={() => onSelect(grp.name)}
            >
              <span className={styles.groupName}>{grp.name}</span>
              <span className={styles.groupCount}>{grp.count}</span>
            </button>
          );
        })}
      </div>

      {canRight && (
        <button
          type="button"
          className={styles.arrowBtn}
          aria-label="向右滚动分组"
          onClick={() => scrollByStep(1)}
        >
          <RightOutlined />
        </button>
      )}
    </nav>
  );
}
