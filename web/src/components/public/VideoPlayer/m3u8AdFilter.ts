import {
  dropWholeBlock,
  getRemainingBlockDir,
  hasStrongDigitLengthJump,
  isBlockFullyDropped,
  isContiguousSequence,
  isMasterPlaylist,
  isVodHttpM3u8Url,
  isVodMediaPlaylist,
  MediaBlock,
  normalizedKeyTag,
  normalizeKeyLine,
  ParsedSegment,
  ParsedVodPlaylist,
  parseVodM3u8Playlist,
  resolveM3u8UrlRef,
} from "./m3u8PlaylistParser";

export { isContiguousSequence, isMasterPlaylist, isVodHttpM3u8Url, isVodMediaPlaylist, resolveM3u8UrlRef };

export interface AdFilterRemovedInfo {
  removedCount: number;
  removedDuration: number;
}

export interface StripM3u8Result extends AdFilterRemovedInfo {
  content: string;
}

export function formatAdFilterSummary(result: AdFilterRemovedInfo): string {
  if (result.removedCount <= 0) {
    return "广告过滤已开启 · 跳过 0 段广告";
  }
  const sec = Math.max(1, Math.round(result.removedDuration));
  return `已跳过 ${result.removedCount} 段插播广告 · 约 ${sec} 秒`;
}

