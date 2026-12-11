import assert from "node:assert/strict";
import { test } from "node:test";
import {
  buildHlsCleanUrl,
  extractMasterVariantUrl,
  fetchCleanPlaylistInfo,
  formatAdFilterSummary,
  isHttpM3u8Url,
  readCleanPlaylistInfo,
} from "./adFilterCloud";

test("只把 http(s) m3u8 交给云端清洗", () => {
  assert.equal(isHttpM3u8Url("https://cdn.example.com/vod/index.m3u8?k=1"), true);
  assert.equal(isHttpM3u8Url("https://cdn.example.com/vod/video.mp4"), false);
  assert.equal(isHttpM3u8Url("/vod/index.m3u8"), false);
  assert.equal(
    buildHlsCleanUrl("https://cdn.example.com/vod/a.m3u8?x=1", "https://eco.example.com"),
    "https://eco.example.com/api/hls/clean?u=https%3A%2F%2Fcdn.example.com%2Fvod%2Fa.m3u8%3Fx%3D1",
  );
  assert.equal(buildHlsCleanUrl("https://cdn.example.com/vod/a.mp4", "https://eco.example.com"), null);
});

test("媒体清单无响应头按 0 段提示，主清单不报", () => {
  const media = "#EXTM3U\n#EXTINF:5,\n0001.ts\n#EXT-X-ENDLIST";
  const master = "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\n3000k/index.m3u8";
  assert.equal(readCleanPlaylistInfo(null, master), null);
  assert.deepEqual(readCleanPlaylistInfo(null, media), { removedCount: 0, removedDuration: 0 });
  assert.deepEqual(readCleanPlaylistInfo("2,9.6", media), { removedCount: 2, removedDuration: 9.6 });
  assert.equal(formatAdFilterSummary({ removedCount: 0, removedDuration: 0 }), "广告过滤已开启 · 跳过 0 段广告");
  assert.equal(formatAdFilterSummary({ removedCount: 2, removedDuration: 9.6 }), "已跳过 2 段插播广告 · 约 10 秒");
});

test("fetchCleanPlaylistInfo 遇到主清单时继续跟进子清单统计", async () => {
  const requested: string[] = [];
  const fakeFetch: typeof fetch = async (input) => {
    const url = String(input);
    requested.push(url);
    if (url.includes("master.m3u8")) {
      return new Response(
        "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\n/api/hls/clean?u=https%3A%2F%2Fcdn.example.com%2Fsub%2Findex.m3u8",
        { status: 200 },
      );
    }
    return new Response("#EXTM3U\n#EXTINF:5,\nhttps://cdn.example.com/sub/0001.ts\n#EXT-X-ENDLIST", {
      status: 200,
      headers: { "X-AdFilter-Removed": "2,9.6" },
    });
  };

  assert.equal(
    extractMasterVariantUrl(
      "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\n/api/hls/clean?u=sub",
      "https://eco.example.com/api/hls/clean?u=master",
    ),
    "https://eco.example.com/api/hls/clean?u=sub",
  );
  const info = await fetchCleanPlaylistInfo(
    "https://eco.example.com/api/hls/clean?u=https%3A%2F%2Fcdn.example.com%2Fmaster.m3u8",
    undefined,
    fakeFetch,
  );
  assert.deepEqual(info, { removedCount: 2, removedDuration: 9.6 });
  assert.deepEqual(requested, [
    "https://eco.example.com/api/hls/clean?u=https%3A%2F%2Fcdn.example.com%2Fmaster.m3u8",
    "https://eco.example.com/api/hls/clean?u=https%3A%2F%2Fcdn.example.com%2Fsub%2Findex.m3u8",
  ]);
});
