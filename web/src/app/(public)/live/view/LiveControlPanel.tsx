"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import { Spin, Switch } from "antd";
import {
  LeftOutlined,
  LoadingOutlined,
  ReloadOutlined,
  RightOutlined,
  ThunderboltOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { formatProbeLabel, type SourceProbeResult } from "@/lib/playSourceProbe";
import LiveChannelLogo from "./LiveChannelLogo";
import { isMixedHttpStream, type LiveProbeStream } from "./useLiveProbe";
import type { LiveChannelItem, LiveEpgNow, LiveEpgProgram } from "./types";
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
  epgNow?: LiveEpgNow;
  programs: LiveEpgProgram[];
  epgLoading: boolean;
  epgFocusToken?: number;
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
  epgNow,
  programs,
  epgLoading,
  epgFocusToken = 0,
  onPrevChannel,
  onNextChannel,
  onSelectStream,
  onTogglePrefer,
  onManualProbe,
  onReconnect,
}: LiveControlPanelProps) {
  const [panelTab, setPanelTab] = useState<"streams" | "epg">("streams");
  const [nowSec, setNowSec] = useState(0);
  const epgScrollRef = useRef<HTMLDivElement | null>(null);
  const activeEpgRowRef = useRef<HTMLDivElement | null>(null);
  const autoScrolledKeyRef = useRef("");
  const activeChannelKey = activeChannel?.key ?? "";

  useEffect(() => {
    if (panelTab !== "epg") return;
    const tick = () => setNowSec(Math.floor(Date.now() / 1000));
    tick();
    const timer = window.setInterval(tick, 30000);
    return () => window.clearInterval(timer);
  }, [panelTab]);

  const activeProgramIdx = useMemo(
    () => (nowSec > 0 ? programs.findIndex((p) => p.start <= nowSec && nowSec < p.end) : -1),
    [programs, nowSec],
  );

  // 切到节目单、切台、节目单加载完成或本次播放开始时自动定位当前播出项，不打断手动浏览
  useEffect(() => {
    if (panelTab !== "epg") {
      autoScrolledKeyRef.current = "";
      return;
    }
    if (epgLoading || activeProgramIdx < 0) return;
    const activeProgram = programs[activeProgramIdx];
    const scrollKey = `${epgFocusToken}:${activeChannelKey}:${activeProgram?.start ?? activeProgramIdx}`;
    if (autoScrolledKeyRef.current === scrollKey) return;
    const container = epgScrollRef.current;
    const activeEl = activeEpgRowRef.current;
    if (!container || !activeEl) return;
    const cRect = container.getBoundingClientRect();
    const aRect = activeEl.getBoundingClientRect();
    const nextTop =
      container.scrollTop + (aRect.top - cRect.top) - (container.clientHeight - aRect.height) / 2;
    container.scrollTo({ top: Math.max(0, nextTop), behavior: "auto" });
    autoScrolledKeyRef.current = scrollKey;
  }, [panelTab, epgLoading, epgFocusToken, activeChannelKey, programs, activeProgramIdx]);
  const hasHttpsStream = activeChannel
    ? activeChannel.streams.some((s) => !isMixedHttpStream(s.url))
    : false;

  return (
    <section className={styles.panel} aria-label="播放控制">
      {activeChannel ? (
        <>
          <div className={styles.headerRow}>
            <div className={styles.channelIdentity}>
              <LiveChannelLogo src={activeChannel.logo} alt={activeChannel.name} size="sm" />
              <div className={styles.channelMeta}>
                <div className={styles.channelTitleRow}>
                  <span className={styles.liveDot} aria-hidden="true" />
                  <h2 className={styles.channelName}>{activeChannel.name}</h2>
                  {activeChannel.groupName ? (
                    <span className={styles.groupBadge}>{activeChannel.groupName}</span>
                  ) : null}
                </div>
                {epgNow?.current && (
                  <div className={styles.nowPlayingInline}>
                    <span className={styles.nowPlayingTitle}>{epgNow.current.title}</span>
                    <div className={styles.progressTrack}>
                      <div
                        className={styles.progressFill}
                        style={{
                          width: `${Math.min(100, Math.max(0, Math.round((epgNow.progress || 0) * 100)))}%`,
                        }}
                      />
                    </div>
                  </div>
                )}
              </div>
            </div>

            <div className={styles.quickNav}>
              <button
                type="button"
                className={styles.navBtn}
                onClick={onPrevChannel}
                disabled={!canPrevChannel}
                title="上一台 (↑)"
              >
                <LeftOutlined />
                <span>上一台</span>
              </button>
              <button
                type="button"
                className={styles.navBtn}
                onClick={onNextChannel}
                disabled={!canNextChannel}
                title="下一台 (↓)"
              >
                <span>下一台</span>
                <RightOutlined />
              </button>
              {currentStream && (
                <button
                  type="button"
                  className={styles.navBtn}
                  onClick={onReconnect}
                  title="重连"
                >
                  <ReloadOutlined />
                  <span>重连</span>
                </button>
              )}
            </div>
          </div>

          <div className={styles.toolbarRow}>
            <div className={styles.panelTabs}>
              <button
                type="button"
                className={`${styles.tabBtn} ${panelTab === "streams" ? styles.tabBtnActive : ""}`}
                onClick={() => setPanelTab("streams")}
              >
                线路 ({activeChannel.streams.length})
              </button>
              <button
                type="button"
                className={`${styles.tabBtn} ${panelTab === "epg" ? styles.tabBtnActive : ""}`}
                onClick={() => setPanelTab("epg")}
              >
                节目单{programs.length > 0 ? ` (${programs.length})` : ""}
              </button>
            </div>

            {panelTab === "streams" && (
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
                    {isProbing ? <LoadingOutlined spin /> : <ThunderboltOutlined />}
                    <span>{isProbing ? "测速中" : "测速"}</span>
                  </button>
                )}
              </div>
            )}
          </div>

          {panelTab === "streams" ? (
            <div className={styles.streamList}>
              {activeChannel.streams.map((st, idx) => {
                const probe = probeByIndex[idx];
                const testing = probingIndexes.includes(idx) && !probe;
                const mixed = isMixedHttpStream(st.url);
                const probeLabel = mixed
                  ? "协议不支持"
                  : probe?.status === "unreachable"
                    ? "不可播"
                    : formatProbeLabel(probe, testing);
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
                    key={`${st.url}-${idx}`}
                    type="button"
                    title={`线路 ${idx + 1}`}
                    className={`${styles.streamChip} ${isActive ? styles.streamChipActive : ""}`}
                    onClick={() => onSelectStream(idx)}
                  >
                    <span className={styles.streamIndex}>线路 {idx + 1}</span>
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
          ) : (
            <div ref={epgScrollRef} className={styles.epgScroll}>
              {epgLoading ? (
                <div className={styles.epgEmpty}>
                  <Spin size="small" />
                </div>
              ) : programs.length === 0 ? (
                <div className={styles.epgEmpty}>暂无节目单</div>
              ) : (
                programs.map((p, i) => {
                  const isCurrent = i === activeProgramIdx;
                  return (
                    <div
                      key={`${p.start}-${i}`}
                      ref={isCurrent ? activeEpgRowRef : undefined}
                      className={`${styles.epgRow} ${isCurrent ? styles.epgRowActive : ""}`}
                    >
                      <span className={styles.epgTime}>
                        {dayjs.unix(p.start).format("HH:mm")}
                      </span>
                      <span className={styles.epgTitle}>{p.title}</span>
                      {isCurrent && <span className={styles.epgBadge}>播出中</span>}
                    </div>
                  );
                })
              )}
            </div>
          )}
        </>
      ) : (
        <div className={styles.emptyPanel}>
          <VideoCameraOutlined className={styles.emptyIcon} />
          <span>请选择频道</span>
        </div>
      )}
    </section>
  );
}
