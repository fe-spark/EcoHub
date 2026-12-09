export interface SwitchStreamCandidateInput {
  streams: readonly { url: string }[];
  currentIndex: number;
  bestIndex: number | null;
  probeByIndex: Record<number, { status: string } | undefined>;
  failedIndexes: ReadonlySet<number>;
  isBlockedUrl: (url: string) => boolean;
}

/**
 * 在当前线路播放失败后选择下一个未失败的可用线路；无可用线路时返回 null。
 */
export function pickNextFallbackStreamIndex({
  streams,
  currentIndex,
  bestIndex,
  probeByIndex,
  failedIndexes,
  isBlockedUrl,
}: SwitchStreamCandidateInput): number | null {
  if (streams.length <= 1) return null;

  if (
    bestIndex !== null &&
    bestIndex !== currentIndex &&
    !failedIndexes.has(bestIndex) &&
    bestIndex >= 0 &&
    bestIndex < streams.length
  ) {
    const bestResult = probeByIndex[bestIndex];
    if (bestResult?.status === "ok" && !isBlockedUrl(streams[bestIndex].url)) {
      return bestIndex;
    }
  }

  for (let offset = 1; offset < streams.length; offset += 1) {
    const idx = (currentIndex + offset) % streams.length;
    if (failedIndexes.has(idx)) continue;
    const st = streams[idx];
    const probe = probeByIndex[idx];
    if (isBlockedUrl(st.url)) continue;
    if (probe && (probe.status === "timeout" || probe.status === "unreachable")) continue;
    return idx;
  }

  return null;
}
