"use client";

import React, { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { CheckOutlined, CloseOutlined, ReloadOutlined } from "@ant-design/icons";
import { compactDanmakuReason, type DanmakuCandidate, type DanmakuMeta } from "../danmakuStatus";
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
  const [anchorPos, setAnchorPos] = useState<{ left: number; bottom: number; width: number } | null>(null);

  useLayoutEffect(() => {
    if (!open || !container) {
      setAnchorPos(null);
      return;
    }
    const updatePosition = () => {
      const pRect = container.getBoundingClientRect();
      if (!pRect.width) return;
      const width = Math.min(336, Math.max(200, pRect.width - 16));
      const btn = container.querySelector("[data-ecohub-danmaku-source='1']") as HTMLElement | null;
      if (!btn) {
        setAnchorPos({ left: Math.max(8, (pRect.width - width) / 2), bottom: 54, width });
        return;
      }
      const bRect = btn.getBoundingClientRect();
      const btnCenter = bRect.left - pRect.left + bRect.width / 2;
      const maxLeft = Math.max(8, pRect.width - width - 8);
      const left = Math.min(Math.max(8, btnCenter - width / 2), maxLeft);
      const bottom = Math.max(46, Math.round(pRect.bottom - bRect.top + 10));
      setAnchorPos({ left: Math.round(left), bottom, width: Math.round(width) });
    };
    updatePosition();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(updatePosition) : null;
    ro?.observe(container);
    window.addEventListener("resize", updatePosition);
    return () => {
      ro?.disconnect();
      window.removeEventListener("resize", updatePosition);
    };
  }, [open, container]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as HTMLElement | null;
      if (!target) return;
      if (panelRef.current?.contains(target)) return;
      if (target.closest("[data-ecohub-danmaku-source='1']")) return;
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
    meta && meta.networkStatus !== "ok" && meta.networkReason
      ? compactDanmakuReason(meta.networkReason)
      : "";

  return createPortal(
    <div
      ref={panelRef}
      className={styles.panel}
      style={
        anchorPos
          ? { left: `${anchorPos.left}px`, bottom: `${anchorPos.bottom}px`, width: `${anchorPos.width}px` }
          : undefined
      }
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
