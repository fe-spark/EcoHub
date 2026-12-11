export interface TsSegmentSignature {
  pts: number | null;
  codecSig: string | null;
}

export type TsSegmentProbeFn = (
  url: string,
  signal: AbortSignal,
) => Promise<TsSegmentSignature | null>;

const TS_PACKET_SIZE = 188;
const TS_SYNC_BYTE = 0x47;
const STREAM_TYPE_H264 = 0x1b;
const STREAM_TYPE_H265 = 0x24;
const STREAM_TYPE_MPEG2 = 0x02;
const PROBE_RANGE_BYTES = 32 * 1024;
const MAX_VIDEO_ES_BYTES = 24 * 1024;

function toHex(bytes: Uint8Array, start: number, len: number): string {
  const end = Math.min(bytes.length, start + len);
  let out = "";
  for (let i = start; i < end; i++) {
    out += bytes[i].toString(16).padStart(2, "0");
  }
  return out;
}

function findTsSyncOffset(bytes: Uint8Array): number {
  const limit = Math.min(bytes.length, TS_PACKET_SIZE * 2);
  for (let i = 0; i < limit; i++) {
    if (bytes[i] !== TS_SYNC_BYTE) continue;
    const nextOk = i + TS_PACKET_SIZE >= bytes.length || bytes[i + TS_PACKET_SIZE] === TS_SYNC_BYTE;
    const thirdOk =
      i + TS_PACKET_SIZE * 2 >= bytes.length || bytes[i + TS_PACKET_SIZE * 2] === TS_SYNC_BYTE;
    if (nextOk && thirdOk) return i;
  }
  return -1;
}

function parsePatForPmtPid(payload: Uint8Array): number | null {
  if (payload.length < 13) return null;
  const secStart = 1 + payload[0];
  if (secStart + 12 > payload.length || payload[secStart] !== 0x00) return null;
  const secLen = ((payload[secStart + 1] & 0x0f) << 8) | payload[secStart + 2];
  const loopStart = secStart + 8;
  const loopEnd = Math.min(payload.length, secStart + 3 + secLen - 4);
  for (let i = loopStart; i + 4 <= loopEnd; i += 4) {
    const programNum = (payload[i] << 8) | payload[i + 1];
    const pid = ((payload[i + 2] & 0x1f) << 8) | payload[i + 3];
    if (programNum !== 0) return pid;
  }
  return null;
}

function parsePmtForVideoPid(payload: Uint8Array): { videoPid: number; streamType: number } | null {
  if (payload.length < 17) return null;
  const secStart = 1 + payload[0];
  if (secStart + 12 > payload.length || payload[secStart] !== 0x02) return null;
  const secLen = ((payload[secStart + 1] & 0x0f) << 8) | payload[secStart + 2];
  const progInfoLen = ((payload[secStart + 10] & 0x0f) << 8) | payload[secStart + 11];
  let pos = secStart + 12 + progInfoLen;
  const loopEnd = Math.min(payload.length, secStart + 3 + secLen - 4);

  while (pos + 5 <= loopEnd) {
    const streamType = payload[pos];
    const elemPid = ((payload[pos + 1] & 0x1f) << 8) | payload[pos + 2];
    const esInfoLen = ((payload[pos + 3] & 0x0f) << 8) | payload[pos + 4];
    if (streamType === STREAM_TYPE_H264 || streamType === STREAM_TYPE_H265 || streamType === STREAM_TYPE_MPEG2) {
      return { videoPid: elemPid, streamType };
    }
    pos += 5 + esInfoLen;
  }
  return null;
}

