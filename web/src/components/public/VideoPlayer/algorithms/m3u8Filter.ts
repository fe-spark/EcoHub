/**
 * M3U8 播放列表广告切片过滤算法
 *
 * Adapted from 101Movies (https://github.com/dexterchock/101movies/blob/main/src/m3u8Filter.ts)
 * Copyright (c) 2026 Dexter
 * Licensed under the MIT License
 */

import {
  dropWholeBlock,
  getRemainingBlockDir,
  isBlockFullyDropped,
  isContiguousSequence,
  normalizeKey,
  parseMediaBlocks,
  rebuildM3u8Playlist,
  type MediaBlock,
  type ParsedSegment,
} from "./m3u8Playlist";

export interface StripM3u8AdsResult {
  content: string;
  removedCount: number;
  removedDuration: number;
}

// 仅匹配高置信度广告路径关键词，避免误伤正片
const AD_PATH_PATTERNS: RegExp[] = [
  /adjump/i,
  /guanggao/i,
  /adplayer/i,
  /\/cms\/ad\//i,
  /redtraffic/i,
];

const MAX_REMOVAL_RATIO = 0.2;
const MIN_DOMINANT_SEGMENTS = 20;
const MIN_DOMINANT_DIR_RATIO = 0.65;
export const MAX_MIDROLL_DURATION = 45;
export const MAX_PREROLL_DURATION = 45;
export const MAX_ISLAND_SEGMENTS = 25;
const SOFT_MAX_REMOVED_SECONDS = 180;
const SOFT_MAX_REMOVED_DURATION_RATIO = 0.05;
const HARD_MAX_REMOVED_SECONDS = 360;
const KEY_NONE_SENTINEL = "__NONE__";
export const NON_SEQUENTIAL_FORMATS = new Set(["hex32", "hex16_plus", "random_alnum"]);

/** 校验本次删片是否在安全比例与时长熔断阈值之内 */
export function passesRemovalSafetyCheck(
  totalSegments: number,
  totalDuration: number,
  removedCount: number,
  removedDuration: number,
): boolean {
  if (removedCount <= 0) return false;
  const remainingCount = totalSegments - removedCount;
  const durationRatio = totalDuration > 0 ? removedDuration / totalDuration : 1;
  return !(
    remainingCount === 0 ||
    removedCount / totalSegments > MAX_REMOVAL_RATIO ||
    removedDuration > HARD_MAX_REMOVED_SECONDS ||
    (removedDuration > SOFT_MAX_REMOVED_SECONDS && durationRatio > SOFT_MAX_REMOVED_DURATION_RATIO)
  );
}

function matchesAdPath(seg: ParsedSegment): boolean {
  return AD_PATH_PATTERNS.some((pattern) => pattern.test(seg.matchPath));
}

function getNormalizedKeyTag(seg: ParsedSegment): string {
  return normalizeKey(seg.activeKey) ?? KEY_NONE_SENTINEL;
}

function hasStrongDigitLengthJump(stemA: string, stemB: string): boolean {
  const matchA = stemA.match(/^(.*?)(\d+)$/);
  const matchB = stemB.match(/^(.*?)(\d+)$/);
  if (!matchA || !matchB) return false;
  return Math.abs(matchA[2].length - matchB[2].length) >= 3 && !isContiguousSequence(stemA, stemB);
}

