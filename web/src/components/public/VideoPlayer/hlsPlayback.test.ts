import assert from "node:assert/strict";
import { test } from "node:test";
import Hls from "hls.js";
import {
  extractBestVariantUrl,
  filterVodPlaylistWithProbe,
  resolveHlsFatalErrorAction,
  shouldFilterPlaylistContext,
} from "./hlsPlayback";
import { formatAdFilterSummary, type AdFilterRemovedInfo } from "./m3u8AdFilter";

test("清单类致命错误优先回退原流，回退后仍失败则直接上报 fatal（禁止调用 startLoad 造成死等）", () => {
  for (const details of [
    Hls.ErrorDetails.MANIFEST_LOAD_ERROR,
    Hls.ErrorDetails.MANIFEST_LOAD_TIMEOUT,
    Hls.ErrorDetails.MANIFEST_PARSING_ERROR,
  ]) {
    assert.equal(
      resolveHlsFatalErrorAction(
        { details, type: Hls.ErrorTypes.NETWORK_ERROR, networkRecoverTried: false, mediaRecoverTried: false },
        true,
      ),
      "fallback",
    );
    assert.equal(
      resolveHlsFatalErrorAction(
        { details, type: Hls.ErrorTypes.NETWORK_ERROR, networkRecoverTried: false, mediaRecoverTried: false },
        false,
      ),
      "fatal",
    );
  }
});

test("分片等非清单类网络错误先尝试 startLoad，再次失败则回退或上报 fatal", () => {
  const ctx = {
    details: Hls.ErrorDetails.FRAG_LOAD_ERROR,
    type: Hls.ErrorTypes.NETWORK_ERROR,
    networkRecoverTried: false,
    mediaRecoverTried: false,
  };
  assert.equal(resolveHlsFatalErrorAction(ctx, true), "startLoad");
  assert.equal(
    resolveHlsFatalErrorAction({ ...ctx, networkRecoverTried: true }, true),
    "fallback",
  );
  assert.equal(
    resolveHlsFatalErrorAction({ ...ctx, networkRecoverTried: true }, false),
    "fatal",
  );
});

test("extractBestVariantUrl 取最高码率分轨", () => {
  const master = [
    "#EXTM3U",
    "#EXT-X-STREAM-INF:BANDWIDTH=800000",
    "800/index.m3u8",
    "#EXT-X-STREAM-INF:BANDWIDTH=2400000",
    "2400/index.m3u8",
  ].join("\n");
  assert.equal(
    extractBestVariantUrl(master, "https://cdn.example/vod/master.m3u8"),
    "https://cdn.example/vod/2400/index.m3u8",
  );
});

test("清单加载后立即触发过滤提示（含 0 段跳过与正整数跳过），Master 清单不重复触发", async () => {
  const events: AdFilterRemovedInfo[] = [];
  const signal = new AbortController().signal;
  const master = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\n3000k/index.m3u8";
  assert.equal(await filterVodPlaylistWithProbe(master, "https://cdn.example.com/index.m3u8", false, signal, (i) => events.push(i)), master);
  assert.equal(events.length, 0);

  const cleanVod = "#EXTM3U\n#EXTINF:5,\n0001.ts\n#EXTINF:5,\n0002.ts\n#EXT-X-ENDLIST";
  await filterVodPlaylistWithProbe(cleanVod, "https://cdn.example.com/3000k/index.m3u8", false, signal, (i) => events.push(i));
  assert.equal(events.length, 1);
  assert.equal(events[0].removedCount, 0);
  assert.equal(formatAdFilterSummary(events[0]), "广告过滤已开启 · 跳过 0 段广告");
  assert.equal(formatAdFilterSummary({ removedCount: 2, removedDuration: 9.6 }), "已跳过 2 段插播广告 · 约 10 秒");

  assert.equal(shouldFilterPlaylistContext({ type: "manifest" }), true);
  assert.equal(shouldFilterPlaylistContext({ type: "level" }), true);
  assert.equal(shouldFilterPlaylistContext({ type: "audioTrack" }), false);
  assert.equal(shouldFilterPlaylistContext({ type: "subtitleTrack" }), false);
});
