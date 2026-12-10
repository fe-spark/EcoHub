import Hls, { type ErrorData } from "hls.js";
import {
  extractRemovedHeaderFromNetworkDetails,
  resolveWebHlsCleanUrl,
  type AdFilterRemovedInfo,
} from "./hlsCleanUrl";

export interface AttachHlsStreamOptions {
  video: HTMLMediaElement;
  url: string;
  initialTime: number;
  adFilterEnabled: boolean;
  isLive?: boolean;
  autoplay?: boolean;
  onAdFiltered?: (result: AdFilterRemovedInfo) => void;
  onAdFilterFallback?: () => void;
  onFatalError: (data: ErrorData) => void;
}

export interface HlsStreamController {
  setAdFilterEnabled: (enabled: boolean) => void;
  destroy: () => void;
}

export interface HlsFatalErrorContext {
  details?: string;
  type?: string;
  networkRecoverTried: boolean;
  mediaRecoverTried: boolean;
}

export type HlsErrorRecoveryAction =
  | "fallback"
  | "startLoad"
  | "recoverMedia"
  | "fatal";

const MANIFEST_FATAL_DETAILS = new Set<string>([
  Hls.ErrorDetails.MANIFEST_PARSING_ERROR,
  Hls.ErrorDetails.MANIFEST_LOAD_ERROR,
  Hls.ErrorDetails.MANIFEST_LOAD_TIMEOUT,
]);

/**
 * 决策 HLS 致命错误的恢复动作：
 * 初始清单失败时 hls.startLoad() 不会重新拉取清单，必须回退原流或立即上报致命错误，避免无限 loading。
 */
export function resolveHlsFatalErrorAction(
  ctx: HlsFatalErrorContext,
  canFallback: boolean,
): HlsErrorRecoveryAction {
  if (ctx.details && MANIFEST_FATAL_DETAILS.has(ctx.details)) {
    return canFallback ? "fallback" : "fatal";
  }
  switch (ctx.type) {
    case Hls.ErrorTypes.NETWORK_ERROR:
      if (!ctx.networkRecoverTried) return "startLoad";
      return canFallback ? "fallback" : "fatal";
    case Hls.ErrorTypes.MEDIA_ERROR:
      if (!ctx.mediaRecoverTried) return "recoverMedia";
      return canFallback ? "fallback" : "fatal";
    default:
      return canFallback ? "fallback" : "fatal";
  }
}

function buildStreamController(options: {
  url: string;
  initialTime: number;
  isLive: boolean;
  video: HTMLMediaElement;
  isDestroyed: () => boolean;
  getCurrentEnabled: () => boolean;
  setCurrentEnabled: (v: boolean) => void;
  resetFallback: () => void;
  mount: (enable: boolean, seekTime: number, resumePlayback: boolean) => void;
  onDestroy: () => void;
}): HlsStreamController {
  return {
    setAdFilterEnabled: (nextEnabled: boolean) => {
      if (options.isDestroyed() || options.isLive || nextEnabled === options.getCurrentEnabled()) {
        return;
      }
      const prevTarget = resolveWebHlsCleanUrl(options.url, options.getCurrentEnabled(), options.isLive);
      const nextTarget = resolveWebHlsCleanUrl(options.url, nextEnabled, options.isLive);
      options.setCurrentEnabled(nextEnabled);
      if (prevTarget === nextTarget) return;
      options.resetFallback();
      const resumeAt = options.video.currentTime > 0 ? options.video.currentTime : options.initialTime;
      const shouldResume = !options.video.paused;
      options.mount(nextEnabled, resumeAt, shouldResume);
    },
    destroy: options.onDestroy,
  };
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

    const targetUrl = resolveWebHlsCleanUrl(url, effectiveAdFilter, isLive);
    const usedCleanUrl = targetUrl !== url;
    let notifiedInSession = false;
    let mediaRecoverTried = false;
    let networkRecoverTried = false;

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
      // 清洗代理失败时不长时间退避重试，单次失败后立即切回原流；原流也不拖长无意义重试
      manifestLoadingMaxRetry: usedCleanUrl ? 0 : 1,
      manifestLoadPolicy: {
        default: {
          maxTimeToFirstByteMs: Infinity,
          maxLoadTimeMs: 12000,
          timeoutRetry: {
            maxNumRetry: usedCleanUrl ? 0 : 1,
            retryDelayMs: 500,
            maxRetryDelayMs: 1000,
          },
          errorRetry: {
            maxNumRetry: usedCleanUrl ? 0 : 1,
            retryDelayMs: 1000,
            maxRetryDelayMs: 2000,
          },
        },
      },
      startLevel: -1,
      abrEwmaDefaultEstimate: 5000000,
      testBandwidth: true,
    });

    currentHls = hls;
    hls.loadSource(targetUrl);
    hls.attachMedia(video);

    const handleLoadedHeaders = (_event: unknown, data: { networkDetails?: unknown }) => {
      if (destroyed || notifiedInSession || !usedCleanUrl) return;
      const info = extractRemovedHeaderFromNetworkDetails(data?.networkDetails);
      if (info) {
        notifiedInSession = true;
        onAdFiltered?.(info);
      }
    };
    hls.on(Hls.Events.MANIFEST_LOADED, handleLoadedHeaders);
    hls.on(Hls.Events.LEVEL_LOADED, handleLoadedHeaders);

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
      if (!usedCleanUrl || adFilterFallbackTried) {
        return false;
      }
      adFilterFallbackTried = true;
      const resumeAt = video.currentTime > 0 ? video.currentTime : seekTime;
      const shouldResume = !video.paused || resumePlayback || (!isLive && autoplay && video.currentTime === 0);
      onAdFilterFallback?.();
      mount(false, resumeAt, shouldResume);
      return true;
    };

    hls.on(Hls.Events.ERROR, (_, data) => {
      if (!data.fatal || destroyed) return;
      console.error("HLS Fatal Error:", data);

      const action = resolveHlsFatalErrorAction(
        {
          details: data.details,
          type: data.type,
          networkRecoverTried,
          mediaRecoverTried,
        },
        usedCleanUrl && !adFilterFallbackTried,
      );

      switch (action) {
        case "fallback":
          tryFallbackToUnfiltered();
          break;
        case "startLoad":
          networkRecoverTried = true;
          hls.startLoad();
          break;
        case "recoverMedia":
          mediaRecoverTried = true;
          hls.recoverMediaError();
          break;
        case "fatal":
          onFatalError(data);
          break;
      }
    });
  };

  mount(isLive ? false : adFilterEnabled, initialTime, isLive ? autoplay : false);

  return buildStreamController({
    url,
    initialTime,
    isLive,
    video,
    isDestroyed: () => destroyed,
    getCurrentEnabled: () => currentAdFilterEnabled,
    setCurrentEnabled: (v) => {
      currentAdFilterEnabled = v;
    },
    resetFallback: () => {
      adFilterFallbackTried = false;
    },
    mount,
    onDestroy: () => {
      destroyed = true;
      destroyCurrent();
    },
  });
}

