import type Hls from "hls.js";
import type {
  HlsConfig,
  Loader,
  LoaderCallbacks,
  LoaderConfiguration,
  LoaderStats,
  PlaylistLoaderConstructor,
  PlaylistLoaderContext,
} from "hls.js";
import { stripM3u8Ads, type StripM3u8AdsResult } from "@/lib/m3u8Filter";

export type AdFilteredCallback = (result: StripM3u8AdsResult) => void;

type PlaylistLoaderLike = Pick<
  typeof Hls,
  "DefaultConfig"
>;

/**
 * 包装 Hls.js 默认播放列表加载器，在清单解析前拦截并剔除 M3U8 广告切片。
 * 解析失败或未命中过滤条件时自动透传原始清单，确保不阻塞正常播放。
 */
export function createAdFilterPlaylistLoader(
  HlsCtor: PlaylistLoaderLike,
  onFiltered?: AdFilteredCallback,
  stripFn: typeof stripM3u8Ads = stripM3u8Ads,
): PlaylistLoaderConstructor | undefined {
  const BaseLoader = HlsCtor?.DefaultConfig?.pLoader || HlsCtor?.DefaultConfig?.loader;
  if (typeof BaseLoader !== "function") {
    return undefined;
  }

  class AdFilterPlaylistLoader implements Loader<PlaylistLoaderContext> {
    private inner: Loader<PlaylistLoaderContext>;

    constructor(config: HlsConfig) {
      this.inner = new BaseLoader(config) as unknown as Loader<PlaylistLoaderContext>;
    }

    get context(): PlaylistLoaderContext | null {
      return this.inner.context;
    }

    set context(val: PlaylistLoaderContext | null) {
      this.inner.context = val;
    }

    get stats(): LoaderStats {
      return this.inner.stats;
    }

    set stats(val: LoaderStats) {
      this.inner.stats = val;
    }

    load(
      context: PlaylistLoaderContext,
      config: LoaderConfiguration,
      callbacks: LoaderCallbacks<PlaylistLoaderContext>,
    ): void {
      const isPlaylist =
        context?.type === "manifest" || context?.type === "level";

      if (!isPlaylist || typeof callbacks?.onSuccess !== "function") {
        this.inner.load(context, config, callbacks);
        return;
      }

      const wrappedCallbacks: LoaderCallbacks<PlaylistLoaderContext> = {
        ...callbacks,
        onSuccess: (response, stats, ctx, networkDetails) => {
          let nextResponse = response;
          if (nextResponse && typeof nextResponse.data === "string") {
            const baseUrl =
              (typeof nextResponse.url === "string" && nextResponse.url) ||
              (typeof ctx?.url === "string" && ctx.url) ||
              undefined;
            try {
              const filtered = stripFn(nextResponse.data, baseUrl);
              if (filtered.removedCount > 0) {
                nextResponse = {
                  ...nextResponse,
                  data: filtered.content,
                };
                if (typeof window !== "undefined") {
                  console.info("[AdFilter] 已过滤 M3U8 广告切片", {
                    url: baseUrl,
                    removedCount: filtered.removedCount,
                    removedDuration: Number(filtered.removedDuration.toFixed(1)),
                  });
                }
                onFiltered?.(filtered);
              } else if (
                typeof window !== "undefined" &&
                !/#EXT-X-STREAM-INF\b/i.test(nextResponse.data)
              ) {
                console.debug("[AdFilter] 清单未命中过滤规则", {
                  url: baseUrl,
                  hasDiscontinuity: nextResponse.data.includes("#EXT-X-DISCONTINUITY"),
                  hasCueOut: /#EXT-X-CUE-OUT/i.test(nextResponse.data),
                });
              }
            } catch {
              // 过滤异常时自动回退原始播放列表
            }
          }
          callbacks.onSuccess(nextResponse, stats, ctx, networkDetails);
        },
      };

      this.inner.load(context, config, wrappedCallbacks);
    }

    abort(): void {
      this.inner.abort?.();
    }

    destroy(): void {
      this.inner.destroy?.();
    }

    getCacheAge(): number | null {
      return this.inner.getCacheAge?.() ?? null;
    }

    getResponseHeader(name: string): string | null {
      return this.inner.getResponseHeader?.(name) ?? null;
    }
  }

  return AdFilterPlaylistLoader as unknown as PlaylistLoaderConstructor;
}
