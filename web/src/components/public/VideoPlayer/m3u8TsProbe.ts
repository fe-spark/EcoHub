import {
  dropWholeBlock,
  normalizeKeyLine,
  parseVodM3u8Playlist,
  resolveM3u8UrlRef,
  type MediaBlock,
} from "./m3u8PlaylistParser";
import {
  isMasterPlaylist,
  isVodMediaPlaylist,
  MAX_ISLAND_SEGMENTS,
  MAX_MIDROLL_DURATION,
  MAX_PREROLL_DURATION,
  NON_SEQ_FORMATS,
  passesRemovalSafetyCheck,
  renderFilteredPlaylist,
  stripM3u8Ads,
  type StripM3u8Result,
} from "./m3u8AdFilter";
import {
  fetchTsSegmentSignature,
  parseMpegTsHeader,
  type TsSegmentProbeFn,
  type TsSegmentSignature,
} from "./mpegTsHeader";

export { parseMpegTsHeader, type TsSegmentProbeFn, type TsSegmentSignature };

export interface StripM3u8AdsWithTsProbeOptions {
  absolutize?: boolean;
  signal?: AbortSignal;
  probeSegment?: TsSegmentProbeFn;
  timeoutMs?: number;
  maxProbes?: number;
}

const DEFAULT_TIMEOUT_MS = 5000;
const DEFAULT_MAX_PROBES = 32;
const PROBE_CONCURRENCY = 8;
const OFFSET_MATCH_TOLERANCE_SEC = 1.5;
const TIMELINE_CONSERVATION_TOLERANCE_SEC = 2.5;
const MIN_AD_OFFSET_JUMP_SEC = 3.0;

interface TimelineRun {
  blockIndices: number[];
  startTime: number;
  duration: number;
  segmentCount: number;
  firstPts: number | null;
  offset: number | null;
  codecSig: string | null;
  hasUnresolved: boolean;
  dropped: boolean;
}

function computeBlockStarts(blocks: MediaBlock[]): number[] {
  const starts: number[] = [];
  let acc = 0;
  for (const block of blocks) {
    starts.push(acc);
    acc += block.duration;
  }
  return starts;
}

function hasSameTimelineContinuity(
  sigA: TsSegmentSignature | null | undefined,
  startA: number,
  sigB: TsSegmentSignature | null | undefined,
  startB: number,
): boolean {
  if (!sigA || !sigB || sigA.pts === null || sigB.pts === null) return false;
  if (sigA.codecSig && sigB.codecSig && sigA.codecSig !== sigB.codecSig) return false;
  return Math.abs(sigA.pts - startA - (sigB.pts - startB)) <= OFFSET_MATCH_TOLERANCE_SEC;
}

function linkTimeoutSignal(timeoutMs: number, outerSignal?: AbortSignal) {
  const controller = new AbortController();
  const onAbort = () => controller.abort();
  if (outerSignal) {
    if (outerSignal.aborted) controller.abort();
    else outerSignal.addEventListener("abort", onAbort, { once: true });
  }
  const timer = globalThis.setTimeout(() => controller.abort(), timeoutMs);
  return {
    signal: controller.signal,
    cleanup: () => {
      globalThis.clearTimeout(timer);
      outerSignal?.removeEventListener("abort", onAbort);
    },
  };
}

function buildTimelineRuns(
  blocks: MediaBlock[],
  blockStarts: number[],
  resolvedSigs: Array<TsSegmentSignature | null | undefined>,
): TimelineRun[] {
  const runs: TimelineRun[] = [];
  for (let i = 0; i < blocks.length; i++) {
    const block = blocks[i];
    const sig = resolvedSigs[i];
    const hasPts = sig !== null && sig !== undefined && sig.pts !== null;
    const offset = hasPts ? sig.pts! - blockStarts[i] : null;
    const prevRun = runs[runs.length - 1];
    if (
      prevRun &&
      !prevRun.hasUnresolved &&
      hasPts &&
      prevRun.offset !== null &&
      (!prevRun.codecSig || !sig.codecSig || prevRun.codecSig === sig.codecSig) &&
      Math.abs(prevRun.offset - offset!) <= OFFSET_MATCH_TOLERANCE_SEC
    ) {
      prevRun.blockIndices.push(i);
      prevRun.duration += block.duration;
      prevRun.segmentCount += block.segments.length;
      if (!prevRun.codecSig && sig.codecSig) prevRun.codecSig = sig.codecSig;
    } else {
      runs.push({
        blockIndices: [i],
        startTime: blockStarts[i],
        duration: block.duration,
        segmentCount: block.segments.length,
        firstPts: hasPts ? sig.pts : null,
        offset,
        codecSig: sig?.codecSig ?? null,
        hasUnresolved: !hasPts,
        dropped: false,
      });
    }
  }
  return runs;
}

