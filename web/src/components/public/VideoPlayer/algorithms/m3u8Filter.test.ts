import assert from "node:assert/strict";
import { test } from "node:test";
import { stripM3u8Ads } from "./m3u8Filter";

function buildMainSegments(count: number, start = 0, duration = 6, prefix = "seg") {
  const lines: string[] = [];
  for (let i = 0; i < count; i++) {
    const num = String(start + i).padStart(4, "0");
    lines.push(`#EXTINF:${duration},`);
    lines.push(`${prefix}${num}.ts`);
  }
  return lines;
}

test("非 M3U8 与 Master Playlist 原样透传", () => {
  assert.equal(stripM3u8Ads("").removedCount, 0);
  assert.equal(stripM3u8Ads("not a playlist").removedCount, 0);

  const master = [
    "#EXTM3U",
    "#EXT-X-STREAM-INF:BANDWIDTH=1200000",
    "720p/index.m3u8",
    "#EXT-X-STREAM-INF:BANDWIDTH=2400000",
    "1080p/index.m3u8",
  ].join("\n");
  const res = stripM3u8Ads(master, "https://cdn.example/master.m3u8");
  assert.equal(res.removedCount, 0);
  assert.equal(res.content, master);
});

test("规则1：识别 CUE-OUT/CUE-IN 标记与强广告路径关键词", () => {
  const m3u8 = [
    "#EXTM3U",
    "#EXT-X-VERSION:3",
    "#EXT-X-TARGETDURATION:10",
    ...buildMainSegments(10, 1, 6),
    "#EXT-X-CUE-OUT:10",
    "#EXTINF:5,",
    "ad_01.ts",
    "#EXTINF:5,",
    "ad_02.ts",
    "#EXT-X-CUE-IN",
    ...buildMainSegments(5, 11, 6),
    "#EXTINF:4,",
    "https://ad.example/guanggao/slot.ts",
    ...buildMainSegments(5, 16, 6),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res = stripM3u8Ads(m3u8, "https://cdn.example/vod/index.m3u8");
  assert.equal(res.removedCount, 3);
  assert.equal(res.removedDuration, 14);
  assert.equal(res.content.includes("ad_01.ts"), false);
  assert.equal(res.content.includes("guanggao"), false);
  assert.equal(res.content.includes("seg0001.ts"), true);
  assert.equal(res.content.includes("seg0011.ts"), true);
  assert.equal(res.content.includes("seg0016.ts"), true);
  assert.equal(res.content.includes("#EXT-X-ENDLIST"), true);
});

test("规则2：剔除 DISCONTINUITY 隔离的跨目录片头、中插与同目录片尾广告", () => {
  const header = ["#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:10"];
  const preroll = ["#EXTINF:5,", "/ads/pre01.ts", "#EXTINF:5,", "/ads/pre02.ts", "#EXT-X-DISCONTINUITY"];
  const part1 = buildMainSegments(15, 0, 6);
  const midroll = [
    "#EXT-X-DISCONTINUITY",
    "#EXTINF:5,",
    "/ads/mid01.ts",
    "#EXTINF:5,",
    "/ads/mid02.ts",
    "#EXT-X-DISCONTINUITY",
  ];
  const part2 = buildMainSegments(15, 15, 6);
  const postroll = ["#EXT-X-DISCONTINUITY", "#EXTINF:5,", "/ads/post01.ts"];
  const m3u8 = [...header, ...preroll, ...part1, ...midroll, ...part2, ...postroll, "#EXT-X-ENDLIST"].join("\r\n");

  const res = stripM3u8Ads(m3u8, "https://cdn.example/movie/index.m3u8");
  assert.equal(res.removedCount, 5);
  assert.equal(res.removedDuration, 25);
  assert.equal(res.content.includes("/ads/"), false);
  assert.equal(res.content.includes("\r\n"), true);
  // 剔除中插后 seg0014 -> seg0015 序号连续，无需保留多余 DISCONTINUITY
  assert.equal(res.content.includes("#EXT-X-DISCONTINUITY"), false);
});

function buildUnpaddedSegments(count: number, start: number, duration = 6, prefix = "clip_") {
  const lines: string[] = [];
  for (let i = 0; i < count; i++) {
    lines.push(`#EXTINF:${duration},`);
    lines.push(`${prefix}${start + i}.ts`);
  }
  return lines;
}

test("规则3：同目录 DISCONTINUITY 孤岛在正片编号连续且发生进位时准确剔除", () => {
  const m3u8 = [
    "#EXTM3U",
    "#EXT-X-VERSION:3",
    "#EXT-X-TARGETDURATION:10",
    ...buildUnpaddedSegments(12, 988, 6, "clip_"),
    "#EXT-X-DISCONTINUITY",
    "#EXTINF:5,",
    "clip_90001.ts",
    "#EXTINF:5,",
    "clip_90002.ts",
    "#EXT-X-DISCONTINUITY",
    ...buildUnpaddedSegments(12, 1000, 6, "clip_"),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res = stripM3u8Ads(m3u8, "https://cdn.example/vod/index.m3u8");
  assert.equal(res.removedCount, 2);
  assert.equal(res.content.includes("clip_90001.ts"), false);
  assert.equal(res.content.includes("clip_999.ts"), true);
  assert.equal(res.content.includes("clip_1000.ts"), true);
  assert.equal(res.content.includes("#EXT-X-DISCONTINUITY"), false);
});

test("安全熔断：删片比例超过 20% 时回退原始清单", () => {
  const m3u8 = [
    "#EXTM3U",
    "#EXT-X-TARGETDURATION:10",
    "#EXT-X-CUE-OUT:20",
    "#EXTINF:5,",
    "ad1.ts",
    "#EXTINF:5,",
    "ad2.ts",
    "#EXT-X-CUE-IN",
    "#EXTINF:6,",
    "main1.ts",
    "#EXTINF:6,",
    "main2.ts",
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res = stripM3u8Ads(m3u8, "https://cdn.example/vod/index.m3u8");
  assert.equal(res.removedCount, 0);
  assert.equal(res.content, m3u8);
});

test("加密与非连续拼接：保留 EXT-X-KEY 与 EXT-X-DISCONTINUITY 边界", () => {
  const m3u8 = [
    "#EXTM3U",
    "#EXT-X-TARGETDURATION:10",
    '#EXT-X-KEY:METHOD=AES-128,URI="main.key"',
    ...buildMainSegments(12, 0, 6),
    "#EXT-X-DISCONTINUITY",
    "#EXT-X-KEY:METHOD=NONE",
    "#EXTINF:6,",
    "https://other-ad.test/adjump/1.ts",
    "#EXT-X-DISCONTINUITY",
    '#EXT-X-KEY:METHOD=AES-128,URI="main.key"',
    // 跳号（0011 -> 0020），拼接处需保留 DISCONTINUITY
    ...buildMainSegments(12, 20, 6),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res = stripM3u8Ads(m3u8, "https://cdn.example/vod/index.m3u8");
  assert.equal(res.removedCount, 1);
  assert.equal(res.content.includes("adjump"), false);
  assert.equal(res.content.includes("#EXT-X-KEY:METHOD=NONE"), false);
  assert.equal(res.content.includes('#EXT-X-KEY:METHOD=AES-128,URI="main.key"'), true);
  assert.equal(res.content.includes("#EXT-X-DISCONTINUITY"), true);
});

test("规则3a：同目录片头广告（命名格式不同或位数跳变）紧跟 DISCONTINUITY 时正确剔除", () => {
  const formatPreRoll = [
    "#EXTM3U",
    "#EXT-X-TARGETDURATION:10",
    "#EXTINF:6,",
    "ad_intro_1.ts",
    "#EXTINF:6,",
    "ad_intro_2.ts",
    "#EXT-X-DISCONTINUITY",
    ...buildMainSegments(20, 0, 6),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res1 = stripM3u8Ads(formatPreRoll, "https://cdn.example/vod/index.m3u8");
  assert.equal(res1.removedCount, 2);
  assert.equal(res1.content.includes("ad_intro_1.ts"), false);
  assert.equal(res1.content.includes("seg0000.ts"), true);

  const digitJumpPreRoll = [
    "#EXTM3U",
    "#EXT-X-TARGETDURATION:10",
    "#EXTINF:5,",
    "1.ts",
    "#EXTINF:5,",
    "2.ts",
    "#EXT-X-DISCONTINUITY",
    ...buildMainSegments(20, 1, 6, ""),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res2 = stripM3u8Ads(digitJumpPreRoll, "https://cdn.example/vod/index.m3u8");
  assert.equal(res2.removedCount, 2);
  assert.equal(res2.content.includes("\n1.ts"), false);
  assert.equal(res2.content.includes("0001.ts"), true);
});

test("密钥不匹配：AES-128 加密正片中的未加密 DISCONTINUITY 广告块可被剔除", () => {
  const m3u8 = [
    "#EXTM3U",
    "#EXT-X-TARGETDURATION:10",
    "#EXTINF:5,",
    "00001.ts",
    "#EXTINF:5,",
    "00002.ts",
    "#EXT-X-DISCONTINUITY",
    '#EXT-X-KEY:METHOD=AES-128,URI="enc.key"',
    ...buildMainSegments(12, 100, 6, ""),
    "#EXT-X-DISCONTINUITY",
    "#EXT-X-KEY:METHOD=NONE",
    "#EXTINF:5,",
    "00901.ts",
    "#EXT-X-DISCONTINUITY",
    '#EXT-X-KEY:METHOD=AES-128,URI="enc.key"',
    ...buildMainSegments(12, 200, 6, ""),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res = stripM3u8Ads(m3u8, "https://cdn.example/vod/index.m3u8");
  assert.equal(res.removedCount, 3);
  assert.equal(res.content.includes("00001.ts"), false);
  assert.equal(res.content.includes("00901.ts"), false);
  assert.equal(res.content.includes("0100.ts"), true);
  assert.equal(res.content.includes("0200.ts"), true);
});

test("规则3b：同目录 hex32 哈希流中被双侧 DISCONTINUITY 包裹的短中插广告可被剔除", () => {
  const makeHexSegments = (count: number, seed: number, duration = 4) => {
    const lines: string[] = [];
    for (let i = 0; i < count; i++) {
      const hex = (seed + i).toString(16).padStart(32, "a");
      lines.push(`#EXTINF:${duration.toFixed(6)},`);
      lines.push(`${hex}.ts`);
    }
    return lines;
  };

  const m3u8 = [
    "#EXTM3U",
    "#EXT-X-VERSION:3",
    "#EXT-X-PLAYLIST-TYPE:VOD",
    "#EXT-X-MEDIA-SEQUENCE:0",
    "#EXT-X-TARGETDURATION:8",
    "#EXT-X-DISCONTINUITY",
    ...makeHexSegments(30, 1, 4),
    "#EXT-X-DISCONTINUITY",
    ...makeHexSegments(5, 9000, 3.9),
    "#EXT-X-DISCONTINUITY",
    ...makeHexSegments(20, 500, 4),
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res = stripM3u8Ads(m3u8, "https://vod.example/20221109/2000k/hls/mixed.m3u8");
  assert.equal(res.removedCount, 5);
  assert.equal(Math.round(res.removedDuration * 10) / 10, 19.5);
  assert.equal(res.content.includes(`${(9000).toString(16).padStart(32, "a")}.ts`), false);
  assert.equal(res.content.includes(`${(1).toString(16).padStart(32, "a")}.ts`), true);
  assert.equal(res.content.includes(`${(500).toString(16).padStart(32, "a")}.ts`), true);
});

test("高频 DISCONTINUITY 碎片化 hex32 正片流不会被误判为中插广告", () => {
  const makeHexSegments = (count: number, seed: number, duration = 4) => {
    const lines: string[] = [];
    for (let i = 0; i < count; i++) {
      const hex = (seed + i).toString(16).padStart(32, "b");
      lines.push(`#EXTINF:${duration.toFixed(3)},`);
      lines.push(`${hex}.ts`);
    }
    return lines;
  };

  // 模拟每 5/10/20 片插入一次 DISCONTINUITY 的正片清单，短块占比超过一半
  const blockSizes = [5, 5, 5, 10, 5, 5, 15, 5, 10, 5, 20, 5, 5];
  const body: string[] = [];
  let seed = 100;
  for (const size of blockSizes) {
    body.push("#EXT-X-DISCONTINUITY");
    body.push(...makeHexSegments(size, seed, 4));
    seed += size;
  }

  const m3u8 = [
    "#EXTM3U",
    "#EXT-X-VERSION:3",
    "#EXT-X-TARGETDURATION:8",
    ...body,
    "#EXT-X-ENDLIST",
  ].join("\n");

  const res = stripM3u8Ads(m3u8, "https://vip.example/20230925/3000k/hls/mixed.m3u8");
  assert.equal(res.removedCount, 0);
  assert.equal(res.content, m3u8);
});
