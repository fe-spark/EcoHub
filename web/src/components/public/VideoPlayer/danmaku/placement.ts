import {
  DANMAKU_LAYERS,
  danmakuLayerOffset,
  danmakuLengthSpeedFactor,
  danmakuRowSpeedFactor,
  type Size,
} from "./layout";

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
  resolveRowSpeed?: (rowIndex: number) => number;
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
export function computeDanmakuTop(params: ComputeDanmakuTopParams): number | undefined {
  return computeDanmakuPlacement(params).top;
}

/** 计算弹幕可用纵坐标与实际行速度（支持按行差异化流速并精确校验防追尾） */
export function computeDanmakuPlacement({
  mode,
  layer,
  layerOffset,
  rowGap,
  height,
  speed,
  resolveRowSpeed,
  visibles,
  clientWidth,
  clientHeight,
  marginTop,
  marginBottom,
  antiOverlap,
}: ComputeDanmakuTopParams): { top: number | undefined; speed: number } {
  const maxTop = clientHeight - marginBottom;
  if (maxTop <= marginTop) return { top: marginTop, speed };

  const danmus: VisibleDanmuMetric[] = [];
  for (let i = 0; i < visibles.length; i += 1) {
    const item = visibles[i];
    if (item.mode !== mode || item.top > maxTop) continue;
    // 滚动弹幕在各自景深层内独立避让，允许外层叠在内层之上形成层次；固定弹幕全层避让
    if (mode === 0 && layer !== undefined && item.layer !== undefined && item.layer !== layer) {
      continue;
    }
    danmus.push(item);
  }
  danmus.sort((a, b) => a.top - b.top);

  const offset = mode === 0 && layerOffset ? Math.max(0, layerOffset) : 0;
  const startTop = marginTop + offset + height <= maxTop + 0.5 ? marginTop + offset : marginTop;
  const gap = Math.max(0, rowGap ?? 0);
  const rowStep = Math.max(1, height + gap);
  const speedForTop = (top: number): number => {
    if (mode !== 0 || !resolveRowSpeed) return speed;
    const rowIdx = Math.max(0, Math.round((top - startTop) / rowStep));
    return Math.max(1, resolveRowSpeed(rowIdx));
  };

  if (danmus.length === 0) {
    const top = mode === 2 ? maxTop - height : startTop;
    return { top, speed: speedForTop(top) };
  }

  // 1. 滚动弹幕自上而下寻找无水平遮挡且不追尾的车道
  if (mode === 0) {
    if (height <= 0) return { top: startTop, speed: speedForTop(startTop) };
    const minGap = 18;
    let cursorTop = startTop;
    while (cursorTop + height <= maxTop + 0.5) {
      const rowSpeed = speedForTop(cursorTop);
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
          } else if (rowSpeed > item.speed) {
            const gapRight = item.right - minGap;
            if (gapRight <= 0 || gapRight / (rowSpeed - item.speed) <= item.time) {
              canFit = false;
            }
          }
        }
      }
      if (!hasOverlap || canFit) return { top: cursorTop, speed: rowSpeed };
      const nextTop = maxBottom + gap;
      cursorTop = nextTop > cursorTop ? nextTop : cursorTop + Math.max(height + gap, 1);
    }
    if (antiOverlap) return { top: undefined, speed };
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
        if (next.top - (item.top + item.height) >= height) return { top: next.top - height, speed };
      }
    } else {
      for (let i = 1; i < padded.length; i += 1) {
        const item = padded[i];
        const prev = padded[i - 1];
        const prevBottom = prev.top + prev.height;
        if (item.top - prevBottom >= height) return { top: prevBottom, speed };
      }
    }
    if (antiOverlap) return { top: undefined, speed };
  }

  // 2. 非防重叠满屏兜底：优先选择条数最少、右侧空隙最大的车道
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
  if (lanes.length === 0) {
    const top = mode === 2 ? maxTop - height : startTop;
    return { top, speed: speedForTop(top) };
  }

  lanes.sort((a, b) => {
    if (a.count !== b.count) return a.count - b.count;
    return mode === 0 ? b.minRight - a.minRight : a.maxWidth - b.maxWidth;
  });
  const top = lanes[0].top;
  return { top, speed: speedForTop(top) };
}

export interface CascadingPlacementResult {
  layer: number;
  fontPx: number;
  box: { width: number; height: number };
  restTime: number;
  top: number | undefined;
}

