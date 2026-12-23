import {
  danmakuLayerOffset,
  danmakuLayerSpec,
  isScrollOnlyWidth,
  type DanmakuPlayItem,
  type Size,
} from "./layout";
import {
  computeDanmakuTop,
  resolveMarginPx,
  type DanmakuMode,
  type VisibleDanmuMetric,
} from "./placement";

export interface ActiveDanmaku {
  text: string;
  time: number;
  color: string;
  mode: DanmakuMode;
  renderMode: DanmakuMode;
  border?: boolean;
  $state: "wait" | "ready" | "emit" | "stop" | "done";
  $width: number;
  $height: number;
  $top: number;
  $restTime: number;
  $span: number;
  $fromLeft: number;
  $toLeft: number;
  $styleLeft: number;
  $layer: number;
  $alpha: number;
  $pad: number;
  $spriteW: number;
  $spriteH: number;
  $srcW: number;
  $srcH: number;
  $sprite: HTMLCanvasElement | null;
}

/** 判断弹幕是否为彩色弹幕（默认白色归入底层白色系） */
export function isColoredDanmaku(color?: string): boolean {
  const normalized = (color || "").trim().toLowerCase();
  if (!normalized) return false;
  if (
    normalized === "#ffffff" ||
    normalized === "#fff" ||
    normalized === "#ffffffff" ||
    normalized === "white"
  ) {
    return false;
  }
  return !/^rgba?\(\s*255\s*,\s*255\s*,\s*255(?:\s*,\s*1(?:\.0+)?)?\s*\)$/.test(normalized);
}

/** 权重：白色(0) < 彩色(1) < 自己发送的带边框弹幕(2) */
function danmakuPriorityRank(item: Pick<ActiveDanmaku, "border" | "color">): number {
  if (item.border) return 2;
  return isColoredDanmaku(item.color) ? 1 : 0;
}

/** 绘制序（升序）：先画里层再画外层，同层内白色 < 彩色，本人带边框弹幕始终最顶层 */
export function compareDanmakuDrawOrder(
  a: Pick<ActiveDanmaku, "border" | "color" | "$layer">,
  b: Pick<ActiveDanmaku, "border" | "color" | "$layer">,
): number {
  const borderDiff = (a.border ? 1 : 0) - (b.border ? 1 : 0);
  if (borderDiff !== 0) return borderDiff;
  const layerDiff = a.$layer - b.$layer;
  if (layerDiff !== 0) return layerDiff;
  return (isColoredDanmaku(a.color) ? 1 : 0) - (isColoredDanmaku(b.color) ? 1 : 0);
}

/** 计算指定景深层的绘制透明度（由里向外由柔到实，彩色与本人弹幕保持高亮） */
export function danmakuLayerAlpha(
  layer: number,
  item: Pick<ActiveDanmaku, "border" | "color">,
): number {
  if (item.border) return 1;
  const base = danmakuLayerSpec(layer).alpha;
  return isColoredDanmaku(item.color) ? Math.min(1, base + 0.08) : base;
}

/** 入场优先级（降序）：高密度触发门限时优先放行本人与彩色弹幕 */
export function compareDanmakuEmitPriority(
  a: Pick<ActiveDanmaku, "border" | "color">,
  b: Pick<ActiveDanmaku, "border" | "color">,
): number {
  return danmakuPriorityRank(b) - danmakuPriorityRank(a);
}

/** 按有效渲染面积计算多层总同屏弹幕上限（兼顾 4 层层次感与画面通透度） */
export function computeMaxVisibleDanmakus(clientWidth: number, availHeight: number): number {
  if (!(clientWidth > 0) || !(availHeight > 0)) return 40;
  return Math.min(120, Math.max(24, Math.round((clientWidth * availHeight) / 3600)));
}

