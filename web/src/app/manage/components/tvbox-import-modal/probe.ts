import { ApiGet, ApiPost } from "@/lib/client-api";
import { type ParsedTVBoxSite, truncateToUtf8Bytes } from "@/lib/tvbox-import";

export const MAX_NAME_BYTES = 20;
const PROBE_CONCURRENCY = 4;

export interface ProbeState {
  status: "ok" | "fail";
  message?: string;
}

export interface FailedTVBoxSite extends ParsedTVBoxSite {
  reason: string;
}

/** 通过后端安全代拉外部 TVBox 订阅地址原文（带 okhttp UA 与 SSRF 防护）。 */
export async function fetchTVBoxUrlContent(
  url: string,
  useProxy: boolean,
): Promise<{ content?: string; error?: string }> {
  try {
    const resp = await ApiPost<{ content?: string }>("/manage/collect/tvbox/fetch", {
      url: url.trim(),
      useProxy,
    });
    if (resp.code === 0 && typeof resp.data?.content === "string") {
      return { content: resp.data.content };
    }
    return { error: resp.msg || "拉取订阅地址失败" };
  } catch {
    return { error: "拉取订阅地址请求异常" };
  }
}

/** 读取全局采集代理是否就绪（仅管理员可查询）。 */
export async function fetchSpiderProxyReady(isAdmin: boolean): Promise<boolean> {
  if (!isAdmin) {
    return false;
  }
  try {
    const resp = await ApiGet("/manage/proxy/config");
    if (resp.code === 0 && resp.data) {
      return Boolean(
        resp.data.enabled &&
          String(resp.data.proxyUrl || "").trim() &&
          resp.data.modules?.spider,
      );
    }
    return false;
  } catch {
    return false;
  }
}

/** 测活单个站点，返回可用或失败原因。 */
export async function probeSingleTVBoxSite(
  item: ParsedTVBoxSite,
  useProxy: boolean,
): Promise<ProbeState> {
  // 测活接口校验 name UTF-8 字节数 ≤ 20，直连源模式可能较长，临时截断仅用于探测
  const safeName = truncateToUtf8Bytes(item.name.trim(), MAX_NAME_BYTES) || "站点";
  try {
    const resp = await ApiPost("/manage/collect/test", {
      name: safeName,
      uri: item.api,
      format: item.format,
      useProxy,
    });
    if (resp.code === 0) {
      return { status: "ok", message: "可用" };
    }
    return { status: "fail", message: resp.msg || "测活失败" };
  } catch {
    return { status: "fail", message: "请求异常" };
  }
}

interface ProbeBatchOptions {
  items: ParsedTVBoxSite[];
  useProxy: boolean;
  isCancelled: () => boolean;
  onItemUpdate: (id: string, state: ProbeState) => void;
  onProgress: (done: number, total: number) => void;
}

/** 以低并发度复用 /manage/collect/test 批量测活待导入站点。 */
export async function probeTVBoxSites({
  items,
  useProxy,
  isCancelled,
  onItemUpdate,
  onProgress,
}: ProbeBatchOptions): Promise<{ ok: number; fail: number; total: number }> {
  const total = items.length;
  let cursor = 0;
  let done = 0;
  let ok = 0;
  let fail = 0;

  const runWorker = async () => {
    while (!isCancelled()) {
      const idx = cursor;
      cursor += 1;
      if (idx >= total) break;
      const item = items[idx];
      const state = await probeSingleTVBoxSite(item, useProxy);
      if (isCancelled()) break;
      if (state.status === "ok") {
        ok += 1;
      } else {
        fail += 1;
      }
      onItemUpdate(item.id, state);
      done += 1;
      onProgress(done, total);
    }
  };

  await Promise.all(
    Array.from({ length: Math.min(PROBE_CONCURRENCY, total) }, () => runWorker()),
  );
  return { ok, fail, total };
}
