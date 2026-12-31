import assert from "node:assert/strict";
import { test } from "node:test";
import { repairMojibake } from "./liveText";

test("UTF-8 被按 windows-1252 解码的频道名可还原", () => {
  assert.equal(repairMojibake("å¹¿ä¸œå\u008d«è§†"), "广东卫视");
  assert.equal(repairMojibake("æ¹–å\u008d—å\u008d«è§†"), "湖南卫视");
});

test("正常中文与英文名不受影响", () => {
  assert.equal(repairMojibake("广东卫视"), "广东卫视");
  assert.equal(repairMojibake("CCTV-6"), "CCTV-6");
  assert.equal(repairMojibake(""), "");
});
