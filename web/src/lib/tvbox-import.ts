// TVBox 单仓 JSON 配置解析与标准化工具，供采集站导入与自定义直连源导入共用。

export type TVBoxSourceFormat = "json" | "xml";

export interface ParsedTVBoxSite {
  /** 表格渲染与选择用的稳定临时键 */
  id: string;
  key: string;
  /** 清洗并按需截断后的推荐名称 */
  name: string;
  /** JSON 原始名称，用于对照提示 */
  rawName: string;
  /** 0: XML, 1: JSON */
  type: 0 | 1;
  format: TVBoxSourceFormat;
  /** 清洗后的采集接口地址 */
  api: string;
  /** 用于去重比对的规范化键 */
  dedupeKey: string;
  searchable: boolean;
  /** 是否与当前页面已有站点重复 */
  alreadyExists: boolean;
}

export interface TVBoxParseStats {
  total: number;
  matched: number;
  filteredPlugin: number;
  filteredInvalidApi: number;
  dedupedInPayload: number;
  existingMatched: number;
}

export interface TVBoxParseResult {
  items: ParsedTVBoxSite[];
  stats: TVBoxParseStats;
  error?: string;
}

export interface ParseTVBoxOptions {
  /** 页面已有站点的 URI/API 列表，用于去重标记 */
  existingApis?: string[];
  /** 推荐名称的最大 UTF-8 字节数（采集站模式传 20） */
  maxNameBytes?: number;
}

const COLLECT_QUERY_KEYS = new Set(["ac", "pg", "t", "wd", "ids", "h"]);
const utf8Encoder = new TextEncoder();

/** 计算字符串的 UTF-8 字节长度（与 Go 端 len(s) 一致）。 */
export function utf8ByteLength(text: string): number {
  return utf8Encoder.encode(text).length;
}

/** 按 Unicode 字符边界安全截断字符串，保证 UTF-8 字节数不超过 maxBytes。 */
export function truncateToUtf8Bytes(text: string, maxBytes: number): string {
  if (maxBytes <= 0 || !text) {
    return "";
  }
  let used = 0;
  let out = "";
  for (const ch of text) {
    const size = utf8ByteLength(ch);
    if (used + size > maxBytes) {
      break;
    }
    out += ch;
    used += size;
  }
  return out.trim();
}

/** 轻量状态机：跳过字符串字面量，剔除 //、/* *\/ 注释及 }/] 前的尾逗号。 */
export function stripJsonCommentsAndTrailingCommas(raw: string): string {
  const src = raw.replace(/^\uFEFF/, "");
  let out = "";
  let i = 0;
  let inString = false;
  let escaped = false;

  while (i < src.length) {
    const ch = src[i];
    const next = src[i + 1];

    if (inString) {
      out += ch;
      if (escaped) {
        escaped = false;
      } else if (ch === "\\") {
        escaped = true;
      } else if (ch === '"') {
        inString = false;
      }
      i += 1;
      continue;
    }

    if (ch === '"') {
      inString = true;
      out += ch;
      i += 1;
      continue;
    }

    if (ch === "/" && next === "/") {
      i += 2;
      while (i < src.length && src[i] !== "\n" && src[i] !== "\r") {
        i += 1;
      }
      continue;
    }

    if (ch === "/" && next === "*") {
      i += 2;
      while (i < src.length && !(src[i] === "*" && src[i + 1] === "/")) {
        i += 1;
      }
      i += i < src.length ? 2 : 0;
      continue;
    }

    out += ch;
    i += 1;
  }

  // 再做一轮字符串感知的尾逗号清理
  let cleaned = "";
  i = 0;
  inString = false;
  escaped = false;
  while (i < out.length) {
    const ch = out[i];
    if (inString) {
      cleaned += ch;
      if (escaped) {
        escaped = false;
      } else if (ch === "\\") {
        escaped = true;
      } else if (ch === '"') {
        inString = false;
      }
      i += 1;
      continue;
    }
    if (ch === '"') {
      inString = true;
      cleaned += ch;
      i += 1;
      continue;
    }
    if (ch === ",") {
      let j = i + 1;
      while (j < out.length && /\s/.test(out[j])) {
        j += 1;
      }
      if (out[j] === "}" || out[j] === "]") {
        i += 1;
        continue;
      }
    }
    cleaned += ch;
    i += 1;
  }
  return cleaned.trim();
}

/** 规范化采集接口地址：仅保留 http/https，移除 ac/pg 等采集参数。 */
export function normalizeCollectApiUrl(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed || !/^https?:\/\//i.test(trimmed)) {
    return null;
  }
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    return null;
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    return null;
  }
  if (!parsed.hostname) {
    return null;
  }
  parsed.hash = "";
  for (const key of Array.from(parsed.searchParams.keys())) {
    if (COLLECT_QUERY_KEYS.has(key.toLowerCase())) {
      parsed.searchParams.delete(key);
    }
  }
  return parsed.toString();
}

