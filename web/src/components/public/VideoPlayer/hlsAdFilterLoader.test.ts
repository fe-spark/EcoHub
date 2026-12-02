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
