/**
 * 弹幕显示设置的本地持久化。
 * 插件设置面板里改的开关、透明度、字号、速度、显示区域、弹幕类型、防重叠，
 * 存到 localStorage，下次创建播放器（含换集）时作为插件初始参数传入。
 *
 * 只存用户真正改过的项（和改之前比有变化的字段）。插件每次改设置都会把整份参数发出来，
 * 以前整份存下，插件默认值也被当成「用户选的」。
 * 字号存的是按大播放器计的值，小播放器上由 danmakuLayout 按宽度缩小后再用。
 */
import type { Size } from "./danmakuLayout";

export interface DanmakuSettings {
  visible?: boolean;
  opacity?: number;
  fontSize?: Size;
  speed?: number;
  margin?: [Size, Size];
  modes?: (0 | 1 | 2)[];
  antiOverlap?: boolean;
  synchronousPlayback?: boolean;
}

export interface ResolvedDanmakuSettings {
  visible: boolean;
  opacity: number;
  fontSize: Size;
  speed: number;
  margin: [Size, Size];
  modes: (0 | 1 | 2)[];
  antiOverlap: boolean;
  synchronousPlayback: boolean;
}

export const DEFAULT_DANMAKU_SETTINGS: ResolvedDanmakuSettings = {
  visible: true,
  opacity: 1,
  fontSize: 25,
  speed: 5,
  margin: [10, "50%"],
  modes: [0, 1, 2],
  antiOverlap: false,
  synchronousPlayback: true,
};

const STORAGE_KEY = "ecohub:danmaku-settings";

const isSize = (v: unknown): v is Size =>
  (typeof v === "number" && Number.isFinite(v)) || (typeof v === "string" && /^\d+(\.\d+)?%$/.test(v));

// 只保留类型正确的字段，插件会对参数做类型校验，脏数据会让插件初始化直接报错
function sanitize(raw: unknown): DanmakuSettings {
  if (!raw || typeof raw !== "object") return {};
  const src = raw as Record<string, unknown>;
  const out: DanmakuSettings = {};
  if (typeof src.visible === "boolean") out.visible = src.visible;
  if (typeof src.antiOverlap === "boolean") out.antiOverlap = src.antiOverlap;
  if (typeof src.synchronousPlayback === "boolean") out.synchronousPlayback = src.synchronousPlayback;
  if (typeof src.opacity === "number" && src.opacity >= 0 && src.opacity <= 1) out.opacity = src.opacity;
  if (typeof src.speed === "number" && src.speed >= 1 && src.speed <= 10) out.speed = src.speed;
  if (isSize(src.fontSize)) out.fontSize = src.fontSize;
  if (Array.isArray(src.margin) && src.margin.length === 2 && src.margin.every(isSize)) {
    out.margin = [src.margin[0], src.margin[1]];
  }
  if (Array.isArray(src.modes) && src.modes.every((m) => m === 0 || m === 1 || m === 2)) {
    out.modes = src.modes as (0 | 1 | 2)[];
  }
  return out;
}

export function loadDanmakuSettings(): DanmakuSettings {
  try {
    return sanitize(JSON.parse(window.localStorage.getItem(STORAGE_KEY) || "null"));
  } catch {
    return {};
  }
}

/** 从插件参数里取出要持久化的字段 */
export function pickDanmakuSettings(option: unknown): DanmakuSettings {
  return sanitize(option);
}

/** next 相对 prev 有变化的字段 */
export function changedDanmakuSettings(prev: DanmakuSettings, next: DanmakuSettings): DanmakuSettings {
  const out: Record<string, unknown> = {};
  for (const key of Object.keys(next) as (keyof DanmakuSettings)[]) {
    if (JSON.stringify(prev[key]) !== JSON.stringify(next[key])) out[key] = next[key];
  }
  return out as DanmakuSettings;
}

export function resolveDanmakuSettings(saved: DanmakuSettings = loadDanmakuSettings()): ResolvedDanmakuSettings {
  return {
    visible: saved.visible ?? DEFAULT_DANMAKU_SETTINGS.visible,
    opacity: saved.opacity ?? DEFAULT_DANMAKU_SETTINGS.opacity,
    fontSize: saved.fontSize ?? DEFAULT_DANMAKU_SETTINGS.fontSize,
    speed: saved.speed ?? DEFAULT_DANMAKU_SETTINGS.speed,
    margin: saved.margin ?? DEFAULT_DANMAKU_SETTINGS.margin,
    modes: saved.modes ?? DEFAULT_DANMAKU_SETTINGS.modes,
    antiOverlap: saved.antiOverlap ?? DEFAULT_DANMAKU_SETTINGS.antiOverlap,
    synchronousPlayback: saved.synchronousPlayback ?? DEFAULT_DANMAKU_SETTINGS.synchronousPlayback,
  };
}

export function saveDanmakuSettings(patch: DanmakuSettings): void {
  try {
    const clean = sanitize(patch);
    if (Object.keys(clean).length === 0) return;
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ ...loadDanmakuSettings(), ...clean }));
  } catch {
    // localStorage 不可用（隐私模式等）时不持久化
  }
}
