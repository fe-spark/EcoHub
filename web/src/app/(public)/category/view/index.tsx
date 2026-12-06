"use client";

import React, { useEffect, useRef, useState } from "react";
import { Empty } from "antd";
import {
  FireOutlined,
  LeftOutlined,
  RightOutlined,
  SlidersOutlined,
  SyncOutlined,
  ThunderboltOutlined,
} from "@ant-design/icons";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import FilmList from "@/components/public/FilmList";
import EmptyCollectGuide from "@/components/public/EmptyCollectGuide";
import styles from "./index.module.less";

interface CategoryChild {
  id: number | string;
  pid?: number | string;
  name: string;
  show?: boolean;
}

interface CategoryData {
  title?: {
    id?: number | string;
    name?: string;
    pid?: number;
    children?: CategoryChild[];
  };
  indexReady?: boolean;
  content?: {
    news?: any[];
    top?: any[];
    recent?: any[];
  };
}

/**
 * 二级类别单行轨道：支持横向滚动、两端溢出渐隐提示及左右箭头点击滚动。
 */
function SubCategoryRail({
  subCategories,
  onSelect,
}: {
  subCategories: CategoryChild[];
  onSelect: (childId: number | string) => void;
}) {
  const navRef = useRef<HTMLElement | null>(null);
  const [scrollState, setScrollState] = useState({ canLeft: false, canRight: false });

  useEffect(() => {
    const navEl = navRef.current;
    if (!navEl) {
      return;
    }

    const syncOverflow = () => {
      const canLeft = navEl.scrollLeft > 2;
      const canRight = navEl.scrollWidth - navEl.clientWidth - navEl.scrollLeft > 2;
      setScrollState((prev) =>
        prev.canLeft === canLeft && prev.canRight === canRight ? prev : { canLeft, canRight },
      );
    };

    syncOverflow();
    navEl.addEventListener("scroll", syncOverflow, { passive: true });

    if (typeof ResizeObserver === "undefined") {
      window.addEventListener("resize", syncOverflow);
      return () => {
        navEl.removeEventListener("scroll", syncOverflow);
        window.removeEventListener("resize", syncOverflow);
      };
    }

    const observer = new ResizeObserver(syncOverflow);
    observer.observe(navEl);
    return () => {
      navEl.removeEventListener("scroll", syncOverflow);
      observer.disconnect();
    };
  }, [subCategories]);

  const scrollByStep = (direction: -1 | 1) => {
    const navEl = navRef.current;
    if (!navEl) {
      return;
    }
    const step = Math.max(180, Math.round(navEl.clientWidth * 0.65));
    navEl.scrollBy({ left: direction * step, behavior: "smooth" });
  };

  const maskClass =
    scrollState.canLeft && scrollState.canRight
      ? styles.subNavMaskBoth
      : scrollState.canRight
        ? styles.subNavMaskRight
        : scrollState.canLeft
          ? styles.subNavMaskLeft
          : "";

  return (
    <div className={styles.subNavWrap}>
      {scrollState.canLeft && (
        <button
          type="button"
          className={styles.scrollArrowBtn}
          aria-label="向左滚动子分类"
          onClick={() => scrollByStep(-1)}
        >
          <LeftOutlined />
        </button>
      )}

      <nav
        ref={navRef}
        className={`${styles.subNav} ${maskClass}`}
        aria-label="子分类快捷入口"
      >
        {subCategories.map((child) => (
          <button
            key={child.id}
            type="button"
            className={styles.subNavBtn}
            onClick={() => onSelect(child.id)}
          >
            {child.name}
          </button>
        ))}
      </nav>

      {scrollState.canRight && (
        <button
          type="button"
          className={styles.scrollArrowBtn}
          aria-label="向右查看更多子分类"
          onClick={() => scrollByStep(1)}
        >
          <RightOutlined />
        </button>
      )}
    </div>
  );
}

