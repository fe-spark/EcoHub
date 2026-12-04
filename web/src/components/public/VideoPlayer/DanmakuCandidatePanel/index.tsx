"use client";

import React, { useEffect, useRef } from "react";
import { createPortal } from "react-dom";
import { CheckOutlined, CloseOutlined, ReloadOutlined } from "@ant-design/icons";
import type { DanmakuCandidate, DanmakuMeta } from "../danmakuStatus";
import styles from "./index.module.less";

interface DanmakuCandidatePanelProps {
  open: boolean;
  loading: boolean;
  episode: number;
  meta: DanmakuMeta | null;
  hasManualSelection: boolean;
  container: HTMLElement | null;
  onSelect: (candidate: DanmakuCandidate) => void;
  onResetAuto: () => void;
  onClose: () => void;
}

function matchesMetaAnime(candidate: DanmakuCandidate, meta: DanmakuMeta | null): boolean {
  if (!meta) return false;
  if (meta.matchedAnimeId && candidate.animeId) {
    return meta.matchedAnimeId === candidate.animeId;
  }
  return Boolean(meta.matchedAnime) && candidate.animeTitle === meta.matchedAnime;
}

const DanmakuCandidatePanel: React.FC<DanmakuCandidatePanelProps> = ({
  open,
  loading,
  episode,
  meta,
  hasManualSelection,
  container,
  onSelect,
  onResetAuto,
  onClose,
}) => {
  const panelRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as HTMLElement | null;
      if (!target) return;
      if (panelRef.current?.contains(target)) return;
      if (target.closest("[data-ecohub-danmaku-source='1'], .ecohub-danmaku-status")) return;
      onClose();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("pointerdown", onPointerDown, true);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown, true);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open, onClose]);

  if (!open || !container) return null;

  const candidates = meta?.candidates ?? [];
  const unmatchedHint =
    meta && meta.networkStatus !== "ok" && meta.networkReason ? meta.networkReason : "";

  return createPortal(
    <div
      ref={panelRef}
      className={styles.panel}
      role="dialog"
      aria-label="弹幕作品"
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
      onMouseDown={(e) => e.stopPropagation()}
      onTouchStart={(e) => e.stopPropagation()}
    >
      <div className={styles.header}>
        <span className={styles.title}>弹幕作品</span>
        <div className={styles.actions}>
          {hasManualSelection && (
            <button
              type="button"
              className={styles.resetBtn}
              disabled={loading}
              onClick={onResetAuto}
            >
              <ReloadOutlined />
              <span>自动匹配</span>
            </button>
          )}
          <button
            type="button"
            className={styles.closeBtn}
            aria-label="关闭"
            onClick={onClose}
          >
            <CloseOutlined />
          </button>
        </div>
      </div>

      {unmatchedHint && <div className={styles.statusHint}>{unmatchedHint}</div>}

      <div className={styles.list}>
        {candidates.length === 0 ? (
          <div className={styles.empty}>暂无候选作品</div>
        ) : (
          candidates.map((item, idx) => {
            const matched = matchesMetaAnime(item, meta);
            const active = meta?.networkStatus === "ok" && matched;
            const attempted = meta?.networkStatus !== "ok" && matched;
            const hasEpisode = Boolean(item.episodeId && item.episodeId > 0);
            const epText = hasEpisode
              ? item.episodeTitle || `第${episode}集`
              : `无第${episode}集`;

            return (
              <button
                key={`${item.animeId || 0}-${item.animeTitle}-${idx}`}
                type="button"
                disabled={!hasEpisode || loading}
                className={`${styles.item} ${active ? styles.itemActive : ""} ${attempted ? styles.itemAttempted : ""}`}
                onClick={() => onSelect(item)}
              >
                <div className={styles.itemBody}>
                  <div className={styles.itemTitle} title={item.animeTitle}>
                    {item.animeTitle}
                  </div>
                  <div className={styles.itemSub}>
                    <span>{item.episodeCount} 集</span>
                    <span className={styles.dot}>·</span>
                    <span className={hasEpisode ? styles.epText : styles.epMissing}>{epText}</span>
                  </div>
                </div>
                {active && <CheckOutlined className={styles.checkIcon} />}
                {attempted && <ReloadOutlined className={styles.retryIcon} />}
              </button>
            );
          })
        )}
      </div>
    </div>,
    container,
  );
};

export default DanmakuCandidatePanel;
