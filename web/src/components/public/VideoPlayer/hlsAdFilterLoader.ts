import Hls, {
  type Loader,
  type LoaderCallbacks,
  type LoaderConfiguration,
  type PlaylistLoaderConstructor,
  type PlaylistLoaderContext,
} from "hls.js";
import {
  isMasterPlaylist,
  isVodMediaPlaylist,
  type AdFilterRemovedInfo,
} from "./m3u8AdFilter";
import { stripM3u8AdsWithTsProbe } from "./m3u8TsProbe";

export function shouldFilterPlaylistContext(ctx?: { type?: string }): boolean {
  return ctx?.type === "manifest" || ctx?.type === "level";
}

export function createFilteredPlaylistLoader(
  onPlaylistLoaded: (text: string, manifestUrl: string, signal: AbortSignal) => Promise<string>,
): PlaylistLoaderConstructor {
  const BaseLoader = Hls.DefaultConfig.loader as unknown as {
    new (config: unknown): Loader<PlaylistLoaderContext>;
  };
  return class extends BaseLoader {
    private probeController: AbortController | null = null;
    private loaderDisposed = false;

    private abortProbe(): void {
      if (this.probeController) {
        this.probeController.abort();
        this.probeController = null;
      }
    }

    override abort(): void {
      this.abortProbe();
      super.abort();
    }

    override destroy(): void {
      this.loaderDisposed = true;
      this.abortProbe();
      super.destroy();
    }

    override load(
      context: PlaylistLoaderContext,
      config: LoaderConfiguration,
      callbacks: LoaderCallbacks<PlaylistLoaderContext>,
    ): void {
      super.load(context, config, {
        ...callbacks,
        onSuccess: (response, stats, ctx, networkDetails) => {
          if (this.loaderDisposed) return;
          if (!shouldFilterPlaylistContext(ctx) || typeof response.data !== "string") {
            callbacks.onSuccess(response, stats, ctx, networkDetails);
            return;
          }
          const rawText = response.data;
          if (isMasterPlaylist(rawText) || !isVodMediaPlaylist(rawText)) {
            callbacks.onSuccess(response, stats, ctx, networkDetails);
            return;
          }
          this.abortProbe();
          const controller = new AbortController();
          this.probeController = controller;
          void onPlaylistLoaded(rawText, response.url || ctx.url, controller.signal)
            .then((nextText) => {
              if (this.loaderDisposed || controller.signal.aborted) return;
              if (this.probeController === controller) this.probeController = null;
              callbacks.onSuccess({ ...response, data: nextText }, stats, ctx, networkDetails);
            })
            .catch(() => {
              if (this.loaderDisposed || controller.signal.aborted) return;
              if (this.probeController === controller) this.probeController = null;
              callbacks.onSuccess(response, stats, ctx, networkDetails);
            });
        },
      });
    }
  };
}

export async function filterVodPlaylistWithProbe(
  text: string,
  manifestUrl: string,
  absolutize: boolean,
  signal: AbortSignal,
  onChecked: (info: AdFilterRemovedInfo) => void,
): Promise<string> {
  if (isMasterPlaylist(text) || !isVodMediaPlaylist(text)) return text;
  const result = await stripM3u8AdsWithTsProbe(text, manifestUrl, { absolutize, signal });
  if (typeof window !== "undefined") {
    console.info("[AdFilter]", {
      url: manifestUrl,
      removedCount: result.removedCount,
      removedDuration: result.removedDuration,
      hasDiscontinuity: text.includes("#EXT-X-DISCONTINUITY"),
      hasKey: /#EXT-X-KEY:(?!.*METHOD=NONE)/i.test(text),
    });
  }
  if (!signal.aborted) {
    onChecked({ removedCount: result.removedCount, removedDuration: result.removedDuration });
  }
  return result.removedCount > 0 ? result.content : text;
}