function applyDiscontinuityAdRules(
  blocks: MediaBlock[],
  dominantDir: string,
  dominantFormat: string | null,
  dominantKey: string | null,
): void {
  const midRollAdDirs: Record<string, boolean> = {};
  const hasRemainingDomBefore = (idx: number) =>
    blocks.slice(0, idx).some((b) => !isBlockFullyDropped(b) && getRemainingBlockDir(b) === dominantDir);
  const hasRemainingDomAfter = (idx: number) =>
    blocks.slice(idx + 1).some((b) => !isBlockFullyDropped(b) && getRemainingBlockDir(b) === dominantDir);

  // 记录规则 1 已命中的非主目录中插广告目录，联动清理同源片尾
  for (let b = 0; b < blocks.length; b++) {
    const block = blocks[b];
    if (
      block.singleDir &&
      block.singleDir !== dominantDir &&
      block.hasLeadingDiscontinuity &&
      isBlockFullyDropped(block) &&
      block.duration <= MAX_MIDROLL_DURATION &&
      block.segments.length <= MAX_ISLAND_SEGMENTS &&
      hasRemainingDomBefore(b) &&
      hasRemainingDomAfter(b)
    ) {
      midRollAdDirs[block.singleDir] = true;
    }
  }

  // 规则 2a：受 DISCONTINUITY 隔离的跨目录中插 / 短片头
  for (let b = 0; b < blocks.length; b++) {
    const block = blocks[b];
    if (isBlockFullyDropped(block) || !block.singleDir || block.singleDir === dominantDir) continue;
    if (block.segments.length > MAX_ISLAND_SEGMENTS) continue;

    const nextBlock = b + 1 < blocks.length ? blocks[b + 1] : null;
    const domBefore = hasRemainingDomBefore(b);
    const domAfter = hasRemainingDomAfter(b);

    if (
      block.hasLeadingDiscontinuity &&
      domBefore &&
      domAfter &&
      block.duration <= MAX_MIDROLL_DURATION &&
      nextBlock !== null &&
      nextBlock.hasLeadingDiscontinuity
    ) {
      dropWholeBlock(block);
      midRollAdDirs[block.singleDir] = true;
    } else if (
      !domBefore &&
      domAfter &&
      block.duration <= MAX_PREROLL_DURATION &&
      nextBlock !== null &&
      nextBlock.hasLeadingDiscontinuity &&
      getRemainingBlockDir(nextBlock) === dominantDir
    ) {
      dropWholeBlock(block);
      midRollAdDirs[block.singleDir] = true;
    }
  }

  // 规则 2b：与已确认中插广告同目录的片尾广告
  for (let b = 1; b < blocks.length; b++) {
    const block = blocks[b];
    if (isBlockFullyDropped(block) || !block.hasLeadingDiscontinuity) continue;
    if (!block.singleDir || block.singleDir === dominantDir || !midRollAdDirs[block.singleDir]) continue;
    if (block.duration > MAX_PREROLL_DURATION || block.segments.length > MAX_ISLAND_SEGMENTS) continue;
    if (!hasRemainingDomBefore(b) || hasRemainingDomAfter(b)) continue;
    dropWholeBlock(block);
  }

  // 规则 3a：同目录片头广告（紧跟 DISCONTINUITY + 主正片块，且存在加密密钥或命名结构明显不匹配）
  if (blocks.length >= 2) {
    const firstBlock = blocks[0];
    const secondBlock = blocks[1];
    if (
      !isBlockFullyDropped(firstBlock) &&
      firstBlock.singleDir === dominantDir &&
      firstBlock.duration <= MAX_PREROLL_DURATION &&
      firstBlock.segments.length <= MAX_ISLAND_SEGMENTS &&
      secondBlock.hasLeadingDiscontinuity &&
      !isBlockFullyDropped(secondBlock) &&
      getRemainingBlockDir(secondBlock) === dominantDir
    ) {
      const nextSeg = secondBlock.segments.find((s) => !s.dropped) ?? null;
      const lastPreSeg = firstBlock.segments[firstBlock.segments.length - 1];
      if (nextSeg && lastPreSeg) {
        const keyMismatch =
          dominantKey !== null &&
          getNormalizedKeyTag(nextSeg) === dominantKey &&
          firstBlock.segments.every((seg) => getNormalizedKeyTag(seg) !== dominantKey);
        const formatMismatch =
          dominantFormat !== null &&
          dominantFormat !== "other" &&
          nextSeg.format === dominantFormat &&
          (dominantFormat !== "random_alnum" || firstBlock.segments.length >= 2) &&
          firstBlock.segments.every((seg) => seg.format !== dominantFormat);
        const digitJump =
          dominantFormat === "digits" &&
          nextSeg.format === "digits" &&
          hasStrongDigitLengthJump(lastPreSeg.stem, nextSeg.stem);

        if (keyMismatch || formatMismatch || digitJump) {
          dropWholeBlock(firstBlock);
        }
      }
    }
  }

  // 若清单中存在大量高频短块 DISCONTINUITY（如每隔 5 个分片切一次的防屏蔽切片），
  // 纯结构长度启发式无法区分正片与广告，必须禁用 nonSequentialIsland 避免误删正片
  const shortBlockCount = blocks.filter(
    (b) => b.segments.length <= 8 || b.duration <= MAX_MIDROLL_DURATION,
  ).length;
  const isFragmentedDiscontinuityStream =
    blocks.length >= 10 && shortBlockCount / blocks.length > 0.45;

  // 规则 3b：同目录下受 DISCONTINUITY 隔离的插播孤岛（前后主序号连续、命名格式或加密密钥不匹配）
  for (let b = 1; b < blocks.length - 1; b++) {
    const block = blocks[b];
    const prevBlock = blocks[b - 1];
    const nextBlock = blocks[b + 1];
    if (isBlockFullyDropped(block) || !block.hasLeadingDiscontinuity || !nextBlock.hasLeadingDiscontinuity) {
      continue;
    }
    if (block.singleDir !== dominantDir) continue;
    if (block.duration > MAX_MIDROLL_DURATION || block.segments.length > MAX_ISLAND_SEGMENTS) continue;
    if (isBlockFullyDropped(prevBlock) || isBlockFullyDropped(nextBlock)) continue;
    if (getRemainingBlockDir(prevBlock) !== dominantDir || getRemainingBlockDir(nextBlock) !== dominantDir) {
      continue;
    }

    const prevSeg = [...prevBlock.segments].reverse().find((s) => !s.dropped) ?? null;
    const nextSeg = nextBlock.segments.find((s) => !s.dropped) ?? null;
    if (!prevSeg || !nextSeg) continue;

    const contiguousAround =
      isContiguousSequence(prevSeg.stem, nextSeg.stem) &&
      !isContiguousSequence(prevSeg.stem, block.segments[0].stem);

    const formatMismatch =
      !contiguousAround &&
      dominantFormat !== null &&
      dominantFormat !== "other" &&
      prevSeg.format === dominantFormat &&
      nextSeg.format === dominantFormat &&
      (dominantFormat !== "random_alnum" || block.segments.length >= 2) &&
      block.segments.every((seg) => seg.format !== dominantFormat);

    const keyMismatch =
      dominantKey !== null &&
      getNormalizedKeyTag(prevSeg) === dominantKey &&
      getNormalizedKeyTag(nextSeg) === dominantKey &&
      block.segments.every((seg) => getNormalizedKeyTag(seg) !== dominantKey);

    // 针对随机哈希命名（如 hex32/random_alnum）且无序列号可循的 VOD 流：
    // 仅在非高频碎片流、且双侧均为足够长的连续正片块（>=10 片且均 >=2 倍孤岛时长）时视为中插广告
    const nonSequentialIsland =
      !isFragmentedDiscontinuityStream &&
      dominantFormat !== null &&
      NON_SEQUENTIAL_FORMATS.has(dominantFormat) &&
      prevBlock.segments.length >= 10 &&
      nextBlock.segments.length >= 10 &&
      prevBlock.duration >= block.duration * 2 &&
      nextBlock.duration >= block.duration * 2;

    if (contiguousAround || formatMismatch || keyMismatch || nonSequentialIsland) {
      dropWholeBlock(block);
    }
  }
}

