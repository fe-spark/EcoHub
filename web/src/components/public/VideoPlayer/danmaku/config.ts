/**
 * 弹幕显示设置与手动选片的本地持久化（localStorage）。
 */
import type { Size } from "./layout";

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

const SETTINGS_STORAGE_KEY = "ecohub:danmaku-settings";
const SELECTION_STORAGE_KEY = "ecohub:danmaku-selection";
const MAX_SELECTION_ENTRIES = 200;

const isSize = (v: unknown): v is Size =>
  (typeof v === "number" && Number.isFinite(v)) || (typeof v === "string" && /^\d+(\.\d+)?%$/.test(v));

function sanitizeSettings(raw: unknown): DanmakuSettings {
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
    return sanitizeSettings(JSON.parse(window.localStorage.getItem(SETTINGS_STORAGE_KEY) || "null"));
  } catch {
    return {};
  }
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
    const clean = sanitizeSettings(patch);
    if (Object.keys(clean).length === 0) return;
    window.localStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify({ ...loadDanmakuSettings(), ...clean }));
  } catch {
    // 隐私模式等场景忽略持久化失败
  }
}

export interface DanmakuSelection {
  animeId?: number;
  animeTitle: string;
}

interface StoredDanmakuSelection extends DanmakuSelection {
  updatedAt: number;
}

function readSelectionMap(): Record<string, StoredDanmakuSelection> {
  try {
    const raw = JSON.parse(window.localStorage.getItem(SELECTION_STORAGE_KEY) || "null");
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
    const out: Record<string, StoredDanmakuSelection> = {};
    for (const [k, v] of Object.entries(raw as Record<string, unknown>)) {
      if (!v || typeof v !== "object") continue;
      const item = v as Record<string, unknown>;
      const animeTitle = typeof item.animeTitle === "string" ? item.animeTitle.trim() : "";
      const animeId = typeof item.animeId === "number" && item.animeId > 0 ? item.animeId : undefined;
      if (!animeTitle && !animeId) continue;
      out[k] = {
        animeTitle,
        animeId,
        updatedAt: typeof item.updatedAt === "number" ? item.updatedAt : 0,
      };
    }
    return out;
  } catch {
    return {};
  }
}

function writeSelectionMap(map: Record<string, StoredDanmakuSelection>): void {
  try {
    const entries = Object.entries(map);
    if (entries.length > MAX_SELECTION_ENTRIES) {
      entries.sort((a, b) => b[1].updatedAt - a[1].updatedAt);
      map = Object.fromEntries(entries.slice(0, MAX_SELECTION_ENTRIES));
    }
    window.localStorage.setItem(SELECTION_STORAGE_KEY, JSON.stringify(map));
  } catch {
    // 隐私模式等场景忽略持久化失败
  }
}

export function loadDanmakuSelection(filmId?: string | number): DanmakuSelection | null {
  if (filmId == null || String(filmId).trim() === "") return null;
  const hit = readSelectionMap()[String(filmId)];
  if (!hit) return null;
  return { animeId: hit.animeId, animeTitle: hit.animeTitle };
}

export function saveDanmakuSelection(filmId: string | number | undefined, selection: DanmakuSelection): void {
  if (filmId == null || String(filmId).trim() === "") return;
  const animeTitle = selection.animeTitle.trim();
  const animeId = selection.animeId && selection.animeId > 0 ? selection.animeId : undefined;
  if (!animeTitle && !animeId) return;
  const map = readSelectionMap();
  map[String(filmId)] = { animeId, animeTitle, updatedAt: Date.now() };
  writeSelectionMap(map);
}

export function clearDanmakuSelection(filmId?: string | number): void {
  if (filmId == null || String(filmId).trim() === "") return;
  const map = readSelectionMap();
  const key = String(filmId);
  if (!(key in map)) return;
  delete map[key];
  writeSelectionMap(map);
}
