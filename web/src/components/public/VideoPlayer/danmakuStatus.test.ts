import assert from "node:assert/strict";
import { test } from "node:test";
import {
  compactDanmakuReason,
  danmakuLoadedStatus,
  danmakuRequestFailedStatus,
  matchesDanmakuAnime,
} from "./danmakuStatus";
import { danmakuFontScale, danmakuScrollDuration, isScrollOnlyWidth } from "./danmakuLayout";
import { computeDanmakuTop } from "./danmakuPlacement";
import { createActiveDanmaku, rebalanceActiveDanmakus } from "./danmakuQueue";
import {
  compareDanmakuDrawOrder,
  compareDanmakuEmitPriority,
  computeLayerCaps,
  computeMaxVisibleDanmakus,
  danmakuDepthAlpha,
  danmakuDepthLayer,
  isColoredDanmaku,
  parallaxSpeedFactor,
} from "./danmakuParallax";

test("compactDanmakuReason 能够归一化常见中英文超时与连接错误", () => {
  assert.equal(compactDanmakuReason("全网弹幕请求超时"), "请求超时");
  assert.equal(compactDanmakuReason("timeout of 80000ms exceeded"), "请求超时");
  assert.equal(compactDanmakuReason("Network Error"), "连接失败");
  assert.equal(compactDanmakuReason(""), "未知原因");
});

test("danmakuLoadedStatus 与 danmakuRequestFailedStatus 能输出准确文案与状态色", () => {
  const failed = danmakuRequestFailedStatus("timeout of 80000ms exceeded");
  assert.equal(failed.tone, "error");
  assert.equal(failed.placeholder, "加载失败：请求超时");

  const ok = danmakuLoadedStatus(120, {
    local: 20,
    network: 100,
    networkStatus: "ok",
    matchedAnime: "测试番剧",
  });
  assert.equal(ok.tone, "ok");
  assert.equal(ok.placeholder, "共 120 条弹幕，说点什么吧");

  const multi = danmakuLoadedStatus(0, {
    local: 0,
    network: 0,
    networkStatus: "empty",
    networkReason: "存在多个同名候选",
    candidates: [
      { animeId: 1, animeTitle: "A", episodeCount: 12 },
      { animeId: 2, animeTitle: "B", episodeCount: 12 },
    ],
  });
  assert.equal(multi.tone, "warn");
  assert.equal(multi.placeholder, "存在多个同名候选");

  const localOnly = danmakuLoadedStatus(12, null);
  assert.equal(localOnly.tone, "none");
  assert.equal(localOnly.placeholder, "共 12 条弹幕，说点什么吧");
});

test("matchesDanmakuAnime 优先按 animeId 匹配并以片名兜底", () => {
  const candidate = { animeId: 360, animeTitle: "大夏守墓人(2026)【动漫】from 360", episodeCount: 22 };
  assert.equal(matchesDanmakuAnime(candidate, { animeId: 360, animeTitle: "不同标题" }), true);
  assert.equal(matchesDanmakuAnime(candidate, { animeId: 100, animeTitle: candidate.animeTitle }), false);
  assert.equal(matchesDanmakuAnime(candidate, { animeTitle: candidate.animeTitle }), true);
  assert.equal(matchesDanmakuAnime(candidate, null), false);
});

test("danmakuScrollDuration 在大屏下适度拉长横穿时长并响应倍速与窄屏判断", () => {
  assert.equal(isScrollOnlyWidth(600), true);
  assert.equal(isScrollOnlyWidth(768), false);

  const base960 = danmakuScrollDuration(5, 960, 1, true);
  const wide1920 = danmakuScrollDuration(5, 1920, 1, true);
  const doubleRate = danmakuScrollDuration(5, 960, 2, true);
  assert.equal(base960, 5);
  assert.ok(wide1920 > 6 && wide1920 < 7.5);
  assert.equal(doubleRate, 2.5);
});

