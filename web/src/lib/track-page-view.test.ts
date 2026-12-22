import assert from "node:assert/strict";
import { test } from "node:test";
import { isAnalyticsEnabled, onAnalyticsReady, syncTelemetryConfig } from "./telemetry";
import { sanitizeTrackingUrl } from "./track-page-view";

test("sanitizeTrackingUrl 裁剪动态/外链/敏感参数并保留稳定业务参数", () => {
  assert.equal(sanitizeTrackingUrl(""), "/");
  assert.equal(sanitizeTrackingUrl("/play?id=123&currentTime=502&u=https%3A%2F%2Fevil.example%2Fa.m3u8&token=secret#frag"), "/play?id=123");
  assert.equal(sanitizeTrackingUrl("/play?source=feifan&episode=2&id=88&redirect=%2Fmanage"), "/play?source=feifan&episode=2&id=88");
  assert.equal(sanitizeTrackingUrl("/search?wd=%E6%B2%99%E4%B8%98&page=1"), "/search?wd=%E6%B2%99%E4%B8%98");
  assert.equal(sanitizeTrackingUrl("/category/filter?pid=1&category=2&sort=hits&key=abc"), "/category/filter?pid=1&category=2&sort=hits");
  assert.equal(sanitizeTrackingUrl("/login?redirect=%2Fplay"), "/login");
});

test("onAnalyticsReady 仅在未初始化阶段排队，关闭时不堆积历史回调", () => {
  assert.equal(isAnalyticsEnabled(), false);
  let called = 0;
  onAnalyticsReady(() => {
    called += 1;
  });
  assert.equal(called, 0);

  // 未初始化 -> 开启：补发一次
  syncTelemetryConfig({
    analyticsEnabled: true,
    sentry: { enabled: false, dsn: "" },
  });
  assert.equal(called, 1);

  // 已开启后新注册回调立即触发
  onAnalyticsReady(() => {
    called += 1;
  });
  assert.equal(called, 2);

  // 明确关闭后注册的回调不应排队，后续重新开启时也不补发历史事件
  syncTelemetryConfig({
    analyticsEnabled: false,
    sentry: { enabled: false, dsn: "" },
  });
  onAnalyticsReady(() => {
    called += 1;
  });
  syncTelemetryConfig({
    analyticsEnabled: true,
    sentry: { enabled: false, dsn: "" },
  });
  assert.equal(called, 2);
});
