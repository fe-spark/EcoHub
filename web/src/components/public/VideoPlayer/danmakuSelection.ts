/**
 * 按影片 ID（mid）在本地记住观看者手动确认的全网弹幕作品，换集或刷新后自动沿用。
 */

export interface DanmakuSelection {
  animeId?: number;
  animeTitle: string;
}

interface StoredDanmakuSelection extends DanmakuSelection {
  updatedAt: number;
}

const STORAGE_KEY = "ecohub:danmaku-selection";
const MAX_ENTRIES = 200;

function readMap(): Record<string, StoredDanmakuSelection> {
  try {
    const raw = JSON.parse(window.localStorage.getItem(STORAGE_KEY) || "null");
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

function writeMap(map: Record<string, StoredDanmakuSelection>): void {
  try {
    const entries = Object.entries(map);
    if (entries.length > MAX_ENTRIES) {
      entries.sort((a, b) => b[1].updatedAt - a[1].updatedAt);
      map = Object.fromEntries(entries.slice(0, MAX_ENTRIES));
    }
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(map));
  } catch {
    // 隐私模式等场景忽略持久化失败
  }
}

export function loadDanmakuSelection(filmId?: string | number): DanmakuSelection | null {
  if (filmId == null || String(filmId).trim() === "") return null;
  const hit = readMap()[String(filmId)];
  if (!hit) return null;
  return { animeId: hit.animeId, animeTitle: hit.animeTitle };
}

export function saveDanmakuSelection(filmId: string | number | undefined, selection: DanmakuSelection): void {
  if (filmId == null || String(filmId).trim() === "") return;
  const animeTitle = selection.animeTitle.trim();
  const animeId = selection.animeId && selection.animeId > 0 ? selection.animeId : undefined;
  if (!animeTitle && !animeId) return;
  const map = readMap();
  map[String(filmId)] = { animeId, animeTitle, updatedAt: Date.now() };
  writeMap(map);
}

export function clearDanmakuSelection(filmId?: string | number): void {
  if (filmId == null || String(filmId).trim() === "") return;
  const map = readMap();
  const key = String(filmId);
  if (!(key in map)) return;
  delete map[key];
  writeMap(map);
}
