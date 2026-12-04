import assert from "node:assert/strict";
import { test } from "node:test";
import { DanmakuCanvasEngine } from "./danmakuEngine";
import {
  collectWindowDanmakus,
  createActiveDanmaku,
  pickStalledRefillCandidate,
} from "./danmakuQueue";
import { DanmakuSpritePool } from "./danmakuSprite";

function withMockDom<T>(fn: (env: {
  rafQueue: Map<number, FrameRequestCallback>;
  advanceTime: (ms: number) => void;
  cancelCount: () => number;
  clearRectCalls: Array<{ w: number; h: number }>;
  containerReadCount: () => number;
  paintedCount: () => number;
}) => T): T {
  const prevDoc = globalThis.document;
  const prevWin = globalThis.window;
  const prevPerfNow = globalThis.performance.now.bind(globalThis.performance);

  let fakeNow = 1000;
  globalThis.performance.now = () => fakeNow;

  let nextId = 1;
  let cancels = 0;
  let containerReads = 0;
  let paints = 0;
  const rafQueue = new Map<number, FrameRequestCallback>();
  const clearRectCalls: Array<{ w: number; h: number }> = [];

  const makeCtx = (isMain: boolean) => {
    let font = "";
    return {
      get font() {
        return font;
      },
      set font(val: string) {
        font = val;
      },
      textBaseline: "middle",
      lineJoin: "round",
      miterLimit: 2,
      lineWidth: 2,
      strokeStyle: "",
      fillStyle: "",
      globalAlpha: 1,
      setTransform() {},
      clearRect(_x: number, _y: number, w: number, h: number) {
        clearRectCalls.push({ w, h });
      },
      measureText(text: string) {
        return { width: text.length * 16 };
      },
      strokeText() {
        if (!isMain) paints += 1;
      },
      fillText() {},
      fillRect() {},
      strokeRect() {},
      drawImage() {},
    };
  };

  let createdCount = 0;
  const makeCanvas = () => {
    const isMain = createdCount === 0;
    createdCount += 1;
    const ctx = makeCtx(isMain);
    return {
      width: 0,
      height: 0,
      style: { cssText: "", opacity: "1" },
      getContext: () => ctx,
      remove() {},
    };
  };

  const container = {
    style: { contain: "" },
    textContent: "",
    appendChild() {},
    get clientWidth() {
      containerReads += 1;
      return 960;
    },
    get clientHeight() {
      containerReads += 1;
      return 540;
    },
  };

  (globalThis as unknown as { document: unknown }).document = {
    createElement: (tag: string) => (tag === "canvas" ? makeCanvas() : {}),
  };
  (globalThis as unknown as { window: unknown }).window = {
    devicePixelRatio: 1.5,
    requestAnimationFrame: (cb: FrameRequestCallback) => {
      const id = nextId++;
      rafQueue.set(id, cb);
      return id;
    },
    cancelAnimationFrame: (id: number) => {
      if (rafQueue.delete(id)) cancels += 1;
    },
  };

  try {
    return fn({
      rafQueue,
      advanceTime: (ms: number) => {
        fakeNow += ms;
      },
      cancelCount: () => cancels,
      clearRectCalls,
      containerReadCount: () => containerReads,
      paintedCount: () => paints,
    });
  } finally {
    globalThis.performance.now = prevPerfNow;
    (globalThis as unknown as { document: unknown }).document = prevDoc;
    (globalThis as unknown as { window: unknown }).window = prevWin;
    void container;
  }
}

test("DanmakuSpritePool 复用更大离屏画布时清空整张画布避免边缘残影", () => {
  withMockDom(({ clearRectCalls }) => {
    const pool = new DanmakuSpritePool();
    const big = pool.paint({
      text: "一段中等长度弹幕",
      color: "#ffffff",
      fontPx: 25,
      boxW: 120,
      boxH: 28,
      dpr: 1.5,
    });
    pool.release(big.canvas);
    clearRectCalls.length = 0;

    const small = pool.paint({
      text: "短弹幕",
      color: "#ffffff",
      fontPx: 25,
      boxW: 60,
      boxH: 28,
      dpr: 1.5,
    });
    assert.equal(clearRectCalls.length, 1);
    assert.equal(clearRectCalls[0].w, small.canvas.width);
    assert.equal(clearRectCalls[0].h, small.canvas.height);
    assert.ok(small.canvas.width > small.srcW);
  });
});

