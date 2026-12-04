import type { Size } from "./danmakuLayout";

export type DanmakuMode = 0 | 1 | 2;

export interface VisibleDanmuMetric {
  mode: DanmakuMode;
  layer?: number;
  top: number;
  left: number;
  right: number;
  width: number;
  height: number;
  speed: number;
  distance: number;
  time: number;
}

export interface ComputeDanmakuTopParams {
  mode: DanmakuMode;
  layer?: number;
  layerOffset?: number;
  rowGap?: number;
  height: number;
  speed: number;
  visibles: VisibleDanmuMetric[];
  clientWidth: number;
  clientHeight: number;
  marginTop: number;
  marginBottom: number;
  antiOverlap: boolean;
}

/** 将像素或百分比边距解析为当前视口下的像素值 */
export function resolveMarginPx(val: Size, totalHeight: number, fallback: number): number {
  if (typeof val === "number" && Number.isFinite(val)) {
    return Math.min(totalHeight, Math.max(0, val));
  }
  if (typeof val === "string" && val.endsWith("%")) {
    const ratio = Number.parseFloat(val) / 100;
    if (Number.isFinite(ratio)) return Math.min(totalHeight, Math.max(0, totalHeight * ratio));
  }
  return fallback;
}

/** 计算弹幕可用纵坐标；防重叠开启且无空位时返回 undefined */
export function computeDanmakuTop({
  mode,
  layer,
  layerOffset,
  rowGap,
  height,
  speed,
  visibles,
  clientWidth,
  clientHeight,
  marginTop,
  marginBottom,
  antiOverlap,
}: ComputeDanmakuTopParams): number | undefined {
  const maxTop = clientHeight - marginBottom;
  if (maxTop <= marginTop) return marginTop;

  const danmus: VisibleDanmuMetric[] = [];
  for (let i = 0; i < visibles.length; i += 1) {
    const item = visibles[i];
    if (item.mode !== mode || item.top > maxTop) continue;
    // 滚动弹幕仅在同视差层内避让，保留前景压背景的交错感；固定弹幕全层避让避免叠字
    if (mode === 0 && layer !== undefined && item.layer !== undefined && item.layer !== layer) {
      continue;
    }
    danmus.push(item);
  }
  danmus.sort((a, b) => a.top - b.top);

  const offset = mode === 0 && layerOffset ? Math.max(0, layerOffset) : 0;
  const startTop = marginTop + offset + height <= maxTop + 0.5 ? marginTop + offset : marginTop;
  const gap = Math.max(0, rowGap ?? 0);

  if (danmus.length === 0) {
    return mode === 2 ? maxTop - height : startTop;
  }

  // 1. 滚动弹幕优先从上到下找水平方向无遮挡且不会追尾的空位（先复用已留出空隙的上方轨道，避免排成斜线）
  if (mode === 0) {
    if (height <= 0) return startTop;
    const minGap = 20;
    let cursorTop = startTop;
    while (cursorTop + height <= maxTop + 0.5) {
      let hasOverlap = false;
      let canFit = true;
      let maxBottom = cursorTop;
      for (let i = 0; i < danmus.length; i += 1) {
        const item = danmus[i];
        if (item.top >= cursorTop + height + gap - 0.5) break;
        if (item.top + item.height + gap <= cursorTop + 0.5) continue;
        hasOverlap = true;
        if (item.top + item.height > maxBottom) maxBottom = item.top + item.height;
        if (canFit) {
          if (clientWidth < item.distance + minGap) {
            canFit = false;
          } else if (speed > item.speed) {
            const gapRight = item.right - minGap;
            if (gapRight <= 0 || gapRight / (speed - item.speed) <= item.time) {
              canFit = false;
            }
          }
        }
      }
      if (!hasOverlap || canFit) return cursorTop;
      const nextTop = maxBottom + gap;
      cursorTop = nextTop > cursorTop ? nextTop : cursorTop + Math.max(height + gap, 1);
    }
    if (antiOverlap) return undefined;
  } else {
    // 顶部/底部固定弹幕：优先找垂直空隙
    const padded: VisibleDanmuMetric[] = [
      { mode, top: 0, left: 0, right: 0, width: clientWidth, height: marginTop, speed: 0, distance: clientWidth, time: 0 },
      ...danmus,
      { mode, top: maxTop, left: 0, right: 0, width: clientWidth, height: marginBottom, speed: 0, distance: clientWidth, time: 0 },
    ];
    if (mode === 2) {
      for (let i = padded.length - 2; i >= 0; i -= 1) {
        const item = padded[i];
        const next = padded[i + 1];
        if (next.top - (item.top + item.height) >= height) return next.top - height;
      }
    } else {
      for (let i = 1; i < padded.length; i += 1) {
        const item = padded[i];
        const prev = padded[i - 1];
        const prevBottom = prev.top + prev.height;
        if (item.top - prevBottom >= height) return prevBottom;
      }
    }
    if (antiOverlap) return undefined;
  }

  // 2. 非防重叠模式下满屏兜底：按行分组，优先挑同屏条数最少、右侧空隙最大的行均匀叠放
  interface LaneSummary {
    top: number;
    count: number;
    minRight: number;
    maxWidth: number;
  }
  const lanes: LaneSummary[] = [];
  for (let i = 0; i < danmus.length; i += 1) {
    const item = danmus[i];
    const last = lanes[lanes.length - 1];
    if (last && Math.abs(last.top - item.top) < 1) {
      last.count += 1;
      if (item.right < last.minRight) last.minRight = item.right;
      if (item.width > last.maxWidth) last.maxWidth = item.width;
    } else {
      lanes.push({ top: item.top, count: 1, minRight: item.right, maxWidth: item.width });
    }
  }
  if (lanes.length === 0) return mode === 2 ? maxTop - height : startTop;

  lanes.sort((a, b) => {
    if (a.count !== b.count) return a.count - b.count;
    return mode === 0 ? b.minRight - a.minRight : a.maxWidth - b.maxWidth;
  });
  return lanes[0].top;
}
