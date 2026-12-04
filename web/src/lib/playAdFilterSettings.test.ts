import assert from "node:assert/strict";
import { test } from "node:test";
import {
  readAdFilterEnabled,
  writeAdFilterEnabled,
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

test("默认广告过滤开关为关闭", () => {
  const storage = createMemoryStorage();
  assert.equal(readAdFilterEnabled(storage), false);
});

test("支持持久化切换广告过滤开关", () => {
  const storage = createMemoryStorage();
  assert.equal(writeAdFilterEnabled(true, storage), true);
  assert.equal(readAdFilterEnabled(storage), true);

  assert.equal(writeAdFilterEnabled(false, storage), false);
  assert.equal(readAdFilterEnabled(storage), false);
});

test("存储异常时安全回退默认关闭", () => {
  const brokenStorage: StorageLike = {
    getItem: () => {
      throw new Error("storage disabled");
    },
    setItem: () => {
      throw new Error("quota exceeded");
    },
  };
  assert.equal(readAdFilterEnabled(brokenStorage), false);
  assert.equal(writeAdFilterEnabled(true, brokenStorage), true);
});
