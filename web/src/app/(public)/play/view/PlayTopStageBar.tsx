"use client";

import React, { useEffect } from "react";
import {
  CompressOutlined,
  ExpandOutlined,
  HomeOutlined,
  RightOutlined,
} from "@ant-design/icons";
import { usePublicCategories } from "@/components/public/PublicCategoryContext";
import styles from "./index.module.less";

export interface PlayBreadcrumbData {
  rootId?: number;
  rootName?: string;
  subId?: number;
  subName?: string;
}

interface PlayTopStageBarProps {
  breadcrumb?: PlayBreadcrumbData;
  filmPid: number;
  filmCid: number;
  filmRawPid?: number;
  filmRawCid?: number;
  cName: string;
  filmName: string;
  episodeName?: string;
  theaterMode: boolean;
  onToggleTheater: () => void;
  onNavigate: (href: string, label?: string) => void;
}

/**
 * 播放页顶部舞台栏：优先使用后端按分类规则解析的规范层级，完整展示 首页 > 一级大类 > 二级分类 > 片名/集数，并联动高亮顶栏。
 */
export default function PlayTopStageBar({
  breadcrumb,
  filmPid,
  filmCid,
  filmRawPid = 0,
  filmRawCid = 0,
  cName,
  filmName,
  episodeName,
  theaterMode,
  onToggleTheater,
  onNavigate,
}: PlayTopStageBarProps) {
  const { navList, setActiveCategoryOverridePid } = usePublicCategories();

  const findNavByPid = (id: number) =>
    id > 0 ? navList.find((item) => String(item.id) === String(id)) : undefined;

  const apiRootId = Number(breadcrumb?.rootId) || 0;
  const apiRootName = String(breadcrumb?.rootName || "").trim();
  const apiSubId = Number(breadcrumb?.subId) || 0;
  const apiSubName = String(breadcrumb?.subName || "").trim();
  const hasApiBreadcrumb =
    apiRootId > 0 || Boolean(apiRootName) || apiSubId > 0 || Boolean(apiSubName);

  // 未提供规则解析结果时，回退到本地 navList 匹配（兼容旧快照）
  const rawCategory = findNavByPid(filmRawPid);
  const legacyCategory = findNavByPid(filmPid);
  const fallbackPid = rawCategory
    ? filmRawPid
    : legacyCategory
      ? filmPid
      : filmRawPid || filmPid;
  const fallbackCid = rawCategory
    ? filmRawCid || filmCid
    : legacyCategory
      ? filmCid || filmRawCid
      : filmRawCid || filmCid;
  const fallbackPName = String((rawCategory || legacyCategory)?.name || "").trim();

  const resolvedPid = hasApiBreadcrumb ? apiRootId : fallbackPid;
  const pName = hasApiBreadcrumb ? apiRootName : fallbackPName;
  const resolvedCid = hasApiBreadcrumb ? apiSubId : fallbackCid;
  const resolvedSubName = hasApiBreadcrumb ? apiSubName : cName;

  useEffect(() => {
    setActiveCategoryOverridePid(resolvedPid > 0 ? String(resolvedPid) : null);
    return () => setActiveCategoryOverridePid(null);
  }, [resolvedPid, setActiveCategoryOverridePid]);

  const showSubCategory = Boolean(resolvedSubName) && resolvedSubName !== pName;
  const subCategoryHref =
    resolvedPid > 0 && resolvedCid > 0
      ? `/category/filter?pid=${resolvedPid}&Category=${resolvedCid}`
      : "";

  return (
    <div className={styles.topStageBar}>
      <nav className={styles.breadcrumb} aria-label="面包屑导航">
        <button
          type="button"
          className={styles.crumbLink}
          onClick={() => onNavigate("/", "首页加载中...")}
          aria-label="回到首页"
          title="回到首页"
        >
          <HomeOutlined />
        </button>

        {pName ? (
          <>
            <RightOutlined className={styles.crumbSep} />
            <button
              type="button"
              className={styles.crumbLink}
              onClick={() => onNavigate(`/category?pid=${resolvedPid}`, "频道加载中...")}
            >
              {pName}
            </button>
          </>
        ) : null}

        {showSubCategory ? (
          <>
            <RightOutlined className={styles.crumbSep} />
            {subCategoryHref ? (
              <button
                type="button"
                className={styles.crumbLink}
                onClick={() => onNavigate(subCategoryHref, "片库加载中...")}
              >
                {resolvedSubName}
              </button>
            ) : (
              <span className={styles.crumbText}>{resolvedSubName}</span>
            )}
          </>
        ) : null}

        <RightOutlined className={styles.crumbSep} />
        <span className={styles.crumbCurrent}>{filmName}</span>
        {episodeName ? <span className={styles.crumbEpisode}>{episodeName}</span> : null}
      </nav>

      <button
        type="button"
        className={`${styles.theaterBtn} ${theaterMode ? styles.theaterActive : ""}`}
        onClick={onToggleTheater}
        aria-pressed={theaterMode}
      >
        {theaterMode ? <CompressOutlined /> : <ExpandOutlined />}
        <span>{theaterMode ? "退出宽屏" : "剧场宽屏"}</span>
      </button>
    </div>
  );
}
