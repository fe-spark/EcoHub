/**
 * 弹幕按播放器尺寸排版。
 *
 * 插件的字号是固定像素（默认 25px），这里以常规桌面小屏（BASE_WIDTH=960）为 1x 基准动态缩放字号：
 * 手机/窄屏按比例缩小，全屏只略放大（1080p 约 1.2 倍，再大也不超过这个上限）；
 * 显示区域沿用插件原生的 [上边距, 下边距]（如 [10, "50%"]），全屏与小屏均从播放器顶部起算，
 * 存在上下黑边时可充分利用黑边空间，减少对正片画面的遮挡。
 */
import { WIDE_FROM } from "./playerLayout";

export type Size = number | `${number}%`;

/** 基准播放器宽度（常规桌面小屏约 960×540 时使用 1x 原始字号，窄屏按比例缩小、全屏最多 1.2 倍） */
export const BASE_WIDTH = 960;
const MIN_SCALE = 0.5;
const MAX_SCALE = 1.2;
const UP_SCALE_FACTOR = 0.2;
const MIN_FONT_SIZE = 12;
const MAX_FONT_SIZE = 120;
export const DEFAULT_FONT_SIZE = 25;
export const DEFAULT_MARGIN: [Size, Size] = [10, "50%"];
// 四档字号比例按出现权重分布（25px 时约 22 / 25 / 28 / 30）：保留轻度远近层次，避免同屏字号反差过大。同一句永远同一档。
const DANMAKU_SIZE_SCALES = [0.88, 0.88, 0.88, 1, 1, 1, 1.1, 1.2];

/** 同一句永远同一档，发射时再乘当前全局字号。 */
export function danmakuFontScale(text: string): number {
  let h = 0;
  for (let i = 0; i < text.length; i++) h = (h * 31 + text.charCodeAt(i)) >>> 0;
  return DANMAKU_SIZE_SCALES[h % DANMAKU_SIZE_SCALES.length];
}

export interface DanmakuPlayItem {
  text: string;
  time: number;
  color: string;
  mode: 0 | 1 | 2;
  fontScale?: number;
}

/** 本站弹幕（local）用用户字号；全网弹幕只记档位比例。来源看字段，不看数组下标。 */
export function toDanmakuPlayItems(
  items: { text: string; time: number; color?: string; mode?: number; local?: boolean }[],
): DanmakuPlayItem[] {
  return items.map((item) => {
    const mode = item.mode === 1 ? 1 : item.mode === 2 ? 2 : 0;
    const base: DanmakuPlayItem = {
      text: item.text,
      time: Number(item.time) || 0,
      color: item.color || "#ffffff",
      mode,
    };
    if (item.local) return base;
    return { ...base, fontScale: danmakuFontScale(item.text) };
  });
}
/**
 * 播放器窄于这个宽度（playerLayout.ts 的 compact、medium 两档）时，顶部/底部固定弹幕按滚动弹幕显示，
 * 和滚动弹幕一起避让：半屏只有五到八行，固定弹幕会压住滚动弹幕。
 */
export const SCROLL_ONLY_WIDTH = WIDE_FROM;

export function danmakuScale(playerWidth: number, playerHeight = 0): number {
  // 按 16:9 等效宽度取宽高的较小约束，避免超宽屏/竖屏单边过大导致字号失真
  const effectiveWidth = playerHeight > 0 ? Math.min(playerWidth, playerHeight * (16 / 9)) : playerWidth;
  if (!(effectiveWidth > 0)) return 1;
  const ratio = effectiveWidth / BASE_WIDTH;
  const raw = ratio > 1 ? 1 + (ratio - 1) * UP_SCALE_FACTOR : ratio;
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, raw));
}

/** 窄屏字号上限：约每 22px 宽 1px 字，避免用户调大字号后在小屏撑满屏幕 */
const SMALL_PLAYER_CHARS_PER_PX = 22;

/**
 * 用户设定的字号（按 1x 基准播放器计）换算成当前播放器上的像素。
 * 百分比字号按当前播放器高度换算。
 */
export function effectiveFontSize(base: Size, playerWidth: number, playerHeight: number): number {
  const px = typeof base === "number" ? base : (Number.parseFloat(base) / 100) * playerHeight;
  let size = px * danmakuScale(playerWidth, playerHeight);
  if (playerWidth > 0 && playerWidth < BASE_WIDTH) size = Math.min(size, playerWidth / SMALL_PLAYER_CHARS_PER_PX);
  return Math.min(MAX_FONT_SIZE, Math.max(MIN_FONT_SIZE, Math.round(size)));
}

/** 当前播放器上的像素字号反算回 1x 基准播放器字号，用于保存 */
export function baseFontSize(px: number, playerWidth: number, playerHeight = 0): number {
  return Math.min(MAX_FONT_SIZE, Math.max(MIN_FONT_SIZE, Math.round(px / danmakuScale(playerWidth, playerHeight))));
}

/** 用户设定：字号按大播放器计，显示区域相对播放器 */
export interface DanmakuBase {
  fontSize: Size;
  margin: [Size, Size];
}

export interface DanmakuLayoutOptions {
  fontSize: number;
  margin: [Size, Size];
}

export function computeDanmakuLayout(
  base: DanmakuBase,
  playerWidth: number,
  playerHeight: number,
): DanmakuLayoutOptions {
  return {
    fontSize: effectiveFontSize(base.fontSize, playerWidth, playerHeight),
    margin: base.margin,
  };
}

/**
 * 播放器窄于这个宽度（playerLayout.ts 的 compact、medium 两档）时，顶部/底部固定弹幕按滚动弹幕显示，
 * 和滚动弹幕一起避让：半屏只有五到八行，固定弹幕会压住滚动弹幕。
 */
export function isScrollOnlyWidth(playerWidth: number): boolean {
  return playerWidth > 0 && playerWidth < WIDE_FROM;
}

/**
 * 计算滚动弹幕横穿屏幕的总时长（秒）。
 * 以 960px 为 1x 基准；大屏按宽度适度拉长横穿时长，保持物理阅读流速平稳（避免 2K/4K 下流速过快导致晕眩）。
 */
export function danmakuScrollDuration(
  baseSpeedSeconds: number,
  playerWidth: number,
  playbackRate = 1,
  synchronousPlayback = true,
): number {
  const rate = synchronousPlayback && playbackRate > 0 ? playbackRate : 1;
  const base = baseSpeedSeconds / rate;
  const w = playerWidth > 0 ? playerWidth : BASE_WIDTH;
  const widthScale = w > BASE_WIDTH ? 1 + (Math.min(w, 3840) / BASE_WIDTH - 1) * 0.35 : Math.max(0.85, w / BASE_WIDTH);
  return Math.max(0.5, base * widthScale);
}
