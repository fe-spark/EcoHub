export interface AdFilterRemovedInfo {
  removedCount: number;
  removedDuration: number;
}

/**
 * 若开启广告过滤且当前源为点播 HTTP(S) M3U8 地址，包装为服务端统一清洗接口；否则原样返回。
 */
export function resolveWebHlsCleanUrl(
  rawUrl: string,
  enabled: boolean,
  isLive = false,
): string {
  const url = rawUrl.trim();
  if (!enabled || isLive || !url) {
    return rawUrl;
  }

  let parsed: URL;
  try {
    const base = typeof window !== "undefined" ? window.location.origin : "https://m3u8.local";
    parsed = new URL(url, base);
  } catch {
    return rawUrl;
  }

  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    return rawUrl;
  }

  const lowerPath = parsed.pathname.toLowerCase();
  if (!lowerPath.includes(".m3u8") || lowerPath.endsWith("/api/hls/clean")) {
    return rawUrl;
  }

  const target = /^https?:\/\//i.test(url) ? url : parsed.href;
  return `/api/hls/clean?u=${encodeURIComponent(target)}`;
}

/**
 * 解析服务端返回的 `X-AdFilter-Removed: <count>,<duration>` 响应头。
 */
export function parseAdFilterRemovedHeader(
  raw: string | null | undefined,
): AdFilterRemovedInfo | null {
  if (!raw) return null;
  const [countRaw, durRaw] = raw.split(",");
  const removedCount = Number.parseInt((countRaw ?? "").trim(), 10);
  const removedDuration = Number.parseFloat((durRaw ?? "").trim());
  if (!Number.isFinite(removedCount) || removedCount <= 0) {
    return null;
  }
  return {
    removedCount,
    removedDuration: Number.isFinite(removedDuration) && removedDuration > 0 ? removedDuration : 0,
  };
}

/**
 * 从 hls.js `networkDetails`（XHR 或 Fetch Response）提取 `X-AdFilter-Removed` 头。
 */
export function extractRemovedHeaderFromNetworkDetails(
  networkDetails: unknown,
): AdFilterRemovedInfo | null {
  if (!networkDetails || typeof networkDetails !== "object") {
    return null;
  }
  const details = networkDetails as {
    getResponseHeader?: (name: string) => string | null;
    headers?: { get?: (name: string) => string | null };
  };
  let headerVal: string | null = null;
  try {
    if (typeof details.getResponseHeader === "function") {
      headerVal = details.getResponseHeader("X-AdFilter-Removed");
    } else if (details.headers && typeof details.headers.get === "function") {
      headerVal = details.headers.get("X-AdFilter-Removed");
    }
  } catch {
    return null;
  }
  return parseAdFilterRemovedHeader(headerVal);
}
