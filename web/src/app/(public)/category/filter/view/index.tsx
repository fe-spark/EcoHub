"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState, useTransition } from "react";
import {
  AppstoreOutlined,
  FilterOutlined,
  RedoOutlined,
  SlidersOutlined,
  SortAscendingOutlined,
} from "@ant-design/icons";
import { useRouter } from "next/navigation";
import { Pagination } from "antd";
import FilmList, { FilmListSkeleton } from "@/components/public/FilmList";
import EmptyCollectGuide from "@/components/public/EmptyCollectGuide";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import {
  forceFinishNavigationLoading,
  startNavigationLoading,
} from "@/components/public/TopLoadingBar";
import DesktopFilterPanel from "./components/DesktopFilterPanel";
import MobileFilterDrawer from "./components/MobileFilterDrawer";
import {
  hasVisibleCategoryTags,
  isDefaultSortValue,
  normalizeTagValue,
  resolveActiveTagValue,
} from "./filter-params";
import styles from "./index.module.less";

function getSafeTags(tags: any[] | undefined) {
  if (!Array.isArray(tags)) {
    return [];
  }
  return tags.filter((tag, index) => {
    const value = normalizeTagValue(tag?.Value);
    if (value !== "") {
      return true;
    }
    return index === 0 && tag?.Name === "全部";
  });
}