/** 创建待调度弹幕运行态记录 */
export function createActiveDanmaku(
  item: DanmakuPlayItem & { border?: boolean },
  fallbackTime: number,
): ActiveDanmaku | null {
  const text = item.text.trim();
  if (!text) return null;
  const mode: DanmakuMode = item.mode === 1 ? 1 : item.mode === 2 ? 2 : 0;
  return {
    text,
    time: Number.isFinite(item.time) ? Math.max(0, item.time) : fallbackTime,
    color: item.color || "#ffffff",
    mode,
    renderMode: mode,
    border: item.border,
    $state: "wait",
    $width: 0,
    $height: 0,
    $top: 0,
    $restTime: 0,
    $span: 0,
    $fromLeft: 0,
    $toLeft: 0,
    $styleLeft: 0,
    $layer: 0,
    $alpha: 1,
    $pad: 0,
    $spriteW: 0,
    $spriteH: 0,
    $srcW: 0,
    $srcH: 0,
    $sprite: null,
  };
}

/** 按时间戳二分插入有序待播队列 */
export function insertDanmakuByTime(list: ActiveDanmaku[], item: ActiveDanmaku): void {
  const last = list[list.length - 1];
  if (!last || item.time >= last.time) {
    list.push(item);
    return;
  }
  let lo = 0;
  let hi = list.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (list[mid].time < item.time) lo = mid + 1;
    else hi = mid;
  }
  list.splice(lo, 0, item);
}

/** 二分定位并收集当前时间窗口内的待发射弹幕（支持顺向推进衔接，避免高倍速抖动漏弹幕） */
export function collectWindowDanmakus(
  waitList: ActiveDanmaku[],
  readyList: ActiveDanmaku[],
  currentTime: number,
  lastScanTime = -1,
): ActiveDanmaku[] {
  const out = readyList.splice(0, readyList.length);
  const loT =
    lastScanTime >= 0 && currentTime >= lastScanTime
      ? Math.max(currentTime - 0.6, Math.min(currentTime - 0.12, lastScanTime - 0.02))
      : currentTime - 0.12;
  const hiT = currentTime + 0.1;
  let lo = 0;
  let hi = waitList.length;
  while (lo < hi) {
    const mid = (lo + hi) >> 1;
    if (waitList[mid].time < loT) lo = mid + 1;
    else hi = mid;
  }
  for (let i = lo; i < waitList.length && waitList[i].time <= hiT; i++) {
    const d = waitList[i];
    if (d.$state === "wait") {
      out.push(d);
    }
  }
  return out;
}

export interface ViewportBounds {
  scrollOnly: boolean;
  marginTop: number;
  marginBottom: number;
  maxVisible: number;
}

/** 计算当前播放器尺寸与显示区配置下的边距及同屏条数上限 */
export function resolveViewportBounds(
  cw: number,
  ch: number,
  margin: [Size, Size],
): ViewportBounds {
  const scrollOnly = isScrollOnlyWidth(cw);
  const marginTop = resolveMarginPx(margin[0], ch, 10);
  const marginBottom = resolveMarginPx(margin[1], ch, ch * 0.5);
  const availHeight = Math.max(1, ch - marginTop - marginBottom);
  const maxVisible = computeMaxVisibleDanmakus(cw, availHeight);
  return { scrollOnly, marginTop, marginBottom, maxVisible };
}

/** 计算滚动弹幕当前横坐标 */
export function visualDanmakuLeft(d: ActiveDanmaku): number {
  const span = d.$span || 0.001;
  const progress = Math.min(1, Math.max(0, 1 - d.$restTime / span));
  return d.$fromLeft + (d.$toLeft - d.$fromLeft) * progress;
}

/** 将一条弹幕转为碰撞检测快照 */
export function toVisibleDanmakuMetric(d: ActiveDanmaku, cw: number): VisibleDanmuMetric {
  const left = d.renderMode === 0 ? visualDanmakuLeft(d) : (cw - d.$width) / 2;
  const distance = left + d.$width;
  return {
    mode: d.renderMode,
    layer: d.$layer,
    top: d.$top,
    left,
    right: cw - distance,
    width: d.$width,
    height: d.$height,
    speed: distance / Math.max(0.001, d.$restTime),
    distance,
    time: d.$restTime,
  };
}