test("DanmakuCanvasEngine 在关闭弹幕时不调度 rAF，空白时不重复 clearRect 且帧内不轮询 DOM 尺寸", () => {
  withMockDom(({ rafQueue, clearRectCalls, containerReadCount }) => {
    const container = {
      style: { contain: "" },
      textContent: "",
      appendChild() {},
      get clientWidth() {
        return 960;
      },
      get clientHeight() {
        return 540;
      },
    } as unknown as HTMLElement;

    let reads = 0;
    const trackedContainer = {
      ...container,
      get clientWidth() {
        reads += 1;
        return 960;
      },
      get clientHeight() {
        reads += 1;
        return 540;
      },
    } as unknown as HTMLElement;

    const engine = new DanmakuCanvasEngine({
      container: trackedContainer,
      getCurrentTime: () => 1,
      getPlaybackRate: () => 1,
      config: {
        visible: false,
        opacity: 1,
        fontSize: 25,
        speed: 5,
        margin: [10, "50%"],
        modes: [0, 1, 2],
        antiOverlap: false,
        synchronousPlayback: true,
      },
    });

    engine.start();
    assert.equal(rafQueue.size, 0, "关闭弹幕时不应调度 requestAnimationFrame");
    assert.equal(clearRectCalls.length, 0, "初始空白画布不应重复调用 clearRect");

    engine.updateConfig({ visible: true });
    assert.equal(rafQueue.size, 1, "开启弹幕后应恢复 requestAnimationFrame 调度");
    const readsAfterInit = reads;

    // 连续触发 3 帧空帧（无弹幕），不应再触发 container.clientWidth/Height 读取，也不应重复 clearRect
    for (let i = 0; i < 3; i++) {
      const entry = rafQueue.entries().next().value;
      assert.ok(entry);
      rafQueue.delete(entry[0]);
      entry[1](100 + i * 16);
    }
    assert.equal(reads, readsAfterInit, "rAF 循环内不应轮询容器 clientWidth/clientHeight");
    assert.equal(clearRectCalls.length, 0, "空画布帧不应反复执行 clearRect");

    engine.destroy();
    void containerReadCount;
  });
});

test("被屏蔽的弹幕模式不会触发光栅化也不会抢占可见滚动弹幕的景深配额", () => {
  withMockDom(({ rafQueue, paintedCount }) => {
    const container = {
      style: { contain: "" },
      textContent: "",
      appendChild() {},
      get clientWidth() {
        return 960;
      },
      get clientHeight() {
        return 540;
      },
    } as unknown as HTMLElement;

    const engine = new DanmakuCanvasEngine({
      container,
      getCurrentTime: () => 5,
      getPlaybackRate: () => 1,
      config: {
        visible: true,
        opacity: 1,
        fontSize: 25,
        speed: 5,
        margin: [10, "50%"],
        modes: [0], // 仅允许滚动弹幕，屏蔽顶部/底部
        antiOverlap: false,
        synchronousPlayback: true,
      },
    });

    engine.setDanmakus([
      { text: "顶部屏蔽1", time: 5, color: "#fe0302", mode: 1, fontScale: 1.2 },
      { text: "顶部屏蔽2", time: 5, color: "#fe0302", mode: 1, fontScale: 1.2 },
      { text: "底部屏蔽3", time: 5, color: "#fe0302", mode: 2, fontScale: 1.2 },
      { text: "底部屏蔽4", time: 5, color: "#fe0302", mode: 2, fontScale: 1.2 },
      { text: "可见滚动", time: 5, color: "#ffffff", mode: 0, fontScale: 1.2 },
    ]);
    engine.start();

    const first = rafQueue.entries().next().value;
    assert.ok(first);
    rafQueue.delete(first[0]);
    first[1](100);

    // 仅“可见滚动”1 条被光栅化，4 条被屏蔽模式的彩色大字弹幕不光栅化且不抢占配额
    assert.equal(paintedCount(), 1);
    engine.destroy();
  });
});