export default function CategoryFilterPageView({
  data,
  currentParams,
}: {
  data: any;
  currentParams: Record<string, string>;
}) {
  const router = useRouter();
  const { navigate } = useContentNavigate();
  const [isRoutePending, startTransition] = useTransition();
  const [navigatingUrl, setNavigatingUrl] = useState("");
  const [filtersOpen, setFiltersOpen] = useState(true);

  const { title, list, search, params, page } = data || {};
  const safeList = Array.isArray(list) ? list : [];
  const safeSearch = {
    titles: search?.titles ?? {},
    sortList: Array.isArray(search?.sortList) ? search.sortList : [],
    tags: search?.tags ?? {},
  };
  const safeParams = params ?? {};
  const safePage = page ?? { total: 0, pageSize: 48 };
  const isIndexNotReady = data?.indexReady === false;
  const pid = safeParams.pid || safeParams.Pid || currentParams.pid || currentParams.Pid || "0";
  const categoryName = title?.name || "分类";
  const categoryKey = [
    pid,
    safeParams.category || safeParams.Category || currentParams.category || currentParams.Category || "",
  ].join(":");

  const normalizeQueryKey = useCallback((input: string | Record<string, string>) => {
    let entries: [string, string][];
    if (typeof input === "string") {
      const q = input.includes("?") ? input.slice(input.indexOf("?") + 1) : input;
      entries = [...new URLSearchParams(q).entries()];
    } else {
      entries = Object.entries(input);
    }
    const filtered = entries
      .filter(([k, v]) => !k.startsWith("_") && v !== "")
      .sort(([a], [b]) => a.localeCompare(b));
    return new URLSearchParams(filtered).toString();
  }, []);

  const currentQueryKey = useMemo(
    () => normalizeQueryKey(currentParams),
    [currentParams, normalizeQueryKey],
  );
  const currentUrl = `/category/filter?${currentQueryKey}`;
  const reachedTarget =
    navigatingUrl === "" ||
    normalizeQueryKey(navigatingUrl) === currentQueryKey;
  const isPending = isRoutePending || (navigatingUrl !== "" && !reachedTarget);
  const loadingBarStartedRef = useRef(false);

  useEffect(() => {
    if (isPending) {
      loadingBarStartedRef.current = true;
      return;
    }
    if (loadingBarStartedRef.current) {
      loadingBarStartedRef.current = false;
      forceFinishNavigationLoading();
    }
  }, [isPending]);

  if (!isPending && navigatingUrl && reachedTarget) {
    setNavigatingUrl("");
  }

  useEffect(() => {
    if (!navigatingUrl) {
      return;
    }
    const timer = window.setTimeout(() => {
      setNavigatingUrl("");
      forceFinishNavigationLoading();
    }, 15_000);
    return () => window.clearTimeout(timer);
  }, [navigatingUrl]);

  const tagsMap = useMemo(() => {
    const map: Record<string, any[]> = {};
    for (const key of safeSearch.sortList) {
      map[key] = getSafeTags(safeSearch.tags[key]);
    }
    return map;
  }, [safeSearch.sortList, safeSearch.tags]);

  const pushFilterUrl = (nextUrl: string, barLabel: string) => {
    if (nextUrl === currentUrl || isPending) {
      return;
    }
    startNavigationLoading(barLabel);
    setNavigatingUrl(nextUrl);
    startTransition(() => {
      router.push(nextUrl);
    });
  };

  const handleTagClick = (key: string, value: string) => {
    if (isPending) {
      return;
    }

    const nextParams = new URLSearchParams(currentParams);
    const normalizedValue = normalizeTagValue(value);
    if (normalizedValue === "" || isDefaultSortValue(key, normalizedValue)) {
      nextParams.delete(key);
    } else {
      nextParams.set(key, normalizedValue);
    }
    nextParams.set("current", "1");
    pushFilterUrl(`/category/filter?${nextParams.toString()}`, "筛选中...");
  };

  const handlePageChange = (pageNo: number) => {
    if (isPending) {
      return;
    }

    const nextParams = new URLSearchParams(currentParams);
    nextParams.set("current", pageNo.toString());
    pushFilterUrl(`/category/filter?${nextParams.toString()}`, "加载中...");
  };

  const activeFilterKeys = useMemo(() => {
    return safeSearch.sortList.filter((key: string) => {
      const rawVal = normalizeTagValue(currentParams[key]);
      return Boolean(rawVal) && !isDefaultSortValue(key, rawVal);
    });
  }, [safeSearch.sortList, currentParams]);

  const activeFilterCount = activeFilterKeys.length;
  const hasActiveNonSortFilters = activeFilterKeys.some((key: string) => key !== "Sort");

  const handleResetFilters = () => {
    if (isPending || activeFilterCount === 0) {
      return;
    }
    const nextParams = new URLSearchParams();
    const pidVal = currentParams.pid || currentParams.Pid;
    if (pidVal) {
      nextParams.set("pid", pidVal);
    }
    nextParams.set("current", "1");
    pushFilterUrl(`/category/filter?${nextParams.toString()}`, "重置筛选...");
  };

  const handleApplyFilters = (nextObj: Record<string, string>) => {
    const nextParams = new URLSearchParams();
    const pidVal = currentParams.pid || currentParams.Pid;
    if (pidVal) {
      nextParams.set("pid", pidVal);
    }
    for (const [k, v] of Object.entries(nextObj)) {
      if (v && v !== "" && k.toLowerCase() !== "pid" && k !== "current") {
        if (isDefaultSortValue(k, v)) {
          continue;
        }
        nextParams.set(k, v);
      }
    }
    nextParams.set("current", "1");
    pushFilterUrl(`/category/filter?${nextParams.toString()}`, "筛选中...");
  };

  const sortTags = tagsMap["Sort"] || [];
  const activeSortVal = resolveActiveTagValue("Sort", normalizeTagValue(currentParams["Sort"]));
  const visibleFilterKeys = safeSearch.sortList.filter((key: string) => {
    if (key === "Sort") return false;
    const tags = tagsMap[key] || [];
    if (tags.length === 0) return false;
    if (key === "Category" && !hasVisibleCategoryTags(tags)) return false;
    return true;
  });
  const hasDesktopFilterRows = visibleFilterKeys.length > 0;

  return (
    <div className={`${styles.container} ${isPending ? styles.isPending : ""}`}>
      {/* 统一顶部片库控制台：整合标题、总数、切换器、多维筛选与排序栏，避免头轻脚重 */}
      <section className={styles.libraryConsole} aria-label="片库检索控制台">
        <div className={styles.consoleGlow} aria-hidden />

        <header className={styles.consoleHead}>
          <div className={styles.headLeft}>
            <span className={styles.headIcon}>
              <FilterOutlined />
            </span>
            <h1 className={styles.stageTitle}>{categoryName}片库</h1>
            <span className={styles.totalBadge}>
              {Number(safePage.total ?? 0).toLocaleString()} 部
            </span>
          </div>

          <div className={styles.tabSwitcher}>
            <button
              type="button"
              className={styles.tabBtn}
              onClick={() =>
                navigate(`/category?pid=${encodeURIComponent(pid)}`, "频道加载中...")
              }
            >
              <AppstoreOutlined />
              <span>精选</span>
            </button>
            <button
              type="button"
              className={`${styles.tabBtn} ${styles.active}`}
              onClick={() =>
                navigate(`/category/filter?pid=${encodeURIComponent(pid)}`, "片库加载中...")
              }
            >
              <SlidersOutlined />
              <span>全部片库</span>
            </button>
          </div>
        </header>

        {/* PC 端多维筛选矩阵（可折叠，内嵌于控制台） */}
        {hasDesktopFilterRows && filtersOpen && (
          <div className={styles.consoleFilters}>
            <DesktopFilterPanel
              sortList={safeSearch.sortList}
              titles={safeSearch.titles}
              tagsMap={tagsMap}
              activeParams={currentParams}
              isPending={isPending}
              excludeKeys={sortTags.length > 0 ? ["Sort"] : []}
              onTagClick={handleTagClick}
              normalizeTagValue={normalizeTagValue}
            />
          </div>
        )}

        {/* 移动端：1行快滑 + 抽屉筛选 */}
        {hasDesktopFilterRows && (
          <div className={styles.consoleMobileFilters}>
            <MobileFilterDrawer
              sortList={safeSearch.sortList}
              titles={safeSearch.titles}
              tagsMap={tagsMap}
              activeParams={currentParams}
              activeCount={activeFilterCount}
              isPending={isPending}
              onApplyFilters={handleApplyFilters}
              onQuickSelect={handleTagClick}
              normalizeTagValue={normalizeTagValue}
            />
          </div>
        )}

        {/* 控制台底栏：排序与折叠/重置 */}
        <div className={styles.consoleFooter}>
          <div className={styles.footerLeft}>
            {sortTags.length > 0 && (
              <div className={styles.sortGroup} aria-label="排序">
                <SortAscendingOutlined className={styles.sortLeadIcon} />
                {sortTags.map((tag: any, idx: number) => {
                  const val = normalizeTagValue(tag.Value);
                  const active = activeSortVal === val;
                  return (
                    <button
                      key={`sort-${val}-${idx}`}
                      type="button"
                      className={`${styles.sortBtn} ${active ? styles.sortActive : ""}`}
                      disabled={isPending}
                      onClick={() => handleTagClick("Sort", tag.Value)}
                    >
                      {tag.Name}
                    </button>
                  );
                })}
              </div>
            )}
          </div>

          <div className={styles.footerRight}>
            {hasActiveNonSortFilters && (
              <button
                type="button"
                className={styles.resetPill}
                disabled={isPending}
                onClick={handleResetFilters}
              >
                <RedoOutlined />
                <span>重置</span>
              </button>
            )}
            {hasDesktopFilterRows && (
              <button
                type="button"
                className={`${styles.collapseBtn} ${filtersOpen ? styles.collapseOpen : ""}`}
                onClick={() => setFiltersOpen((prev) => !prev)}
              >
                <SlidersOutlined />
                <span>{filtersOpen ? "收起筛选" : "展开筛选"}</span>
              </button>
            )}
          </div>
        </div>
      </section>

      {/* 列表与无闪烁骨架屏 */}
      <div className={styles.content}>
        {isPending ? (
          <FilmListSkeleton count={Math.min(safePage.pageSize || 24, 24)} col={6} />
        ) : isIndexNotReady && safeList.length === 0 ? (
          <EmptyCollectGuide
            compact
            badgeText={`${categoryName} · 待采集`}
            title="片库尚未同步"
            description={`前往采集中心同步「${categoryName}」片源后即可筛选。`}
          />
        ) : (
          <FilmList key={categoryKey} list={safeList} col={6} />
        )}
      </div>

      {/* 分页 */}
      {!isPending && safeList.length > 0 && (
        <div className={styles.paginationWrapper}>
          <Pagination
            current={parseInt(currentParams.current || "1", 10)}
            total={safePage.total ?? 0}
            pageSize={safePage.pageSize || 20}
            onChange={handlePageChange}
            showSizeChanger={false}
            hideOnSinglePage
          />
        </div>
      )}
    </div>
  );
}
