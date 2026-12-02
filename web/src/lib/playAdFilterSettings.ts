/**
 * 播放页 M3U8 广告过滤设置（纯前端 localStorage 持久化）
 *
 * 支持全局开关（默认开启）以及按播放源粒度本地禁用。
 */

export interface AdFilterSettings {
  enabled: boolean;
  disabledSourceIds: string[];
}

export interface StorageLike {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

const STORAGE_KEY = "ecohub.play.adFilter";

const DEFAULT_SETTINGS: AdFilterSettings = {
  enabled: true,
  disabledSourceIds: [],
};

function resolveStorage(storage?: StorageLike | null): StorageLike | null {
  if (storage) return storage;
  if (typeof window === "undefined") return null;
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

function sanitizeSettings(raw: unknown): AdFilterSettings {
  if (!raw || typeof raw !== "object") {
    return { enabled: DEFAULT_SETTINGS.enabled, disabledSourceIds: [] };
  }
  const obj = raw as Record<string, unknown>;
  const enabled = typeof obj.enabled === "boolean" ? obj.enabled : DEFAULT_SETTINGS.enabled;
  const disabledSourceIds = Array.isArray(obj.disabledSourceIds)
    ? Array.from(
        new Set(
          obj.disabledSourceIds
            .filter((item): item is string => typeof item === "string")
            .map((item) => item.trim())
            .filter(Boolean),
        ),
      )
    : [];
  return { enabled, disabledSourceIds };
}

function persistSettings(next: AdFilterSettings, storage?: StorageLike | null): AdFilterSettings {
  const clean = sanitizeSettings(next);
  const store = resolveStorage(storage);
  if (store) {
    try {
      store.setItem(STORAGE_KEY, JSON.stringify(clean));
    } catch {
      // 隐私模式或存储配额受限时忽略持久化异常
    }
  }
  return clean;
}

/** 提取用于广告过滤开关的稳定源标识（采集站优先按 sourceId 聚合，手动线路按 id 区分） */
export function getAdFilterSourceKey(source?: { id?: string; sourceId?: string } | null): string {
  const sourceId = typeof source?.sourceId === "string" ? source.sourceId.trim() : "";
  if (sourceId && sourceId !== "manual") {
    return sourceId;
  }
  return typeof source?.id === "string" ? source.id.trim() : "";
}

export function loadAdFilterSettings(storage?: StorageLike | null): AdFilterSettings {
  const store = resolveStorage(storage);
  if (!store) {
    return { enabled: DEFAULT_SETTINGS.enabled, disabledSourceIds: [] };
  }
  try {
    const raw = store.getItem(STORAGE_KEY);
    if (!raw) {
      return { enabled: DEFAULT_SETTINGS.enabled, disabledSourceIds: [] };
    }
    return sanitizeSettings(JSON.parse(raw));
  } catch {
    return { enabled: DEFAULT_SETTINGS.enabled, disabledSourceIds: [] };
  }
}

export function writeAdFilterGlobalEnabled(
  enabled: boolean,
  storage?: StorageLike | null,
): AdFilterSettings {
  const current = loadAdFilterSettings(storage);
  return persistSettings({ ...current, enabled }, storage);
}

export function setAdFilterSourceDisabled(
  sourceKey: string,
  disabled: boolean,
  storage?: StorageLike | null,
): AdFilterSettings {
  const cleanKey = sourceKey.trim();
  const current = loadAdFilterSettings(storage);
  if (!cleanKey) return current;

  const set = new Set(current.disabledSourceIds);
  if (disabled) {
    set.add(cleanKey);
  } else {
    set.delete(cleanKey);
  }
  return persistSettings({ ...current, disabledSourceIds: Array.from(set) }, storage);
}

export function isAdFilterEffectiveForSource(
  settings: AdFilterSettings,
  sourceKey?: string,
): boolean {
  if (!settings.enabled) return false;
  const cleanKey = sourceKey?.trim() || "";
  if (!cleanKey) return true;
  return !settings.disabledSourceIds.includes(cleanKey);
}
