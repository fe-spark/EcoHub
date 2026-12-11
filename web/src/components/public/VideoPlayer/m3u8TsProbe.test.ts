import assert from "node:assert/strict";
import { test } from "node:test";
import { fetchTsSegmentSignature, parseMpegTsHeader } from "./mpegTsHeader";
import { stripM3u8AdsWithTsProbe, type TsSegmentSignature } from "./m3u8TsProbe";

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
  return [
    0x21 | ((Math.floor(pts90k / 1073741824) & 0x07) << 1),
    Math.floor(pts90k / 4194304) & 0xff,
    0x01 | ((Math.floor(pts90k / 32768) & 0x7f) << 1),
    Math.floor(pts90k / 128) & 0xff,
    0x01 | ((pts90k & 0x7f) << 1),
  ];
}

function buildSyntheticTsBytes(ptsSeconds: number, streamType: number, spsBody: number[]): Uint8Array {
  const pat = new Uint8Array([0x00, 0x00, 0xb0, 0x0d, 0x00, 0x01, 0xc1, 0x00, 0x00, 0x00, 0x01, 0xf0, 0x00, 0, 0, 0, 0]);
  const pmt = new Uint8Array([0x00, 0x02, 0xb0, 0x12, 0x00, 0x01, 0xc1, 0x00, 0x00, 0xe1, 0x00, 0xf0, 0x00, streamType, 0xe1, 0x00, 0xf0, 0x00, 0, 0, 0, 0]);
  const nalHeader = streamType === 0x24 ? [0x42, 0x01] : [0x67];
  const pes = new Uint8Array([0x00, 0x00, 0x01, 0xe0, 0x00, 0x00, 0x80, 0x80, 0x05, ...encodePtsBytes(ptsSeconds), 0, 0, 0, 1, ...nalHeader, ...spsBody, 0, 0, 1, 0x68, 0xee]);
  const out = new Uint8Array(188 * 3);
  out.set(makeTsPacket(0x0000, true, pat), 0);
  out.set(makeTsPacket(0x1000, true, pmt), 188);
  out.set(makeTsPacket(0x0100, true, pes), 376);
  return out;
}

function buildFragmentedHexPlaylist(blocks: Array<{ count: number; dur: number; prefix: string }>) {
  const lines = ["#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:8"];
  let idx = 1;
  for (const blk of blocks) {
    lines.push("#EXT-X-DISCONTINUITY");
    for (let i = 0; i < blk.count; i++) {
      lines.push(`#EXTINF:${blk.dur.toFixed(3)},`, `${blk.prefix}${(idx++).toString(16).padStart(28, "0")}.ts`);
    }
  }
  lines.push("#EXT-X-ENDLIST");
  return lines.join("\n");
}

test("parseMpegTsHeader 能解析 PAT/PMT 与 H.264/H.265 的 PTS 和 SPS", () => {
  const h264 = parseMpegTsHeader(buildSyntheticTsBytes(343.726, 0x1b, [0x64, 0x00, 0x1f, 0xac, 0xd9]));
  assert.ok(h264.pts !== null && Math.abs(h264.pts - 343.726) < 0.001);
  assert.equal(h264.codecSig, "h264:64001facd9");

  const h265 = parseMpegTsHeader(buildSyntheticTsBytes(12.5, 0x24, [0x01, 0x04, 0x08, 0x80]));
  assert.ok(h265.pts !== null && Math.abs(h265.pts - 12.5) < 0.001);
  assert.equal(h265.codecSig, "h265:01040880");
});