const MAX_REMOVAL_RATIO = 0.2;
const MIN_DOMINANT_SEGMENTS = 20;
const MIN_DOMINANT_DIR_RATIO = 0.65;
export const MAX_MIDROLL_DURATION = 45;
export const MAX_PREROLL_DURATION = 45;
export const MAX_ISLAND_SEGMENTS = 25;
const SOFT_MAX_REMOVED_SECONDS = 180;
const SOFT_MAX_REMOVED_DUR_RATIO = 0.05;
const HARD_MAX_REMOVED_SECONDS = 360;
export const NON_SEQ_FORMATS = new Set(["hex32", "hex16_plus", "random_alnum"]);
const AD_PATH_PATTERNS = [/adjump/i, /guanggao/i, /adplayer/i, /\/cms\/ad\//i, /redtraffic/i];

export function passesRemovalSafetyCheck(
  totalSegs: number,
  totalDur: number,
  removedCount: number,
  removedDur: number,
): boolean {
  if (removedCount <= 0 || totalSegs <= 0 || totalSegs - removedCount === 0) return false;
  const durRatio = totalDur > 0 ? removedDur / totalDur : 1;
  return !(
    removedCount / totalSegs > MAX_REMOVAL_RATIO ||
    removedDur > HARD_MAX_REMOVED_SECONDS ||
    (removedDur > SOFT_MAX_REMOVED_SECONDS && durRatio > SOFT_MAX_REMOVED_DUR_RATIO)
  );
}

function applyDiscontinuityRules(
  blocks: MediaBlock[],
  dominantDir: string,
  dominantFormat: string,
  dominantKey: string,
): void {
  const midRollAdDirs = new Set<string>();
  const hasDomBefore = (idx: number) =>
    blocks.slice(0, idx).some((b) => !isBlockFullyDropped(b) && getRemainingBlockDir(b) === dominantDir);
  const hasDomAfter = (idx: number) =>
    blocks.slice(idx + 1).some((b) => !isBlockFullyDropped(b) && getRemainingBlockDir(b) === dominantDir);

  for (let b = 0; b < blocks.length; b++) {
    const blk = blocks[b];
    if (
      blk.hasSingleDir &&
      blk.singleDir !== dominantDir &&
      blk.hasLeadingDiscontinuity &&
      isBlockFullyDropped(blk) &&
      blk.duration <= MAX_MIDROLL_DURATION &&
      blk.segments.length <= MAX_ISLAND_SEGMENTS &&
      hasDomBefore(b) &&
      hasDomAfter(b)
    ) {
      midRollAdDirs.add(blk.singleDir);
    }
  }

  for (let b = 0; b < blocks.length; b++) {
    const blk = blocks[b];
    if (isBlockFullyDropped(blk) || !blk.hasSingleDir || blk.singleDir === dominantDir) continue;
    if (blk.segments.length > MAX_ISLAND_SEGMENTS) continue;
    const nextBlk = b + 1 < blocks.length ? blocks[b + 1] : null;
    const domBefore = hasDomBefore(b);
    const domAfter = hasDomAfter(b);
    if (
      blk.hasLeadingDiscontinuity &&
      domBefore &&
      domAfter &&
      blk.duration <= MAX_MIDROLL_DURATION &&
      nextBlk?.hasLeadingDiscontinuity
    ) {
      dropWholeBlock(blk);
      midRollAdDirs.add(blk.singleDir);
    } else if (
      !domBefore &&
      domAfter &&
      blk.duration <= MAX_PREROLL_DURATION &&
      nextBlk?.hasLeadingDiscontinuity &&
      getRemainingBlockDir(nextBlk) === dominantDir
    ) {
      dropWholeBlock(blk);
      midRollAdDirs.add(blk.singleDir);
    }
  }

  for (let b = 1; b < blocks.length; b++) {
    const blk = blocks[b];
    if (isBlockFullyDropped(blk) || !blk.hasLeadingDiscontinuity) continue;
    if (!blk.hasSingleDir || blk.singleDir === dominantDir || !midRollAdDirs.has(blk.singleDir)) continue;
    if (blk.duration > MAX_PREROLL_DURATION || blk.segments.length > MAX_ISLAND_SEGMENTS) continue;
    if (!hasDomBefore(b) || hasDomAfter(b)) continue;
    dropWholeBlock(blk);
  }

  if (blocks.length >= 2) {
    const first = blocks[0];
    const second = blocks[1];
    if (
      !isBlockFullyDropped(first) &&
      first.hasSingleDir &&
      first.singleDir === dominantDir &&
      first.duration <= MAX_PREROLL_DURATION &&
      first.segments.length <= MAX_ISLAND_SEGMENTS &&
      second.hasLeadingDiscontinuity &&
      !isBlockFullyDropped(second) &&
      getRemainingBlockDir(second) === dominantDir
    ) {
      const nextSeg = second.segments.find((s) => !s.dropped);
      const lastPre = first.segments[first.segments.length - 1];
      if (nextSeg && lastPre) {
        const keyMismatch =
          Boolean(dominantKey) &&
          normalizedKeyTag(nextSeg) === dominantKey &&
          first.segments.every((s) => normalizedKeyTag(s) !== dominantKey);
        const fmtMismatch =
          Boolean(dominantFormat) &&
          dominantFormat !== "other" &&
          nextSeg.format === dominantFormat &&
          (dominantFormat !== "random_alnum" || first.segments.length >= 2) &&
          first.segments.every((s) => s.format !== dominantFormat);
        const digitJump =
          dominantFormat === "digits" &&
          nextSeg.format === "digits" &&
          hasStrongDigitLengthJump(lastPre.stem, nextSeg.stem);
        if (keyMismatch || fmtMismatch || digitJump) dropWholeBlock(first);
      }
    }
  }

  const shortBlocks = blocks.filter((b) => b.segments.length <= 8 || b.duration <= MAX_MIDROLL_DURATION).length;
  const isFragmented = blocks.length >= 10 && shortBlocks / blocks.length > 0.45;
  for (let b = 1; b < blocks.length - 1; b++) {
    const blk = blocks[b];
    const prev = blocks[b - 1];
    const next = blocks[b + 1];
    if (isBlockFullyDropped(blk) || !blk.hasLeadingDiscontinuity || !next.hasLeadingDiscontinuity) continue;
    if (!blk.hasSingleDir || blk.singleDir !== dominantDir) continue;
    if (blk.duration > MAX_MIDROLL_DURATION || blk.segments.length > MAX_ISLAND_SEGMENTS) continue;
    if (isBlockFullyDropped(prev) || isBlockFullyDropped(next)) continue;
    if (getRemainingBlockDir(prev) !== dominantDir || getRemainingBlockDir(next) !== dominantDir) continue;

    const prevSeg = [...prev.segments].reverse().find((s) => !s.dropped);
    const nextSeg = next.segments.find((s) => !s.dropped);
    if (!prevSeg || !nextSeg || blk.segments.length === 0) continue;

    const contiguousAround =
      isContiguousSequence(prevSeg.stem, nextSeg.stem) && !isContiguousSequence(prevSeg.stem, blk.segments[0].stem);
    const fmtMismatch =
      !contiguousAround &&
      Boolean(dominantFormat) &&
      dominantFormat !== "other" &&
      prevSeg.format === dominantFormat &&
      nextSeg.format === dominantFormat &&
      (dominantFormat !== "random_alnum" || blk.segments.length >= 2) &&
      blk.segments.every((s) => s.format !== dominantFormat);
    const keyMismatch =
      Boolean(dominantKey) &&
      normalizedKeyTag(prevSeg) === dominantKey &&
      normalizedKeyTag(nextSeg) === dominantKey &&
      blk.segments.every((s) => normalizedKeyTag(s) !== dominantKey);
    const nonSeqIsland =
      !isFragmented &&
      NON_SEQ_FORMATS.has(dominantFormat) &&
      prev.segments.length >= 10 &&
      next.segments.length >= 10 &&
      prev.duration >= blk.duration * 2 &&
      next.duration >= blk.duration * 2;
    if (contiguousAround || fmtMismatch || keyMismatch || nonSeqIsland) dropWholeBlock(blk);
  }
}

export function renderFilteredPlaylist(parsed: ParsedVodPlaylist): string {
  const outLines = [...parsed.headerLines];
  let lastEmittedKey = "";
  let lastEmittedMap = "";
  let lastKept: ParsedSegment | null = null;
  let hadDropSinceLastKept = false;

  for (const blk of parsed.blocks) {
    let firstInBlock = true;
    for (const seg of blk.segments) {
      if (seg.dropped) {
        hadDropSinceLastKept = true;
        continue;
      }
      if (!lastKept || !hadDropSinceLastKept) {
        if (firstInBlock && blk.hasLeadingDiscontinuity && !hadDropSinceLastKept) {
          outLines.push("#EXT-X-DISCONTINUITY");
        }
      } else {
        const contiguous = lastKept.dirPrefix === seg.dirPrefix && isContiguousSequence(lastKept.stem, seg.stem);
        if (!contiguous) outLines.push("#EXT-X-DISCONTINUITY");
      }

      const normK = normalizeKeyLine(seg.activeKey);
      if (normK !== lastEmittedKey) {
        outLines.push(normK || "#EXT-X-KEY:METHOD=NONE");
        lastEmittedKey = normK;
      }
      if (seg.activeMap && seg.activeMap !== lastEmittedMap) {
        outLines.push(seg.activeMap);
        lastEmittedMap = seg.activeMap;
      }
      outLines.push(...seg.preTags, seg.uri);
      lastKept = seg;
      hadDropSinceLastKept = false;
      firstInBlock = false;
    }
  }
  if (parsed.hasEndList) outLines.push("#EXT-X-ENDLIST");
  return outLines.join(parsed.eol) + (parsed.hasTrailingNewline ? parsed.eol : "");
}

/**
 * 纯文本/结构规则过滤点播 M3U8 清单中的广告切片；可选将输出中的相对地址绝对化（用于 Blob 播放）。
 */
export function stripM3u8Ads(m3u8Text: string, baseURL: string, absolutize = false): StripM3u8Result {
  const noop: StripM3u8Result = { content: m3u8Text, removedCount: 0, removedDuration: 0 };
  if (!m3u8Text || !m3u8Text.includes("#EXTM3U") || !isVodMediaPlaylist(m3u8Text)) return noop;

  const parsed = parseVodM3u8Playlist(m3u8Text, baseURL, absolutize);
  let totalSegments = 0;
  let totalDuration = 0;
  const dirDur = new Map<string, number>();
  const fmtCount = new Map<string, number>();
  const keyDur = new Map<string, number>();

  for (const blk of parsed.blocks) {
    for (const seg of blk.segments) {
      totalSegments++;
      totalDuration += seg.duration;
      dirDur.set(seg.dirPrefix, (dirDur.get(seg.dirPrefix) ?? 0) + seg.duration);
      fmtCount.set(seg.format, (fmtCount.get(seg.format) ?? 0) + 1);
      const kt = normalizedKeyTag(seg);
      keyDur.set(kt, (keyDur.get(kt) ?? 0) + seg.duration);
    }
  }
  if (totalSegments === 0) return noop;

  let dominantDir = "";
  let dominantDirDur = -1;
  for (const [dir, dur] of dirDur) {
    if (dur > dominantDirDur) {
      dominantDirDur = dur;
      dominantDir = dir;
    }
  }
  const dominantDirRatio = totalDuration > 0 ? dominantDirDur / totalDuration : 0;

  let dominantFormat = "";
  for (const [fmt, cnt] of fmtCount) {
    if (cnt / totalSegments >= 0.8) {
      dominantFormat = fmt;
      break;
    }
  }
  let dominantKey = "";
  if (totalDuration > 0) {
    for (const [k, dur] of keyDur) {
      if (dur / totalDuration >= 0.8) {
        dominantKey = k;
        break;
      }
    }
  }

  for (const blk of parsed.blocks) {
    for (const seg of blk.segments) {
      if (seg.inCueOut || AD_PATH_PATTERNS.some((re) => re.test(seg.matchPath))) seg.dropped = true;
    }
  }

  if (totalSegments >= MIN_DOMINANT_SEGMENTS && dominantDirRatio >= MIN_DOMINANT_DIR_RATIO) {
    applyDiscontinuityRules(parsed.blocks, dominantDir, dominantFormat, dominantKey);
  }

  let removedCount = 0;
  let removedDuration = 0;
  for (const blk of parsed.blocks) {
    for (const seg of blk.segments) {
      if (seg.dropped) {
        removedCount++;
        removedDuration += seg.duration;
      }
    }
  }
  if (!passesRemovalSafetyCheck(totalSegments, totalDuration, removedCount, removedDuration)) return noop;

  return {
    content: renderFilteredPlaylist(parsed),
    removedCount,
    removedDuration: Math.round(removedDuration * 1000) / 1000,
  };
}
