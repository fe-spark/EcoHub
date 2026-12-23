"use client";

import React, { useRef } from "react";
import { createPortal } from "react-dom";
import { CheckOutlined, CloseOutlined, LoadingOutlined, ReloadOutlined } from "@ant-design/icons";
import {
  compactDanmakuReason,
  filterDanmakuCandidatesByEpisodes,
  matchesDanmakuAnime,
  type DanmakuAnimeRef,
  type DanmakuCandidate,
  type DanmakuMeta,
} from "../danmaku/status";
import { usePlayerPopover } from "../usePlayerPopover";
import styles from "./index.module.less";

interface DanmakuCandidatePanelProps {
  open: boolean;
  loading: boolean;
  loadingTarget?: DanmakuAnimeRef | null;
  episode: number;
  totalEpisodes?: number;
  meta: DanmakuMeta | null;
  hasManualSelection: boolean;
  container: HTMLElement | null;
  anchorEl: HTMLElement | null;
  onSelect: (candidate: DanmakuCandidate) => void;
  onResetAuto: () => void;
  onRetry: () => void;
  onClose: () => void;
  onHoverChange?: (hovered: boolean) => void;
}

const DanmakuCandidatePanel: React.FC<DanmakuCandidatePanelProps> = ({
  open,
  loading,
  loadingTarget,
  episode,
  totalEpisodes,
  meta,
  hasManualSelection,
  container,
  anchorEl,
  onSelect,
  onResetAuto,
  onRetry,
  onClose,
  onHoverChange,
}) => {
  const panelRef = useRef<HTMLDivElement>(null);
  const pos = usePlayerPopover({
    open,
    container,
    anchorEl,
    panelRef,
    maxWidth: 320,
    onClose,
  });

  if (!open || !container) return null;

  const metaAnime: DanmakuAnimeRef | null = meta
    ? { animeId: meta.matchedAnimeId, animeTitle: meta.matchedAnime }
    : null;
  const validCandidates = (meta?.candidates ?? []).filter(
    (item) => Boolean(item.episodeId && item.episodeId > 0),
  );
  const candidates = filterDanmakuCandidatesByEpisodes(
    validCandidates,
    totalEpisodes,
    loadingTarget ?? metaAnime,
  );
  const isError = meta?.networkStatus === "error";
  const hasAttemptedCandidate = candidates.some(
    (item) => meta?.networkStatus !== "ok" && matchesDanmakuAnime(item, metaAnime),
  );
  const unmatchedHint =
    meta && meta.networkStatus !== "ok" && meta.networkReason
      ? compactDanmakuReason(meta.networkReason)
      : "";

  return createPortal(
    <div
      ref={panelRef}
      className={styles.panel}
      style={
        pos
          ? {
              left: `${pos.left}px`,
              bottom: `${pos.bottom}px`,
              width: `${pos.width}px`,
              maxHeight: `${pos.maxHeight}px`,
            }
          : undefined
      }
      role="dialog"
      aria-label="弹幕作品"
      onMouseEnter={() => onHoverChange?.(true)}
      onMouseLeave={() => onHoverChange?.(false)}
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

      {unmatchedHint && (
        <div className={`${styles.statusHint} ${isError ? styles.statusHintError : ""}`}>
          <span>{unmatchedHint}</span>
          {(isError || hasAttemptedCandidate) && candidates.length > 0 && (
            <button type="button" className={styles.hintRetryBtn} disabled={loading} onClick={onRetry}>
              {loading ? "重试中…" : "重试"}
            </button>
          )}
        </div>
      )}

      <div className={styles.list}>
        {candidates.length === 0 ? (
          <div className={styles.empty}>
            <div className={styles.emptyText}>
              {loading ? "正在加载弹幕…" : isError ? "弹幕加载失败，暂无候选作品" : "暂无候选作品"}
            </div>
            <button
              type="button"
              className={styles.emptyRetryBtn}
              disabled={loading}
              onClick={onRetry}
            >
              <ReloadOutlined spin={loading} />
              <span>{loading ? "加载中…" : isError ? "重试" : "重新加载"}</span>
            </button>
          </div>
        ) : (
          candidates.map((item, idx) => {
            const matched = matchesDanmakuAnime(item, metaAnime);
            const itemLoading = loading && matchesDanmakuAnime(item, loadingTarget);
            const active = !loading && meta?.networkStatus === "ok" && matched;
            const attempted = !loading && meta?.networkStatus !== "ok" && matched;
            const epText = item.episodeTitle || `第${episode}集`;

            return (
              <button
                key={`${item.animeId || 0}-${item.animeTitle}-${idx}`}
                type="button"
                disabled={loading}
                className={`${styles.item} ${itemLoading ? styles.itemLoading : ""} ${active ? styles.itemActive : ""} ${attempted ? styles.itemAttempted : ""}`}
                onClick={() => onSelect(item)}
              >
                <div className={styles.itemBody}>
                  <div className={styles.itemTitle} title={item.animeTitle}>
                    {item.animeTitle}
                  </div>
                  <div className={styles.itemSub}>
                    <span>{item.episodeCount} 集</span>
                    <span className={styles.dot}>·</span>
                    <span className={styles.epText}>{epText}</span>
                  </div>
                </div>
                {itemLoading && <LoadingOutlined spin className={styles.loadingIcon} />}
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
