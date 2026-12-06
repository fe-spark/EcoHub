"use client";

import React, { useEffect, useState } from "react";
import {
  DeleteOutlined,
  LinkOutlined,
  PlayCircleFilled,
  PlayCircleOutlined,
  SafetyCertificateOutlined,
} from "@ant-design/icons";
import VideoPlayer from "@/components/public/VideoPlayer";
import { useAppMessage } from "@/lib/useAppMessage";
import styles from "./index.module.less";

const CUSTOM_STREAM_HISTORY_KEY = "ecohub_custom_stream_history";
const MAX_STREAM_HISTORY = 6;
const STREAM_URL_PATTERN = /^https?:\/\/[^\s]+\.(m3u8|mp4)(\?[^\s]*)?$/i;

interface StreamHistoryItem {
  url: string;
  label: string;
  updatedAt: number;
}

function deriveStreamLabel(url: string): string {
  try {
    const parsed = new URL(url);
    const filename = parsed.pathname.split("/").filter(Boolean).pop();
    return filename ? `${parsed.hostname} · ${filename}` : parsed.hostname;
  } catch {
    return url;
  }
}

function readStreamHistory(): StreamHistoryItem[] {
  if (typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(CUSTOM_STREAM_HISTORY_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.slice(0, MAX_STREAM_HISTORY) : [];
  } catch {
    return [];
  }
}

function writeStreamHistory(list: StreamHistoryItem[]) {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(
      CUSTOM_STREAM_HISTORY_KEY,
      JSON.stringify(list.slice(0, MAX_STREAM_HISTORY)),
    );
  } catch {}
}

export default function CustomPlayPageView() {
  const { message } = useAppMessage();
  const [url, setUrl] = useState("");
  const [currentUrl, setCurrentUrl] = useState("");
  const [playSeq, setPlaySeq] = useState(0);
  const [recentStreams, setRecentStreams] = useState<StreamHistoryItem[]>([]);

  useEffect(() => {
    setRecentStreams(readStreamHistory());
  }, []);

  const playStream = (rawUrl: string) => {
    const trimmed = rawUrl.trim();
    if (!STREAM_URL_PATTERN.test(trimmed)) {
      message.error("请输入有效的 .mp4 或 .m3u8 链接");
      return;
    }

    setUrl(trimmed);
    setCurrentUrl(trimmed);
    setPlaySeq((n) => n + 1);

    const nextItem: StreamHistoryItem = {
      url: trimmed,
      label: deriveStreamLabel(trimmed),
      updatedAt: Date.now(),
    };
    const nextList = [
      nextItem,
      ...recentStreams.filter((item) => item.url !== trimmed),
    ].slice(0, MAX_STREAM_HISTORY);
    setRecentStreams(nextList);
    writeStreamHistory(nextList);
  };

  const clearRecent = () => {
    setRecentStreams([]);
    if (typeof window !== "undefined") {
      try {
        window.localStorage.removeItem(CUSTOM_STREAM_HISTORY_KEY);
      } catch {}
    }
  };

  return (
    <div className={styles.container}>
      <header className={styles.header}>
        <div className={styles.titleGroup}>
          <span className={styles.titleIcon}>
            <LinkOutlined />
          </span>
          <h1 className={styles.title}>流媒体播放台</h1>
        </div>
        <span className={styles.formatBadge}>
          <SafetyCertificateOutlined />
          <span>HLS · MP4</span>
        </span>
      </header>

      <div className={styles.urlBar}>
        <input
          type="url"
          placeholder="输入 .m3u8 或 .mp4 链接（支持鉴权参数）"
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && playStream(url)}
          aria-label="流媒体播放地址"
        />
        <button
          type="button"
          className={styles.playSubmitBtn}
          onClick={() => playStream(url)}
        >
          <PlayCircleFilled />
          <span>播放</span>
        </button>
      </div>

      <div className={styles.playerArea}>
        {currentUrl ? (
          <VideoPlayer key={`${currentUrl}:${playSeq}`} src={currentUrl} autoplay />
        ) : (
          <div className={styles.placeholder}>
            <PlayCircleOutlined className={styles.placeholderIcon} />
            <p className={styles.placeholderText}>输入流地址开始播放</p>
          </div>
        )}
      </div>

      {recentStreams.length > 0 && (
        <section className={styles.recentSection} aria-label="最近解析记录">
          <div className={styles.recentHeader}>
            <span className={styles.recentTitle}>最近播放</span>
            <button
              type="button"
              className={styles.clearBtn}
              onClick={clearRecent}
              aria-label="清空记录"
            >
              <DeleteOutlined />
              <span>清空</span>
            </button>
          </div>
          <div className={styles.recentGrid}>
            {recentStreams.map((item) => (
              <button
                key={item.url}
                type="button"
                className={styles.recentCard}
                onClick={() => playStream(item.url)}
              >
                <div className={styles.recentInfo}>
                  <span className={styles.recentLabel}>{item.label}</span>
                  <span className={styles.recentUrl}>{item.url}</span>
                </div>
                <span className={styles.recentPlayBadge}>
                  <PlayCircleFilled />
                </span>
              </button>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
