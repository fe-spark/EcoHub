import type Hls from "hls.js";
import type {
  HlsConfig,
  Loader,
  LoaderCallbacks,
  LoaderConfiguration,
  LoaderResponse,
  LoaderStats,
  PlaylistLoaderConstructor,
  PlaylistLoaderContext,
} from "hls.js";
import { stripM3u8Ads, type StripM3u8AdsResult } from "./algorithms/m3u8Filter";
import {
  shouldProbeM3u8WithTs,
  stripM3u8AdsWithTsProbe,
  type TsSegmentProbeFn,
} from "./algorithms/m3u8TsProbe";

export type AdFilteredCallback = (result: StripM3u8AdsResult) => void;

type PlaylistLoaderLike = Pick<
  typeof Hls,
  "DefaultConfig"
>;

function applyFilteredResult(
  response: LoaderResponse,
  filtered: StripM3u8AdsResult,
  baseUrl: string | undefined,
  onFiltered?: AdFilteredCallback,
): LoaderResponse {
  if (filtered.removedCount > 0) {
    if (typeof window !== "undefined") {
      console.info("[AdFilter] 已过滤 M3U8 广告切片", {
        url: baseUrl,
        removedCount: filtered.removedCount,
        removedDuration: Number(filtered.removedDuration.toFixed(1)),
      });
    }
    onFiltered?.(filtered);
    return {
      ...response,
      data: filtered.content,
    };
  }

  if (
    typeof window !== "undefined" &&
    typeof response.data === "string" &&
    !/#EXT-X-STREAM-INF\b/i.test(response.data)
  ) {
    console.debug("[AdFilter] 清单未命中过滤规则", {
      url: baseUrl,
      hasDiscontinuity: response.data.includes("#EXT-X-DISCONTINUITY"),
      hasCueOut: /#EXT-X-CUE-OUT/i.test(response.data),
    });
  }
  return response;
}

/**
 * 包装 Hls.js 默认播放列表加载器，在清单解析前拦截并剔除 M3U8 广告切片。
 * 解析失败或未命中过滤条件时自动透传原始清单，确保不阻塞正常播放。
 */
export function createAdFilterPlaylistLoader(
  HlsCtor: PlaylistLoaderLike,
  onFiltered?: AdFilteredCallback,
  stripFn?: typeof stripM3u8Ads,
  probeSegment?: TsSegmentProbeFn,
): PlaylistLoaderConstructor | undefined {
  const BaseLoader = HlsCtor?.DefaultConfig?.pLoader || HlsCtor?.DefaultConfig?.loader;
  if (typeof BaseLoader !== "function") {
    return undefined;
  }

  const effectiveStripFn = stripFn ?? stripM3u8Ads;
  const enableTsProbe = !stripFn;

  class AdFilterPlaylistLoader implements Loader<PlaylistLoaderContext> {
    private inner: Loader<PlaylistLoaderContext>;
    private probeController: AbortController | null = null;
    private disposed = false;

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

    private abortPendingProbe(): void {
      if (this.probeController) {
        this.probeController.abort();
        this.probeController = null;
      }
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
          if (this.disposed) return;

          if (!response || typeof response.data !== "string") {
            callbacks.onSuccess(response, stats, ctx, networkDetails);
            return;
          }

          const rawText = response.data;
          const baseUrl =
            (typeof response.url === "string" && response.url) ||
            (typeof ctx?.url === "string" && ctx.url) ||
            undefined;

          let syncResult: StripM3u8AdsResult;
          try {
            syncResult = effectiveStripFn(rawText, baseUrl);
          } catch {
            // 过滤异常时自动回退原始播放列表
            callbacks.onSuccess(response, stats, ctx, networkDetails);
            return;
          }

          const needsTsProbe =
            enableTsProbe &&
            shouldProbeM3u8WithTs(syncResult.content, baseUrl, Boolean(probeSegment));

          if (!needsTsProbe) {
            const nextResponse = applyFilteredResult(response, syncResult, baseUrl, onFiltered);
            callbacks.onSuccess(nextResponse, stats, ctx, networkDetails);
            return;
          }

          this.abortPendingProbe();
          const controller = new AbortController();
          this.probeController = controller;

          void stripM3u8AdsWithTsProbe(rawText, baseUrl, {
            signal: controller.signal,
            probeSegment,
          })
            .then((asyncResult) => {
              if (this.disposed || controller.signal.aborted) return;
              if (this.probeController === controller) {
                this.probeController = null;
              }
              const nextResponse = applyFilteredResult(response, asyncResult, baseUrl, onFiltered);
              callbacks.onSuccess(nextResponse, stats, ctx, networkDetails);
            })
            .catch(() => {
              if (this.disposed || controller.signal.aborted) return;
              if (this.probeController === controller) {
                this.probeController = null;
              }
              const nextResponse = applyFilteredResult(response, syncResult, baseUrl, onFiltered);
              callbacks.onSuccess(nextResponse, stats, ctx, networkDetails);
            });
        },
      };

      this.inner.load(context, config, wrappedCallbacks);
    }

    abort(): void {
      this.abortPendingProbe();
      this.inner.abort?.();
    }

    destroy(): void {
      this.disposed = true;
      this.abortPendingProbe();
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
