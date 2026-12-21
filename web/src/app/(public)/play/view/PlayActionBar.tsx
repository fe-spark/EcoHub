"use client";

import React, { type ReactNode } from "react";
import { PlayCircleOutlined, StepForwardOutlined } from "@ant-design/icons";
import styles from "./PlayActionBar.module.less";

interface PlayActionBarProps {
  currentEpisodeName?: string;
  playingSourceName?: string;
  autoplay: boolean;
  hasNext: boolean;
  actions?: ReactNode;
  onToggleAutoplay: () => void;
  onPlayNext: () => void;
}

/**
 * 播放器底部动作条：承接当前播放状态展示与连播、下一集快捷操作，同时自然拉高左栏以扩展右侧选集区可视空间。
 */
export default function PlayActionBar({
  currentEpisodeName,
  playingSourceName,
  autoplay,
  hasNext,
  actions,
  onToggleAutoplay,
  onPlayNext,
}: PlayActionBarProps) {
  return (
    <div className={styles.actionBar}>
      <div className={styles.statusGroup}>
        <span className={styles.statusDot} aria-hidden="true" />
        <span className={styles.statusLabel}>正在播放</span>
        {currentEpisodeName ? (
          <span className={styles.episodeBadge} title={currentEpisodeName}>
            {currentEpisodeName}
          </span>
        ) : null}
        {playingSourceName ? (
          <span className={styles.sourceName} title={playingSourceName}>
            · {playingSourceName}
          </span>
        ) : null}
      </div>

      <div className={styles.controls}>
        {actions}
        <button
          type="button"
          className={`${styles.actionBtn} ${autoplay ? styles.active : ""}`}
          aria-pressed={autoplay}
          onClick={onToggleAutoplay}
        >
          <PlayCircleOutlined />
          <span>{autoplay ? "连播 开" : "连播 关"}</span>
        </button>

        {hasNext ? (
          <button
            type="button"
            className={`${styles.actionBtn} ${styles.nextBtn}`}
            onClick={onPlayNext}
          >
            <StepForwardOutlined />
            <span>下一集</span>
          </button>
        ) : null}
      </div>
    </div>
  );
}
