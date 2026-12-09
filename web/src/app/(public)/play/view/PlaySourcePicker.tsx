"use client";

import React, { useEffect, useRef, useState } from "react";
import { ReloadOutlined, SwapOutlined } from "@ant-design/icons";
import { formatProbeLabel, type SourceProbeResult } from "@/lib/playSourceProbe";
import { useHorizontalRail } from "@/lib/use-horizontal-rail";
import styles from "./PlaySourcePicker.module.less";

interface PlaySourcePickerProps {
  sources: any[];
  viewingSourceId: string;
  playingSourceId: string;
  preferEnabled: boolean;
  isProbing: boolean;
  probingSourceIds: string[];
  preferredSourceId?: string;
  probeBySourceId: Record<string, SourceProbeResult>;
  onSelectViewingSource: (id: string) => void;
  onTogglePrefer: () => void;
  onRetestPrefer: () => void;
}

export default function PlaySourcePicker({
  sources,
  viewingSourceId,
  playingSourceId,
  preferEnabled,
  isProbing,
  probingSourceIds,
  preferredSourceId,
  probeBySourceId,
  onSelectViewingSource,
  onTogglePrefer,
  onRetestPrefer,
}: PlaySourcePickerProps) {
  const sourceList = Array.isArray(sources) ? sources : [];
  const hasMultipleSources = sourceList.length > 1;
  const viewingIndex = sourceList.findIndex((item: any) => item.id === viewingSourceId);
  const viewingSource = viewingIndex >= 0 ? sourceList[viewingIndex] : sourceList[0];

  const [menuOpen, setMenuOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);

  const { scrollerRef } = useHorizontalRail({
    activeSelector: '[aria-pressed="true"]',
    activeKey: viewingSourceId,
    itemCount: sourceList.length,
  });

  useEffect(() => {
    if (!menuOpen) return;
    const handlePointerDown = (event: MouseEvent | TouchEvent) => {
      if (!menuRef.current?.contains(event.target as Node)) {
        setMenuOpen(false);
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setMenuOpen(false);
      }
    };
    document.addEventListener("mousedown", handlePointerDown);
    document.addEventListener("touchstart", handlePointerDown);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handlePointerDown);
      document.removeEventListener("touchstart", handlePointerDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [menuOpen]);

  const probeOf = (sourceId: string) => {
    const result = probeBySourceId[sourceId];
    const label = formatProbeLabel(result, probingSourceIds.includes(sourceId) && !result);
    if (!label) return null;
    const isBest = preferredSourceId === sourceId && result?.status === "ok";
    const toneClass = isBest
      ? styles.toneBest
      : result?.status === "ok"
        ? styles.toneOk
        : result?.status === "timeout" || result?.status === "unreachable"
          ? styles.toneBad
          : styles.tonePending;
    return { label, isBest, toneClass };
  };

  const viewingProbe = viewingSourceId ? probeOf(viewingSourceId) : null;
  const countLabel =
    hasMultipleSources && viewingIndex >= 0
      ? `${viewingIndex + 1}/${sourceList.length}`
      : hasMultipleSources
        ? `${sourceList.length} 路`
        : "";

  return (
    <div className={styles.sourceBlock}>
      <div className={styles.sourceHead}>
        <div className={styles.sourceHeadTitleWrap}>
          <span className={styles.sourceHeadTitle}>播放源</span>
          {countLabel ? <span className={styles.sourceCount}>{countLabel}</span> : null}
        </div>
        <div className={styles.sourceHeadActions}>
          <span className={styles.preferLabel}>测速优选</span>
          <button
            type="button"
            className={`${styles.preferSwitch} ${preferEnabled ? styles.on : ""}`}
            role="switch"
            aria-checked={preferEnabled}
            aria-label="测速优选"
            onClick={onTogglePrefer}
          >
            <span className={styles.preferKnob} />
          </button>
          {preferEnabled ? (
            <button
              type="button"
              className={styles.retestBtn}
              disabled={isProbing}
              title={isProbing ? "测速中" : "重新测速"}
              aria-label={isProbing ? "测速中" : "重新测速"}
              onClick={onRetestPrefer}
            >
              <ReloadOutlined spin={isProbing} />
            </button>
          ) : null}
        </div>
      </div>

      <div className={styles.sourcePicker} ref={menuRef}>
        <button
          type="button"
          className={`${styles.sourcePickerTrigger} ${menuOpen ? styles.open : ""} ${
            !hasMultipleSources ? styles.single : ""
          }`}
          aria-expanded={hasMultipleSources ? menuOpen : undefined}
          disabled={!hasMultipleSources}
          onClick={() => {
            if (hasMultipleSources) {
              setMenuOpen((prev) => !prev);
            }
          }}
        >
          {hasMultipleSources ? <SwapOutlined className={styles.sourceSwapIcon} /> : null}
          <span className={styles.sourcePickerValue} title={viewingSource?.name}>
            {viewingSource?.name || "选择播放源"}
          </span>
          <span className={styles.sourcePickerAside}>
            {viewingProbe ? (
              <span className={`${styles.sourceSpeed} ${viewingProbe.toneClass}`}>
                {viewingProbe.label}
              </span>
            ) : null}
            {hasMultipleSources ? (
              <>
                <span className={styles.sourceSwitchBadge}>切换</span>
                <span className={styles.sourcePickerArrow} aria-hidden="true" />
              </>
            ) : null}
          </span>
        </button>

        {menuOpen && hasMultipleSources && (
          <div className={styles.sourcePickerMenu}>
            {sourceList.map((item: any) => {
              const isViewing = viewingSourceId === item.id;
              const isPlaying = playingSourceId === item.id;
              const episodeCount = item.linkList?.length ?? 0;
              const probe = probeOf(item.id);

              return (
                <button
                  type="button"
                  key={item.id}
                  className={`${styles.sourcePickerOption} ${isViewing ? styles.active : ""}`}
                  onClick={() => {
                    onSelectViewingSource(item.id);
                    setMenuOpen(false);
                  }}
                >
                  <span className={styles.sourcePickerOptionBody}>
                    <span className={styles.sourcePickerOptionMain}>{item.name}</span>
                    <span className={styles.sourcePickerOptionSub}>
                      <span>{episodeCount} 集</span>
                      {isPlaying ? <span className={styles.playingText}>播放中</span> : null}
                    </span>
                  </span>
                  {probe ? (
                    <span className={`${styles.sourceMetric} ${probe.toneClass}`}>
                      {probe.label}
                    </span>
                  ) : null}
                </button>
              );
            })}
          </div>
        )}
      </div>

      <div className={styles.sourceTabs} ref={scrollerRef}>
        {sourceList.map((item: any) => {
          const isActive = viewingSourceId === item.id;
          const probe = probeOf(item.id);
          const tabProbe = probe?.toneClass === styles.tonePending ? null : probe;
          return (
            <button
              type="button"
              key={item.id}
              aria-pressed={isActive}
              className={`${styles.tab} ${isActive ? styles.active : ""}`}
              onClick={() => onSelectViewingSource(item.id)}
              title={tabProbe ? `${item.name} · ${tabProbe.label}` : item.name}
            >
              <span className={styles.tabName}>{item.name}</span>
              {tabProbe ? (
                <span className={`${styles.tabSpeed} ${tabProbe.toneClass}`}>
                  {tabProbe.label}
                </span>
              ) : null}
            </button>
          );
        })}
      </div>
    </div>
  );
}
