import assert from "node:assert/strict";
import { test } from "node:test";
import { dimensions } from "./avatar-bitmap";

test("dimensions 解析合法 PNG IHDR 宽高", () => {
  const buf = new Uint8Array(24);
  const view = new DataView(buf.buffer);
  view.setUint32(0, 0x89504e47);
  view.setUint32(12, 0x49484452);
  view.setUint32(16, 192);
  view.setUint32(20, 128);
  assert.deepEqual(dimensions(view), [192, 128]);
});

test("dimensions 拒绝畸形图片头", () => {
  const buf = new Uint8Array(24);
  assert.throws(() => dimensions(new DataView(buf.buffer)), /invalid header/);
});