test("computeDanmakuTop 能按车道空隙排布滚动弹幕并在防重叠满屏时返回 undefined", () => {
  const firstTop = computeDanmakuTop({
    mode: 0,
    height: 28,
    speed: 200,
    visibles: [],
    clientWidth: 1000,
    clientHeight: 500,
    marginTop: 10,
    marginBottom: 250,
    antiOverlap: true,
  });
  assert.equal(firstTop, 10);

  // 第一条仍在屏幕右侧占位，第二条应避开到下一行 (10 + 28 = 38)
  const secondTop = computeDanmakuTop({
    mode: 0,
    height: 28,
    speed: 200,
    visibles: [
      {
        mode: 0,
        top: 10,
        left: 850,
        right: -50,
        width: 200,
        height: 28,
        speed: 200,
        distance: 1050,
        time: 5,
      },
    ],
    clientWidth: 1000,
    clientHeight: 500,
    marginTop: 10,
    marginBottom: 250,
    antiOverlap: true,
  });
  assert.equal(secondTop, 38);

  // 可用高度不足一行时返回 undefined
  const blocked = computeDanmakuTop({
    mode: 0,
    height: 28,
    speed: 200,
    visibles: [
      {
        mode: 0,
        top: 10,
        left: 850,
        right: -50,
        width: 200,
        height: 28,
        speed: 200,
        distance: 1050,
        time: 5,
      },
    ],
    clientWidth: 1000,
    clientHeight: 100,
    marginTop: 10,
    marginBottom: 60,
    antiOverlap: true,
  });
  assert.equal(blocked, undefined);

  // 非防重叠模式下，第一行右侧一旦留出足够空隙，下一条应直接复用第一行而非继续往下排斜线
  const reusedFirstLane = computeDanmakuTop({
    mode: 0,
    height: 28,
    speed: 200,
    visibles: [
      {
        mode: 0,
        top: 10,
        left: 600,
        right: 250,
        width: 150,
        height: 28,
        speed: 200,
        distance: 750,
        time: 3.75,
      },
    ],
    clientWidth: 1000,
    clientHeight: 500,
    marginTop: 10,
    marginBottom: 250,
    antiOverlap: false,
  });
  assert.equal(reusedFirstLane, 10);
});

test("compareDanmakuDrawOrder 满足带边框置顶、彩色高于白色、同层字号越大越靠顶层", () => {
  assert.equal(isColoredDanmaku("#ffffff"), false);
  assert.equal(isColoredDanmaku("#FFF"), false);
  assert.equal(isColoredDanmaku("rgb(255, 255, 255)"), false);
  assert.equal(isColoredDanmaku("#FE0302"), true);

  const items = [
    { id: "white-big", border: false, color: "#ffffff", $fontPx: 40 },
    { id: "self-small", border: true, color: "#ffffff", $fontPx: 20 },
    { id: "color-small", border: false, color: "#fe0302", $fontPx: 19 },
    { id: "white-small", border: false, color: "#FFF", $fontPx: 19 },
    { id: "color-big", border: false, color: "#00cd00", $fontPx: 32 },
  ];
  const sortedIds = [...items].sort(compareDanmakuDrawOrder).map((item) => item.id);
  assert.deepEqual(sortedIds, [
    "white-small",
    "white-big",
    "color-small",
    "color-big",
    "self-small",
  ]);
});

test("danmakuFontScale 输出的字号跨度具备轻度层次、跨度可控且同句稳定", () => {
  const samples = new Set<number>();
  for (let i = 0; i < 64; i++) {
    samples.add(danmakuFontScale(`测试弹幕-${i}`));
  }
  const min = Math.min(...samples);
  const max = Math.max(...samples);
  assert.ok(min >= 0.88 && max <= 1.2, `期望字号倍率在温和可读区间 0.88..1.2，实际 ${min}..${max}`);
  assert.ok(
    max / min >= 1.3 && max / min <= 1.45,
    `期望最大最小字号倍率比控制在 1.3..1.45 倍之间，实际 ${min}..${max}`,
  );
  assert.equal(danmakuFontScale("固定一句"), danmakuFontScale("固定一句"));
});

test("视差参数满足近快远慢、近实远虚与高密优先级控制", () => {
  assert.ok(parallaxSpeedFactor(1.2) > parallaxSpeedFactor(1.1));
  assert.ok(parallaxSpeedFactor(1.1) > parallaxSpeedFactor(1));
  assert.ok(parallaxSpeedFactor(1) > parallaxSpeedFactor(0.88));

  const farWhite = danmakuDepthAlpha({ color: "#ffffff", fontScale: 0.88 });
  const nearWhite = danmakuDepthAlpha({ color: "#ffffff", fontScale: 1.2 });
  const farColor = danmakuDepthAlpha({ color: "#fe0302", fontScale: 0.88 });
  const selfSent = danmakuDepthAlpha({ border: true, color: "#ffffff", fontScale: 0.88 });
  assert.ok(farWhite < nearWhite);
  assert.ok(farWhite < farColor);
  assert.equal(selfSent, 1);

  assert.equal(danmakuDepthLayer(0.88), 0);
  assert.equal(danmakuDepthLayer(1), 1);
  assert.equal(danmakuDepthLayer(1.1), 2);
  assert.equal(danmakuDepthLayer(1.2), 3);

  const candidates = [
    { color: "#ffffff", fontScale: 0.88 },
    { color: "#fe0302", fontScale: 1 },
    { border: true, color: "#ffffff", fontScale: 1 },
    { color: "#ffffff", fontScale: 1.2 },
  ];
  candidates.sort(compareDanmakuEmitPriority);
  assert.equal(candidates[0].border, true);
  assert.equal(candidates[1].color, "#fe0302");
  assert.equal(candidates[2].fontScale, 1.2);

  const totalCap = computeMaxVisibleDanmakus(960, 240);
  assert.equal(totalCap, 33);
  const [c0, c1, c2, c3] = computeLayerCaps(totalCap);
  assert.equal(c0 + c1 + c2 + c3, totalCap);
  assert.ok(c0 >= c1 && c1 > c2 && c2 >= c3, "远景小字配额应高于前景大字，避免大字霸屏");
});

