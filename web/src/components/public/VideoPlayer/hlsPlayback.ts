import Hls, { type ErrorData } from "hls.js";
import type { StripM3u8AdsResult } from "./algorithms/m3u8Filter";
import { createAdFilterPlaylistLoader } from "./hlsAdFilterLoader";

export interface AttachHlsStreamOptions {
  video: HTMLMediaElement;
  url: string;
  initialTime: number;
  adFilterEnabled: boolean;
  isLive?: boolean;
  autoplay?: boolean;
  onAdFiltered?: (result: StripM3u8AdsResult) => void;
  onAdFilterFallback?: () => void;
  onFatalError: (data: ErrorData) => void;
}

export interface HlsStreamController {
  setAdFilterEnabled: (enabled: boolean) => void;
  destroy: () => void;
}

/**
 * 初始化并挂载 Hls.js 播放实例，支持 M3U8 广告过滤、热切换以及致命异常时自动回退原流重试。
 * 返回控制器用于运行时切换广告过滤或卸载 Hls 实例。
 */
export function attachHlsStream({
  video,
  url,
  initialTime,
  adFilterEnabled,
  isLive = false,
  autoplay = false,
  onAdFiltered,
  onAdFilterFallback,
  onFatalError,
}: AttachHlsStreamOptions): HlsStreamController {
  let destroyed = false;
  let currentAdFilterEnabled = isLive ? false : adFilterEnabled;
  let adFilterFallbackTried = false;
  let currentHls: Hls | null = null;

  const destroyCurrent = () => {
    if (currentHls) {
      currentHls.destroy();
      currentHls = null;
    }
  };

  const mount = (enableAdFilter: boolean, seekTime: number, resumePlayback: boolean) => {
    if (destroyed) return;
    destroyCurrent();
    const effectiveAdFilter = isLive ? false : enableAdFilter;
    currentAdFilterEnabled = effectiveAdFilter;

    let filteredInSession = false;
    let mediaRecoverTried = false;
    let networkRecoverTried = false;

    const pLoader = effectiveAdFilter
      ? createAdFilterPlaylistLoader(Hls, (result) => {
          filteredInSession = true;
          onAdFiltered?.(result);
        })
      : undefined;

    const hls = new Hls({
      enableWorker: true,
      maxBufferSize: 60 * 1024 * 1024,
      maxBufferLength: isLive ? 20 : 30,
      maxMaxBufferLength: isLive ? 30 : 60,
      backBufferLength: isLive ? 10 : 30,
      ...(isLive
        ? {
            liveSyncDurationCount: 3,
            liveMaxLatencyDurationCount: 10,
          }
        : {}),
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
    hls.loadSource(url);
    hls.attachMedia(video);

    hls.on(Hls.Events.MANIFEST_PARSED, () => {
      if (destroyed) return;
      if (!isLive && seekTime > 0) {
        video.currentTime = seekTime;
      }
      if (resumePlayback) {
        void video.play().catch(() => {});
      }
    });

    const tryFallbackToUnfiltered = (): boolean => {
      if (!effectiveAdFilter || !filteredInSession || adFilterFallbackTried) {
        return false;
      }
      adFilterFallbackTried = true;
      const resumeAt = video.currentTime > 0 ? video.currentTime : seekTime;
      const shouldResume = !video.paused;
      onAdFilterFallback?.();
      mount(false, resumeAt, shouldResume);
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

  mount(isLive ? false : adFilterEnabled, initialTime, isLive ? autoplay : false);

  return {
    setAdFilterEnabled: (nextEnabled: boolean) => {
      if (destroyed || isLive || nextEnabled === currentAdFilterEnabled) return;
      adFilterFallbackTried = false;
      const resumeAt = video.currentTime > 0 ? video.currentTime : initialTime;
      const shouldResume = !video.paused;
      mount(nextEnabled, resumeAt, shouldResume);
    },
    destroy: () => {
      destroyed = true;
      destroyCurrent();
    },
  };
}
