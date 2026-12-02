/**
 * M3U8 媒体播放列表解析、分片序号分析与安全重建工具
 *
 * Adapted from 101Movies (https://github.com/dexterchock/101movies/blob/main/src/m3u8Filter.ts)
 * Copyright (c) 2026 Dexter
 * Licensed under the MIT License
 */

export interface ParsedSegment {
  rawUri: string;
  dirPrefix: string;
  stem: string;
  format: string;
  duration: number;
  activeKey: string | null;
  activeMap: string | null;
  inCueOut: boolean;
  preTags: string[];
  matchPath: string;
  dropped: boolean;
}

export interface MediaBlock {
  hasLeadingDiscontinuity: boolean;
  segments: ParsedSegment[];
  duration: number;
  singleDir: string | null;
}

const FALLBACK_BASE_URL = "https://m3u8.local/_base_/index.m3u8";

function incrementDecimalString(digits: string): string {
  let carry = 1;
  let out = "";
  for (let i = digits.length - 1; i >= 0; i--) {
    const sum = Number(digits.charAt(i)) + carry;
    if (sum >= 10) {
      out = String(sum - 10) + out;
      carry = 1;
    } else {
      out = String(sum) + out;
      carry = 0;
    }
  }
  return carry > 0 ? "1" + out : out;
}

export function isContiguousSequence(stemA: string, stemB: string): boolean {
  const matchA = stemA.match(/^(.*?)(\d+)$/);
  const matchB = stemB.match(/^(.*?)(\d+)$/);
  if (!matchA || !matchB) return false;

  const [, prefixA, digitsA] = matchA;
  const [, prefixB, digitsB] = matchB;
  if (prefixA !== prefixB) return false;

  const normA = digitsA.replace(/^0+/, "") || "0";
  const normB = digitsB.replace(/^0+/, "") || "0";
  if (incrementDecimalString(normA) !== normB) return false;

  if (digitsA.length === digitsB.length) return true;
  // 位数进位（如 999 -> 1000、seg_099 -> seg_100）
  return digitsB.length === digitsA.length + 1 && /^9+$/.test(normA);
}

function classifyStemFormat(stem: string): string {
  if (/^\d+$/.test(stem)) return "digits";
  if (/^[0-9a-f]{32}$/i.test(stem)) return "hex32";
  if (/^[0-9a-f]{16,}$/i.test(stem)) return "hex16_plus";

  const sepPrefix = stem.match(/^([a-zA-Z][a-zA-Z0-9_-]*?[_-])(\d+)$/);
  if (sepPrefix) return "prefix_digits:" + sepPrefix[1];

  const wordPrefix = stem.match(/^([a-z]{2,12}|[A-Z]{2,12})(\d+)$/);
  if (wordPrefix) return "prefix_digits:" + wordPrefix[1];

  if (/^[a-zA-Z0-9]{6,14}$/.test(stem)) return "random_alnum";
  return "other";
}

export function normalizeKey(keyLine: string | null): string | null {
  if (!keyLine) return null;
  if (/METHOD\s*=\s*NONE\b/i.test(keyLine)) return null;
  return keyLine;
}

function parseSegmentLocation(rawUri: string, baseUrl?: string) {
  const effectiveBase = baseUrl || FALLBACK_BASE_URL;
  try {
    const parsed = new URL(rawUri, effectiveBase);
    const pathname = parsed.pathname || "/";
    const lastSlash = pathname.lastIndexOf("/");
    const dirPath = lastSlash >= 0 ? pathname.slice(0, lastSlash + 1) : "/";
    const filename = lastSlash >= 0 ? pathname.slice(lastSlash + 1) : pathname;
    const dotIdx = filename.lastIndexOf(".");
    const stem = dotIdx > 0 ? filename.slice(0, dotIdx) : filename;
    const isSyntheticHost = parsed.hostname === "m3u8.local";
    const cleanedPath = isSyntheticHost
      ? pathname.replace(/^\/_base_(?=\/)/, "")
      : pathname;
    const matchPath =
      (isSyntheticHost ? "" : parsed.hostname) + cleanedPath + parsed.search;

    return {
      dirPrefix: parsed.origin + dirPath,
      stem,
      matchPath,
    };
  } catch {
    const clean = rawUri.split("?")[0].split("#")[0];
    const lastSlash = clean.lastIndexOf("/");
    const dirPrefix = lastSlash >= 0 ? clean.slice(0, lastSlash + 1) : "";
    const filename = lastSlash >= 0 ? clean.slice(lastSlash + 1) : clean;
    const dotIdx = filename.lastIndexOf(".");
    const stem = dotIdx > 0 ? filename.slice(0, dotIdx) : filename;
    return {
      dirPrefix,
      stem,
      matchPath: rawUri,
    };
  }
}

function isHeaderOnlyTag(trimmed: string): boolean {
  return (
    trimmed === "#EXTM3U" ||
    trimmed.startsWith("#EXT-X-VERSION:") ||
    trimmed.startsWith("#EXT-X-TARGETDURATION:") ||
    trimmed.startsWith("#EXT-X-MEDIA-SEQUENCE:") ||
    trimmed.startsWith("#EXT-X-PLAYLIST-TYPE:") ||
    trimmed.startsWith("#EXT-X-DISCONTINUITY-SEQUENCE:") ||
    trimmed.startsWith("#EXT-X-ALLOW-CACHE:") ||
    trimmed.startsWith("#EXT-X-INDEPENDENT-SEGMENTS") ||
    trimmed.startsWith("#EXT-X-START:")
  );
}

