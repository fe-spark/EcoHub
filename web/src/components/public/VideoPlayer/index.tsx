"use client";

import React, { useEffect, useRef, useState } from "react";
import Artplayer from "artplayer";
import Hls from "hls.js";
import { Button, Result } from "antd";
import { CloseCircleFilled, ReloadOutlined } from "@ant-design/icons";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { bindLivePlaybackMode, bindMiniPlayer, bindPlayerWidthClass, type PlayerWidthClass } from "./playerLayout";
import { type DanmakuCandidate } from "./danmakuStatus";
import {
  createDanmakuController,
  type DanmakuController,
  type DanmakuControllerState,
} from "./danmakuController";
import { clearDanmakuSelection, loadDanmakuSelection, saveDanmakuSelection } from "./danmakuSelection";
import { resolveDanmakuSettings, type DanmakuSettings } from "./danmakuSettings";
import DanmakuControls, { type DanmakuPopoverKind } from "./DanmakuControls";
import DanmakuCandidatePanel from "./DanmakuCandidatePanel";
import { readAdFilterEnabled } from "@/lib/playAdFilterSettings";
import { attachHlsStream, type HlsStreamController } from "./hlsPlayback";
import { createAdFilterSettingItem } from "./adFilterSetting";
import { createAdFilterToast, type AdFilterToastController } from "./adFilterToast";
import styles from "./index.module.less";

interface VideoPlayerProps {
  src: string;
  filmId?: string | number;
  filmTitle?: string;
  episode?: number;
  poster?: string;
  autoplay?: boolean;
  initialTime?: number;
  isLive?: boolean;
  streamType?: "m3u8" | "auto";
  onEnded?: () => void;
  onTimeUpdate?: (currentTime: number, duration: number) => void;
  onError?: (error: unknown) => void;
  onPlayStart?: () => void;
  /** 视频真实分辨率可用或变化时回调（loadedmetadata / resize，例如 HLS 切换清晰度）。 */
  onVideoSize?: (width: number, height: number) => void;
}

const INITIAL_DANMAKU_STATE = (filmId?: string | number): DanmakuControllerState => ({
  loading: false,
  loadingTarget: null,
  hasManualSelection: Boolean(loadDanmakuSelection(filmId)),
  meta: null,
  status: null,
  settings: resolveDanmakuSettings(),
});

/**
 * 播放器组件：采用 "src as key" 策略。
 * 核心原则：加载失败即展示 UI 报错与重试按钮，不进行静默处理。
 */
