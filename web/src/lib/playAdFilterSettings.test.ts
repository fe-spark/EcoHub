import assert from "node:assert/strict";
import { test } from "node:test";
import {
  getAdFilterSourceKey,
  isAdFilterEffectiveForSource,
  loadAdFilterSettings,
  setAdFilterSourceDisabled,
  writeAdFilterGlobalEnabled,
  type StorageLike,
} from "./playAdFilterSettings";

function createMemoryStorage(initial?: Record<string, string>): StorageLike {
  const map = new Map<string, string>(Object.entries(initial ?? {}));
  return {
    getItem: (key) => map.get(key) ?? null,
    setItem: (key, value) => {
      map.set(key, value);
    },
  };
}

test("默认配置为全局开启且无禁用源", () => {
  const storage = createMemoryStorage();
  const cfg = loadAdFilterSettings(storage);
  assert.equal(cfg.enabled, true);
  assert.deepEqual(cfg.disabledSourceIds, []);
  assert.equal(isAdFilterEffectiveForSource(cfg, "src_1"), true);
});

test("支持全局开关与单源本地禁用互不干扰", () => {
  const storage = createMemoryStorage();
  setAdFilterSourceDisabled("src_bad", true, storage);
  let cfg = loadAdFilterSettings(storage);
  assert.equal(isAdFilterEffectiveForSource(cfg, "src_bad"), false);
  assert.equal(isAdFilterEffectiveForSource(cfg, "src_good"), true);

  cfg = writeAdFilterGlobalEnabled(false, storage);
  assert.equal(cfg.enabled, false);
  assert.equal(isAdFilterEffectiveForSource(cfg, "src_good"), false);

  cfg = writeAdFilterGlobalEnabled(true, storage);
  assert.equal(isAdFilterEffectiveForSource(cfg, "src_bad"), false);
  assert.equal(isAdFilterEffectiveForSource(cfg, "src_good"), true);

  cfg = setAdFilterSourceDisabled("src_bad", false, storage);
  assert.equal(isAdFilterEffectiveForSource(cfg, "src_bad"), true);
});

test("脏数据或异常 JSON 自动回退安全默认值", () => {
  const storage = createMemoryStorage({
    "ecohub.play.adFilter": "{broken json",
  });
  const cfg = loadAdFilterSettings(storage);
  assert.equal(cfg.enabled, true);
  assert.deepEqual(cfg.disabledSourceIds, []);
});

test("getAdFilterSourceKey 区分采集源与手动线路", () => {
  assert.equal(getAdFilterSourceKey({ id: "src_a#0", sourceId: "src_a" }), "src_a");
  assert.equal(getAdFilterSourceKey({ id: "manual#1", sourceId: "manual" }), "manual#1");
  assert.equal(getAdFilterSourceKey({ id: "fallback_id" }), "fallback_id");
  assert.equal(getAdFilterSourceKey(null), "");
});