/**
 * 过滤 HLS 媒体播放列表中可确认的拼接广告切片：
 * - 显式 CUE-OUT/CUE-IN 标记与高置信度广告路径
 * - DISCONTINUITY 隔离的跨目录/同目录广告孤岛
 * - 触发比例或时长熔断阈值时自动回退原始清单，优先保障零误删
 */
export function stripM3u8Ads(
  m3u8Text: string,
  baseUrl?: string,
): StripM3u8AdsResult {
  const noop: StripM3u8AdsResult = {
    content: m3u8Text,
    removedCount: 0,
    removedDuration: 0,
  };

  if (!m3u8Text || !m3u8Text.includes("#EXTM3U")) {
    return noop;
  }
  if (/#EXT-X-STREAM-INF\b/i.test(m3u8Text)) {
    return noop;
  }

  const eol = m3u8Text.includes("\r\n") ? "\r\n" : "\n";
  const hasTrailingNewline = /\r?\n$/.test(m3u8Text);
  const { headerLines, blocks, hasEndList } = parseMediaBlocks(m3u8Text, baseUrl);

  let totalSegments = 0;
  let totalDuration = 0;
  const dirDurationMap: Record<string, number> = {};
  const formatCountMap: Record<string, number> = {};
  const keyDurationMap: Record<string, number> = {};

  for (const block of blocks) {
    for (const seg of block.segments) {
      totalSegments++;
      totalDuration += seg.duration;
      dirDurationMap[seg.dirPrefix] = (dirDurationMap[seg.dirPrefix] || 0) + seg.duration;
      formatCountMap[seg.format] = (formatCountMap[seg.format] || 0) + 1;
      const keyTag = getNormalizedKeyTag(seg);
      keyDurationMap[keyTag] = (keyDurationMap[keyTag] || 0) + seg.duration;
    }
  }
  if (totalSegments === 0) return noop;

  let dominantDir = "";
  let dominantDirDuration = -1;
  for (const [dir, dur] of Object.entries(dirDurationMap)) {
    if (dur > dominantDirDuration) {
      dominantDirDuration = dur;
      dominantDir = dir;
    }
  }
  const dominantDirRatio = totalDuration > 0 ? dominantDirDuration / totalDuration : 0;

  let dominantFormat: string | null = null;
  for (const [fmt, count] of Object.entries(formatCountMap)) {
    if (count / totalSegments >= 0.8) {
      dominantFormat = fmt;
      break;
    }
  }

  let dominantKey: string | null = null;
  if (totalDuration > 0) {
    for (const [keyTag, dur] of Object.entries(keyDurationMap)) {
      if (dur / totalDuration >= 0.8) {
        dominantKey = keyTag;
        break;
      }
    }
  }

  // 规则 1：显式广告标记或强广告路径
  for (const block of blocks) {
    for (const seg of block.segments) {
      if (seg.inCueOut || matchesAdPath(seg)) {
        seg.dropped = true;
      }
    }
  }

  // 规则 2 & 3：仅当存在明确主导正片流（>=20片 且 >=65% 时长）时启用结构启发式
  if (totalSegments >= MIN_DOMINANT_SEGMENTS && dominantDirRatio >= MIN_DOMINANT_DIR_RATIO) {
    applyDiscontinuityAdRules(blocks, dominantDir, dominantFormat, dominantKey);
  }

  let removedCount = 0;
  let removedDuration = 0;
  for (const block of blocks) {
    for (const seg of block.segments) {
      if (seg.dropped) {
        removedCount++;
        removedDuration += seg.duration;
      }
    }
  }
  if (removedCount === 0) return noop;

  if (!passesRemovalSafetyCheck(totalSegments, totalDuration, removedCount, removedDuration)) {
    return noop;
  }

  return {
    content: rebuildM3u8Playlist(headerLines, blocks, hasEndList, eol, hasTrailingNewline),
    removedCount,
    removedDuration,
  };
}
