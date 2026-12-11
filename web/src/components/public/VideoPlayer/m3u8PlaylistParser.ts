export interface ParsedSegment {
  uri: string;
  dirPrefix: string;
  stem: string;
  format: string;
  duration: number;
  activeKey: string;
  activeMap: string;
  inCueOut: boolean;
  preTags: string[];
  matchPath: string;
  dropped: boolean;
}

export interface MediaBlock {
  hasLeadingDiscontinuity: boolean;
  segments: ParsedSegment[];
  duration: number;
  singleDir: string;
  hasSingleDir: boolean;
}

export interface ParsedVodPlaylist {
  eol: string;
  hasTrailingNewline: boolean;
  headerLines: string[];
  blocks: MediaBlock[];
  hasEndList: boolean;
}

export const KEY_NONE_SENTINEL = "__NONE__";
const FALLBACK_BASE_URL = "https://m3u8.local/_base_/index.m3u8";

const RE_STREAM_INF = /#EXT-X-STREAM-INF\b/i;
const RE_VOD_TYPE = /#EXT-X-PLAYLIST-TYPE\s*:\s*VOD\b/i;
const RE_ENDLIST = /#EXT-X-ENDLIST\b/i;
const RE_CUE_OUT = /^#EXT-X-CUE-OUT(?::|-CONT\b|$)/i;
const RE_CUE_IN = /^#EXT-X-CUE-IN(?::|$)/i;
const RE_EXTINF_DUR = /^#EXTINF:([\d.]+)/;
const RE_URI_ATTR = /(URI=")([^"]*)(")/gi;
const RE_KEY_METHOD_NONE = /METHOD\s*=\s*NONE\b/i;
const RE_TRAIL_DIGITS = /^(.*?)(\d+)$/;
const RE_ALL_DIGITS = /^\d+$/;
const RE_HEX32 = /^[0-9a-f]{32}$/i;
const RE_HEX16_PLUS = /^[0-9a-f]{16,}$/i;
const RE_SEP_PREFIX = /^([a-zA-Z][a-zA-Z0-9_-]*?[_-])(\d+)$/;
const RE_WORD_PREFIX = /^([a-z]{2,12}|[A-Z]{2,12})(\d+)$/;
const RE_RANDOM_ALNUM = /^[a-zA-Z0-9]{6,14}$/;
const RE_ALL_NINES = /^9+$/;

export function isMasterPlaylist(text: string): boolean {
  return RE_STREAM_INF.test(text);
}

export function isVodMediaPlaylist(text: string): boolean {
  return !isMasterPlaylist(text) && (RE_ENDLIST.test(text) || RE_VOD_TYPE.test(text));
}

export function isVodHttpM3u8Url(rawUrl: string, isLive: boolean): boolean {
  if (isLive) return false;
  const trimmed = rawUrl.trim();
  if (!/^https?:\/\//i.test(trimmed)) return false;
  try {
    return new URL(trimmed).pathname.toLowerCase().includes(".m3u8");
  } catch {
    return trimmed.split(/[?#]/)[0].toLowerCase().includes(".m3u8");
  }
}

export function resolveM3u8UrlRef(baseURL: string, rawRef: string): string {
  const trimmed = rawRef.trim();
  if (!trimmed || !baseURL) return trimmed;
  try {
    return new URL(trimmed, baseURL).toString();
  } catch {
    return trimmed;
  }
}

function absolutizeUriAttr(tagLine: string, baseURL: string): string {
  if (!baseURL) return tagLine;
  return tagLine.replace(RE_URI_ATTR, (_all, p1: string, uri: string, p3: string) => {
    return `${p1}${resolveM3u8UrlRef(baseURL, uri)}${p3}`;
  });
}

function incrementDecimalString(digits: string): string {
  const arr = digits.split("");
  let carry = 1;
  for (let i = arr.length - 1; i >= 0; i--) {
    const sum = Number(arr[i]) + carry;
    if (sum >= 10) {
      arr[i] = String(sum - 10);
      carry = 1;
    } else {
      arr[i] = String(sum);
      carry = 0;
    }
  }
  return carry > 0 ? `1${arr.join("")}` : arr.join("");
}

export function isContiguousSequence(stemA: string, stemB: string): boolean {
  const mA = RE_TRAIL_DIGITS.exec(stemA);
  const mB = RE_TRAIL_DIGITS.exec(stemB);
  if (!mA || !mB || mA[1] !== mB[1]) return false;
  const digitsA = mA[2];
  const digitsB = mB[2];
  const normA = digitsA.replace(/^0+/, "") || "0";
  const normB = digitsB.replace(/^0+/, "") || "0";
  if (incrementDecimalString(normA) !== normB) return false;
  if (digitsA.length === digitsB.length) return true;
  return digitsB.length === digitsA.length + 1 && RE_ALL_NINES.test(normA);
}

export function hasStrongDigitLengthJump(stemA: string, stemB: string): boolean {
  const mA = RE_TRAIL_DIGITS.exec(stemA);
  const mB = RE_TRAIL_DIGITS.exec(stemB);
  if (!mA || !mB) return false;
  return Math.abs(mA[2].length - mB[2].length) >= 3 && !isContiguousSequence(stemA, stemB);
}

function classifyStemFormat(stem: string): string {
  if (RE_ALL_DIGITS.test(stem)) return "digits";
  if (RE_HEX32.test(stem)) return "hex32";
  if (RE_HEX16_PLUS.test(stem)) return "hex16_plus";
  const sep = RE_SEP_PREFIX.exec(stem);
  if (sep) return `prefix_digits:${sep[1]}`;
  const word = RE_WORD_PREFIX.exec(stem);
  if (word) return `prefix_digits:${word[1]}`;
  if (RE_RANDOM_ALNUM.test(stem)) return "random_alnum";
  return "other";
}

export function normalizeKeyLine(keyLine: string): string {
  if (!keyLine || RE_KEY_METHOD_NONE.test(keyLine)) return "";
  return keyLine;
}

export function normalizedKeyTag(seg: ParsedSegment): string {
  return normalizeKeyLine(seg.activeKey) || KEY_NONE_SENTINEL;
}

function parseSegmentLocation(rawURI: string, baseURL: string): { dirPrefix: string; stem: string; matchPath: string } {
  const effectiveBase = baseURL || FALLBACK_BASE_URL;
  try {
    const resolved = new URL(rawURI, effectiveBase);
    const pathname = resolved.pathname || "/";
    const lastSlash = pathname.lastIndexOf("/");
    const dirPath = lastSlash >= 0 ? pathname.slice(0, lastSlash + 1) : "/";
    const filename = lastSlash >= 0 ? pathname.slice(lastSlash + 1) : pathname;
    const dotIdx = filename.lastIndexOf(".");
    const stem = dotIdx > 0 ? filename.slice(0, dotIdx) : filename;
    const isSynth = resolved.hostname.toLowerCase() === "m3u8.local";
    const cleanedPath = isSynth ? pathname.replace(/^\/_base_/, "") : pathname;
    const hostPart = isSynth ? "" : resolved.hostname;
    return { dirPrefix: `${resolved.origin}${dirPath}`, stem, matchPath: `${hostPart}${cleanedPath}${resolved.search}` };
  } catch {
    const clean = rawURI.split("#")[0].split("?")[0];
    const lastSlash = clean.lastIndexOf("/");
    const dirPrefix = lastSlash >= 0 ? clean.slice(0, lastSlash + 1) : "";
    const filename = lastSlash >= 0 ? clean.slice(lastSlash + 1) : clean;
    const dotIdx = filename.lastIndexOf(".");
    return { dirPrefix, stem: dotIdx > 0 ? filename.slice(0, dotIdx) : filename, matchPath: rawURI };
  }
}

function computeBlockStats(block: MediaBlock): void {
  let duration = 0;
  let singleDir = "";
  let mixed = false;
  for (let i = 0; i < block.segments.length; i++) {
    const seg = block.segments[i];
    duration += seg.duration;
    if (i === 0) singleDir = seg.dirPrefix;
    else if (seg.dirPrefix !== singleDir) mixed = true;
  }
  block.duration = duration;
  block.singleDir = !mixed && block.segments.length > 0 ? singleDir : "";
  block.hasSingleDir = !mixed && block.segments.length > 0;
}

export function isBlockFullyDropped(block: MediaBlock): boolean {
  return block.segments.every((s) => s.dropped);
}

export function dropWholeBlock(block: MediaBlock): void {
  for (const s of block.segments) s.dropped = true;
}

export function getRemainingBlockDir(block: MediaBlock): string | null {
  let dir: string | null = null;
  for (const seg of block.segments) {
    if (seg.dropped) continue;
    if (dir === null) dir = seg.dirPrefix;
    else if (seg.dirPrefix !== dir) return null;
  }
  return dir;
}

/**
 * 将点播 M3U8 清单解析为带上下文状态的媒体块序列。
 */
export function parseVodM3u8Playlist(m3u8Text: string, baseURL: string, absolutize: boolean): ParsedVodPlaylist {
  const eol = m3u8Text.includes("\r\n") ? "\r\n" : "\n";
  const hasTrailingNewline = /\r?\n$/.test(m3u8Text);
  const rawLines = m3u8Text.replace(/\r\n/g, "\n").split("\n");
  const headerLines: string[] = [];
  const blocks: MediaBlock[] = [];
  let currentBlock: MediaBlock = { hasLeadingDiscontinuity: false, segments: [], duration: 0, singleDir: "", hasSingleDir: false };

  let inBody = false;
  let currentKey = "";
  let currentMap = "";
  let inCueOut = false;
  let pendingDuration = 0;
  let pendingSegTags: string[] = [];
  let hasEndList = false;

  for (const rawLine of rawLines) {
    const trimmed = rawLine.trim();
    if (!trimmed) continue;
    if (trimmed === "#EXT-X-ENDLIST") {
      hasEndList = true;
      break;
    }
    if (trimmed.startsWith("#EXT-X-KEY:")) {
      currentKey = absolutize ? absolutizeUriAttr(trimmed, baseURL) : trimmed;
      continue;
    }
    if (trimmed.startsWith("#EXT-X-MAP:")) {
      currentMap = absolutize ? absolutizeUriAttr(trimmed, baseURL) : trimmed;
      continue;
    }
    if (RE_CUE_OUT.test(trimmed)) {
      inBody = true;
      inCueOut = true;
      continue;
    }
    if (RE_CUE_IN.test(trimmed)) {
      inBody = true;
      inCueOut = false;
      continue;
    }
    if (trimmed === "#EXT-X-DISCONTINUITY") {
      inBody = true;
      if (currentBlock.segments.length > 0) {
        computeBlockStats(currentBlock);
        blocks.push(currentBlock);
        currentBlock = { hasLeadingDiscontinuity: true, segments: [], duration: 0, singleDir: "", hasSingleDir: false };
      } else {
        currentBlock.hasLeadingDiscontinuity = true;
      }
      pendingSegTags = [];
      pendingDuration = 0;
      continue;
    }
    if (trimmed.startsWith("#")) {
      if (trimmed.startsWith("#EXTINF:")) {
        inBody = true;
        const m = RE_EXTINF_DUR.exec(trimmed);
        if (m) pendingDuration = Number.parseFloat(m[1]) || 0;
        pendingSegTags.push(trimmed);
      } else if (!inBody) {
        headerLines.push(trimmed);
      } else {
        pendingSegTags.push(trimmed);
      }
      continue;
    }

    inBody = true;
    const loc = parseSegmentLocation(trimmed, baseURL);
    currentBlock.segments.push({
      uri: absolutize ? resolveM3u8UrlRef(baseURL, trimmed) : trimmed,
      dirPrefix: loc.dirPrefix,
      stem: loc.stem,
      format: classifyStemFormat(loc.stem),
      duration: pendingDuration,
      activeKey: currentKey,
      activeMap: currentMap,
      inCueOut,
      preTags: pendingSegTags,
      matchPath: loc.matchPath,
      dropped: false,
    });
    pendingSegTags = [];
    pendingDuration = 0;
  }

  if (currentBlock.segments.length > 0) {
    computeBlockStats(currentBlock);
    blocks.push(currentBlock);
  }
  return { eol, hasTrailingNewline, headerLines, blocks, hasEndList };
}
