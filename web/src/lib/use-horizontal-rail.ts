"use client";

import { useCallback, useEffect, useRef, useState } from "react";

export interface UseHorizontalRailOptions {
  /** 用于定位当前选中标签的 CSS 选择器 */
  activeSelector?: string;
  /** 选中项变化标记（变化时自动居中聚焦） */
  activeKey?: string | number;
  /** 列表长度或结构变更标记（变化时重新检测两端溢出状态） */
  itemCount?: number;
  /** 选中项聚焦时是否使用平滑滚动 */
  smoothCenter?: boolean;
}

/**
 * 横向单行轨道通用 Hook：提供溢出状态检测、PC 鼠标滚轮横向滚动、步进翻页与选中项居中聚焦。
 */
export function useHorizontalRail<T extends HTMLElement = HTMLDivElement>({
  activeSelector = '[aria-pressed="true"]',
  activeKey,
  itemCount,
  smoothCenter = true,
}: UseHorizontalRailOptions = {}) {
  const scrollerRef = useRef<T>(null);
  const [scrollState, setScrollState] = useState({ canLeft: false, canRight: false });

  useEffect(() => {
    const el = scrollerRef.current;
    if (!el) return;

    const syncOverflow = () => {
      const canLeft = el.scrollLeft > 2;
      const canRight = el.scrollWidth - el.clientWidth - el.scrollLeft > 2;
      setScrollState((prev) =>
        prev.canLeft === canLeft && prev.canRight === canRight ? prev : { canLeft, canRight },
      );
    };

    const onWheel = (event: WheelEvent) => {
      if (el.scrollWidth <= el.clientWidth) return;
      if (Math.abs(event.deltaY) <= Math.abs(event.deltaX)) return;
      event.preventDefault();
      el.scrollLeft += event.deltaY;
    };

    syncOverflow();
    el.addEventListener("scroll", syncOverflow, { passive: true });
    el.addEventListener("wheel", onWheel, { passive: false });

    const observer =
      typeof ResizeObserver !== "undefined" ? new ResizeObserver(syncOverflow) : null;
    observer?.observe(el);
    window.addEventListener("resize", syncOverflow);

    return () => {
      el.removeEventListener("scroll", syncOverflow);
      el.removeEventListener("wheel", onWheel);
      observer?.disconnect();
      window.removeEventListener("resize", syncOverflow);
    };
  }, [itemCount]);

  useEffect(() => {
    const el = scrollerRef.current;
    const activeEl = el?.querySelector(activeSelector);
    if (!el || !(activeEl instanceof HTMLElement)) return;
    const elRect = el.getBoundingClientRect();
    const activeRect = activeEl.getBoundingClientRect();
    const targetLeft =
      el.scrollLeft + (activeRect.left - elRect.left) - (el.clientWidth - activeRect.width) / 2;
    el.scrollTo({
      left: Math.max(0, targetLeft),
      behavior: smoothCenter ? "smooth" : "auto",
    });
  }, [activeKey, activeSelector, itemCount, smoothCenter]);

  const scrollByStep = useCallback((direction: -1 | 1) => {
    const el = scrollerRef.current;
    if (!el) return;
    const step = Math.max(180, Math.round(el.clientWidth * 0.65));
    el.scrollBy({ left: direction * step, behavior: "smooth" });
  }, []);

  return {
    scrollerRef,
    canLeft: scrollState.canLeft,
    canRight: scrollState.canRight,
    scrollByStep,
  };
}