test("视频暂停/缓冲导致时间轴停滞时，持续补发同时刻附近弹幕而不破坏原始 waitList", () => {
  withMockDom(({ rafQueue, advanceTime, paintedCount }) => {
    const container = {
      style: { contain: "" },
      textContent: "",
      appendChild() {},
      get clientWidth() {
        return 960;
      },
      get clientHeight() {
        return 540;
      },
    } as unknown as HTMLElement;

    let videoTime = 100;
    const engine = new DanmakuCanvasEngine({
      container,
      getCurrentTime: () => videoTime,
      getPlaybackRate: () => 1,
      config: {
        visible: true,
        opacity: 1,
        fontSize: 25,
        speed: 5,
        margin: [10, "50%"],
        modes: [0, 1, 2],
        antiOverlap: false,
        synchronousPlayback: true,
      },
    });

    engine.setDanmakus([
      { text: "停滞前1", time: 98, color: "#ffffff", mode: 0 },
      { text: "停滞前2", time: 99, color: "#ffffff", mode: 0 },
      { text: "同时刻", time: 100, color: "#fe0302", mode: 0 },
      { text: "后续未来", time: 103, color: "#ffffff", mode: 0 },
    ]);
    engine.start();

    // 模拟时间停在 100s 持续 ~1.5 秒（每帧推进 50ms -> 30 帧）
    for (let i = 0; i < 30; i++) {
      advanceTime(50);
      const next = rafQueue.entries().next().value;
      assert.ok(next);
      rafQueue.delete(next[0]);
      next[1](1000 + (i + 1) * 50);
    }

    // 不仅首帧的“同时刻”1 条被绘制，停滞超过 0.6s 后也补发了 98/99 附近的弹幕
    assert.ok(paintedCount() >= 3, `期望停滞后持续补发，实际光栅化次数 ${paintedCount()}`);

    // 恢复播放推进到 103s 时，“后续未来”仍未提前消耗，可正常按时间点出现
    const beforeResume = paintedCount();
    videoTime = 103;
    advanceTime(50);
    const resume = rafQueue.entries().next().value;
    assert.ok(resume);
    rafQueue.delete(resume[0]);
    resume[1](3000);
    assert.equal(paintedCount(), beforeResume + 1);

    engine.destroy();
  });
});

test("高倍速或跳帧导致时间步进超过 0.22s 时，collectWindowDanmakus 顺向衔接不漏弹幕", () => {
  const waitList = [
    createActiveDanmaku({ text: "A", time: 10.0, color: "#ffffff", mode: 0 }, 0)!,
    createActiveDanmaku({ text: "B", time: 10.14, color: "#ffffff", mode: 0 }, 0)!,
    createActiveDanmaku({ text: "C", time: 10.35, color: "#ffffff", mode: 0 }, 0)!,
  ];
  // 模拟上一帧停在 10.00（A 已发射），下一帧在 3x 倍速抖动下直接跳到 10.30
  waitList[0].$state = "emit";
  const picked = collectWindowDanmakus(waitList, [], 10.3, 10.0).map((d) => d.text);
  assert.deepEqual(picked, ["B", "C"]);
});

test("pickStalledRefillCandidate 跳过配额已满的景深层，优先补入仍有空位的图层", () => {
  const mk = (text: string, time: number, fontScale: number) =>
    createActiveDanmaku({ text, time, color: "#ffffff", mode: 0, fontScale }, 0)!;
  const waitList = [
    mk("大字1", 99, 1.2),
    mk("大字2", 99.5, 1.2),
    mk("小字1", 100, 0.88),
  ];
  const emitList = [mk("在屏大字1", 98, 1.2), mk("在屏大字2", 98.5, 1.2)];
  emitList[0].$layer = 3;
  emitList[1].$layer = 3;

  // layer 3 配额已满（2/2），游标从 0 开始也应跳过两条大字直接命中 layer 0 的“小字1”
  const res = pickStalledRefillCandidate({
    waitList,
    emitList,
    currentTime: 100,
    cursor: 0,
    enabledModes: [0],
    layerCounts: [0, 0, 0, 2],
    layerCaps: [10, 8, 4, 2],
  });
  assert.ok(res);
  assert.equal(res.item.text, "小字1");
});