export default function CategoryPageView({
  data,
  pid,
}: {
  data: CategoryData;
  pid: string;
}) {
  const { title, content, indexReady } = data || {};
  const { navigate } = useContentNavigate();
  const categoryName = title?.name || "分类";
  const isIndexNotReady = indexReady === false;

  const newsList = Array.isArray(content?.news) ? content.news : [];
  const topList = Array.isArray(content?.top) ? content.top : [];
  const recentList = Array.isArray(content?.recent) ? content.recent : [];
  const hasMovies = newsList.length > 0 || topList.length > 0 || recentList.length > 0;

  const subCategories = (Array.isArray(title?.children) ? title.children : []).filter(
    (child) => child && child.show !== false && Number(child.id) > 0,
  );

  const renderSection = (
    titleStr: string,
    icon: React.ReactNode,
    list: any[],
    sort: string,
    options?: { mobileScroll?: boolean; showRankBadge?: boolean; actionLabel?: string },
  ) => {
    if (list.length === 0) {
      return null;
    }
    return (
      <section className={styles.section} aria-label={titleStr}>
        <div className={styles.sectionHeader}>
          <div className={styles.titleMain}>
            <span className={styles.sectionIcon}>{icon}</span>
            <h2 className={styles.titleText}>{titleStr}</h2>
          </div>
          <button
            type="button"
            className={styles.moreLink}
            onClick={() =>
              navigate(
                `/category/filter?pid=${encodeURIComponent(pid)}&Sort=${encodeURIComponent(sort)}`,
                "片库加载中...",
              )
            }
          >
            <span>{options?.actionLabel || "更多"}</span>
            <RightOutlined className={styles.arrowIcon} />
          </button>
        </div>
        <FilmList
          list={list}
          col={6}
          mobileScroll={options?.mobileScroll}
          showRankBadge={options?.showRankBadge}
        />
      </section>
    );
  };

  return (
    <div className={styles.container}>
      {/* 频道页头：桌面端标题、单行子分类胶囊与全部片库按钮保持同一水平行 */}
      <header className={styles.channelBar}>
        <h1 className={styles.channelTitle}>{categoryName}</h1>

        {hasMovies && subCategories.length > 0 && (
          <SubCategoryRail
            key={pid}
            subCategories={subCategories}
            onSelect={(childId) =>
              navigate(
                `/category/filter?pid=${encodeURIComponent(pid)}&Category=${encodeURIComponent(String(childId))}`,
                "片库筛选中...",
              )
            }
          />
        )}

        <div className={styles.channelActions}>
          <button
            type="button"
            className={styles.libraryBtn}
            onClick={() =>
              navigate(`/category/filter?pid=${encodeURIComponent(pid)}`, "片库加载中...")
            }
          >
            <SlidersOutlined />
            <span>全部片库</span>
            <RightOutlined className={styles.modeArrow} />
          </button>
        </div>
      </header>

      {/* 内容板块 */}
      <div className={styles.content}>
        {hasMovies ? (
          <>
            {renderSection("最新上映", <ThunderboltOutlined />, newsList.slice(0, 12), "year", {
              mobileScroll: true,
              actionLabel: "更多",
            })}
            {renderSection("热度排行", <FireOutlined />, topList.slice(0, 12), "hits", {
              mobileScroll: true,
              showRankBadge: true,
              actionLabel: "完整榜单",
            })}
            {renderSection(
              "最近更新",
              <SyncOutlined />,
              recentList.slice(0, 18),
              "update_stamp",
              { actionLabel: "全部" },
            )}
          </>
        ) : isIndexNotReady ? (
          <EmptyCollectGuide
            compact
            badgeText={`${categoryName} · 待采集`}
            title="片库尚未同步"
            description={`前往采集中心同步「${categoryName}」片源后即可浏览。`}
          />
        ) : (
          <div className={styles.emptyState}>
            <Empty description={`「${categoryName}」暂无影片`} />
          </div>
        )}
      </div>
    </div>
  );
}