function parsePesHeader(payload: Uint8Array): { pts: number | null; esOffset: number } | null {
  if (payload.length < 9 || payload[0] !== 0x00 || payload[1] !== 0x00 || payload[2] !== 0x01) {
    return null;
  }
  const streamId = payload[3];
  if (streamId < 0xe0 || streamId > 0xef) return null;
  const ptsDtsFlags = (payload[7] >> 6) & 0x03;
  const headerDataLen = payload[8];
  const esOffset = 9 + headerDataLen;
  if (esOffset > payload.length) return null;

  let pts: number | null = null;
  if ((ptsDtsFlags === 2 || ptsDtsFlags === 3) && payload.length >= 14) {
    const pts90k =
      (payload[9] & 0x0e) * 536870912 +
      payload[10] * 4194304 +
      (payload[11] & 0xfe) * 16384 +
      payload[12] * 128 +
      (payload[13] >> 1);
    pts = pts90k / 90000;
  }
  return { pts, esOffset };
}

function extractSpsFromVideoEs(es: Uint8Array, streamType: number | null): string | null {
  for (let i = 0; i + 4 < es.length; i++) {
    if (es[i] !== 0x00 || es[i + 1] !== 0x00) continue;
    let nalOffset = -1;
    if (es[i + 2] === 0x01) nalOffset = i + 3;
    else if (i + 4 < es.length && es[i + 2] === 0x00 && es[i + 3] === 0x01) nalOffset = i + 4;
    if (nalOffset < 0 || nalOffset + 2 >= es.length) continue;

    const nalHeader = es[nalOffset];
    const isH265 = streamType === STREAM_TYPE_H265;
    const isSps = isH265 ? ((nalHeader >> 1) & 0x3f) === 33 : (nalHeader & 0x1f) === 7;
    if (!isSps) continue;

    const bodyStart = isH265 ? nalOffset + 2 : nalOffset + 1;
    let bodyEnd = Math.min(es.length, bodyStart + 12);
    for (let k = bodyStart; k + 2 < bodyEnd; k++) {
      if (
        es[k] === 0x00 &&
        es[k + 1] === 0x00 &&
        (es[k + 2] === 0x01 || (k + 3 < es.length && es[k + 2] === 0x00 && es[k + 3] === 0x01))
      ) {
        bodyEnd = k;
        break;
      }
    }
    if (bodyEnd <= bodyStart) continue;
    return (isH265 ? "h265:" : "h264:") + toHex(es, bodyStart, bodyEnd - bodyStart);
  }
  return null;
}

/** 从 MPEG-TS 头部字节解析首个视频帧 PTS 与 H.264/H.265 SPS 编码指纹 */
export function parseMpegTsHeader(bytes: Uint8Array): TsSegmentSignature {
  const syncOffset = findTsSyncOffset(bytes);
  if (syncOffset < 0) return { pts: null, codecSig: null };

  let pmtPid: number | null = null;
  let videoPid: number | null = null;
  let videoStreamType: number | null = null;
  let firstPts: number | null = null;
  const esChunks: Uint8Array[] = [];
  let esTotalLen = 0;

  for (let i = syncOffset; i + TS_PACKET_SIZE <= bytes.length; i += TS_PACKET_SIZE) {
    if (bytes[i] !== TS_SYNC_BYTE) continue;
    const pusi = (bytes[i + 1] & 0x40) !== 0;
    const pid = ((bytes[i + 1] & 0x1f) << 8) | bytes[i + 2];
    const afc = (bytes[i + 3] >> 4) & 0x03;
    if (afc === 0 || afc === 2) continue;

    let payloadOffset = i + 4;
    if (afc === 3) payloadOffset += 1 + bytes[i + 4];
    const packetEnd = i + TS_PACKET_SIZE;
    if (payloadOffset >= packetEnd) continue;
    const payload = bytes.subarray(payloadOffset, packetEnd);

    if (pid === 0x0000 && pusi && pmtPid === null) {
      pmtPid = parsePatForPmtPid(payload);
      continue;
    }
    if (pmtPid !== null && pid === pmtPid && pusi && videoPid === null) {
      const info = parsePmtForVideoPid(payload);
      if (info) {
        videoPid = info.videoPid;
        videoStreamType = info.streamType;
      }
      continue;
    }

    const isKnownVideoPid = videoPid !== null && pid === videoPid;
    let sliceToAppend: Uint8Array | null = null;
    if (pusi) {
      const pes = parsePesHeader(payload);
      if (pes && (isKnownVideoPid || videoPid === null)) {
        if (videoPid === null) videoPid = pid;
        if (firstPts === null && pes.pts !== null) firstPts = pes.pts;
        if (pes.esOffset < payload.length) sliceToAppend = payload.subarray(pes.esOffset);
      }
    } else if (isKnownVideoPid) {
      sliceToAppend = payload;
    }

    if (sliceToAppend && esTotalLen < MAX_VIDEO_ES_BYTES) {
      const take = Math.min(sliceToAppend.length, MAX_VIDEO_ES_BYTES - esTotalLen);
      esChunks.push(sliceToAppend.subarray(0, take));
      esTotalLen += take;
    }
  }

  let codecSig: string | null = null;
  if (esTotalLen > 0) {
    const merged = new Uint8Array(esTotalLen);
    let cursor = 0;
    for (const chunk of esChunks) {
      merged.set(chunk, cursor);
      cursor += chunk.length;
    }
    codecSig = extractSpsFromVideoEs(merged, videoStreamType);
  }
  return { pts: firstPts, codecSig };
}

