import Hls, { type ErrorData } from "hls.js";
import {
  isMasterPlaylist,
  isVodHttpM3u8Url,
  isVodMediaPlaylist,
  resolveM3u8UrlRef,
  type AdFilterRemovedInfo,
} from "./m3u8AdFilter";
import {
  createFilteredPlaylistLoader,
  filterVodPlaylistWithProbe,
  shouldFilterPlaylistContext,
} from "./hlsAdFilterLoader";
import { stripM3u8AdsWithTsProbe } from "./m3u8TsProbe";

export { filterVodPlaylistWithProbe, shouldFilterPlaylistContext };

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

/**
 * 初始化并挂载 Hls.js 播放实例，客户端 pLoader 直接过滤点播 M3U8 广告片段并支持开关热切换。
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
    const effectiveAdFilter = !isLive && enableAdFilter;
    currentAdFilterEnabled = !isLive && enableAdFilter;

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
      manifestLoadingMaxRetry: 1,
      manifestLoadPolicy: {
        default: {
          maxTimeToFirstByteMs: Infinity,
          maxLoadTimeMs: 12000,
          timeoutRetry: {
            maxNumRetry: 1,
            retryDelayMs: 500,
            maxRetryDelayMs: 1000,
          },
          errorRetry: {
            maxNumRetry: 1,
            retryDelayMs: 1000,
            maxRetryDelayMs: 2000,
          },
        },
      },
      ...(effectiveAdFilter
        ? {
            pLoader: createFilteredPlaylistLoader((text, manifestUrl, signal) =>
              filterVodPlaylistWithProbe(text, manifestUrl, false, signal, (info) => {
                if (!destroyed && !notifiedInSession) {
                  notifiedInSession = true;
                  onAdFiltered?.(info);
                }
              }),
            ),
          }
        : {}),
      startLevel: -1,
      abrEwmaDefaultEstimate: 5000000,
      testBandwidth: true,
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
        effectiveAdFilter && !adFilterFallbackTried,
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

/** 主清单取码率最高的媒体分轨。无 BANDWIDTH 时保留先出现的那条。 */
export function extractBestVariantUrl(masterText: string, masterUrl: string): string | null {
  let bestBw = -1;
  let bestUri: string | null = null;
  let pendingBw = -1;
  for (const raw of masterText.replace(/\r\n/g, "\n").split("\n")) {
    const line = raw.trim();
    if (!line) continue;
    if (line.startsWith("#EXT-X-STREAM-INF:")) {
      const matched = /BANDWIDTH=(\d+)/i.exec(line);
      pendingBw = matched ? Number(matched[1]) : 0;
      continue;
    }
    if (line.startsWith("#")) continue;
    const resolved = resolveM3u8UrlRef(masterUrl, line);
    if (bestUri === null || pendingBw > bestBw) {
      bestBw = pendingBw;
      bestUri = resolved;
    }
    pendingBw = -1;
  }
  return bestUri;
}

/**
 * Safari 等原生 HLS 环境客户端拉取并清洗 M3U8，通过 Blob URL 播放，异常时回退原流。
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
  let usedBlobUrl = false;
  let activeBlobUrl: string | null = null;
  let mountSeq = 0;
  let pendingSeek = initialTime;
  let pendingResume = false;
  let session: AbortController | null = null;

  const revokeBlob = () => {
    if (activeBlobUrl) {
      URL.revokeObjectURL(activeBlobUrl);
      activeBlobUrl = null;
    }
    usedBlobUrl = false;
  };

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
    if (!usedBlobUrl || adFilterFallbackTried) {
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
    revokeBlob();
    const effective = !isLive && enableAdFilter && (isVodHttpM3u8Url(url, isLive) || url.trim().startsWith("/"));
    currentAdFilterEnabled = !isLive && enableAdFilter;
    pendingSeek = seekTime;
    pendingResume = resumePlayback;

    if (!effective) {
      video.src = url;
      return;
    }

    void (async () => {
      const fetchHop = (target: string) => {
        const ctrl = new AbortController();
        const timer = setTimeout(() => ctrl.abort(), 4000);
        const onAbort = () => ctrl.abort();
        current.signal.addEventListener("abort", onAbort, { once: true });
        return fetch(target, { signal: ctrl.signal }).finally(() => {
          clearTimeout(timer);
          current.signal.removeEventListener("abort", onAbort);
        });
      };
      try {
        let curUrl = url;
        let text = "";
        for (let hop = 0; hop < 2; hop++) {
          const resp = await fetchHop(curUrl);
          if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
          text = await resp.text();
          curUrl = resp.url || curUrl;
          if (!isMasterPlaylist(text)) break;
          const next = extractBestVariantUrl(text, curUrl);
          if (!next || next === curUrl) break;
          curUrl = next;
        }
        if (destroyed || seq !== mountSeq) return;
        const result = await stripM3u8AdsWithTsProbe(text, curUrl, { absolutize: true, signal: current.signal });
        if (destroyed || seq !== mountSeq) return;
        if (!isMasterPlaylist(text) && isVodMediaPlaylist(text)) {
          onAdFiltered?.({
            removedCount: result.removedCount,
            removedDuration: result.removedDuration,
          });
        }
        if (result.removedCount > 0) {
          const blob = new Blob([result.content], { type: "application/vnd.apple.mpegurl" });
          activeBlobUrl = URL.createObjectURL(blob);
          usedBlobUrl = true;
          video.src = activeBlobUrl;
          return;
        }
        video.src = url;
      } catch {
        if (!destroyed && seq === mountSeq) {
          video.src = url;
        }
      }
    })();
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
      revokeBlob();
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