/**
 * 滚动弹幕逐层溢出排布：从最里层(0)开始尝试本层无重叠车道，铺满后再依次溢出到外层(1..N-1)并放大字体、加快速度，
 * 形成近大远小、近快远慢的滚动视差层次；全层铺满时按防重叠开关决定是否在外层兜底叠放。
 */
export function resolveCascadingLayerPlacement(params: {
  renderMode: DanmakuMode;
  text: string;
  border?: boolean;
  baseFontSize: number;
  baseVelocity: number;
  fixedDuration: number;
  visibles: VisibleDanmuMetric[];
  cw: number;
  ch: number;
  marginTop: number;
  marginBottom: number;
  antiOverlap: boolean;
  measureText: (text: string, fontPx: number, border?: boolean) => { width: number; height: number };
}): CascadingPlacementResult | null {
  const {
    renderMode,
    text,
    border,
    baseFontSize,
    baseVelocity,
    fixedDuration,
    visibles,
    cw,
    ch,
    marginTop,
    marginBottom,
    antiOverlap,
    measureText,
  } = params;

  if (renderMode !== 0) {
    const fontPx = Math.max(14, Math.round(baseFontSize));
    const box = measureText(text, fontPx, border);
    if (box.width <= 0) return null;
    const restTime = Math.max(0.5, fixedDuration);
    const top = computeDanmakuTop({
      mode: renderMode,
      rowGap: Math.max(4, Math.round(box.height * 0.16)),
      height: box.height,
      speed: 0,
      visibles,
      clientWidth: cw,
      clientHeight: ch,
      marginTop,
      marginBottom,
      antiOverlap: border ? false : antiOverlap,
    });
    return { layer: 0, fontPx, box, restTime, top };
  }

  let outerLayer = 0;
  let outerFontPx = Math.max(14, Math.round(baseFontSize));
  let outerBox = { width: 0, height: 0 };
  let outerVelocity = Math.max(1, baseVelocity);

  for (let layer = 0; layer < DANMAKU_LAYERS.length; layer++) {
    const spec = DANMAKU_LAYERS[layer];
    const fontPx = Math.max(14, Math.round(baseFontSize * spec.fontScale));
    const box = measureText(text, fontPx, border);
    if (box.width <= 0) return null;
    const distance = cw + box.width;
    const layerVelocity = Math.max(1, baseVelocity * spec.speedFactor * danmakuLengthSpeedFactor(box.width, cw));
    const placed = computeDanmakuPlacement({
      mode: 0,
      layer,
      layerOffset: danmakuLayerOffset(layer, baseFontSize),
      rowGap: Math.max(4, Math.round(box.height * 0.16)),
      height: box.height,
      speed: layerVelocity,
      resolveRowSpeed: (rowIdx) => layerVelocity * danmakuRowSpeedFactor(layer, rowIdx),
      visibles,
      clientWidth: cw,
      clientHeight: ch,
      marginTop,
      marginBottom,
      antiOverlap: true,
    });
    if (placed.top !== undefined) {
      return {
        layer,
        fontPx,
        box,
        restTime: distance / Math.max(1, placed.speed),
        top: placed.top,
      };
    }
    outerLayer = layer;
    outerFontPx = fontPx;
    outerBox = box;
    outerVelocity = layerVelocity;
  }

  const distance = cw + outerBox.width;
  if (antiOverlap && !border) {
    return {
      layer: outerLayer,
      fontPx: outerFontPx,
      box: outerBox,
      restTime: distance / outerVelocity,
      top: undefined,
    };
  }
  const fallback = computeDanmakuPlacement({
    mode: 0,
    layer: outerLayer,
    layerOffset: danmakuLayerOffset(outerLayer, baseFontSize),
    rowGap: Math.max(4, Math.round(outerBox.height * 0.16)),
    height: outerBox.height,
    speed: outerVelocity,
    resolveRowSpeed: (rowIdx) => outerVelocity * danmakuRowSpeedFactor(outerLayer, rowIdx),
    visibles,
    clientWidth: cw,
    clientHeight: ch,
    marginTop,
    marginBottom,
    antiOverlap: false,
  });
  return {
    layer: outerLayer,
    fontPx: outerFontPx,
    box: outerBox,
    restTime: distance / Math.max(1, fallback.speed),
    top: fallback.top,
  };
}
