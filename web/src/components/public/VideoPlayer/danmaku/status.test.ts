import assert from "node:assert/strict";
import { test } from "node:test";
import {
  compactDanmakuReason,
  danmakuLoadedStatus,
  danmakuRequestFailedStatus,
  filterDanmakuCandidatesByEpisodes,
  matchesDanmakuAnime,
} from "./status";
import { DANMAKU_LAYERS, danmakuScrollDuration, isScrollOnlyWidth } from "./layout";
import { computeDanmakuTop, resolveCascadingLayerPlacement, type VisibleDanmuMetric } from "./placement";
import {
  compareDanmakuDrawOrder,
  compareDanmakuEmitPriority,
  computeMaxVisibleDanmakus,
  createActiveDanmaku,
  danmakuLayerAlpha,
  isColoredDanmaku,
  rebalanceActiveDanmakus,
} from "./queue";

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

test("filterDanmakuCandidatesByEpisodes 按总集数过滤剧场版/速览版等不匹配候选", () => {
  const raw = [
    { animeId: 1, animeTitle: "仙逆(2023)", episodeCount: 129 },
    { animeId: 2, animeTitle: "仙逆 第一季(2023)", episodeCount: 172 },
    { animeId: 3, animeTitle: "仙逆剧场版", episodeCount: 1 },
    { animeId: 4, animeTitle: "仙逆合集篇", episodeCount: 12 },
    { animeId: 5, animeTitle: "仙逆速览版", episodeCount: 6 },
  ];
  assert.deepEqual(
    filterDanmakuCandidatesByEpisodes(raw, 172, { animeId: 2 }).map((c) => c.animeId),
    [1, 2],
  );
  assert.deepEqual(
    filterDanmakuCandidatesByEpisodes(raw, 1, null).map((c) => c.animeId),
    [3],
  );
  assert.deepEqual(
    filterDanmakuCandidatesByEpisodes([raw[3]], 172, null).map((c) => c.animeId),
    [4],
  );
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

test("绘制序由里向外且本人置顶，景深层满足字号放大、速度递增、透明度由柔到实", () => {
  assert.equal(isColoredDanmaku("#ffffff"), false);
  assert.equal(isColoredDanmaku("#FFF"), false);
  assert.equal(isColoredDanmaku("rgb(255, 255, 255)"), false);
  assert.equal(isColoredDanmaku("#FE0302"), true);

  for (let i = 1; i < DANMAKU_LAYERS.length; i++) {
    assert.ok(DANMAKU_LAYERS[i].fontScale > DANMAKU_LAYERS[i - 1].fontScale, "外层字号应大于里层");
    assert.ok(DANMAKU_LAYERS[i].speedFactor > DANMAKU_LAYERS[i - 1].speedFactor, "外层滚动速度应快于里层");
    assert.ok(DANMAKU_LAYERS[i].alpha > DANMAKU_LAYERS[i - 1].alpha, "外层透明度应高于里层");
  }
  assert.ok(danmakuLayerAlpha(0, { color: "#ffffff" }) < danmakuLayerAlpha(3, { color: "#ffffff" }));
  assert.equal(danmakuLayerAlpha(0, { border: true, color: "#ffffff" }), 1);

  const items = [
    { id: "self-inner", border: true, color: "#ffffff", $layer: 0 },
    { id: "outer-white", border: false, color: "#ffffff", $layer: 2 },
    { id: "inner-color", border: false, color: "#fe0302", $layer: 0 },
    { id: "inner-white", border: false, color: "#FFF", $layer: 0 },
    { id: "mid-white", border: false, color: "#ffffff", $layer: 1 },
  ];
  assert.deepEqual(
    [...items].sort(compareDanmakuDrawOrder).map((i) => i.id),
    ["inner-white", "inner-color", "mid-white", "outer-white", "self-inner"],
  );
  assert.deepEqual(
    [...items].sort(compareDanmakuEmitPriority).map((i) => i.id),
    ["self-inner", "inner-color", "outer-white", "inner-white", "mid-white"],
  );
  assert.equal(computeMaxVisibleDanmakus(960, 240), 64);
});

test("resolveCascadingLayerPlacement 最里层铺满后逐层向外溢出，字体放大且速度逐层加快", () => {
  const measureText = (text: string, fontPx: number) => ({
    width: text.length * fontPx,
    height: Math.ceil(fontPx * 1.125),
  });
  const visibles: VisibleDanmuMetric[] = [];
  const emitted: Array<{ layer: number; fontPx: number; speed: number }> = [];

  // 可用高度仅够每层排约 1~2 行（ch=90, marginTop=10, marginBottom=10 -> 70px），连续发射多条必触发逐层溢出
  for (let i = 0; i < 8; i++) {
    const res = resolveCascadingLayerPlacement({
      renderMode: 0,
      text: `弹幕${i}`,
      baseFontSize: 25,
      baseVelocity: 200,
      fixedDuration: 5,
      visibles,
      cw: 960,
      ch: 90,
      marginTop: 10,
      marginBottom: 10,
      antiOverlap: true,
      measureText,
    });
    assert.ok(res);
    if (res.top === undefined) continue;
    const distance = 960 + res.box.width;
    const speed = distance / res.restTime;
    emitted.push({ layer: res.layer, fontPx: res.fontPx, speed });
    visibles.push({
      mode: 0,
      layer: res.layer,
      top: res.top,
      left: 960,
      right: -res.box.width,
      width: res.box.width,
      height: res.box.height,
      speed,
      distance,
      time: res.restTime,
    });
  }

  const layers = emitted.map((e) => e.layer);
  assert.equal(layers[0], 0, "首条弹幕必须落在最里层 0");
  assert.ok(layers.includes(1), "最里层铺满后应溢出到第 2 层");
  assert.ok(layers.includes(2), "第 2 层铺满后应继续溢出到第 3 层");
  assert.ok(layers.includes(3), "第 3 层铺满后应继续溢出到最外层");

  const firstByLayer = (l: number) => emitted.find((e) => e.layer === l)!;
  assert.ok(firstByLayer(1).fontPx > firstByLayer(0).fontPx);
  assert.ok(firstByLayer(2).fontPx > firstByLayer(1).fontPx);
  assert.ok(firstByLayer(3).fontPx > firstByLayer(2).fontPx);
  assert.ok(firstByLayer(1).speed > firstByLayer(0).speed);
  assert.ok(firstByLayer(2).speed > firstByLayer(1).speed);
  assert.ok(firstByLayer(3).speed > firstByLayer(2).speed);

  // 同层不同行的速度应错落变化，避免相邻行齐步僵硬
  const sameLayerRows: Array<{ top: number; speed: number }> = [];
  const rowVisibles: VisibleDanmuMetric[] = [];
  for (let i = 0; i < 4; i++) {
    const res = resolveCascadingLayerPlacement({
      renderMode: 0,
      text: "等长弹幕",
      baseFontSize: 25,
      baseVelocity: 200,
      fixedDuration: 5,
      visibles: rowVisibles,
      cw: 960,
      ch: 300,
      marginTop: 10,
      marginBottom: 10,
      antiOverlap: true,
      measureText,
    });
    assert.ok(res && res.top !== undefined && res.layer === 0);
    const distance = 960 + res.box.width;
    const speed = distance / res.restTime;
    sameLayerRows.push({ top: res.top, speed });
    rowVisibles.push({
      mode: 0,
      layer: 0,
      top: res.top,
      left: 960,
      right: -res.box.width,
      width: res.box.width,
      height: res.box.height,
      speed,
      distance,
      time: res.restTime,
    });
  }
  for (let i = 1; i < sameLayerRows.length; i++) {
    assert.notEqual(
      Math.round(sameLayerRows[i].speed),
      Math.round(sameLayerRows[i - 1].speed),
      "同层相邻两行速度不应相同",
    );
  }
});

test("computeDanmakuTop 非防重叠满屏兜底时按行均匀分散", () => {
  const overflowVisibles = [
    { mode: 0 as const, top: 10, left: 820, right: -20, width: 100, height: 28, speed: 200, distance: 920, time: 4.6 },
    { mode: 0 as const, top: 10, left: 860, right: -40, width: 140, height: 28, speed: 200, distance: 1000, time: 5 },
    { mode: 0 as const, top: 44, left: 860, right: -160, width: 260, height: 28, speed: 200, distance: 1120, time: 5.6 },
  ];
  const fallbackTop = computeDanmakuTop({
    mode: 0,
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
  const mk = (id: number, top: number, restTime = 3) => {
    const d = createActiveDanmaku({ text: `弹幕${id}`, time: 1, color: "#ffffff", mode: 0 }, 1)!;
    d.$width = 120;
    d.$height = 24;
    d.$top = top;
    d.$restTime = restTime;
    d.$span = 5;
    d.$fromLeft = 960;
    d.$toLeft = -120;
    return d;
  };
  const list = [mk(1, 300), mk(2, 360), mk(3, 420), mk(4, 460)];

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

  const fullKept = rebalanceActiveDanmakus({
    list: [
      mk(1, 10, 4.9),
      mk(2, 38, 4.9),
      mk(3, 66, 4.9),
      mk(4, 94, 4.9),
      mk(5, 10, 4.9),
      mk(6, 38, 4.9),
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
