export interface AdFilterRemovedInfo {
  removedCount: number;
  removedDuration: number;
}

const MASTER_PLAYLIST = /#EXT-X-STREAM-INF/i;

export function isHttpM3u8Url(rawUrl: string): boolean {
  const trimmed = rawUrl.trim();
  if (!/^https?:\/\//i.test(trimmed)) return false;
  return trimmed.split(/[?#]/)[0].toLowerCase().includes(".m3u8");
}

/** 把点播地址换成同源 /api/hls/clean。非 http(s) m3u8 或没有站点源时返回 null。 */
export function buildHlsCleanUrl(rawUrl: string, origin?: string): string | null {
  const base = (origin ?? (typeof window === "undefined" ? "" : window.location.origin)).replace(/\/+$/, "");
  const target = rawUrl.trim();
  if (!base || !isHttpM3u8Url(target)) return null;
  const url = new URL("/api/hls/clean", base);
  url.searchParams.set("u", target);
  return url.toString();
}

/**
 * 从清洗接口的响应头和正文得到跳过统计。
 * 主清单还没有分片统计，返回 null。媒体清单没有响应头时按 0 段提示。
 */
export function readCleanPlaylistInfo(header: string | null | undefined, body: string): AdFilterRemovedInfo | null {
  if (!body.includes("#EXTM3U") || MASTER_PLAYLIST.test(body)) return null;
  if (!header) return { removedCount: 0, removedDuration: 0 };
  const [countRaw, durRaw] = header.split(",");
  const removedCount = Number(countRaw);
  const removedDuration = Number(durRaw);
  if (!Number.isFinite(removedCount) || removedCount < 0) {
    return { removedCount: 0, removedDuration: 0 };
  }
  return {
    removedCount,
    removedDuration: Number.isFinite(removedDuration) ? removedDuration : 0,
  };
}

export function formatAdFilterSummary(result: AdFilterRemovedInfo): string {
  if (result.removedCount <= 0) {
    return "广告过滤已开启 · 跳过 0 段广告";
  }
  const sec = Math.max(1, Math.round(result.removedDuration));
  return `已跳过 ${result.removedCount} 段插播广告 · 约 ${sec} 秒`;
}

/** 从主清单提取首条子清单绝对地址；非主清单或无子链时返回 null。 */
export function extractMasterVariantUrl(body: string, baseUrl: string): string | null {
  if (!body.includes("#EXTM3U") || !MASTER_PLAYLIST.test(body)) return null;
  let expectUri = false;
  for (const raw of body.split("\n")) {
    const line = raw.trim();
    if (!line) continue;
    if (line.startsWith("#")) {
      if (MASTER_PLAYLIST.test(line)) expectUri = true;
      continue;
    }
    if (expectUri) {
      try {
        return new URL(line, baseUrl).toString();
      } catch {
        return null;
      }
    }
  }
  return null;
}

/** 拉取清洗清单统计；遇到主清单时继续跟进子清单（最多 2 跳）。 */
export async function fetchCleanPlaylistInfo(
  cleanUrl: string,
  signal?: AbortSignal,
  fetchImpl: typeof fetch = fetch,
): Promise<AdFilterRemovedInfo | null> {
  let currentUrl = cleanUrl;
  for (let hop = 0; hop < 3; hop++) {
    if (signal?.aborted) return null;
    const resp = await fetchImpl(currentUrl, { credentials: "same-origin", signal });
    if (!resp.ok) return null;
    const body = await resp.text();
    const info = readCleanPlaylistInfo(resp.headers.get("X-AdFilter-Removed"), body);
    if (info) return info;
    const nextUrl = extractMasterVariantUrl(body, currentUrl);
    if (!nextUrl || nextUrl === currentUrl) return null;
    currentUrl = nextUrl;
  }
  return null;
}
