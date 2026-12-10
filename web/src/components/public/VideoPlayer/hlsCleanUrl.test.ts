import assert from "node:assert/strict";
import { test } from "node:test";
import {
  extractRemovedHeaderFromNetworkDetails,
  parseAdFilterRemovedHeader,
  resolveWebHlsCleanUrl,
} from "./hlsCleanUrl";

test("resolveWebHlsCleanUrl 仅对开启且点播的 HTTP(S) M3U8 生效", () => {
  const raw = "https://cdn.example.com/vod/index.m3u8?token=abc";
  assert.equal(
    resolveWebHlsCleanUrl(raw, true, false),
    "/api/hls/clean?u=https%3A%2F%2Fcdn.example.com%2Fvod%2Findex.m3u8%3Ftoken%3Dabc",
  );
  assert.equal(resolveWebHlsCleanUrl(raw, false, false), raw);
  assert.equal(resolveWebHlsCleanUrl(raw, true, true), raw);
  assert.equal(resolveWebHlsCleanUrl("https://cdn.example.com/vod/movie.mp4", true, false), "https://cdn.example.com/vod/movie.mp4");
  assert.equal(resolveWebHlsCleanUrl("blob:https://example.com/123.m3u8", true, false), "blob:https://example.com/123.m3u8");
  assert.equal(resolveWebHlsCleanUrl("/api/hls/clean?u=https%3A%2F%2Fcdn.example.com%2Fa.m3u8", true, false), "/api/hls/clean?u=https%3A%2F%2Fcdn.example.com%2Fa.m3u8");
});

test("parseAdFilterRemovedHeader 与 networkDetails 提取容错", () => {
  assert.deepEqual(parseAdFilterRemovedHeader("3,15.2"), { removedCount: 3, removedDuration: 15.2 });
  assert.equal(parseAdFilterRemovedHeader("0,0"), null);
  assert.equal(parseAdFilterRemovedHeader(null), null);
  assert.equal(parseAdFilterRemovedHeader("invalid"), null);

  assert.deepEqual(
    extractRemovedHeaderFromNetworkDetails({
      getResponseHeader: (name: string) => (name === "X-AdFilter-Removed" ? "2,10.0" : null),
    }),
    { removedCount: 2, removedDuration: 10 },
  );
  assert.deepEqual(
    extractRemovedHeaderFromNetworkDetails({
      headers: { get: (name: string) => (name === "X-AdFilter-Removed" ? "1,5.5" : null) },
    }),
    { removedCount: 1, removedDuration: 5.5 },
  );
});