const VideoPlayer: React.FC<VideoPlayerProps> = ({
  src,
  filmId,
  filmTitle,
  episode = 1,
  poster,
  autoplay = true,
  initialTime = 0,
  isLive = false,
  streamType = "auto",
  onEnded,
  onTimeUpdate,
  onError,
  onPlayStart,
  onVideoSize,
}) => {
  const { config: siteConfig } = useSiteConfig();
  const danmakuEnabled = !isLive && Boolean(siteConfig?.danmaku?.enabled);
  const autoSniffEnabled = danmakuEnabled && Boolean(siteConfig?.danmaku?.autoSniff);
  const danmakuMetaRef = useRef({ filmId, filmTitle, episode });
  useEffect(() => {
    danmakuMetaRef.current = { filmId, filmTitle, episode };
  }, [filmId, filmTitle, episode]);

  const artRef = useRef<HTMLDivElement>(null);
  const playerRef = useRef<Artplayer | null>(null);
  const danmakuCtrlRef = useRef<DanmakuController | null>(null);
  const lastPlaybackRef = useRef<{ src: string; time: number }>({ src: "", time: 0 });
  const popoverHoveredRef = useRef(false);

  const [hasError, setHasError] = useState(false);
  const [retryCount, setRetryCount] = useState(0);
  const [activePopover, setActivePopover] = useState<DanmakuPopoverKind>(null);
  const [playerRoot, setPlayerRoot] = useState<HTMLElement | null>(null);
  const [controlsRoot, setControlsRoot] = useState<HTMLElement | null>(null);
  const [sourceBtnEl, setSourceBtnEl] = useState<HTMLElement | null>(null);
  const [widthClass, setWidthClass] = useState<PlayerWidthClass>("wide");
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [danmakuState, setDanmakuState] = useState<DanmakuControllerState>(() =>
    INITIAL_DANMAKU_STATE(filmId),
  );

  // 回调保护
  const callbacks = useRef({ onEnded, onTimeUpdate, onError, onPlayStart, onVideoSize });
  useEffect(() => {
    callbacks.current = { onEnded, onTimeUpdate, onError, onPlayStart, onVideoSize };
  }, [onEnded, onTimeUpdate, onError, onPlayStart, onVideoSize]);

  // 核心初始化 Effect
  useEffect(() => {
    let disposed = false;
    let localHlsController: HlsStreamController | null = null;
    let adFilterToast: AdFilterToastController | null = null;
    let danmakuCtrl: DanmakuController | null = null;
    let currentAdFilterEnabled = isLive ? false : readAdFilterEnabled();
    let player: Artplayer | null = null;

    if (!artRef.current) return;
    setHasError(false);

    if (isLive || lastPlaybackRef.current.src !== src) {
      lastPlaybackRef.current = { src, time: 0 };
    }
    const effectiveInitialTime =
      !isLive && lastPlaybackRef.current.src === src && lastPlaybackRef.current.time > 0
        ? lastPlaybackRef.current.time
        : isLive
          ? 0
          : initialTime;

    Artplayer.PLAYBACK_RATE = [0.5, 0.75, 1, 1.25, 1.5, 2, 2.5, 3];
    const isM3U8 = streamType === "m3u8" || src.includes(".m3u8") || src.includes("m3u8");

    const art = new Artplayer({
      container: artRef.current,
      url: src,
      type: isM3U8 ? "m3u8" : "",
      isLive,
      poster: poster || "",
      autoplay,
      theme: "#fa8c16",
      volume: 0.7,
      pip: false,
      autoMini: false,
      setting: true,
      playbackRate: !isLive,
      aspectRatio: true,
      fullscreen: true,
      fullscreenWeb: true,
      hotkey: !isLive,
      mutex: true,
      backdrop: false,
      playsInline: true,
      autoPlayback: !isLive && effectiveInitialTime <= 0,
      airplay: true,
      useSSR: typeof window === "undefined",
      settings: isLive
        ? []
        : [
            createAdFilterSettingItem(currentAdFilterEnabled, (nextEnabled) => {
              currentAdFilterEnabled = nextEnabled;
              localHlsController?.setAdFilterEnabled(nextEnabled);
              adFilterToast?.show({
                text: nextEnabled ? "已开启广告过滤" : "已关闭广告过滤",
                durationMs: 2500,
              });
            }),
          ],
      customType: {
        m3u8: function (video: HTMLMediaElement, url: string) {
          // Artplayer 通过 setTimeout(0) 异步调用 customType 且销毁时不检查 isDestroy，
          // 若当前 effect 在触发前已清理（如 React StrictMode），直接跳过避免幽灵实例抢发请求
          if (disposed || art.isDestroy) return;
          if (Hls.isSupported()) {
            localHlsController?.destroy();
            localHlsController = attachHlsStream({
              video,
              url,
              initialTime: effectiveInitialTime,
              adFilterEnabled: currentAdFilterEnabled,
              isLive,
              autoplay,
              onAdFiltered: (result) => {
                if (disposed || art.isDestroy) return;
                const sec = Math.max(1, Math.round(result.removedDuration));
                adFilterToast?.show({
                  text: `已跳过 ${result.removedCount} 段插播广告 · 约 ${sec} 秒`,
                  durationMs: 4000,
                  waitForPlaying: true,
                });
              },
              onAdFilterFallback: () => {
                if (disposed || art.isDestroy) return;
                adFilterToast?.show({
                  text: "广告过滤异常，已自动切回原流",
                  tone: "warn",
                  durationMs: 4000,
                });
              },
              onFatalError: (data) => {
                if (disposed || art.isDestroy) return;
                setHasError(true);
                callbacks.current.onError?.(data);
              },
            });
          } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
            if (currentAdFilterEnabled) {
              console.info("[AdFilter] 当前环境使用原生 HLS 播放，前端 M3U8 过滤未介入", url);
            }
            video.src = url;
            const onLoaded = () => {
              if (effectiveInitialTime > 0) {
                video.currentTime = effectiveInitialTime;
              }
              video.removeEventListener("loadedmetadata", onLoaded);
            };
            video.addEventListener("loadedmetadata", onLoaded);
          }
          video.setAttribute("playsinline", "true");
          video.setAttribute("webkit-playsinline", "true");
          if (/MicroMessenger/i.test(navigator.userAgent)) {
            video.setAttribute("x5-video-player-type", "h5");
            video.setAttribute("x5-video-player-fullscreen", "true");
          }
        },
      },
    });
    player = art;

    // 弹幕浮层挂在 $player 顶层以避开进度条和 $bottom 裁剪，控制条挂在 $controlsCenter
    setPlayerRoot(art.template.$player ?? null);
    if (art.template.$bottom) {
      // 给底部控制区补少量下边距，使控件行在进度条与播放器底边之间视觉更居中
      art.template.$bottom.style.paddingBottom = "4px";
    }
    if (danmakuEnabled && art.template.$controlsCenter) {
      // Artplayer 默认将 .art-controls-center 设为 display: none，启用自研弹幕时显式打开
      art.template.$controlsCenter.style.display = "flex";
      art.template.$controlsCenter.style.minWidth = "0";
      setControlsRoot(art.template.$controlsCenter);
    } else {
      setControlsRoot(null);
    }

    art.on("control", (visible) => {
      if (!visible) {
        if (popoverHoveredRef.current) {
          art.controls.show = true;
        } else {
          setActivePopover(null);
        }
      }
    });
    art.on("setting", (visible) => {
      if (visible) setActivePopover(null);
    });
    const syncFullscreen = () => setIsFullscreen(Boolean(art.fullscreen || art.fullscreenWeb));
    art.on("fullscreen", syncFullscreen);
    art.on("fullscreenWeb", syncFullscreen);

    // 本组件的播放器样式挂在根节点上（网页全屏时根节点会被移出外层容器）
    art.template.$player?.classList.add(styles.artPlayer);
    adFilterToast = createAdFilterToast(art.template.$player, {
      root: styles.adFilterToast,
      visible: styles.adFilterToastVisible,
      warn: styles.adFilterToastWarn,
      icon: styles.adFilterToastIcon,
      text: styles.adFilterToastText,
    });

    const unbindWidthClass = bindPlayerWidthClass(art, (cls) => setWidthClass(cls));

    if (danmakuEnabled) {
      danmakuCtrl = createDanmakuController({
        art,
        autoSniffEnabled,
        getFilmMeta: () => danmakuMetaRef.current,
        onStateChange: (next) => {
          if (!disposed) setDanmakuState(next);
        },
      });
    }
    danmakuCtrlRef.current = danmakuCtrl;

    if (art.template?.$video) {
      const v = art.template.$video;
      v.setAttribute("playsinline", "true");
      v.setAttribute("webkit-playsinline", "true");
      v.setAttribute("x5-playsinline", "true");
      v.setAttribute("x5-video-player-type", "h5");
      v.setAttribute("x5-video-player-fullscreen", "false");
    }

    playerRef.current = art;
    const liveOpts = { dbclickTime: Artplayer.DBCLICK_TIME, dbclickFullscreen: Artplayer.DBCLICK_FULLSCREEN };
    const unbindLiveMode = isLive ? bindLivePlaybackMode(art, liveOpts) : () => {};
    const unbindMiniPlayer = bindMiniPlayer(artRef.current, art);

    art.on("ready", () => {
      if (effectiveInitialTime > 0 && !isM3U8) {
        art.currentTime = effectiveInitialTime;
      }
    });
    art.on("video:ended", () => callbacks.current.onEnded?.());
    art.on("video:timeupdate", () => {
      if (!isLive && art.currentTime > 0) {
        lastPlaybackRef.current = { src, time: art.currentTime };
      }
      callbacks.current.onTimeUpdate?.(art.currentTime, art.duration);
    });

    art.on("error", (err) => {
      if (
        err?.name === "NotAllowedError" ||
        String(err?.message || "").includes("NotAllowedError") ||
        String(err || "").includes("NotAllowedError")
      ) {
        console.warn("Autoplay was prevented by browser policy:", err);
        return;
      }
      console.error("Artplayer Error:", err);
      setHasError(true);
      callbacks.current.onError?.(err);
    });

    const reportVideoSize = () => {
      const { videoWidth, videoHeight } = art.video;
      if (videoWidth > 0 && videoHeight > 0) {
        callbacks.current.onVideoSize?.(videoWidth, videoHeight);
      }
    };
    art.video.addEventListener("loadedmetadata", reportVideoSize);
    art.video.addEventListener("resize", reportVideoSize);

    art.on("video:playing", () => {
      setHasError(false);
      adFilterToast?.markPlaying();
      callbacks.current.onPlayStart?.();
    });

    return () => {
      disposed = true;
      popoverHoveredRef.current = false;
      art.video.removeEventListener("loadedmetadata", reportVideoSize);
      art.video.removeEventListener("resize", reportVideoSize);
      unbindWidthClass();
      unbindLiveMode();
      unbindMiniPlayer();
      danmakuCtrl?.destroy();
      adFilterToast?.destroy();
      adFilterToast = null;
      localHlsController?.destroy();
      localHlsController = null;
      if (player) {
        if (player.mini) player.mini = false;
        player.destroy(true);
      }
      setActivePopover(null);
      setIsFullscreen(false);
      setPlayerRoot(null);
      setControlsRoot(null);
      setSourceBtnEl(null);
      setDanmakuState(INITIAL_DANMAKU_STATE(danmakuMetaRef.current.filmId));
      danmakuCtrlRef.current = null;
      playerRef.current = null;
    };
  }, [retryCount, src, isLive, streamType, danmakuEnabled, autoSniffEnabled]);

  useEffect(() => {
    if (playerRef.current && poster) playerRef.current.poster = poster;
  }, [poster]);

  const handleTogglePopover = (kind: Exclude<DanmakuPopoverKind, null>) => {
    if (playerRef.current?.setting) {
      playerRef.current.setting.show = false;
    }
    setActivePopover((prev) => (prev === kind ? null : kind));
  };

  const handleClosePopover = () => {
    popoverHoveredRef.current = false;
    setActivePopover(null);
  };

  const handlePopoverHover = (hovered: boolean) => {
    popoverHoveredRef.current = hovered;
  };

  const handleUpdateDanmakuSettings = (patch: DanmakuSettings) => {
    danmakuCtrlRef.current?.updateSettings(patch);
  };

  const handleSelectCandidate = (candidate: DanmakuCandidate) => {
    if (danmakuState.loading) return;
    saveDanmakuSelection(filmId, { animeId: candidate.animeId, animeTitle: candidate.animeTitle });
    danmakuCtrlRef.current?.reload({ refresh: true });
  };

  const handleResetAutoMatch = () => {
    if (danmakuState.loading) return;
    clearDanmakuSelection(filmId);
    danmakuCtrlRef.current?.reload({ refresh: true });
  };

  const handleRetryDanmaku = () => {
    if (danmakuState.loading) return;
    danmakuCtrlRef.current?.reload({ refresh: true });
  };

  return (
    <div className={styles.playerWrapper}>
      <div
        ref={artRef}
        style={{
          width: "100%",
          height: "100%",
          display: hasError ? "none" : "block",
        }}
      />
      {danmakuEnabled && (
        <DanmakuControls
          controlsContainer={controlsRoot}
          popoverContainer={playerRoot}
          widthClass={widthClass}
          isFullscreen={isFullscreen}
          autoSniffEnabled={autoSniffEnabled}
          status={danmakuState.status}
          settings={danmakuState.settings}
          activePopover={activePopover}
          onTogglePopover={handleTogglePopover}
          onClosePopover={handleClosePopover}
          onUpdateSettings={handleUpdateDanmakuSettings}
          onSend={(input) => danmakuCtrlRef.current?.sendDanmaku(input) ?? Promise.resolve(false)}
          onRetry={handleRetryDanmaku}
          onSourceAnchorChange={setSourceBtnEl}
          onPopoverHoverChange={handlePopoverHover}
        />
      )}
      {autoSniffEnabled && (
        <DanmakuCandidatePanel
          open={activePopover === "picker"}
          loading={danmakuState.loading}
          loadingTarget={danmakuState.loadingTarget}
          episode={episode}
          meta={danmakuState.meta}
          hasManualSelection={danmakuState.hasManualSelection}
          container={playerRoot}
          anchorEl={sourceBtnEl}
          onSelect={handleSelectCandidate}
          onResetAuto={handleResetAutoMatch}
          onRetry={handleRetryDanmaku}
          onClose={handleClosePopover}
          onHoverChange={handlePopoverHover}
        />
      )}
      {hasError && (
        <div className={styles.errorOverlay}>
          <Result
            status="error"
            icon={<CloseCircleFilled className={styles.resultIconGlyph} />}
            classNames={{
              root: styles.result,
              icon: styles.resultIcon,
              title: styles.resultTitle,
              extra: styles.resultExtra,
            }}
            title="视频加载失败"
            extra={[
              <Button
                type="primary"
                key="retry"
                icon={<ReloadOutlined />}
                className={styles.retryBtn}
                onClick={() => {
                  setHasError(false);
                  setRetryCount((p) => p + 1);
                }}
              >
                立即重试
              </Button>,
              <Button
                key="back"
                ghost
                className={styles.backBtn}
                onClick={() => window.location.reload()}
              >
                刷新页面
              </Button>,
            ]}
          />
        </div>
      )}
    </div>
  );
};

export default VideoPlayer;
