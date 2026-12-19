import type { HistoryRecord } from "@/lib/historyStorage";

const DRAFT_TTL_MS = 24 * 60 * 60 * 1000;

export type Position = Pick<HistoryRecord, "sourceId" | "episodeIndex" | "episode" | "currentTime" | "duration">;
type Draft = { mid: string; revision: string; position: Position; savedAt: number };

export function readProgressDraft(key: string): Draft | null {
  try {
    const raw = localStorage.getItem(key);
    const draft = raw ? JSON.parse(raw) : null;
    if (draft && typeof draft.revision === "string" && typeof draft.mid === "string" &&
      Number.isFinite(draft.position?.currentTime) && Date.now() - draft.savedAt < DRAFT_TTL_MS) return draft;
  } catch {
    // 浏览器禁用存储时，播放与云端保存仍可使用。
  }
  return null;
}

export function writeProgressDraft(key: string, draft: Draft) {
  try {
    localStorage.setItem(key, JSON.stringify(draft));
    return true;
  } catch {
    return false;
  }
}

export function removeProgressDraft(key: string, mid: string, savedAt: number) {
  try {
    const draft = readProgressDraft(key);
    if (draft?.mid === mid && draft.savedAt === savedAt) localStorage.removeItem(key);
  } catch {
    // 存储不可用时无需清理。
  }
}
