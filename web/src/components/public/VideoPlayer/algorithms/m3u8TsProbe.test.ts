import assert from "node:assert/strict";
import { test } from "node:test";
import {
  parseMpegTsHeader,
  shouldProbeM3u8WithTs,
  stripM3u8AdsWithTsProbe,
  type TsSegmentSignature,
} from "./m3u8TsProbe";

function makeTsPacket(pid: number, pusi: boolean, payload: Uint8Array): Uint8Array {
  const pkt = new Uint8Array(188).fill(0xff);
  pkt[0] = 0x47;
  pkt[1] = (pusi ? 0x40 : 0x00) | ((pid >> 8) & 0x1f);
  pkt[2] = pid & 0xff;
  pkt[3] = 0x10;
  pkt.set(payload.subarray(0, 184), 4);
  return pkt;
}

function encodePtsBytes(ptsSeconds: number): number[] {
  const pts90k = Math.round(ptsSeconds * 90000);
  const b0 = 0x21 | ((Math.floor(pts90k / 1073741824) & 0x07) << 1);
  const b1 = Math.floor(pts90k / 4194304) & 0xff;
  const b2 = 0x01 | ((Math.floor(pts90k / 32768) & 0x7f) << 1);
  const b3 = Math.floor(pts90k / 128) & 0xff;
  const b4 = 0x01 | ((pts90k & 0x7f) << 1);
  return [b0, b1, b2, b3, b4];
}

function buildSyntheticTsBytes(ptsSeconds: number, streamType: number, spsBody: number[]): Uint8Array {
  // PAT: program 1 -> PMT PID 0x1000
  const pat = new Uint8Array([
    0x00, // pointer_field
    0x00, 0xb0, 0x0d, 0x00, 0x01, 0xc1, 0x00, 0x00,
    0x00, 0x01, 0xf0, 0x00, // program 1, PID 0x1000
    0x00, 0x00, 0x00, 0x00,
  ]);
  // PMT: video streamType -> PID 0x0100
  const pmt = new Uint8Array([
    0x00,
    0x02, 0xb0, 0x12, 0x00, 0x01, 0xc1, 0x00, 0x00,
    0xe1, 0x00, 0xf0, 0x00,
    streamType, 0xe1, 0x00, 0xf0, 0x00,
    0x00, 0x00, 0x00, 0x00,
  ]);

  const nalHeader = streamType === 0x24 ? [0x42, 0x01] : [0x67];
  const pes = new Uint8Array([
    0x00, 0x00, 0x01, 0xe0, 0x00, 0x00, 0x80, 0x80, 0x05,
    ...encodePtsBytes(ptsSeconds),
    0x00, 0x00, 0x00, 0x01,
    ...nalHeader,
    ...spsBody,
    0x00, 0x00, 0x01, 0x68, 0xee,
  ]);

  const out = new Uint8Array(188 * 3);
  out.set(makeTsPacket(0x0000, true, pat), 0);
  out.set(makeTsPacket(0x1000, true, pmt), 188);
  out.set(makeTsPacket(0x0100, true, pes), 376);
  return out;
}

test("parseMpegTsHeader 能准确解析 PAT/PMT 与 H.264 / H.265 的 PTS 和 SPS", () => {
  const h264Bytes = buildSyntheticTsBytes(343.726, 0x1b, [0x64, 0x00, 0x1f, 0xac, 0xd9]);
  const h264Sig = parseMpegTsHeader(h264Bytes);
  assert.ok(h264Sig.pts !== null);
  assert.ok(Math.abs(h264Sig.pts - 343.726) < 0.001);
  assert.equal(h264Sig.codecSig, "h264:64001facd9");

  const h265Bytes = buildSyntheticTsBytes(12.5, 0x24, [0x01, 0x04, 0x08, 0x80]);
  const h265Sig = parseMpegTsHeader(h265Bytes);
  assert.ok(h265Sig.pts !== null);
  assert.ok(Math.abs(h265Sig.pts - 12.5) < 0.001);
  assert.equal(h265Sig.codecSig, "h265:01040880");
});

function buildFragmentedHexPlaylist(blocks: Array<{ count: number; dur: number; prefix: string }>) {
  const lines = ["#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:8"];
  let idx = 1;
  for (const blk of blocks) {
    lines.push("#EXT-X-DISCONTINUITY");
    for (let i = 0; i < blk.count; i++) {
      const hex = `${blk.prefix}${(idx++).toString(16).padStart(28, "0")}`;
      lines.push(`#EXTINF:${blk.dur.toFixed(3)},`);
      lines.push(`${hex}.ts`);
    }
  }
  lines.push("#EXT-X-ENDLIST");
  return lines.join("\n");
}

test("stripM3u8AdsWithTsProbe 通过分治探测精准剔除高频 DISCONTINUITY 流中的分片广告且不误删正片", async () => {
  // 构造类似 ffzy 的 25 个块（含 1 个被拆成 3+2 片的 20s 中插广告）
  const specs = [
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 4, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 3, dur: 4, prefix: "bbbb", kind: "ad1" },
    { count: 2, dur: 4, prefix: "bbbb", kind: "ad1" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 15, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 20, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
  ];

  const m3u8 = buildFragmentedHexPlaylist(specs);
  const ptsByUrl = new Map<string, TsSegmentSignature>();
  let mainPts = 1.6;
  let adPts = 1.2;
  let segNum = 1;
  for (const blk of specs) {
    for (let i = 0; i < blk.count; i++) {
      const hex = `${blk.prefix}${(segNum++).toString(16).padStart(28, "0")}`;
      const url = `https://vip.example/hls/${hex}.ts`;
      if (blk.kind === "main") {
        ptsByUrl.set(url, { pts: mainPts, codecSig: "h264:64001f" });
        mainPts += blk.dur;
      } else {
        ptsByUrl.set(url, { pts: adPts, codecSig: "h264:640032" });
        adPts += blk.dur;
      }
    }
  }

  let probeCalls = 0;
  const res = await stripM3u8AdsWithTsProbe(m3u8, "https://vip.example/hls/mixed.m3u8", {
    probeSegment: async (url) => {
      probeCalls++;
      return ptsByUrl.get(url) ?? null;
    },
  });

  assert.equal(res.removedCount, 5);
  assert.equal(res.removedDuration, 20);
  assert.equal(res.content.includes("bbbb"), false);
  assert.equal(res.content.includes("aaaa"), true);
  // 分治探测次数应明显少于总块数
  assert.ok(probeCalls < specs.length, `expected fewer probes than ${specs.length}, got ${probeCalls}`);
});

