/**
 * 播放页 M3U8 广告过滤开关（纯前端 localStorage 持久化，默认关闭）
 */

export interface StorageLike {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

const STORAGE_KEY = "ecohub.play.adFilterEnabled";
const DEFAULT_ENABLED = false;

function resolveStorage(storage?: StorageLike | null): StorageLike | null {
  if (storage) return storage;
  if (typeof window === "undefined") return null;
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

/** 读取广告过滤全局开关，未设置或读取异常时默认关闭 */
export function readAdFilterEnabled(storage?: StorageLike | null): boolean {
  const store = resolveStorage(storage);
  if (!store) return DEFAULT_ENABLED;
  try {
    const raw = store.getItem(STORAGE_KEY);
    if (raw === null) return DEFAULT_ENABLED;
    return raw === "1" || raw === "true";
  } catch {
    return DEFAULT_ENABLED;
  }
}

/** 写入广告过滤全局开关并返回最终生效状态 */
export function writeAdFilterEnabled(
  enabled: boolean,
  storage?: StorageLike | null,
): boolean {
  const store = resolveStorage(storage);
  if (store) {
    try {
      store.setItem(STORAGE_KEY, enabled ? "1" : "0");
    } catch {
      // 隐私模式或存储配额受限时忽略持久化异常
    }
  }
  return enabled;
}
