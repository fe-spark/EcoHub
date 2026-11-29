"use client";

import { useState, useEffect, useRef, useCallback } from "react";
import {
  FireOutlined,
  LeftOutlined,
  RightOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import { resolvePlayEntryPath } from "@/lib/playNavigation";
import styles from "./HotCharts.module.less";

export interface RecommendPublicItem {
  id: number | string;
  name: string;
  picture?: string;
  year?: string;
  area?: string;
  cName?: string;
  remarks?: string;
  doubanScore?: string;
  rank: number;
}

export interface RecommendSectionNavChild {
  id: string;
  pid: string;
  name: string;
}

export interface RecommendSectionNav {
  id: string;
  name: string;
  show: boolean;
  children?: RecommendSectionNavChild[];
}

export interface RecommendSection {
  id: string;
  kind?: "recommend" | "category";
  title: string;
  autoSync?: boolean;
  syncChartKey?: string;
  categoryId?: number;
  nav?: RecommendSectionNav;
  items: RecommendPublicItem[];
  hot?: Array<{
    id: string | number;
    name: string;
    picture?: string;
    year?: string;
    cName?: string;
    area?: string;
    remarks?: string;
  }>;
}

function RecommendPoster({ src, alt }: { src?: string; alt: string }) {
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setFailed(false);
  }, [src]);

  if (!src || failed) {
    return (
      <div className={styles.posterFallback}>
        <VideoCameraOutlined style={{ fontSize: 22 }} />
        <span>{alt}</span>
      </div>
    );
  }

  return (
    /* 封面来自采集源动态地址，保持原生 img */
    /* eslint-disable-next-line @next/next/no-img-element */
    <img
      src={src}
      alt={alt}
      loading="lazy"
      className={styles.posterImg}
      onError={() => setFailed(true)}
    />
  );
}

function getRankToneClass(rank: number) {
  if (rank === 1) return styles.rankGold;
  if (rank === 2) return styles.rankSilver;
  if (rank === 3) return styles.rankBronze;
  return "";
}

export function RecommendSectionRow({ section }: { section: RecommendSection }) {
  const { navigate } = useContentNavigate();
  const trackRef = useRef<HTMLDivElement | null>(null);
  const [canPrev, setCanPrev] = useState(false);
  const [canNext, setCanNext] = useState(false);

  const items = (section.items || []).slice(0, 12);

  const syncScrollState = useCallback(() => {
    const el = trackRef.current;
    if (!el) return;
    const maxScroll = el.scrollWidth - el.clientWidth;
    setCanPrev(el.scrollLeft > 4);
    setCanNext(maxScroll > 4 && el.scrollLeft < maxScroll - 4);
  }, []);

  useEffect(() => {
    syncScrollState();
    window.addEventListener("resize", syncScrollState);
    return () => window.removeEventListener("resize", syncScrollState);
  }, [syncScrollState, items.length]);

  const scrollTrack = (dir: -1 | 1) => {
    const el = trackRef.current;
    if (!el) return;
    const step = Math.max(260, el.clientWidth);
    el.scrollBy({ left: dir * step, behavior: "smooth" });
  };

  if (items.length === 0) {
    return null;
  }

  return (
    <section
      key={section.id}
      className={styles.section}
      aria-label={section.title}
    >
      <div className={styles.header}>
        <div className={styles.titleGroup}>
          <FireOutlined className={styles.icon} />
          <h2 className={styles.title}>{section.title}</h2>
          <span className={styles.subTag}>
            {section.syncChartKey ? "豆瓣口碑榜" : "精选推荐"}
          </span>
        </div>

        <div className={styles.navControls} aria-label="翻页控制">
          <button
            type="button"
            className={styles.navBtn}
            onClick={() => scrollTrack(-1)}
            disabled={!canPrev}
            aria-label="上一批"
          >
            <LeftOutlined />
          </button>
          <button
            type="button"
            className={styles.navBtn}
            onClick={() => scrollTrack(1)}
            disabled={!canNext}
            aria-label="下一批"
          >
            <RightOutlined />
          </button>
        </div>
      </div>

      <div
        ref={trackRef}
        className={styles.track}
        onScroll={syncScrollState}
      >
        {items.map((item, idx) => {
          const metaParts = [item.year, item.area, item.cName]
            .map((v) => String(v || "").trim())
            .filter(Boolean);
          const rankTone = getRankToneClass(item.rank);

          return (
            <button
              key={`${section.id}-${item.id}-${idx}`}
              type="button"
              className={styles.card}
              onClick={() =>
                navigate(
                  resolvePlayEntryPath(String(item.id)),
                  "进入播放页...",
                )
              }
            >
              <span className={`${styles.mobileRank} ${rankTone}`}>
                {item.rank}
              </span>

              <div className={styles.stageBox}>
                <span
                  aria-hidden
                  className={`${styles.giantRank} ${
                    item.rank >= 10 ? styles.giantRankDouble : ""
                  } ${rankTone}`}
                >
                  {item.rank}
                </span>

                <div className={styles.posterWrap}>
                  <RecommendPoster src={item.picture} alt={item.name} />
                  {item.doubanScore ? (
                    <span className={styles.scoreBadge}>★ {item.doubanScore}</span>
                  ) : null}
                  {item.remarks ? (
                    <div className={styles.remarksBar}>{item.remarks}</div>
                  ) : null}
                </div>
              </div>

              <div className={styles.cardInfo}>
                <div className={styles.cardTitle} title={item.name}>
                  {item.name}
                </div>
                <div className={styles.cardSubRow}>
                  {item.doubanScore ? (
                    <span className={styles.mobileScore}>★ {item.doubanScore}</span>
                  ) : null}
                  <span className={styles.cardMeta}>
                    {metaParts.slice(0, 2).join(" · ") || "豆瓣佳作"}
                  </span>
                </div>
                {item.remarks ? (
                  <div className={styles.mobileRemark}>{item.remarks}</div>
                ) : null}
              </div>
            </button>
          );
        })}
      </div>
    </section>
  );
}