function findDominantCodec(runs: TimelineRun[]): string | null {
  const durByCodec = new Map<string, number>();
  let totalCodecDur = 0;
  for (const run of runs) {
    if (!run.codecSig) continue;
    durByCodec.set(run.codecSig, (durByCodec.get(run.codecSig) ?? 0) + run.duration);
    totalCodecDur += run.duration;
  }
  if (totalCodecDur <= 0) return null;
  for (const [codec, dur] of durByCodec) {
    if (dur / totalCodecDur >= 0.65) return codec;
  }
  return null;
}

function markAdTimelineRuns(runs: TimelineRun[]): void {
  const dominantCodec = findDominantCodec(runs);
  for (let r = 1; r < runs.length - 1; r++) {
    const run = runs[r];
    if (run.hasUnresolved || run.dropped) continue;
    if (run.duration > MAX_MIDROLL_DURATION || run.segmentCount > MAX_ISLAND_SEGMENTS) continue;
    let prevIdx = r - 1;
    while (prevIdx >= 0 && runs[prevIdx].dropped) prevIdx--;
    let nextIdx = r + 1;
    while (nextIdx < runs.length && runs[nextIdx].dropped) nextIdx++;
    if (prevIdx < 0 || nextIdx >= runs.length) continue;
    const prev = runs[prevIdx];
    const next = runs[nextIdx];
    if (prev.hasUnresolved || next.hasUnresolved) continue;
    if (prev.duration <= run.duration || next.duration <= run.duration) continue;

    const sameFlankCodec =
      dominantCodec !== null
        ? prev.codecSig === dominantCodec && next.codecSig === dominantCodec
        : !prev.codecSig || !next.codecSig || prev.codecSig === next.codecSig;
    const codecMismatch =
      dominantCodec !== null && sameFlankCodec && run.codecSig !== null && run.codecSig !== dominantCodec;
    const timelineConservationSplice =
      sameFlankCodec &&
      prev.offset !== null &&
      next.offset !== null &&
      run.offset !== null &&
      Math.abs(prev.offset - run.offset) > MIN_AD_OFFSET_JUMP_SEC &&
      Math.abs(prev.offset - next.offset - run.duration) <= TIMELINE_CONSERVATION_TOLERANCE_SEC;
    const ptsResetIsland =
      sameFlankCodec &&
      run.firstPts !== null &&
      run.firstPts < 5 &&
      run.startTime > 20 &&
      prev.offset !== null &&
      run.offset !== null &&
      Math.abs(prev.offset - run.offset) > 5;
    if (codecMismatch || timelineConservationSplice || ptsResetIsland) run.dropped = true;
  }

  if (runs.length >= 2 && !runs[0].hasUnresolved && !runs[0].dropped) {
    const first = runs[0];
    const second = runs.slice(1).find((r) => !r.dropped && !r.hasUnresolved);
    if (second && first.duration <= MAX_PREROLL_DURATION && first.segmentCount <= MAX_ISLAND_SEGMENTS && second.segmentCount >= 20) {
      const codecMismatch = dominantCodec !== null && second.codecSig === dominantCodec && first.codecSig !== null && first.codecSig !== dominantCodec;
      const nextStartsAtZero =
        first.duration >= 3 &&
        second.firstPts !== null &&
        second.firstPts < 5 &&
        first.offset !== null &&
        second.offset !== null &&
        Math.abs(first.offset - second.offset) >= first.duration * 0.6;
      if (codecMismatch || nextStartsAtZero) first.dropped = true;
    }
  }

  if (runs.length >= 2) {
    const last = runs[runs.length - 1];
    const prev = [...runs.slice(0, -1)].reverse().find((r) => !r.dropped && !r.hasUnresolved);
    if (
      !last.hasUnresolved &&
      !last.dropped &&
      prev &&
      last.duration <= MAX_PREROLL_DURATION &&
      last.segmentCount <= MAX_ISLAND_SEGMENTS &&
      prev.segmentCount >= 20
    ) {
      const codecMismatch = dominantCodec !== null && prev.codecSig === dominantCodec && last.codecSig !== null && last.codecSig !== dominantCodec;
      const ptsResetTail =
        last.firstPts !== null &&
        last.firstPts < 5 &&
        last.startTime > 20 &&
        prev.offset !== null &&
        last.offset !== null &&
        Math.abs(prev.offset - last.offset) > 5;
      if (codecMismatch || ptsResetTail) last.dropped = true;
    }
  }
}

