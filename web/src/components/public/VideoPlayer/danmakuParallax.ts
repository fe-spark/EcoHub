export interface DanmakuLayerSortable {
  border?: boolean;
  color?: string;
  $fontPx: number;
}

export interface DanmakuDepthInput {
  border?: boolean;
  color?: string;
  fontScale?: number;
}

/** 判断弹幕是否为非白色的彩色弹幕（默认白色与空值归入底层白色系） */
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

/** 弹幕绘制层级权重：白色(0) < 彩色(1) < 自己发送的带边框弹幕(2) */
export function danmakuLayerRank(item: Pick<DanmakuLayerSortable, "border" | "color">): number {
  if (item.border) return 2;
  return isColoredDanmaku(item.color) ? 1 : 0;
}

/** 绘制顺序比较器（升序）：先画底层，后画顶层；同层级内字号越大越在顶层 */
export function compareDanmakuDrawOrder(a: DanmakuLayerSortable, b: DanmakuLayerSortable): number {
  const rankDiff = danmakuLayerRank(a) - danmakuLayerRank(b);
  if (rankDiff !== 0) return rankDiff;
  return a.$fontPx - b.$fontPx;
}

/** 归一化单条弹幕的字号倍率，缺省或非法值回退为 1 */
export function normalizeFontScale(fontScale?: number): number {
  const scale = Number(fontScale);
  return Number.isFinite(scale) && scale > 0 ? scale : 1;
}

/** 将字号倍率映射到 4 个视差景深平面（0 远景 -> 3 近景） */
export function danmakuDepthLayer(fontScale?: number): number {
  const scale = normalizeFontScale(fontScale);
  if (scale < 0.94) return 0;
  if (scale < 1.05) return 1;
  if (scale < 1.15) return 2;
  return 3;
}

/** 近快远慢：根据字号倍率计算线速度倍率（大字前景更敏捷，小字远景更从容） */
export function parallaxSpeedFactor(fontScale?: number): number {
  const scale = normalizeFontScale(fontScale);
  return Math.min(1.42, Math.max(0.78, 0.32 + scale * 0.72));
}

/** 近实远虚：远景白色小字适度降低透明度退作氛围层，前景大字、彩色及本人弹幕保持高亮 */
export function danmakuDepthAlpha(item: DanmakuDepthInput): number {
  if (item.border) return 1;
  const layer = danmakuDepthLayer(item.fontScale);
  if (isColoredDanmaku(item.color)) {
    return layer === 0 ? 0.92 : 1;
  }
  switch (layer) {
    case 0:
      return 0.68;
    case 1:
      return 0.82;
    case 2:
      return 0.94;
    default:
      return 1;
  }
}

/** 各视差平面在垂直方向做轻微错位，避免不同景深层的文字基准线完全重合 */
export function parallaxLayerOffset(layer: number, baseFontPx: number): number {
  const factors = [0, 0.38, 0.2, 0.55];
  const factor = factors[layer] ?? 0;
  return Math.round(Math.max(0, baseFontPx) * factor);
}

/** 根据有效渲染区域面积计算同屏弹幕上限，并按景深平面分配独立配额（避免大字挤死小字） */
export function computeMaxVisibleDanmakus(clientWidth: number, availHeight: number): number {
  if (!(clientWidth > 0) || !(availHeight > 0)) return 24;
  return Math.min(64, Math.max(12, Math.round((clientWidth * availHeight) / 7000)));
}

/** 各景深平面的同屏条数上限（远景小字最多、近景大字精简作前景焦点） */
export function computeLayerCaps(totalCap: number): [number, number, number, number] {
  const cap0 = Math.max(4, Math.round(totalCap * 0.38));
  const cap1 = Math.max(4, Math.round(totalCap * 0.34));
  const cap2 = Math.max(2, Math.round(totalCap * 0.18));
  const cap3 = Math.max(2, totalCap - cap0 - cap1 - cap2);
  return [cap0, cap1, cap2, cap3];
}

/** 入场候选排序（降序）：高密度触发门限时优先保证本人、彩色及大字号前景弹幕进入 */
export function compareDanmakuEmitPriority(a: DanmakuDepthInput, b: DanmakuDepthInput): number {
  const rankDiff = danmakuLayerRank(b) - danmakuLayerRank(a);
  if (rankDiff !== 0) return rankDiff;
  return normalizeFontScale(b.fontScale) - normalizeFontScale(a.fontScale);
}