/** 生成用于查重的规范化键（忽略协议差异、大小写与末尾斜杠）。 */
export function buildApiDedupeKey(raw: string): string {
  const normalized = normalizeCollectApiUrl(raw);
  if (!normalized) {
    return "";
  }
  const parsed = new URL(normalized);
  const path = parsed.pathname.replace(/\/+$/, "") || "/";
  const sortedParams = Array.from(parsed.searchParams.entries())
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k}=${v}`)
    .join("&");
  const port = parsed.port ? `:${parsed.port}` : "";
  return `${parsed.hostname.toLowerCase()}${port}${path}${sortedParams ? `?${sortedParams}` : ""}`;
}

function stripDecorations(text: string): string {
  return text
    .replace(/[\p{Extended_Pictographic}\uFE0F\u200D]/gu, "")
    .replace(/\s+/g, " ")
    .trim();
}

/** 清洗 TVBox 常见的 Emoji 与竖线装饰名（如 "🔥┃红牛资源┃采集" -> "红牛资源"）。 */
export function sanitizeSiteName(raw: string, fallbackKey = "", api = ""): string {
  const cleaned = stripDecorations(raw);
  if (cleaned) {
    const parts = cleaned
      .split(/[┃|｜丨│]+/)
      .map((part) => part.trim())
      .filter((part) => part.length > 0);
    if (parts.length > 0) {
      return parts[0];
    }
    return cleaned;
  }
  const keyClean = stripDecorations(fallbackKey);
  if (keyClean) {
    return keyClean;
  }
  try {
    return new URL(api).hostname;
  } catch {
    return "未命名站点";
  }
}

function parseSiteType(value: unknown): 0 | 1 | null {
  if (value === 0 || value === "0") {
    return 0;
  }
  if (value === 1 || value === "1") {
    return 1;
  }
  return null;
}

function parseSearchable(value: unknown): boolean {
  if (value === undefined || value === null) {
    return true;
  }
  if (typeof value === "boolean") {
    return value;
  }
  if (typeof value === "number") {
    return value !== 0;
  }
  const text = String(value).trim().toLowerCase();
  return text !== "0" && text !== "false";
}

/** 解析粘贴的 TVBox JSON 文本，提取其中的 type: 0/1 标准苹果 CMS 站点。 */
export function parseTVBoxSitesJson(
  raw: string,
  options: ParseTVBoxOptions = {},
): TVBoxParseResult {
  const emptyStats: TVBoxParseStats = {
    total: 0,
    matched: 0,
    filteredPlugin: 0,
    filteredInvalidApi: 0,
    dedupedInPayload: 0,
    existingMatched: 0,
  };

  if (!raw.trim()) {
    return { items: [], stats: emptyStats, error: "请先粘贴 TVBox JSON 配置内容" };
  }

  let data: unknown;
  try {
    data = JSON.parse(stripJsonCommentsAndTrailingCommas(raw));
  } catch {
    return { items: [], stats: emptyStats, error: "JSON 格式无效，请确认粘贴的是完整的单仓配置" };
  }

  if (!data || typeof data !== "object" || !Array.isArray((data as { sites?: unknown }).sites)) {
    const urls = (data as { urls?: unknown } | null)?.urls;
    if (Array.isArray(urls)) {
      return {
        items: [],
        stats: emptyStats,
        error: `检测到多仓目录配置（含 ${urls.length} 个子仓），请填入其中某个单仓地址`,
      };
    }
    return { items: [], stats: emptyStats, error: "配置中缺少有效的 sites 数组" };
  }

  const existingKeys = new Set(
    (options.existingApis ?? [])
      .map((api) => buildApiDedupeKey(api))
      .filter(Boolean),
  );
  const seenInPayload = new Set<string>();
  const sites = (data as { sites: unknown[] }).sites;
  const items: ParsedTVBoxSite[] = [];
  const stats: TVBoxParseStats = { ...emptyStats, total: sites.length };

  sites.forEach((entry, index) => {
    if (!entry || typeof entry !== "object") {
      stats.filteredPlugin += 1;
      return;
    }
    const rec = entry as Record<string, unknown>;
    const siteType = parseSiteType(rec.type);
    if (siteType === null) {
      stats.filteredPlugin += 1;
      return;
    }

    const rawApi = typeof rec.api === "string" ? rec.api : "";
    const api = normalizeCollectApiUrl(rawApi);
    if (!api) {
      stats.filteredInvalidApi += 1;
      return;
    }

    const dedupeKey = buildApiDedupeKey(api);
    if (!dedupeKey || seenInPayload.has(dedupeKey)) {
      stats.dedupedInPayload += 1;
      return;
    }
    seenInPayload.add(dedupeKey);

    const rawName = typeof rec.name === "string" ? rec.name.trim() : "";
    const key = typeof rec.key === "string" ? rec.key.trim() : "";
    let name = sanitizeSiteName(rawName, key, api);
    if (options.maxNameBytes && options.maxNameBytes > 0) {
      name = truncateToUtf8Bytes(name, options.maxNameBytes) || truncateToUtf8Bytes(key || "站点", options.maxNameBytes);
    }

    const alreadyExists = existingKeys.has(dedupeKey);
    if (alreadyExists) {
      stats.existingMatched += 1;
    }

    items.push({
      id: `${index}-${dedupeKey}`,
      key,
      name,
      rawName: rawName || key || name,
      type: siteType,
      format: siteType === 0 ? "xml" : "json",
      api,
      dedupeKey,
      searchable: parseSearchable(rec.searchable),
      alreadyExists,
    });
  });

  stats.matched = items.length;
  return { items, stats };
}