test("computeDanmakuTop 支持同层避让跨层交错，并在满屏兜底时按行均匀分散", () => {
  // 远景层(layer=0)占满第一行时，前景层(layer=3)可跨层交错，同层(layer=0)则退到下一行
  const visibles = [
    {
      mode: 0 as const,
      layer: 0,
      top: 10,
      left: 850,
      right: -50,
      width: 200,
      height: 22,
      speed: 200,
      distance: 1050,
      time: 5,
    },
  ];
  const crossLayerTop = computeDanmakuTop({
    mode: 0,
    layer: 3,
    layerOffset: 14,
    rowGap: 6,
    height: 45,
    speed: 300,
    visibles,
    clientWidth: 1000,
    clientHeight: 500,
    marginTop: 10,
    marginBottom: 250,
    antiOverlap: true,
  });
  assert.equal(crossLayerTop, 24);

  const sameLayerTop = computeDanmakuTop({
    mode: 0,
    layer: 0,
    rowGap: 4,
    height: 22,
    speed: 200,
    visibles,
    clientWidth: 1000,
    clientHeight: 500,
    marginTop: 10,
    marginBottom: 250,
    antiOverlap: true,
  });
  assert.equal(sameLayerTop, 36);

  // 非防重叠满屏兜底时：第1行虽然右侧空隙略大但已有2条，应优先分配给只有1条的第2行
  const overflowVisibles = [
    { mode: 0 as const, layer: 1, top: 10, left: 820, right: -20, width: 100, height: 28, speed: 200, distance: 920, time: 4.6 },
    { mode: 0 as const, layer: 1, top: 10, left: 860, right: -40, width: 140, height: 28, speed: 200, distance: 1000, time: 5 },
    { mode: 0 as const, layer: 1, top: 44, left: 860, right: -160, width: 260, height: 28, speed: 200, distance: 1120, time: 5.6 },
  ];
  const fallbackTop = computeDanmakuTop({
    mode: 0,
    layer: 1,
    rowGap: 6,
    height: 28,
    speed: 200,
    visibles: overflowVisibles,
    clientWidth: 900,
    clientHeight: 120,
    marginTop: 10,
    marginBottom: 50,
    antiOverlap: false,
  });
  assert.equal(fallbackTop, 44);
});

test("rebalanceActiveDanmakus 在切换显示区时立即收缩或铺满在屏弹幕", () => {
  const mk = (id: number, top: number, layer: number, restTime = 3) => {
    const d = createActiveDanmaku({ text: `弹幕${id}`, time: 1, color: "#ffffff", mode: 0 }, 1)!;
    d.$width = 120;
    d.$height = 24;
    d.$top = top;
    d.$layer = layer;
    d.$restTime = restTime;
    d.$span = 5;
    d.$fromLeft = 960;
    d.$toLeft = -120;
    return d;
  };
  const list = [mk(1, 300, 0), mk(2, 360, 1), mk(3, 420, 0), mk(4, 460, 2)];

  // 满屏缩到 1/4（ch=500 -> maxTop=125）：所有保留弹幕必须立即落入 1/4 区域内
  const quarterDropped: string[] = [];
  const quarterKept = rebalanceActiveDanmakus({
    list,
    cw: 960,
    ch: 500,
    baseFontSize: 25,
    margin: [10, "75%"],
    antiOverlap: false,
    onDrop: (d) => quarterDropped.push(d.text),
  });
  assert.ok(quarterKept.length > 0);
  assert.ok(quarterKept.every((d) => d.$top + d.$height <= 125.5));

  // 1/4 扩回满屏（ch=500 -> maxTop=490）：当右缘刚入场的弹幕超过 4 行时，应立即向下展开超过 125
  const fullKept = rebalanceActiveDanmakus({
    list: [
      mk(1, 10, 0, 4.9),
      mk(2, 38, 0, 4.9),
      mk(3, 66, 0, 4.9),
      mk(4, 94, 0, 4.9),
      mk(5, 10, 0, 4.9),
      mk(6, 38, 0, 4.9),
    ],
    cw: 960,
    ch: 500,
    baseFontSize: 25,
    margin: [10, 10],
    antiOverlap: false,
    onDrop: () => {},
  });
  assert.ok(Math.max(...fullKept.map((d) => d.$top)) > 125);
  assert.equal(quarterDropped.length + quarterKept.length, list.length);
});