test("stripM3u8AdsWithTsProbe 通过分治二分 TS 探测剔除同目录高频断块广告", async () => {
  const specs = [
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 3, dur: 4, prefix: "bbbb", kind: "ad" },
    { count: 2, dur: 4, prefix: "bbbb", kind: "ad" },
    { count: 15, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 20, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 10, dur: 4, prefix: "aaaa", kind: "main" },
    { count: 5, dur: 4, prefix: "aaaa", kind: "main" },
  ];
  const m3u8 = buildFragmentedHexPlaylist(specs);
  const ptsByUrl = new Map<string, TsSegmentSignature>();
  let mainPts = 1.6;
  let adPts = 0.5;
  let seq = 1;
  for (const blk of specs) {
    for (let i = 0; i < blk.count; i++) {
      const hex = `${blk.prefix}${(seq++).toString(16).padStart(28, "0")}`;
      ptsByUrl.set(`https://vip.example/hls/${hex}.ts`, blk.kind === "main" ? { pts: mainPts, codecSig: "h264:64001f" } : { pts: adPts, codecSig: "h264:640032" });
      if (blk.kind === "main") mainPts += blk.dur;
      else adPts += blk.dur;
    }
  }
  const res = await stripM3u8AdsWithTsProbe(m3u8, "https://vip.example/hls/mixed.m3u8", {
    probeSegment: async (url) => ptsByUrl.get(url) ?? null,
  });
  assert.equal(res.removedCount, 5);
  assert.equal(res.removedDuration, 20);
  assert.equal(res.content.includes("bbbb"), false);
  assert.equal(res.content.includes("aaaa"), true);
});

test("fetchTsSegmentSignature 在 Range 触发跨域拦截时回退无自定义头流式截断 GET", async () => {
  const tsBytes = buildSyntheticTsBytes(88.5, 0x1b, [0x64, 0x00, 0x1f]);
  let calls = 0;
  const mockFetch = (async (_url: RequestInfo | URL, init?: RequestInit) => {
    calls++;
    const headers = init?.headers as Record<string, string> | undefined;
    if (headers?.Range) {
      throw new TypeError("CORS preflight failed");
    }
    return new Response(new Uint8Array(tsBytes), { status: 200 });
  }) as typeof fetch;

  const sig1 = await fetchTsSegmentSignature("https://cors-no-range.example/001.ts", new AbortController().signal, mockFetch);
  assert.ok(sig1 && sig1.pts !== null && Math.abs(sig1.pts - 88.5) < 0.001);
  assert.equal(calls, 2);

  // 同源第二次请求应直接跳过 Range 预检
  const sig2 = await fetchTsSegmentSignature("https://cors-no-range.example/002.ts", new AbortController().signal, mockFetch);
  assert.ok(sig2 && sig2.codecSig === "h264:64001f");
  assert.equal(calls, 3);
});

test("fetchTsSegmentSignature 的 HTTP 失败不记住源站", async () => {
  const tsBytes = buildSyntheticTsBytes(1, 0x1b, [0x64, 0x00, 0x1f]);
  let rangeCalls = 0;
  const mockFetch = (async (_url: RequestInfo | URL, init?: RequestInit) => {
    const headers = init?.headers as Record<string, string> | undefined;
    if (headers?.Range) {
      rangeCalls++;
      return new Response(null, { status: 404 });
    }
    return new Response(new Uint8Array(tsBytes), { status: 200 });
  }) as typeof fetch;

  await fetchTsSegmentSignature("https://http-fail.example/001.ts", new AbortController().signal, mockFetch);
  await fetchTsSegmentSignature("https://http-fail.example/002.ts", new AbortController().signal, mockFetch);
  assert.equal(rangeCalls, 2);
});

test("stripM3u8AdsWithTsProbe 支持仅含片头广告的两段式 M3U8 列表", async () => {
  const m3u8 = buildFragmentedHexPlaylist([
    { count: 2, dur: 5, prefix: "adad" },
    { count: 22, dur: 5, prefix: "main" },
  ]);
  const res = await stripM3u8AdsWithTsProbe(m3u8, "https://cdn.example/vod/index.m3u8", {
    probeSegment: async (url) => (url.includes("adad") ? { pts: 0.2, codecSig: "h264:42c01e" } : { pts: 0.0, codecSig: "h264:640028" }),
  });
  assert.equal(res.removedCount, 2);
  assert.equal(res.removedDuration, 10);
  assert.equal(res.content.includes("adad"), false);
});
