/**
 * 弹幕按播放器尺寸排版：以 960px 为 1x 基准动态缩放字号与滚动时长。
 */
import { WIDE_FROM } from "../playerLayout";

export type Size = number | `${number}%`;

export const BASE_WIDTH = 960;
const MIN_SCALE = 0.5;
const MAX_SCALE = 1.2;
const UP_SCALE_FACTOR = 0.2;
const MIN_FONT_SIZE = 12;
const MAX_FONT_SIZE = 120;
const SMALL_PLAYER_CHARS_PER_PX = 22;

export const DEFAULT_FONT_SIZE = 25;
export const DEFAULT_MARGIN: [Size, Size] = [10, "50%"];

export interface DanmakuLayerSpec {
  readonly fontScale: number;
  readonly speedFactor: number;
  readonly alpha: number;
  readonly offsetRatio: number;
}

/**
 * 由里到外 4 层景深规格：最里层(0)铺满后逐层向外溢出，字体依次放大、速度依次加快、透明度由柔到实。
 */
export const DANMAKU_LAYERS: readonly DanmakuLayerSpec[] = [
  { fontScale: 0.9, speedFactor: 0.78, alpha: 0.62, offsetRatio: 0 },
  { fontScale: 1, speedFactor: 0.98, alpha: 0.74, offsetRatio: 0.34 },
  { fontScale: 1.12, speedFactor: 1.22, alpha: 0.86, offsetRatio: 0.18 },
  { fontScale: 1.24, speedFactor: 1.52, alpha: 0.96, offsetRatio: 0.5 },
];

/** 同层各行独立速度系数表（0.90~1.09 交替分布，既打破同层齐步感，又保证外层整体快于里层不倒挂） */
const ROW_SPEED_FACTORS = [0.91, 1.09, 0.96, 1.06, 0.9, 1.08, 0.94, 1.05, 0.92, 1.07] as const;

export function danmakuLayerSpec(layer: number): DanmakuLayerSpec {
  const idx = Math.max(0, Math.min(DANMAKU_LAYERS.length - 1, layer));
  return DANMAKU_LAYERS[idx];
}

export function danmakuLayerOffset(layer: number, baseFontPx: number): number {
  const spec = danmakuLayerSpec(layer);
  return Math.round(Math.max(0, baseFontPx) * spec.offsetRatio);
}

/** 根据景深层与行号计算该行独立速度倍率，使每层每一行流速错落自然 */
export function danmakuRowSpeedFactor(layer: number, rowIndex: number): number {
  const len = ROW_SPEED_FACTORS.length;
  const idx = (((rowIndex + layer * 3) % len) + len) % len;
  return ROW_SPEED_FACTORS[idx];
}

/** 长弹幕略快、短弹幕略慢的温和流速调节（约 0.95x ~ 1.13x） */
export function danmakuLengthSpeedFactor(boxWidth: number, clientWidth: number): number {
  if (!(clientWidth > 0) || !(boxWidth > 0)) return 1;
  const ratio = Math.min(1, boxWidth / clientWidth);
  return 0.95 + ratio * 0.18;
}

export interface DanmakuPlayItem {
  text: string;
  time: number;
  color: string;
  mode: 0 | 1 | 2;
}

export interface DanmakuBase {
  fontSize: Size;
  margin: [Size, Size];
}

export function toDanmakuPlayItems(
  items: { text: string; time: number; color?: string; mode?: number; local?: boolean }[],
): DanmakuPlayItem[] {
  return items.map((item) => ({
    text: item.text,
    time: Number(item.time) || 0,
    color: item.color || "#ffffff",
    mode: item.mode === 1 ? 1 : item.mode === 2 ? 2 : 0,
  }));
}

export function danmakuScale(playerWidth: number, playerHeight = 0): number {
  const effectiveWidth = playerHeight > 0 ? Math.min(playerWidth, playerHeight * (16 / 9)) : playerWidth;
  if (!(effectiveWidth > 0)) return 1;
  const ratio = effectiveWidth / BASE_WIDTH;
  const raw = ratio > 1 ? 1 + (ratio - 1) * UP_SCALE_FACTOR : ratio;
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, raw));
}

/** 将用户设定的 1x 基准字号（或百分比）换算为当前播放器像素字号 */
export function effectiveFontSize(base: Size, playerWidth: number, playerHeight: number): number {
  const px = typeof base === "number" ? base : (Number.parseFloat(base) / 100) * playerHeight;
  let size = px * danmakuScale(playerWidth, playerHeight);
  if (playerWidth > 0 && playerWidth < BASE_WIDTH) {
    size = Math.min(size, playerWidth / SMALL_PLAYER_CHARS_PER_PX);
  }
  return Math.min(MAX_FONT_SIZE, Math.max(MIN_FONT_SIZE, Math.round(size)));
}

/** 窄屏下将顶部/底部固定弹幕降级为滚动弹幕，避免压住有限的几行轨道 */
export function isScrollOnlyWidth(playerWidth: number): boolean {
  return playerWidth > 0 && playerWidth < WIDE_FROM;
}

/** 计算滚动弹幕横穿屏幕的总时长（秒），大屏适度拉长以保持阅读流速平稳 */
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
