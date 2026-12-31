// 频道名乱码自愈：个别部署链路会把 UTF-8 中文按 windows-1252 解码后下发
// （如「广东卫视」变成「å¹¿ä¸œå«è§†」）。这里把字符串按 cp1252 反查回字节，
// 再以 UTF-8 严格解码；含正常中文或解码失败时原样返回，不误伤正常文本。

const CP1252_HIGH: Record<number, number> = {
  0x20ac: 0x80, 0x201a: 0x82, 0x0192: 0x83, 0x201e: 0x84, 0x2026: 0x85,
  0x2020: 0x86, 0x2021: 0x87, 0x02c6: 0x88, 0x2030: 0x89, 0x0160: 0x8a,
  0x2039: 0x8b, 0x0152: 0x8c, 0x017d: 0x8e, 0x2018: 0x91, 0x2019: 0x92,
  0x201c: 0x93, 0x201d: 0x94, 0x2022: 0x95, 0x2013: 0x96, 0x2014: 0x97,
  0x02dc: 0x98, 0x2122: 0x99, 0x0161: 0x9a, 0x203a: 0x9b, 0x0153: 0x9c,
  0x017e: 0x9e, 0x0178: 0x9f,
};

export function repairMojibake(text: string): string {
  if (!text) return text;
  // 已含 CJK 字符视为正常文本
  if (/[一-鿿]/.test(text)) return text;
  const bytes: number[] = [];
  for (const ch of text) {
    const code = ch.codePointAt(0) ?? 0;
    if (code < 0x80) {
      bytes.push(code);
    } else if (code <= 0xff) {
      bytes.push(code);
    } else if (CP1252_HIGH[code] !== undefined) {
      bytes.push(CP1252_HIGH[code]);
    } else {
      return text;
    }
  }
  try {
    const decoded = new TextDecoder("utf-8", { fatal: true }).decode(
      new Uint8Array(bytes),
    );
    // 解码后应出现 CJK 或明显减少替换字符，否则视为误判
    if (/[一-鿿]/.test(decoded)) return decoded;
    return text;
  } catch {
    return text;
  }
}