/** 显示区或视口高度变化时重排已在屏弹幕，并释放被裁剪条目的精灵 */
export function rebalanceActiveDanmakus(params: {
  list: ActiveDanmaku[];
  cw: number;
  ch: number;
  baseFontSize: number;
  margin: [Size, Size];
  antiOverlap: boolean;
  onDrop: (d: ActiveDanmaku) => void;
}): ActiveDanmaku[] {
  const { list, cw, ch, baseFontSize, margin, antiOverlap, onDrop } = params;
  const { scrollOnly, marginTop, marginBottom, maxVisible } = resolveViewportBounds(cw, ch, margin);
  const visibles: VisibleDanmuMetric[] = [];
  const kept: ActiveDanmaku[] = [];
  for (let i = 0; i < list.length; i++) {
    const d = list[i];
    d.renderMode = scrollOnly && d.mode !== 0 ? 0 : d.mode;
    if (!d.border && kept.length >= maxVisible) {
      onDrop(d);
      continue;
    }
    const speed =
      d.renderMode === 0
        ? (visualDanmakuLeft(d) + d.$width) / Math.max(0.001, d.$restTime)
        : 0;
    const top = computeDanmakuTop({
      mode: d.renderMode,
      layer: d.$layer,
      layerOffset: danmakuLayerOffset(d.$layer, baseFontSize),
      rowGap: Math.max(4, Math.round(d.$height * 0.16)),
      height: d.$height,
      speed,
      visibles,
      clientWidth: cw,
      clientHeight: ch,
      marginTop,
      marginBottom,
      antiOverlap: d.border ? false : antiOverlap,
    });
    if (top === undefined) {
      onDrop(d);
      continue;
    }
    d.$top = top;
    kept.push(d);
    visibles.push(toVisibleDanmakuMetric(d, cw));
  }
  return kept;
}

/** 视口宽度变更时平移在途滚动弹幕的起止横坐标 */
export function shiftScrollBoundsOnResize(list: ActiveDanmaku[], nextWidth: number): void {
  for (let i = 0; i < list.length; i++) {
    const d = list[i];
    if (d.renderMode !== 0) continue;
    const delta = nextWidth - d.$styleLeft;
    if (delta === 0) continue;
    d.$fromLeft += delta;
    d.$toLeft += delta;
    d.$styleLeft = nextWidth;
  }
}

/** 推进在途弹幕剩余时间，淘汰已离屏条目并交由回调回收画布精灵 */
export function advanceActiveDanmakus(
  emitList: ActiveDanmaku[],
  dt: number,
  onExpire: (d: ActiveDanmaku) => void,
): void {
  let writeIdx = 0;
  for (let i = 0; i < emitList.length; i++) {
    const d = emitList[i];
    d.$restTime -= dt;
    if (d.$restTime <= 0) {
      d.$state = "done";
      onExpire(d);
    } else {
      emitList[writeIdx++] = d;
    }
  }
  emitList.length = writeIdx;
}

export interface StalledRefillResult {
  item: ActiveDanmaku;
  nextCursor: number;
  intervalSec: number;
}

function cloneForStalledRefill(cand: ActiveDanmaku, currentTime: number): ActiveDanmaku {
  return {
    ...cand,
    time: currentTime,
    $state: "wait",
    $sprite: null,
    $restTime: 0,
    $span: 0,
  };
}

/** 批量构建在屏碰撞检测快照 */
export function buildVisibleMetrics(list: ActiveDanmaku[], cw: number): VisibleDanmuMetric[] {
  const out: VisibleDanmuMetric[] = new Array(list.length);
  for (let i = 0; i < list.length; i++) {
    out[i] = toVisibleDanmakuMetric(list[i], cw);
  }
  return out;
}

/**
 * 在视频暂停/缓冲/加载中时间轴停滞时，从当前时刻附近窗口轮流挑选一条弹幕克隆补发，
 * 不修改 waitList 原始状态，避免恢复播放时漏发或错乱。
 */