/**
 * Safari 等原生 HLS 环境接入服务端清洗地址，并支持开关切换与失败回退原流。
 */
export function attachNativeHlsStream({
  video,
  url,
  initialTime,
  adFilterEnabled,
  isLive = false,
  autoplay = false,
  onAdFilterFallback,
  onFatalError,
}: Omit<AttachHlsStreamOptions, "onAdFiltered">): HlsStreamController {
  let destroyed = false;
  let currentAdFilterEnabled = isLive ? false : adFilterEnabled;
  let adFilterFallbackTried = false;
  let usedCleanUrl = false;
  let pendingSeek = initialTime;
  let pendingResume = false;

  const onLoadedMetadata = () => {
    if (destroyed) return;
    if (!isLive && pendingSeek > 0) {
      video.currentTime = pendingSeek;
    }
    if (pendingResume) {
      pendingResume = false;
      void video.play().catch(() => {});
    }
  };

  const onError = () => {
    if (destroyed) return;
    if (!usedCleanUrl || adFilterFallbackTried) {
      onFatalError({
        type: Hls.ErrorTypes.MEDIA_ERROR,
        details: Hls.ErrorDetails.MANIFEST_LOAD_ERROR,
        fatal: true,
      } as ErrorData);
      return;
    }
    adFilterFallbackTried = true;
    const resumeAt = video.currentTime > 0 ? video.currentTime : pendingSeek;
    const shouldResume = !video.paused || (!isLive && autoplay && video.currentTime === 0);
    onAdFilterFallback?.();
    mount(false, resumeAt, shouldResume);
  };

  const mount = (enableAdFilter: boolean, seekTime: number, resumePlayback: boolean) => {
    if (destroyed) return;
    const effective = isLive ? false : enableAdFilter;
    currentAdFilterEnabled = effective;
    const targetUrl = resolveWebHlsCleanUrl(url, effective, isLive);
    usedCleanUrl = targetUrl !== url;
    pendingSeek = seekTime;
    pendingResume = resumePlayback;
    video.src = targetUrl;
  };

  video.addEventListener("loadedmetadata", onLoadedMetadata);
  video.addEventListener("error", onError);
  mount(currentAdFilterEnabled, initialTime, false);

  return buildStreamController({
    url,
    initialTime,
    isLive,
    video,
    isDestroyed: () => destroyed,
    getCurrentEnabled: () => currentAdFilterEnabled,
    setCurrentEnabled: (v) => {
      currentAdFilterEnabled = v;
    },
    resetFallback: () => {
      adFilterFallbackTried = false;
    },
    mount,
    onDestroy: () => {
      destroyed = true;
      video.removeEventListener("loadedmetadata", onLoadedMetadata);
      video.removeEventListener("error", onError);
    },
  });
}

/** 统一挂载 HLS 播放流：优先 Hls.js，不支持时回退原生 HLS（Safari/iOS）。 */
export function attachM3u8Stream(options: AttachHlsStreamOptions): HlsStreamController | null {
  if (Hls.isSupported()) {
    return attachHlsStream(options);
  }
  if (options.video.canPlayType("application/vnd.apple.mpegurl")) {
    return attachNativeHlsStream(options);
  }
  return null;
}
