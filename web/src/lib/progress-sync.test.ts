import assert from "node:assert/strict";
import { test } from "node:test";
import { createProgressSync, type SyncIssue } from "./progress-sync";

function withMockEnv<T>(
  fetchImpl: typeof globalThis.fetch,
  fn: () => Promise<T>,
): Promise<T> {
  const prevFetch = globalThis.fetch;
  const prevStorage = globalThis.localStorage;
  const store = new Map<string, string>();
  (globalThis as unknown as { localStorage: Storage }).localStorage = {
    get length() {
      return store.size;
    },
    clear: () => store.clear(),
    getItem: (k: string) => store.get(k) ?? null,
    key: (i: number) => Array.from(store.keys())[i] ?? null,
    removeItem: (k: string) => {
      store.delete(k);
    },
    setItem: (k: string, v: string) => {
      store.set(k, v);
    },
  };
  globalThis.fetch = fetchImpl;
  return fn().finally(() => {
    globalThis.fetch = prevFetch;
    (globalThis as unknown as { localStorage: Storage | undefined }).localStorage = prevStorage;
  });
}

test("createProgressSync 首次失败静默重试，连续失败两次才提示并在手动重试成功后清除", async () => {
  let callCount = 0;
  let shouldFail = true;
  const reported: Array<SyncIssue | null> = [];

  await withMockEnv(
    (async () => {
      callCount += 1;
      if (shouldFail) {
        return new Response(JSON.stringify({ code: 1, msg: "网络异常" }), { status: 500 });
      }
      return new Response(JSON.stringify({ code: 0, data: { revision: "rev-2" } }), { status: 200 });
    }) as typeof globalThis.fetch,
    async () => {
      const sync = createProgressSync(7, "1001", "rev-1", (issue) => reported.push(issue));
      sync.save({ sourceId: "src1", episodeIndex: 0, episode: "第1集", currentTime: 45, duration: 1800 });
      await new Promise((r) => setTimeout(r, 10));

      assert.equal(callCount, 1);
      assert.deepEqual(reported, [], "首次瞬时失败不应立刻弹出提示");

      // 第二次失败才上报 retrying
      await sync.flush(true);
      assert.equal(callCount, 2);
      assert.deepEqual(reported, [{ kind: "retrying" }]);

      // 服务端恢复后手动重试立即成功并清除提示
      shouldFail = false;
      await sync.flush(true);
      assert.equal(callCount, 3);
      assert.deepEqual(reported, [{ kind: "retrying" }, null]);
    },
  );
});

test("createProgressSync 遇到 403 立即停止同步不再继续发请求", async () => {
  let callCount = 0;
  const reported: Array<SyncIssue | null> = [];

  await withMockEnv(
    (async () => {
      callCount += 1;
      return new Response(JSON.stringify({ code: 1, msg: "禁止访问" }), { status: 403 });
    }) as typeof globalThis.fetch,
    async () => {
      const sync = createProgressSync(7, "1002", "rev-1", (issue) => reported.push(issue));
      sync.save({ sourceId: "src1", episodeIndex: 0, episode: "第1集", currentTime: 30, duration: 1800 });
      await new Promise((r) => setTimeout(r, 10));

      assert.equal(callCount, 1);
      assert.deepEqual(reported, [{ kind: "forbidden" }]);

      sync.save({ sourceId: "src1", episodeIndex: 1, episode: "第2集", currentTime: 60, duration: 1800 });
      await sync.flush(true);
      assert.equal(callCount, 1, "stopped 状态后不应继续请求");
    },
  );
});
