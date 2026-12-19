// Read dimensions before decoding. Reject malformed or unusually long headers.
export function dimensions(v: DataView): [number, number] {
  const u16 = (i: number) => v.getUint16(i);
  const tag = (i: number) => v.getUint32(i);
  if (tag(0) === 0x89504e47 && tag(12) === 0x49484452) return [tag(16), tag(20)]; // PNG IHDR
  if (tag(0) === 0x52494646 && tag(8) === 0x57454250) {
    const kind = tag(12);
    if (kind === 0x56503858) {
      // VP8X
      const size = (i: number) => 1 + v.getUint16(i, true) + v.getUint8(i + 2) * 65536;
      return [size(24), size(27)];
    }
    if (kind === 0x56503820) return [v.getUint16(26, true) & 16383, v.getUint16(28, true) & 16383];
    if (kind === 0x5650384c) {
      const bits = v.getUint32(21, true);
      return [1 + (bits & 16383), 1 + ((bits >>> 14) & 16383)];
    }
  }
  if (u16(0) === 0xffd8) {
    for (let i = 2; i + 9 < v.byteLength && v.getUint8(i) === 255; ) {
      const marker = v.getUint8(i + 1);
      if (marker === 255) {
        i++;
        continue;
      }
      if (marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker))
        return [u16(i + 7), u16(i + 5)];
      const len = u16(i + 2);
      if (len < 2 || marker === 0xda) break;
      i += 2 + len;
    }
  }
  throw Error("invalid header");
}
export async function avatarBitmap(file: File, signal: AbortSignal) {
  const [width, height] = dimensions(new DataView(await file.slice(0, 512 * 1024).arrayBuffer()));
  signal.throwIfAborted();
  if (!width || !height || width * height > 25000000 || Math.max(width, height) > 10000)
    throw new RangeError("图片过大");
  // A single resize axis keeps the native aspect ratio and EXIF orientation.
  return createImageBitmap(
    file,
    Math.min(width, height) > 1024 ? { resizeWidth: 1024, resizeQuality: "high" } : {},
  );
}
