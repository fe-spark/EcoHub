import Hls, { type ErrorData } from "hls.js";
import type { StripM3u8AdsResult } from "@/lib/m3u8Filter";
import { createAdFilterPlaylistLoader } from "./hlsAdFilterLoader";

export interface AttachHlsStreamOptions {
  video: HTMLMediaElement;
  url: string;
  initialTime: number;
  adFilterEnabled: boolean;
  onHlsInstance: (hls: Hls | null) => void;
  onAdFiltered?: (result: StripM3u8AdsResult) => void;
  onAdFilterFallback?: () => void;
  onFatalError: (data: ErrorData) => void;
}

/**
 * 初始化并挂载 Hls.js 播放实例，支持 M3U8 广告过滤及致命异常时自动回退原流重试。
 * 返回清理函数用于卸载当前及回退重建的 Hls 实例。
 */
export function attachHlsStream({
  video,
  url,
  initialTime,
  adFilterEnabled,
  onHlsInstance,
  onAdFiltered,
  onAdFilterFallback,
  onFatalError,
}: AttachHlsStreamOptions): () => void {
  let destroyed = false;
  let adFilterFallbackTried = false;
  let currentHls: Hls | null = null;

  const destroyCurrent = () => {
    if (currentHls) {
      currentHls.destroy();
      currentHls = null;
      onHlsInstance(null);
    }
  };

  const mount = (enableAdFilter: boolean, seekTime: number, isFallback: boolean) => {
    if (destroyed) return;
    destroyCurrent();

    let filteredInSession = false;
    let mediaRecoverTried = false;
    let networkRecoverTried = false;

    const pLoader = enableAdFilter
      ? createAdFilterPlaylistLoader(Hls, (result) => {
          filteredInSession = true;
          onAdFiltered?.(result);
        })
      : undefined;

    const hls = new Hls({
      enableWorker: true,
      maxBufferSize: 60 * 1024 * 1024,
      maxBufferLength: 30,
      maxMaxBufferLength: 60,
      backBufferLength: 30,
      maxBufferHole: 0.5,
      highBufferWatchdogPeriod: 2,
      nudgeOffset: 0.1,
      nudgeMaxRetry: 5,
      fragLoadingMaxRetry: 5,
      levelLoadingMaxRetry: 5,
      manifestLoadingMaxRetry: 3,
      startLevel: -1,
      abrEwmaDefaultEstimate: 5000000,
      testBandwidth: true,
      ...(pLoader ? { pLoader } : {}),
    });

    currentHls = hls;
    onHlsInstance(hls);
    hls.loadSource(url);
    hls.attachMedia(video);

    hls.on(Hls.Events.MANIFEST_PARSED, () => {
      if (destroyed) return;
      if (seekTime > 0) {
        video.currentTime = seekTime;
      }
      if (isFallback) {
        void video.play().catch(() => {});
      }
    });

    const tryFallbackToUnfiltered = (): boolean => {
      if (!enableAdFilter || !filteredInSession || adFilterFallbackTried) {
        return false;
      }
      adFilterFallbackTried = true;
      const resumeAt = video.currentTime > 0 ? video.currentTime : seekTime;
      onAdFilterFallback?.();
      mount(false, resumeAt, true);
      return true;
    };

    hls.on(Hls.Events.ERROR, (_, data) => {
      if (!data.fatal || destroyed) return;
      console.error("HLS Fatal Error:", data);

      if (
        data.details === Hls.ErrorDetails.MANIFEST_PARSING_ERROR &&
        tryFallbackToUnfiltered()
      ) {
        return;
      }

      switch (data.type) {
        case Hls.ErrorTypes.NETWORK_ERROR:
          if (!networkRecoverTried) {
            networkRecoverTried = true;
            hls.startLoad();
          } else if (!tryFallbackToUnfiltered()) {
            onFatalError(data);
          }
          break;
        case Hls.ErrorTypes.MEDIA_ERROR:
          if (!mediaRecoverTried) {
            mediaRecoverTried = true;
            hls.recoverMediaError();
          } else if (!tryFallbackToUnfiltered()) {
            onFatalError(data);
          }
          break;
        default:
          if (!tryFallbackToUnfiltered()) {
            onFatalError(data);
          }
      }
    });
  };

  mount(adFilterEnabled, initialTime, false);

  return () => {
    destroyed = true;
    destroyCurrent();
  };
}