test("stripM3u8AdsWithTsProbe 在广告与正片 SPS 相同时仍能依据时间线守恒与 PTS 归零识别", async () => {
  const specs = [
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 4, dur: 4, prefix: "cccc", kind: "ad" },
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" },
  ];
  const m3u8 = buildFragmentedHexPlaylist(specs);
  const ptsByUrl = new Map<string, TsSegmentSignature>();
  let mainPts = 2.0;
  let adPts = 0.5;
  let segNum = 1;
  for (const blk of specs) {
    for (let i = 0; i < blk.count; i++) {
      const hex = `${blk.prefix}${(segNum++).toString(16).padStart(28, "0")}`;
      const url = `https://vip.example/hls/${hex}.ts`;
      if (blk.kind === "main") {
        ptsByUrl.set(url, { pts: mainPts, codecSig: "h264:64001f" });
        mainPts += blk.dur;
      } else {
        ptsByUrl.set(url, { pts: adPts, codecSig: "h264:64001f" });
        adPts += blk.dur;
      }
    }
  }

  const res = await stripM3u8AdsWithTsProbe(m3u8, "https://vip.example/hls/mixed.m3u8", {
    probeSegment: async (url) => ptsByUrl.get(url) ?? null,
  });
  assert.equal(res.removedCount, 4);
  assert.equal(res.removedDuration, 16);
  assert.equal(res.content.includes("cccc"), false);
});

test("stripM3u8AdsWithTsProbe 在探测全部失败时安全回退文本过滤结果", async () => {
  const specs = [
    { count: 10, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
    { count: 10, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
  ];
  const m3u8 = buildFragmentedHexPlaylist(specs);
  const res = await stripM3u8AdsWithTsProbe(m3u8, "https://vip.example/hls/mixed.m3u8", {
    probeSegment: async () => null,
  });
  assert.equal(res.removedCount, 0);
  assert.equal(res.content, m3u8);
});

test("直播/未完结滑动窗口清单（无 EXT-X-ENDLIST）不触发 TS 头部探测", async () => {
  const specs = [
    { count: 10, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "aaaa" },
    { count: 5, dur: 4, prefix: "bbbb" },
    { count: 10, dur: 4, prefix: "aaaa" },
  ];
  const liveM3u8 = buildFragmentedHexPlaylist(specs).replace(/\n#EXT-X-ENDLIST$/, "");
  assert.equal(shouldProbeM3u8WithTs(liveM3u8, "https://live.example/hls/stream.m3u8"), false);

  let probeCalls = 0;
  const res = await stripM3u8AdsWithTsProbe(liveM3u8, "https://live.example/hls/stream.m3u8", {
    probeSegment: async () => {
      probeCalls++;
      return { pts: 1, codecSig: "h264:live" };
    },
  });
  assert.equal(probeCalls, 0);
  assert.equal(res.removedCount, 0);
});

test("单点锚点探测返回 null 时跳过故障锚点继续收敛，不引发预算耗尽与全量探测", async () => {
  const specs = [
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" }, // 0
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },  // 1
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },  // 2
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },  // 3 (初始锚点之一，故意返回 null)
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },  // 4
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },  // 5
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },  // 6
    { count: 4, dur: 4, prefix: "bbbb", kind: "ad" },    // 7 (广告)
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" }, // 8
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" }, // 9
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" }, // 10
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" }, // 11
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" }, // 12
  ];
  const m3u8 = buildFragmentedHexPlaylist(specs);
  const ptsByUrl = new Map<string, TsSegmentSignature>();
  let mainPts = 1.0;
  let adPts = 0.8;
  let segNum = 1;
  let failUrl = "";
  for (let b = 0; b < specs.length; b++) {
    const blk = specs[b];
    for (let i = 0; i < blk.count; i++) {
      const hex = `${blk.prefix}${(segNum++).toString(16).padStart(28, "0")}`;
      const url = `https://vip.example/hls/${hex}.ts`;
      if (b === 3 && i === 0) failUrl = url;
      if (blk.kind === "main") {
        ptsByUrl.set(url, { pts: mainPts, codecSig: "h264:main" });
        mainPts += blk.dur;
      } else {
        ptsByUrl.set(url, { pts: adPts, codecSig: "h264:ad" });
        adPts += blk.dur;
      }
    }
  }

  let probeCalls = 0;
  const res = await stripM3u8AdsWithTsProbe(m3u8, "https://vip.example/hls/mixed.m3u8", {
    probeSegment: async (url) => {
      probeCalls++;
      if (url === failUrl) return null;
      return ptsByUrl.get(url) ?? null;
    },
  });

  assert.equal(res.removedCount, 4);
  assert.equal(res.content.includes("bbbb"), false);
  assert.ok(probeCalls < specs.length, `expected fewer probes than ${specs.length}, got ${probeCalls}`);
});
