import Hls, { type ErrorData } from "hls.js";
import {
  buildHlsCleanUrl,
  fetchCleanPlaylistInfo,
  readCleanPlaylistInfo,
  type AdFilterRemovedInfo,
} from "./adFilterCloud";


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
  initialTime: number;
  isLive: boolean;
  autoplay: boolean;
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
      options.setCurrentEnabled(nextEnabled);
      options.resetFallback();
      const resumeAt = options.video.currentTime > 0 ? options.video.currentTime : options.initialTime;
      const shouldResume = !options.video.paused || (!options.isLive && options.autoplay && options.video.currentTime === 0);
      options.mount(nextEnabled, resumeAt, shouldResume);
    },
    destroy: options.onDestroy,
  };
}

function playlistText(xhr: XMLHttpRequest): string {
  return xhr.responseType === "text" ? xhr.responseText : "";
}

/**
 * 初始化并挂载 Hls.js。开启过滤时改播 /api/hls/clean，只读响应头做统计，失败切回原流。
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
    const cleanUrl = !isLive && enableAdFilter ? buildHlsCleanUrl(url) : null;
    currentAdFilterEnabled = !isLive && enableAdFilter;

    let notifiedInSession = false;
    let mediaRecoverTried = false;
    let networkRecoverTried = false;

    const hls = new Hls({
      enableWorker: true,
      startPosition: !isLive && seekTime > 0 ? seekTime : -1,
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
      manifestLoadPolicy: {
        default: {
          maxTimeToFirstByteMs: Infinity,
          // 云端清洗含上游拉取和 TS 探测，单次等待对齐服务端 20s，失败后再切原流
          maxLoadTimeMs: cleanUrl ? 20000 : 12000,
          timeoutRetry: {
            maxNumRetry: cleanUrl ? 0 : 1,
            retryDelayMs: 500,
            maxRetryDelayMs: 1000,
          },
          errorRetry: {
            maxNumRetry: cleanUrl ? 0 : 1,
            retryDelayMs: 1000,
            maxRetryDelayMs: 2000,
          },
        },
      },
      ...(cleanUrl
        ? {
            xhrSetup(xhr: XMLHttpRequest, requestUrl: string) {
              if (!requestUrl.includes("/api/hls/clean")) return;
              xhr.addEventListener("load", () => {
                if (destroyed || notifiedInSession || xhr.status < 200 || xhr.status >= 300) return;
                const info = readCleanPlaylistInfo(xhr.getResponseHeader("X-AdFilter-Removed"), playlistText(xhr));
                if (!info) return;
                notifiedInSession = true;
                onAdFiltered?.(info);
              });
            },
          }
        : {}),
      startLevel: -1,
      abrEwmaDefaultEstimate: 5000000,
      testBandwidth: true,
    });

    currentHls = hls;
    hls.loadSource(cleanUrl ?? url);
    hls.attachMedia(video);

    hls.on(Hls.Events.MANIFEST_PARSED, () => {
      if (destroyed) return;
      if (resumePlayback) {
        void video.play().catch(() => {});
      }
    });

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
        Boolean(cleanUrl) && !adFilterFallbackTried,
      );

      switch (action) {
        case "fallback":
          adFilterFallbackTried = true;
          onAdFilterFallback?.();
          mount(
            false,
            video.currentTime > 0 ? video.currentTime : seekTime,
            !video.paused || resumePlayback || (!isLive && autoplay && video.currentTime === 0),
          );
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
    initialTime,
    isLive,
    autoplay,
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
 * Safari 原生 HLS 直接播放 /api/hls/clean。读不到清单响应头，并行请求同一地址只为提示。
 */
export function attachNativeHlsStream({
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
  let usingClean = false;
  let mountSeq = 0;
  let pendingSeek = initialTime;
  let pendingResume = false;
  let session: AbortController | null = null;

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
    if (!usingClean || adFilterFallbackTried) {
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
    session?.abort();
    const current = new AbortController();
    session = current;
    const seq = ++mountSeq;
    const cleanUrl = !isLive && enableAdFilter ? buildHlsCleanUrl(url) : null;
    usingClean = Boolean(cleanUrl);
    currentAdFilterEnabled = !isLive && enableAdFilter;
    pendingSeek = seekTime;
    pendingResume = resumePlayback;
    if (cleanUrl) {
      void fetchCleanPlaylistInfo(cleanUrl, current.signal)
        .then((info) => {
          if (!info || destroyed || seq !== mountSeq) return;
          onAdFiltered?.(info);
        })
        .catch(() => {});
    }
    video.src = cleanUrl ?? url;
  };

  video.addEventListener("loadedmetadata", onLoadedMetadata);
  video.addEventListener("error", onError);
  mount(currentAdFilterEnabled, initialTime, false);

  return buildStreamController({
    initialTime,
    isLive,
    autoplay,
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
      mountSeq++;
      session?.abort();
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
