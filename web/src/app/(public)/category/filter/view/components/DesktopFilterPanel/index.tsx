"use client";

import React, { useState } from "react";
import { DownOutlined, UpOutlined } from "@ant-design/icons";
import { hasVisibleCategoryTags, resolveActiveTagValue } from "../../filter-params";
import styles from "./index.module.less";

interface TagItem {
  Name: string;
  Value: string;
}

interface DesktopFilterPanelProps {
  sortList: string[];
  titles: Record<string, string>;
  tagsMap: Record<string, TagItem[]>;
  activeParams: Record<string, string>;
  isPending: boolean;
  excludeKeys?: string[];
  onTagClick: (key: string, value: string) => void;
  normalizeTagValue: (v: unknown) => string;
}

const COLLAPSE_THRESHOLD = 14;

export default function DesktopFilterPanel({
  sortList,
  titles,
  tagsMap,
  activeParams,
  isPending,
  excludeKeys = [],
  onTagClick,
  normalizeTagValue,
}: DesktopFilterPanelProps) {
  return (
    <div className={styles.desktopPanel} aria-label="PC端多维筛选面板">
      <div className={styles.filterRows}>
        {sortList.map((key) => {
          if (excludeKeys.includes(key)) return null;
          const label = titles[key] || key;
          const tags = tagsMap[key] || [];
          if (tags.length === 0) return null;
          if (key === "Category" && !hasVisibleCategoryTags(tags)) return null;
          const activeValue = resolveActiveTagValue(
            key,
            normalizeTagValue(activeParams[key]),
          );

          return (
            <DesktopRow
              key={`desktop-row-${key}`}
              filterKey={key}
              label={label}
              tags={tags}
              activeValue={activeValue}
              isPending={isPending}
              onTagClick={onTagClick}
              normalizeTagValue={normalizeTagValue}
            />
          );
        })}
      </div>
    </div>
  );
}

function DesktopRow({
  filterKey,
  label,
  tags,
  activeValue,
  isPending,
  onTagClick,
  normalizeTagValue,
}: {
  filterKey: string;
  label: string;
  tags: TagItem[];
  activeValue: string;
  isPending: boolean;
  onTagClick: (key: string, value: string) => void;
  normalizeTagValue: (v: unknown) => string;
}) {
  const isCollapsible = tags.length > COLLAPSE_THRESHOLD;
  const hasHiddenActive =
    isCollapsible &&
    tags.slice(COLLAPSE_THRESHOLD).some((tag) => normalizeTagValue(tag.Value) === activeValue);
  const [expanded, setExpanded] = useState(hasHiddenActive);
  const [prevHasHiddenActive, setPrevHasHiddenActive] = useState(hasHiddenActive);

  if (hasHiddenActive !== prevHasHiddenActive) {
    setPrevHasHiddenActive(hasHiddenActive);
    if (hasHiddenActive) {
      setExpanded(true);
    }
  }

  const visibleTags = isCollapsible && !expanded ? tags.slice(0, COLLAPSE_THRESHOLD) : tags;

  return (
    <div className={styles.row}>
      <div className={styles.label}>{label}</div>
      <div className={styles.optionsArea}>
        <div className={styles.optionsWrap}>
          {visibleTags.map((tag, idx) => {
            const val = normalizeTagValue(tag.Value);
            const isActive = activeValue === val;

            return (
              <button
                key={`${filterKey}-${tag.Value}-${idx}`}
                type="button"
                className={`${styles.tagOption} ${isActive ? styles.active : ""}`}
                disabled={isPending}
                onClick={() => onTagClick(filterKey, tag.Value)}
                aria-pressed={isActive}
              >
                {tag.Name}
              </button>
            );
          })}
        </div>

        {isCollapsible && (
          <button
            type="button"
            className={styles.expandBtn}
            onClick={() => setExpanded(!expanded)}
          >
            <span>{expanded ? "收起" : "更多"}</span>
            {expanded ? <UpOutlined /> : <DownOutlined />}
          </button>
        )}
      </div>
    </div>
  );
}