/** 判断清单是否需要发起轻量 TS 头部连续性探测 */
export function shouldProbeM3u8WithTs(
  m3u8Text: string,
  baseUrl?: string,
  allowNonHttpBaseForTest = false,
): boolean {
  if (!m3u8Text || !m3u8Text.includes("#EXTM3U") || isMasterPlaylist(m3u8Text) || !isVodMediaPlaylist(m3u8Text)) {
    return false;
  }
  if (/#EXT-X-MAP:/i.test(m3u8Text)) return false;
  if (!allowNonHttpBaseForTest && (!baseUrl || !/^https?:\/\//i.test(baseUrl))) return false;

  const { blocks } = parseVodM3u8Playlist(m3u8Text, baseUrl || "", false);
  if (blocks.length < 2) return false;

  let totalSegs = 0;
  const formatCounts = new Map<string, number>();
  for (const block of blocks) {
    for (const seg of block.segments) {
      if (normalizeKeyLine(seg.activeKey)) return false;
      totalSegs++;
      formatCounts.set(seg.format, (formatCounts.get(seg.format) ?? 0) + 1);
    }
  }
  if (totalSegs < 20) return false;

  if (blocks.length === 2) {
    const [b0, b1] = blocks;
    const shortPre = b0.segments.length <= MAX_ISLAND_SEGMENTS && b0.duration <= MAX_PREROLL_DURATION && b1.segments.length >= 20;
    const shortPost = b1.segments.length <= MAX_ISLAND_SEGMENTS && b1.duration <= MAX_PREROLL_DURATION && b0.segments.length >= 20;
    return shortPre || shortPost;
  }

  let dominantFormat = "";
  for (const [fmt, count] of formatCounts) {
    if (count / totalSegs >= 0.8) {
      dominantFormat = fmt;
      break;
    }
  }
  return NON_SEQ_FORMATS.has(dominantFormat) || dominantFormat === "other" || blocks.length >= 8;
}

/** 结合纯文本规则与二分 TS 头部探测清理非线性/高频 DISCONTINUITY 清单中的插播广告 */
export async function stripM3u8AdsWithTsProbe(
  m3u8Text: string,
  baseUrl: string,
  options: StripM3u8AdsWithTsProbeOptions = {},
): Promise<StripM3u8Result> {
  const absolutize = Boolean(options.absolutize);
  const textResult = stripM3u8Ads(m3u8Text, baseUrl, absolutize);
  const probeSegment = options.probeSegment ?? fetchTsSegmentSignature;
  const hasCustomProbe = Boolean(options.probeSegment);

  if (!shouldProbeM3u8WithTs(textResult.content, baseUrl, hasCustomProbe)) return textResult;

  const parsed = parseVodM3u8Playlist(textResult.content, baseUrl, absolutize);
  const blocks = parsed.blocks;
  if (blocks.length < 2) return textResult;

  const blockStarts = computeBlockStarts(blocks);
  const totalSegments = blocks.reduce((acc, b) => acc + b.segments.length, 0);
  const totalDuration = blocks.reduce((acc, b) => acc + b.duration, 0);
  const rawProbes: Array<TsSegmentSignature | null | undefined> = new Array(blocks.length).fill(undefined);
  const { signal, cleanup } = linkTimeoutSignal(options.timeoutMs ?? DEFAULT_TIMEOUT_MS, options.signal);
  const maxProbes = options.maxProbes ?? DEFAULT_MAX_PROBES;
  let probesUsed = 0;

  const probeIndices = async (indices: number[]) => {
    const pending = indices.filter((idx) => rawProbes[idx] === undefined);
    for (let i = 0; i < pending.length && probesUsed < maxProbes && !signal.aborted; i += PROBE_CONCURRENCY) {
      const batch = pending.slice(i, Math.min(pending.length, i + Math.min(PROBE_CONCURRENCY, maxProbes - probesUsed)));
      probesUsed += batch.length;
      await Promise.all(
        batch.map(async (idx) => {
          const segUrl = resolveM3u8UrlRef(baseUrl, blocks[idx].segments[0].uri);
          rawProbes[idx] = segUrl ? await probeSegment(segUrl, signal) : null;
        }),
      );
    }
  };

  try {
    const anchors = [...new Set([0, Math.floor(blocks.length / 4), Math.floor(blocks.length / 2), Math.floor((blocks.length * 3) / 4), blocks.length - 1])].sort((a, b) => a - b);
    await probeIndices(anchors);
    if (!rawProbes.some((p) => p && p.pts !== null) || signal.aborted) return textResult;

    while (probesUsed < maxProbes && !signal.aborted) {
      const valid: number[] = [];
      for (let i = 0; i < rawProbes.length; i++) if (rawProbes[i]?.pts !== null && rawProbes[i] !== undefined) valid.push(i);
      const next: number[] = [];
      for (let i = 0; i + 1 < valid.length; i++) {
        const left = valid[i];
        const right = valid[i + 1];
        if (hasSameTimelineContinuity(rawProbes[left], blockStarts[left], rawProbes[right], blockStarts[right])) continue;
        const cands: number[] = [];
        for (let k = left + 1; k < right; k++) if (rawProbes[k] === undefined) cands.push(k);
        if (cands.length === 0) continue;
        if (cands.length <= 3) next.push(...cands);
        else if (cands.length >= 8 && maxProbes - probesUsed >= 8) next.push(cands[Math.floor(cands.length / 3)], cands[Math.floor((cands.length * 2) / 3)]);
        else next.push(cands[Math.floor(cands.length / 2)]);
      }
      if (next.length === 0) break;
      await probeIndices(next);
    }
  } finally {
    cleanup();
  }

  const resolved = rawProbes.slice();
  const finalValid: number[] = [];
  for (let i = 0; i < resolved.length; i++) if (resolved[i]?.pts !== null && resolved[i] !== undefined) finalValid.push(i);
  for (let i = 0; i + 1 < finalValid.length; i++) {
    const left = finalValid[i];
    const right = finalValid[i + 1];
    if (right > left + 1 && hasSameTimelineContinuity(resolved[left], blockStarts[left], resolved[right], blockStarts[right])) {
      const baseOffset = resolved[left]!.pts! - blockStarts[left];
      const sharedCodec = resolved[left]!.codecSig ?? resolved[right]!.codecSig ?? null;
      for (let k = left + 1; k < right; k++) if (!resolved[k]) resolved[k] = { pts: baseOffset + blockStarts[k], codecSig: sharedCodec };
    }
  }

  const runs = buildTimelineRuns(blocks, blockStarts, resolved);
  markAdTimelineRuns(runs);
  let tsRemovedCount = 0;
  let tsRemovedDuration = 0;
  for (const run of runs) {
    if (!run.dropped) continue;
    for (const blockIdx of run.blockIndices) {
      dropWholeBlock(blocks[blockIdx]);
      tsRemovedCount += blocks[blockIdx].segments.length;
      tsRemovedDuration += blocks[blockIdx].duration;
    }
  }
  if (tsRemovedCount === 0) return textResult;

  const combinedCount = textResult.removedCount + tsRemovedCount;
  const combinedDuration = textResult.removedDuration + tsRemovedDuration;
  if (!passesRemovalSafetyCheck(totalSegments + textResult.removedCount, totalDuration + textResult.removedDuration, combinedCount, combinedDuration)) {
    return textResult;
  }

  return {
    content: renderFilteredPlaylist(parsed),
    removedCount: combinedCount,
    removedDuration: Math.round(combinedDuration * 1000) / 1000,
  };
}
