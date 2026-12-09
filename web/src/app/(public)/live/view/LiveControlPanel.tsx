"use client";

import React from "react";
import { Switch } from "antd";
import {
  LeftOutlined,
  ReloadOutlined,
  RightOutlined,
  ThunderboltOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import { formatProbeLabel, type SourceProbeResult } from "@/lib/playSourceProbe";
import { isMixedHttpStream, type LiveProbeStream } from "./useLiveProbe";
import type { LiveChannelItem } from "./types";
import styles from "./LiveControlPanel.module.less";

interface LiveControlPanelProps {
  activeChannel: LiveChannelItem | null;
  currentStream: LiveProbeStream | null;
  streamIndex: number;
  preferEnabled: boolean;
  isProbing: boolean;
  probingIndexes: number[];
  probeByIndex: Record<number, SourceProbeResult | undefined>;
  bestIndex: number | null;
  canPrevChannel: boolean;
  canNextChannel: boolean;
  onPrevChannel: () => void;
  onNextChannel: () => void;
  onSelectStream: (idx: number) => void;
  onTogglePrefer: (checked: boolean) => void;
  onManualProbe: () => void;
  onReconnect: () => void;
}

export default function LiveControlPanel({
  activeChannel,
  currentStream,
  streamIndex,
  preferEnabled,
  isProbing,
  probingIndexes,
  probeByIndex,
  bestIndex,
  canPrevChannel,
  canNextChannel,
  onPrevChannel,
  onNextChannel,
  onSelectStream,
  onTogglePrefer,
  onManualProbe,
  onReconnect,
}: LiveControlPanelProps) {
  const hasHttpsStream = activeChannel
    ? activeChannel.streams.some((s) => !isMixedHttpStream(s.url))
    : false;

  return (
    <aside className={styles.panelWrapper}>
      <div className={styles.panel}>
        {activeChannel ? (
          <>
            <div className={styles.panelHeader}>
              <div className={styles.channelIdentity}>
                {activeChannel.logo ? (
                  <img
                    src={activeChannel.logo}
                    alt={activeChannel.name}
                    className={styles.channelLogo}
                    onError={(e) => {
                      e.currentTarget.style.display = "none";
                    }}
                  />
                ) : (
                  <span className={styles.logoFallback}>
                    <VideoCameraOutlined />
                  </span>
                )}
                <div className={styles.channelMeta}>
                  <div className={styles.channelTitleRow}>
                    <span className={styles.liveDot} aria-hidden="true" />
                    <h2 className={styles.channelName}>{activeChannel.name}</h2>
                  </div>
                  <div className={styles.channelSubRow}>
                    {activeChannel.groupName ? (
                      <span className={styles.groupBadge}>{activeChannel.groupName}</span>
                    ) : null}
                    <span className={styles.streamCountText}>
                      共 {activeChannel.streams.length} 条线路
                    </span>
                  </div>
                </div>
              </div>

              <div className={styles.quickNav}>
                <button
                  type="button"
                  className={styles.navBtn}
                  onClick={onPrevChannel}
                  disabled={!canPrevChannel}
                  title="上一频道"
                >
                  <LeftOutlined />
                  <span>上一台</span>
                </button>
                <button
                  type="button"
                  className={styles.navBtn}
                  onClick={onNextChannel}
                  disabled={!canNextChannel}
                  title="下一频道"
                >
                  <span>下一台</span>
                  <RightOutlined />
                </button>
                {currentStream && (
                  <button
                    type="button"
                    className={styles.navBtn}
                    onClick={onReconnect}
                    title="重新连接当前线路"
                  >
                    <ReloadOutlined />
                    <span>重连</span>
                  </button>
                )}
              </div>
            </div>

            <div className={styles.probeToolbar}>
              <span className={styles.sectionLabel}>播放线路</span>
              <div className={styles.probeActions}>
                <label className={styles.preferLabel}>
                  <span>自动优选</span>
                  <Switch size="small" checked={preferEnabled} onChange={onTogglePrefer} />
                </label>
                {hasHttpsStream && (
                  <button
                    type="button"
                    className={styles.probeBtn}
                    disabled={isProbing}
                    onClick={onManualProbe}
                  >
                    <ThunderboltOutlined spin={isProbing} />
                    <span>{isProbing ? "测速中" : "测速"}</span>
                  </button>
                )}
              </div>
            </div>

            <div className={styles.streamScroll}>
              {activeChannel.streams.map((st, idx) => {
                const probe = probeByIndex[idx];
                const testing = probingIndexes.includes(idx) && !probe;
                const mixed = isMixedHttpStream(st.url);
                const probeLabel = mixed ? "HTTP 拦截" : formatProbeLabel(probe, testing);
                const isBest =
                  activeChannel.streams.length > 1 &&
                  bestIndex === idx &&
                  probe?.status === "ok";
                const badgeToneClass = mixed
                  ? styles.badgeBad
                  : isBest
                    ? styles.badgeBest
                    : probe?.status === "ok"
                      ? styles.badgeOk
                      : probe?.status === "timeout" || probe?.status === "unreachable"
                        ? styles.badgeBad
                        : styles.badgePending;
                const isActive = idx === streamIndex;

                return (
                  <button
                    key={`${st.sourceId}-${st.url}-${idx}`}
                    type="button"
                    className={`${styles.streamCard} ${isActive ? styles.streamCardActive : ""}`}
                    onClick={() => onSelectStream(idx)}
                  >
                    <div className={styles.streamCardMain}>
                      <span className={styles.streamIndex}>线路 {idx + 1}</span>
                      {st.sourceName ? (
                        <span className={styles.streamSource}>{st.sourceName}</span>
                      ) : null}
                    </div>
                    {probeLabel ? (
                      <span className={`${styles.streamBadge} ${badgeToneClass}`}>
                        {probeLabel}
                      </span>
                    ) : isActive ? (
                      <span className={styles.activeTag}>当前</span>
                    ) : null}
                  </button>
                );
              })}
            </div>
          </>
        ) : (
          <div className={styles.emptyPanel}>
            <VideoCameraOutlined className={styles.emptyIcon} />
            <span>请选择下方频道开始观看</span>
          </div>
        )}
      </div>
    </aside>
  );
}
