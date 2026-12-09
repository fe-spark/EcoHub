import assert from "node:assert/strict";
import { test } from "node:test";
import { pickNextFallbackStreamIndex } from "./liveStreamSwitch";

test("两条都测速成功但都播不出时，不会在 0 和 1 之间来回切换", () => {
  const streams = [
    { url: "https://a.example/0.m3u8" },
    { url: "https://b.example/1.m3u8" },
  ];
  const probeByIndex = {
    0: { status: "ok" },
    1: { status: "ok" },
  };
  const failed = new Set<number>();

  // 线路 0 失败 -> 切到线路 1
  failed.add(0);
  const firstFallback = pickNextFallbackStreamIndex({
    streams,
    currentIndex: 0,
    bestIndex: 0,
    probeByIndex,
    failedIndexes: failed,
    isBlockedUrl: () => false,
  });
  assert.equal(firstFallback, 1);

  // 线路 1 也失败 -> 不应再切回 bestIndex=0，应返回 null 停止循环
  failed.add(1);
  const secondFallback = pickNextFallbackStreamIndex({
    streams,
    currentIndex: 1,
    bestIndex: 0,
    probeByIndex,
    failedIndexes: failed,
    isBlockedUrl: () => false,
  });
  assert.equal(secondFallback, null);
});

test("从非 0 线路失败时可回退到未失败的 0 线路，且测速不可达线路会被跳过", () => {
  const streams = [
    { url: "https://a.example/0.m3u8" },
    { url: "https://b.example/1.m3u8" },
    { url: "https://c.example/2.m3u8" },
  ];
  const failed = new Set<number>([1]);
  const next = pickNextFallbackStreamIndex({
    streams,
    currentIndex: 1,
    bestIndex: null,
    probeByIndex: {
      2: { status: "unreachable" },
    },
    failedIndexes: failed,
    isBlockedUrl: () => false,
  });
  assert.equal(next, 0);
});
