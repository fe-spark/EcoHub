import assert from "node:assert/strict";
import { test } from "node:test";
import type {
  HlsConfig,
  LoaderCallbacks,
  LoaderConfiguration,
  LoaderResponse,
  LoaderStats,
  PlaylistLoaderContext,
} from "hls.js";
import { createAdFilterPlaylistLoader } from "./hlsAdFilterLoader";

function createFakeHlsCtor(responseData: string | ArrayBuffer, responseUrl = "https://cdn.example/vod/index.m3u8") {
  class FakeBaseLoader {
    context: PlaylistLoaderContext | null = null;
    stats = {} as LoaderStats;

    load(
      ctx: PlaylistLoaderContext,
      _config: LoaderConfiguration,
      callbacks: LoaderCallbacks<PlaylistLoaderContext>,
    ) {
      this.context = ctx;
      const response: LoaderResponse = {
        url: responseUrl,
        data: responseData,
      };
      callbacks.onSuccess(response, this.stats, ctx, null);
    }

    abort() {}
    destroy() {}
    getCacheAge() {
      return 12;
    }
    getResponseHeader(name: string) {
      return name === "x-test" ? "ok" : null;
    }
  }

  return {
    DefaultConfig: {
      pLoader: undefined,
      loader: FakeBaseLoader,
    },
  } as unknown as Parameters<typeof createAdFilterPlaylistLoader>[0];
}

test("createAdFilterPlaylistLoader 在 level 清单成功时过滤广告并回调统计", () => {
  const m3u8 = [
    "#EXTM3U",
    "#EXT-X-TARGETDURATION:10",
    ...Array.from({ length: 10 }, (_, i) => `#EXTINF:6,\nseg${i}.ts`),
    "#EXT-X-CUE-OUT:5",
    "#EXTINF:5,",
    "ad_1.ts",
    "#EXT-X-CUE-IN",
    "#EXT-X-ENDLIST",
  ].join("\n");

  let notified = 0;
  let receivedData = "";
  const LoaderCtor = createAdFilterPlaylistLoader(createFakeHlsCtor(m3u8), (res) => {
    notified = res.removedCount;
  });
  assert.ok(LoaderCtor);

  const instance = new LoaderCtor({} as HlsConfig);
  const ctx = { type: "level", url: "https://cdn.example/vod/index.m3u8" } as PlaylistLoaderContext;
  instance.load(ctx, {} as LoaderConfiguration, {
    onSuccess: (res) => {
      receivedData = String(res.data);
    },
    onError: () => {},
    onTimeout: () => {},
  });

  assert.equal(notified, 1);
  assert.equal(receivedData.includes("ad_1.ts"), false);
  assert.equal(instance.getCacheAge?.(), 12);
  assert.equal(instance.getResponseHeader?.("x-test"), "ok");
});

test("非主/级别清单与过滤抛错时均透传原始响应", () => {
  const raw = "#EXTM3U\n#EXTINF:6,\nseg0.ts\n#EXT-X-ENDLIST";
  const LoaderCtor = createAdFilterPlaylistLoader(
    createFakeHlsCtor(raw),
    undefined,
    () => {
      throw new Error("unexpected parser crash");
    },
  );
  assert.ok(LoaderCtor);

  const instance = new LoaderCtor({} as HlsConfig);
  let out = "";

  instance.load(
    { type: "level", url: "https://cdn.example/vod/index.m3u8" } as PlaylistLoaderContext,
    {} as LoaderConfiguration,
    {
      onSuccess: (res) => {
        out = String(res.data);
      },
      onError: () => {},
      onTimeout: () => {},
    },
  );
  assert.equal(out, raw);

  instance.load(
    { type: "audioTrack", url: "https://cdn.example/audio/index.m3u8" } as PlaylistLoaderContext,
    {} as LoaderConfiguration,
    {
      onSuccess: (res) => {
        out = String(res.data);
      },
      onError: () => {},
      onTimeout: () => {},
    },
  );
  assert.equal(out, raw);
});

test("createAdFilterPlaylistLoader 支持异步 TS 头部探测剔除碎片化流广告并响应 abort", async () => {
  const lines = ["#EXTM3U", "#EXT-X-VERSION:3", "#EXT-X-TARGETDURATION:8"];
  const ptsMap = new Map<string, { pts: number; codecSig: string }>();
  const specs = [
    { count: 10, prefix: "aaaa", isAd: false },
    { count: 5, prefix: "aaaa", isAd: false },
    { count: 4, prefix: "bbbb", isAd: true },
    { count: 10, prefix: "aaaa", isAd: false },
    { count: 10, prefix: "aaaa", isAd: false },
  ];
  let idx = 1;
  let mainPts = 1;
  let adPts = 0.5;
  for (const blk of specs) {
    lines.push("#EXT-X-DISCONTINUITY");
    for (let i = 0; i < blk.count; i++) {
      const hex = `${blk.prefix}${(idx++).toString(16).padStart(28, "0")}`;
      const uri = `${hex}.ts`;
      lines.push("#EXTINF:4.000,");
      lines.push(uri);
      const fullUrl = `https://cdn.example/hls/${uri}`;
      if (blk.isAd) {
        ptsMap.set(fullUrl, { pts: adPts, codecSig: "h264:ad" });
        adPts += 4;
      } else {
        ptsMap.set(fullUrl, { pts: mainPts, codecSig: "h264:main" });
        mainPts += 4;
      }
    }
  }
  lines.push("#EXT-X-ENDLIST");
  const m3u8 = lines.join("\n");

  let filteredCount = 0;
  const LoaderCtor = createAdFilterPlaylistLoader(
    createFakeHlsCtor(m3u8, "https://cdn.example/hls/mixed.m3u8"),
    (res) => {
      filteredCount = res.removedCount;
    },
    undefined,
    async (url) => ptsMap.get(url) ?? null,
  );
  assert.ok(LoaderCtor);

  const instance = new LoaderCtor({} as HlsConfig);
  const receivedData = await new Promise<string>((resolve) => {
    instance.load(
      { type: "level", url: "https://cdn.example/hls/mixed.m3u8" } as PlaylistLoaderContext,
      {} as LoaderConfiguration,
      {
        onSuccess: (res) => resolve(String(res.data)),
        onError: () => {},
        onTimeout: () => {},
      },
    );
  });

  assert.equal(filteredCount, 4);
  assert.equal(receivedData.includes("bbbb"), false);
  assert.equal(receivedData.includes("aaaa"), true);

  // 验证 abort() 会取消进行中的探测且不再触发 onSuccess
  let abortedCallbackCalled = false;
  const AbortLoaderCtor = createAdFilterPlaylistLoader(
    createFakeHlsCtor(m3u8, "https://cdn.example/hls/mixed.m3u8"),
    undefined,
    undefined,
    async (_url, signal) =>
      new Promise((resolve) => {
        signal.addEventListener("abort", () => resolve(null), { once: true });
      }),
  );
  assert.ok(AbortLoaderCtor);
  const abortInstance = new AbortLoaderCtor({} as HlsConfig);
  abortInstance.load(
    { type: "level", url: "https://cdn.example/hls/mixed.m3u8" } as PlaylistLoaderContext,
    {} as LoaderConfiguration,
    {
      onSuccess: () => {
        abortedCallbackCalled = true;
      },
      onError: () => {},
      onTimeout: () => {},
    },
  );
  abortInstance.abort?.();
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(abortedCallbackCalled, false);
});
