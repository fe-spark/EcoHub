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

/**
 * 直播分组横向轨道：支持点击自动居中聚焦、PC 滚轮横向滚动及左右箭头翻页。
 */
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
    <div className={styles.railWrap}>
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
          全部 ({totalCount})
        </button>
        {groups.map((grp) => {
          const isActive = activeGroup === grp.name;
          return (
            <button
              key={grp.name}
              type="button"
              aria-pressed={isActive}
              className={`${styles.groupChip} ${isActive ? styles.groupChipActive : ""}`}
              onClick={() => onSelect(grp.name)}
            >
              {grp.name} ({grp.count})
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
    </div>
  );
}