export function pickStalledRefillCandidate(params: {
  waitList: ActiveDanmaku[];
  emitList: ActiveDanmaku[];
  currentTime: number;
  cursor: number;
  enabledModes: DanmakuMode[];
  maxVisible?: number;
}): StalledRefillResult | null {
  const { waitList, emitList, currentTime, cursor, enabledModes, maxVisible } = params;
  if (waitList.length === 0 || enabledModes.length === 0) return null;
  if (maxVisible !== undefined && emitList.length >= maxVisible) return null;

  const findRange = (loT: number, hiT: number): { start: number; end: number } => {
    let lo = 0;
    let hi = waitList.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (waitList[mid].time < loT) lo = mid + 1;
      else hi = mid;
    }
    let end = lo;
    while (end < waitList.length && waitList[end].time <= hiT) end += 1;
    return { start: lo, end };
  };

  let range = findRange(Math.max(0, currentTime - 5), Math.max(6, currentTime + 0.5));
  if (range.end - range.start < 6) {
    range = findRange(Math.max(0, currentTime - 15), Math.max(12, currentTime + 1));
  }
  const spanCount = range.end - range.start;
  if (spanCount <= 0) return null;

  const activeTexts = new Set<string>();
  for (let i = 0; i < emitList.length; i++) {
    activeTexts.add(emitList[i].text);
  }

  let fallbackIdx = -1;
  const startOffset = ((cursor % spanCount) + spanCount) % spanCount;
  for (let k = 0; k < spanCount; k++) {
    const offset = (startOffset + k) % spanCount;
    const cand = waitList[range.start + offset];
    if (!enabledModes.includes(cand.mode)) continue;
    if (fallbackIdx === -1) fallbackIdx = offset;
    if (activeTexts.has(cand.text)) continue;
    return {
      item: cloneForStalledRefill(cand, currentTime),
      nextCursor: (offset + 1) % spanCount,
      intervalSec: Math.max(0.18, Math.min(0.55, 6 / spanCount)),
    };
  }

  if (fallbackIdx === -1) return null;
  return {
    item: cloneForStalledRefill(waitList[range.start + fallbackIdx], currentTime),
    nextCursor: (fallbackIdx + 1) % spanCount,
    intervalSec: Math.max(0.25, Math.min(0.6, 6 / spanCount)),
  };
}

/** 按由里向外景深层级（0 -> N，本人弹幕置顶）排序并绘制当前可见弹幕精灵 */
export function drawSortedDanmakus(
  ctx: CanvasRenderingContext2D,
  drawList: ActiveDanmaku[],
  cw: number,
  dpr: number,
): void {
  drawList.sort(compareDanmakuDrawOrder);
  const scale = dpr || 1;
  let lastAlpha = -1;
  for (let i = 0; i < drawList.length; i++) {
    const d = drawList[i];
    if (!d.$sprite) continue;
    const x = d.renderMode === 0 ? visualDanmakuLeft(d) : (cw - d.$width) / 2;
    const drawX = Math.round((x - d.$pad) * scale) / scale;
    if (d.$alpha !== lastAlpha) {
      ctx.globalAlpha = d.$alpha;
      lastAlpha = d.$alpha;
    }
    ctx.drawImage(
      d.$sprite,
      0,
      0,
      d.$srcW,
      d.$srcH,
      drawX,
      d.$top - d.$pad,
      d.$spriteW,
      d.$spriteH,
    );
  }
  ctx.globalAlpha = 1;
}

/** 将已通过避让与光栅化的弹幕写入发射态几何与精灵属性 */
export function applyEmittedDanmaku(params: {
  danmu: ActiveDanmaku;
  cw: number;
  boxW: number;
  boxH: number;
  restTime: number;
  top: number;
  layer: number;
  alpha: number;
  painted: { canvas: HTMLCanvasElement; pad: number; spriteW: number; spriteH: number; srcW: number; srcH: number };
}): void {
  const { danmu: d, cw, boxW, boxH, restTime, top, layer, alpha, painted } = params;
  d.$width = boxW;
  d.$height = boxH;
  d.$restTime = restTime;
  d.$top = top;
  if (d.renderMode === 0) {
    d.$styleLeft = cw;
    d.$fromLeft = cw;
    d.$toLeft = -boxW;
    d.$span = Math.max(0.001, restTime);
  }
  d.$layer = layer;
  d.$alpha = alpha;
  d.$sprite = painted.canvas;
  d.$pad = painted.pad;
  d.$spriteW = painted.spriteW;
  d.$spriteH = painted.spriteH;
  d.$srcW = painted.srcW;
  d.$srcH = painted.srcH;
  d.$state = "emit";
}
