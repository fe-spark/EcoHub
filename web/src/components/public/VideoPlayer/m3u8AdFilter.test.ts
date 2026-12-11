import assert from "node:assert/strict";
import { test } from "node:test";
import {
  isContiguousSequence,
  isMasterPlaylist,
  isVodHttpM3u8Url,
  isVodMediaPlaylist,
  stripM3u8Ads,
} from "./m3u8AdFilter";

function makeSegs(count: number, start: number, dur = 5, prefix = "seg"): string[] {
  const lines: string[] = [];
  for (let i = 0; i < count; i++) {
    lines.push(`#EXTINF:${dur},`, `${prefix}${String(start + i).padStart(4, "0")}.ts`);
  }
  return lines;
}

test("isVodHttpM3u8Url 与清单类型识别", () => {
  assert.equal(isVodHttpM3u8Url("https://cdn.example.com/vod/index.m3u8?k=1", false), true);
  assert.equal(isVodHttpM3u8Url("https://cdn.example.com/vod/index.m3u8", true), false);
  assert.equal(isVodHttpM3u8Url("https://cdn.example.com/vod/video.mp4", false), false);
  assert.equal(isMasterPlaylist("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1000\na.m3u8"), true);
  assert.equal(isVodMediaPlaylist("#EXTM3U\n#EXTINF:5,\n01.ts\n#EXT-X-ENDLIST"), true);
  assert.equal(isVodMediaPlaylist("#EXTM3U\n#EXT-X-MEDIA-SEQUENCE:10\n#EXTINF:5,\n10.ts"), false);
  assert.equal(isContiguousSequence("seg0009", "seg0010"), true);
  assert.equal(isContiguousSequence("0099", "0100"), true);
  assert.equal(isContiguousSequence("0009", "0011"), false);
});

test("清理跨目录中插广告、关键字广告并绝对化本地地址", () => {
  const raw = [
    "#EXTM3U",
    "#EXT-X-TARGETDURATION:6",
    "#EXT-X-KEY:METHOD=AES-128,URI=\"enc.key\"",
    ...makeSegs(12, 0, 5, "v/"),
    "#EXT-X-DISCONTINUITY",
    "#EXTINF:6,",
    "https://ad.cdn.com/adplayer/001.ts",
    "#EXTINF:6,",
    "https://ad.cdn.com/adplayer/002.ts",
    "#EXT-X-DISCONTINUITY",
    ...makeSegs(12, 12, 5, "v/"),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res = stripM3u8Ads(raw, "https://cdn.example.com/vod/index.m3u8", true);
  assert.equal(res.removedCount, 2);
  assert.equal(res.removedDuration, 12);
  assert.ok(!res.content.includes("adplayer"));
  assert.ok(res.content.includes("https://cdn.example.com/vod/v/0000.ts"));
  assert.ok(res.content.includes('URI="https://cdn.example.com/vod/enc.key"'));
  // 前后主目录编号连续（0011 -> 0012）时，冗余 DISCONTINUITY 也被去掉
  assert.ok(!res.content.includes("#EXT-X-DISCONTINUITY"));
});

test("清理同目录序号孤岛并保留安全熔断机制（防误删超 20% 正片）", () => {
  const sameDir = [
    "#EXTM3U",
    ...makeSegs(15, 0, 5, "seg"),
    "#EXT-X-DISCONTINUITY",
    "#EXTINF:8,",
    "seg_ad_01.ts",
    "#EXT-X-DISCONTINUITY",
    ...makeSegs(15, 15, 5, "seg"),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const cleaned = stripM3u8Ads(sameDir, "https://cdn.example.com/vod/mixed.m3u8");
  assert.equal(cleaned.removedCount, 1);
  assert.ok(!cleaned.content.includes("seg_ad_01.ts"));

  // 超过 20% 切片时触发安全熔断，原样放行
  const tooManyAds = [
    "#EXTM3U",
    ...makeSegs(10, 0, 5, "v/"),
    "#EXT-X-DISCONTINUITY",
    ...makeSegs(5, 0, 5, "adjump/"),
    "#EXT-X-ENDLIST",
  ].join("\n");
  const fused = stripM3u8Ads(tooManyAds, "https://cdn.example.com/vod/mixed.m3u8");
  assert.equal(fused.removedCount, 0);
  assert.equal(fused.content, tooManyAds);
});
