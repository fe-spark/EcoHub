"use client";

import React, { useState } from "react";
import { Popconfirm } from "antd";
import {
  ClockCircleOutlined,
  DeleteOutlined,
  DesktopOutlined,
  MobileOutlined,
  PlayCircleFilled,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { FALLBACK_IMG } from "@/lib/fallbackImg";
import type { HistoryRecord } from "@/lib/historyStorage";
import styles from "./HistoryCard.module.less";

function getProgressPercent(curr?: number, total?: number): number {
  if (!curr || !total || total <= 0) return 0;
  return Math.min(100, Math.max(1, Math.floor((curr / total) * 100)));
}

export default function HistoryCard({
  item,
  showDevice = true,
  favorite = false,
  onOpen,
  selection,
  onDelete,
}: {
  item: HistoryRecord;
  showDevice?: boolean;
  favorite?: boolean;
  onOpen: (link: string) => void;
  selection?: { ids: string[]; toggle: (id: string) => void };
  onDelete: (id: string | number) => void | Promise<void>;
}) {
  const [imgError, setImgError] = useState(false);
  const percent = getProgressPercent(item.currentTime, item.duration);
  const hasValidTime = Number.isFinite(item.timeStamp) && item.timeStamp > 0;
  const coverSrc = imgError || !item.picture ? FALLBACK_IMG : item.picture;

  return (
    <article className={styles.card} onClick={() => selection ? selection.toggle(String(item.id)) : !item.unavailable && onOpen(item.link)} style={item.unavailable ? { cursor: "default" } : undefined}>
      <div className={styles.coverBox}>
        {/* 封面来自历史缓存动态地址 */}
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img
          src={coverSrc}
          alt={item.name}
          className={styles.coverImg}
          referrerPolicy="no-referrer"
          loading="lazy"
          onError={() => setImgError(true)}
        />
        <div className={styles.coverShade} />

        {showDevice && <span className={styles.deviceBadge} title={item.devices ? "移动端" : "桌面端"}>
          {item.devices ? <MobileOutlined /> : <DesktopOutlined />}
        </span>}

        {selection ? <input type="checkbox" aria-label={`选择 ${item.name}`} checked={selection.ids.includes(String(item.id))}
          onClick={(event) => event.stopPropagation()} onChange={() => selection.toggle(String(item.id))}
          style={{position:"absolute",right:8,top:8,width:22,height:22,zIndex:3}} /> : <div className={styles.deleteAction} onClick={(e) => e.stopPropagation()}>
          <Popconfirm
            title={favorite ? "取消收藏？" : "删除记录？"}
            onConfirm={() => onDelete(item.id)}
            okText="确定"
            cancelText="取消"
          >
            <button
              type="button"
              className={styles.deleteBtn}
              aria-label={`${favorite ? "取消收藏" : "删除"} ${item.name}`}
            >
              <DeleteOutlined />
            </button>
          </Popconfirm>
        </div>}

        {!item.unavailable && <div className={styles.coverPlayIcon} aria-hidden>
          <PlayCircleFilled />
        </div>}

        {!favorite && <div className={styles.coverMeta}>
          <span className={styles.episodeText}>{item.episode || "正片"}</span>
          {percent > 0 && <span className={styles.percentText}>{percent}%</span>}
        </div>}

        {percent > 0 && (
          <div className={styles.progressTrack} aria-hidden>
            <div className={styles.progressFill} style={{ width: `${percent}%` }} />
          </div>
        )}
      </div>

      <div className={styles.cardBody}>
        <h3 className={styles.cardTitle} title={item.name}>
          {selection || item.unavailable ? item.name : <a href={item.link} style={{ color: "inherit" }} onClick={(event) => {
            event.stopPropagation();
            if (!event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
              event.preventDefault();
              onOpen(item.link);
            }
          }}>{item.name}</a>}
        </h3>
        <div className={styles.cardSub}>
          {item.sourceName ? (
            <span className={styles.sourceTag}>{item.sourceName}</span>
          ) : null}
          {hasValidTime ? (
            <span className={styles.timeText}>
              <ClockCircleOutlined />
              <span>{dayjs(item.timeStamp).format("MM-DD HH:mm")}</span>
            </span>
          ) : null}
        </div>
        {!favorite && <div className={styles.mobileProgressRow}>
          <span>{item.episode || "正片"}</span>
          {percent > 0 ? <span className={styles.mobilePercent}>{percent}%</span> : null}
        </div>}
      </div>
    </article>
  );
}