function computeBlockStats(block: MediaBlock): void {
  let duration = 0;
  let singleDir: string | null = null;
  let mixedDir = false;

  for (let i = 0; i < block.segments.length; i++) {
    const seg = block.segments[i];
    duration += seg.duration;
    if (i === 0) {
      singleDir = seg.dirPrefix;
    } else if (seg.dirPrefix !== singleDir) {
      mixedDir = true;
    }
  }

  block.duration = duration;
  block.singleDir = mixedDir ? null : singleDir;
}

export function isBlockFullyDropped(block: MediaBlock): boolean {
  return block.segments.every((seg) => seg.dropped);
}

export function dropWholeBlock(block: MediaBlock): void {
  for (const seg of block.segments) {
    seg.dropped = true;
  }
}

export function getRemainingBlockDir(block: MediaBlock): string | null {
  let dir: string | null = null;
  for (const seg of block.segments) {
    if (seg.dropped) continue;
    if (dir === null) {
      dir = seg.dirPrefix;
    } else if (seg.dirPrefix !== dir) {
      return null;
    }
  }
  return dir;
}

export function parseMediaBlocks(m3u8Text: string, baseUrl?: string) {
  const rawLines = m3u8Text.split(/\r?\n/);
  const headerLines: string[] = [];
  const blocks: MediaBlock[] = [];
  let currentBlock: MediaBlock = {
    hasLeadingDiscontinuity: false,
    segments: [],
    duration: 0,
    singleDir: null,
  };

  let inBody = false;
  let currentKey: string | null = null;
  let currentMap: string | null = null;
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
      currentKey = trimmed;
      continue;
    }
    if (trimmed.startsWith("#EXT-X-MAP:")) {
      currentMap = trimmed;
      continue;
    }
    if (/^#EXT-X-CUE-OUT(?::|-CONT\b|$)/i.test(trimmed)) {
      inBody = true;
      inCueOut = true;
      continue;
    }
    if (/^#EXT-X-CUE-IN(?::|$)/i.test(trimmed)) {
      inBody = true;
      inCueOut = false;
      continue;
    }
    if (trimmed === "#EXT-X-DISCONTINUITY") {
      inBody = true;
      if (currentBlock.segments.length > 0) {
        computeBlockStats(currentBlock);
        blocks.push(currentBlock);
        currentBlock = {
          hasLeadingDiscontinuity: true,
          segments: [],
          duration: 0,
          singleDir: null,
        };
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
        const durMatch = trimmed.match(/^#EXTINF:([\d.]+)/);
        pendingDuration = durMatch ? Number(durMatch[1]) || 0 : 0;
        pendingSegTags.push(trimmed);
      } else if (!inBody && isHeaderOnlyTag(trimmed)) {
        headerLines.push(trimmed);
      } else if (!inBody && blocks.length === 0 && currentBlock.segments.length === 0) {
        if (pendingSegTags.length === 0) {
          headerLines.push(trimmed);
        } else {
          pendingSegTags.push(trimmed);
        }
      } else {
        pendingSegTags.push(trimmed);
      }
      continue;
    }

    inBody = true;
    const loc = parseSegmentLocation(trimmed, baseUrl);
    currentBlock.segments.push({
      rawUri: trimmed,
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

  return { headerLines, blocks, hasEndList };
}

/** 重建过滤后的安全播放列表，保留非连续拼接边界与有效 KEY/MAP 状态 */
export function rebuildM3u8Playlist(
  headerLines: string[],
  blocks: MediaBlock[],
  hasEndList: boolean,
  eol: string,
  hasTrailingNewline: boolean,
): string {
  const outLines: string[] = headerLines.slice();
  let lastEmittedKey: string | null = null;
  let lastEmittedMap: string | null = null;
  let lastKeptSeg: ParsedSegment | null = null;
  let hadDropSinceLastKept = false;

  for (const block of blocks) {
    let isFirstKeptInBlock = true;
    for (const seg of block.segments) {
      if (seg.dropped) {
        hadDropSinceLastKept = true;
        continue;
      }

      if (lastKeptSeg === null || !hadDropSinceLastKept) {
        if (isFirstKeptInBlock && block.hasLeadingDiscontinuity && !hadDropSinceLastKept) {
          outLines.push("#EXT-X-DISCONTINUITY");
        }
      } else {
        const contiguousSplice =
          lastKeptSeg.dirPrefix === seg.dirPrefix &&
          isContiguousSequence(lastKeptSeg.stem, seg.stem);
        if (!contiguousSplice) {
          outLines.push("#EXT-X-DISCONTINUITY");
        }
      }

      const normK = normalizeKey(seg.activeKey);
      if (normK !== lastEmittedKey) {
        outLines.push(normK !== null ? normK : "#EXT-X-KEY:METHOD=NONE");
        lastEmittedKey = normK;
      }
      if (seg.activeMap !== null && seg.activeMap !== lastEmittedMap) {
        outLines.push(seg.activeMap);
        lastEmittedMap = seg.activeMap;
      }

      for (const tag of seg.preTags) {
        outLines.push(tag);
      }
      outLines.push(seg.rawUri);

      lastKeptSeg = seg;
      hadDropSinceLastKept = false;
      isFirstKeptInBlock = false;
    }
  }

  if (hasEndList) {
    outLines.push("#EXT-X-ENDLIST");
  }

  return outLines.join(eol) + (hasTrailingNewline ? eol : "");
}