const rangeBlockedOrigins = new Set<string>();

function resolveOriginKey(url: string): string {
  try {
    return new URL(url).origin;
  } catch {
    return "";
  }
}

async function readHeadAndParseTs(res: Response, abortOnDone?: AbortController): Promise<TsSegmentSignature | null> {
  if (!res.body || typeof res.body.getReader !== "function") {
    const buf = new Uint8Array(await res.arrayBuffer());
    return parseMpegTsHeader(buf.subarray(0, PROBE_RANGE_BYTES));
  }

  const reader = res.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    while (total < PROBE_RANGE_BYTES) {
      const { done, value } = await reader.read();
      if (done || !value) break;
      const remain = PROBE_RANGE_BYTES - total;
      chunks.push(value.length > remain ? value.subarray(0, remain) : value);
      total += Math.min(remain, value.length);
      if (total >= PROBE_RANGE_BYTES) {
        void reader.cancel().catch(() => {});
        abortOnDone?.abort();
        break;
      }
    }
  } finally {
    reader.releaseLock();
  }

  if (total === 0) return null;
  const merged = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    merged.set(c, offset);
    offset += c.length;
  }
  return parseMpegTsHeader(merged);
}

/** 通过 HTTP Range（被 CORS 预检拦截时回退无自定义头流式截断）仅读取分片前 32KB 并提取 TS 签名 */
export async function fetchTsSegmentSignature(
  url: string,
  signal: AbortSignal,
  fetchFn: typeof fetch = fetch,
): Promise<TsSegmentSignature | null> {
  if (typeof fetchFn !== "function") return null;
  const origin = resolveOriginKey(url);
  const skipRange = Boolean(origin && rangeBlockedOrigins.has(origin));

  if (!skipRange) {
    try {
      const res = await fetchFn(url, {
        method: "GET",
        headers: { Range: `bytes=0-${PROBE_RANGE_BYTES - 1}` },
        signal,
      });
      if (res.ok) {
        return await readHeadAndParseTs(res);
      }
    } catch (err) {
      if (signal.aborted) return null;
      // HTTP 状态不记住源站。TypeError 才记（预检被拦和断网都是 TypeError，分不开）。
      if (origin && err instanceof TypeError) rangeBlockedOrigins.add(origin);
    }
  }

  // 无自定义头 GET 属于浏览器 CORS 简单请求，不触发 OPTIONS 预检；读满 32KB 立即中止传输
  const localCtrl = new AbortController();
  const onOuterAbort = () => localCtrl.abort();
  if (signal.aborted) return null;
  signal.addEventListener("abort", onOuterAbort, { once: true });
  try {
    const res = await fetchFn(url, { method: "GET", signal: localCtrl.signal });
    if (!res.ok) return null;
    return await readHeadAndParseTs(res, localCtrl);
  } catch {
    return null;
  } finally {
    signal.removeEventListener("abort", onOuterAbort);
  }
}
