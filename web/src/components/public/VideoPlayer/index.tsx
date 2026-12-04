"use client";

import React, { useEffect, useRef, useState } from "react";
import Artplayer from "artplayer";
import Hls from "hls.js";
import { Button, Result } from "antd";
import { CloseCircleFilled, ReloadOutlined } from "@ant-design/icons";
import { useSiteConfig } from "@/components/common/SiteGuard";
import {
  changedDanmakuSettings,
  pickDanmakuSettings,
  saveDanmakuSettings,
  type DanmakuSettings,
} from "./danmakuSettings";
import { bindDanmakuLayout } from "./danmakuLayout";
import { bindMiniPlayer, bindPlayerWidthClass } from "./playerLayout";
import {
  danmakuSourceControlHtml,
  renderDanmakuStatus as renderDanmakuStatusDom,
  type DanmakuCandidate,
  type DanmakuMeta,
} from "./danmakuStatus";
import { createDanmakuController } from "./danmakuPlugin";
import {
  clearDanmakuSelection,
  loadDanmakuSelection,
  saveDanmakuSelection,
} from "./danmakuSelection";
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
  onEnded?: () => void;
  onTimeUpdate?: (currentTime: number, duration: number) => void;
  onError?: (error: unknown) => void;
  onPlayStart?: () => void;
  /** 视频真实分辨率可用或变化时回调（loadedmetadata / resize，例如 HLS 切换清晰度）。 */
  onVideoSize?: (width: number, height: number) => void;
}

/**
 * 极简播放器组件：
 * 采用 "src as key" 策略。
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
  onEnded,
  onTimeUpdate,
  onError,
  onPlayStart,
  onVideoSize,
}) => {
  const { config: siteConfig } = useSiteConfig();
  const danmakuEnabled = Boolean(siteConfig?.danmaku?.enabled);
  const autoSniffEnabled = danmakuEnabled && Boolean(siteConfig?.danmaku?.autoSniff);
  const danmakuMetaRef = useRef({ filmId, filmTitle, episode });
  useEffect(() => {
    danmakuMetaRef.current = { filmId, filmTitle, episode };
  }, [filmId, filmTitle, episode]);
  const artRef = useRef<HTMLDivElement>(null);
  const playerRef = useRef<Artplayer | null>(null);
  const lastPlaybackRef = useRef<{ src: string; time: number }>({ src: "", time: 0 });
  const [hasError, setHasError] = useState(false);
  const [retryCount, setRetryCount] = useState(0);
  const [candidatePanelOpen, setCandidatePanelOpen] = useState(false);
  const [playerRoot, setPlayerRoot] = useState<HTMLElement | null>(null);
  const [danmakuLoading, setDanmakuLoading] = useState(false);
  const [danmakuResponseMeta, setDanmakuResponseMeta] = useState<DanmakuMeta | null>(null);
  const [hasManualSelection, setHasManualSelection] = useState(() => Boolean(loadDanmakuSelection(filmId)));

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
    let currentAdFilterEnabled = readAdFilterEnabled();
    let player: Artplayer | null = null;

    if (!artRef.current) return;
    setHasError(false);

    if (lastPlaybackRef.current.src !== src) {
      lastPlaybackRef.current = { src, time: 0 };
    }
    const effectiveInitialTime =
      lastPlaybackRef.current.src === src && lastPlaybackRef.current.time > 0
        ? lastPlaybackRef.current.time
        : initialTime;

    Artplayer.PLAYBACK_RATE = [0.5, 0.75, 1, 1.25, 1.5, 2, 2.5, 3];
    const isM3U8 = src.includes(".m3u8") || src.includes("m3u8");
    const openPicker = () => {
      if (autoSniffEnabled) setCandidatePanelOpen(true);
    };
    const danmakuCtrl = danmakuEnabled
      ? createDanmakuController({
          playerWidth: artRef.current.clientWidth,
          playerHeight: artRef.current.clientHeight,
          autoSniffEnabled,
          getFilmMeta: () => danmakuMetaRef.current,
          isDisposed: () => disposed,
          getArt: () => player,
          renderStatusDom: ($p, s) => renderDanmakuStatusDom($p, s, autoSniffEnabled ? openPicker : undefined),
          onLoadingChange: setDanmakuLoading,
          onManualSelectionChange: setHasManualSelection,
          onResponseMeta: setDanmakuResponseMeta,
        })
      : null;
    const art = new Artplayer({
      container: artRef.current,
      url: src,
      type: isM3U8 ? "m3u8" : undefined,
      poster: poster || "",
      autoplay,
      theme: "#fa8c16",
      volume: 0.7,
      pip: false,
      autoMini: false,
      setting: true,
      playbackRate: true,
      aspectRatio: true,
      fullscreen: true,
      // 网页全屏和弹幕输入框都创建，窄播放器上由样式按宽度收起（playerLayout.ts）
      fullscreenWeb: true,
      mutex: true,
      backdrop: false,
      playsInline: true,
      autoPlayback: effectiveInitialTime <= 0,
      airplay: true,
      useSSR: typeof window === "undefined",
      settings: [
        createAdFilterSettingItem(currentAdFilterEnabled, (nextEnabled) => {
          currentAdFilterEnabled = nextEnabled;
          localHlsController?.setAdFilterEnabled(nextEnabled);
          adFilterToast?.show({
            text: nextEnabled ? "已开启广告过滤" : "已关闭广告过滤",
            durationMs: 2500,
          });
        }),
      ],
      plugins: danmakuCtrl ? [danmakuCtrl.plugin] : [],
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
    setPlayerRoot(art.template.$player ?? null);
    // 本组件的播放器样式挂在根节点上（网页全屏时根节点会被移出外层容器）
    art.template.$player?.classList.add(styles.artPlayer);
    adFilterToast = createAdFilterToast(art.template.$player, {
      root: styles.adFilterToast,
      visible: styles.adFilterToastVisible,
      warn: styles.adFilterToastWarn,
      icon: styles.adFilterToastIcon,
      text: styles.adFilterToastText,
    });
    // 按播放器显示宽度切换控制条排版（输入框、网页全屏按钮、状态显示位置），尺寸变化时实时切换
    const unbindWidthClass = bindPlayerWidthClass(art, () => danmakuCtrl?.renderStatus());
    if (danmakuCtrl) {
      if (autoSniffEnabled) {
        art.controls.add({
          name: "danmakuSource",
          position: "right",
          index: 5,
          tooltip: "弹幕作品",
          html: danmakuSourceControlHtml(styles.danmakuSourceBtn, styles.danmakuSourceBadge),
          click: () => setCandidatePanelOpen((prev) => !prev),
        });
      }
      art.on("ready", danmakuCtrl.renderStatus);
      // 插件每次改设置都发整份参数：只存用户真正改过的字段；按尺寸换算出来的字号、显示区域不存
      bindDanmakuLayout(
        art,
        danmakuCtrl.danmakuBase,
        (changed) => saveDanmakuSettings(changed as DanmakuSettings),
        (option) => pickDanmakuSettings(option) as Record<string, unknown>,
        (prev, next) => changedDanmakuSettings(prev as DanmakuSettings, next as DanmakuSettings) as Record<string, unknown>,
      );
      art.on("artplayerPluginDanmuku:show", () => saveDanmakuSettings({ visible: true }));
      art.on("artplayerPluginDanmuku:hide", () => saveDanmakuSettings({ visible: false }));
      // 拖动进度后清掉屏幕上正在飞的旧弹幕，新位置之后的弹幕由插件按时间照常发出
      art.on("video:seeking", () => {
        (art.plugins as any)?.artplayerPluginDanmuku?.reset();
      });
    }
    if (art.template?.$video) {
      const v = art.template.$video;
      v.setAttribute("playsinline", "true");
      v.setAttribute("webkit-playsinline", "true");
      v.setAttribute("x5-playsinline", "true");
      v.setAttribute("x5-video-player-type", "h5");
      v.setAttribute("x5-video-player-fullscreen", "false");
    }

    playerRef.current = art;
    const unbindMiniPlayer = bindMiniPlayer(artRef.current, art);

    art.on("ready", () => {
      if (effectiveInitialTime > 0 && !isM3U8) {
        art.currentTime = effectiveInitialTime;
      }
    });
    art.on("video:ended", () => callbacks.current.onEnded?.());
    art.on("video:timeupdate", () => {
      if (art.currentTime > 0) {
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

    // 把视频真实宽高报给外层，用来按「撑满宽度」算播放区高度。
    // 直接监听原生 video 事件：resize 在 HLS 切换清晰度、分辨率变化时也会触发。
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
      art.video.removeEventListener("loadedmetadata", reportVideoSize);
      art.video.removeEventListener("resize", reportVideoSize);
      unbindWidthClass();
      unbindMiniPlayer();
      adFilterToast?.destroy();
      adFilterToast = null;
      localHlsController?.destroy();
      localHlsController = null;
      if (player) {
        if (player.mini) player.mini = false;
        player.destroy(true);
      }
      setPlayerRoot(null);
      playerRef.current = null;
    };
  }, [retryCount, src, danmakuEnabled, autoSniffEnabled]);

  useEffect(() => {
    if (playerRef.current && poster) playerRef.current.poster = poster;
  }, [poster]);

  const handleSelectCandidate = (candidate: DanmakuCandidate) => {
    saveDanmakuSelection(filmId, { animeId: candidate.animeId, animeTitle: candidate.animeTitle });
    setHasManualSelection(true);
    setCandidatePanelOpen(false);
    (playerRef.current?.plugins as any)?.artplayerPluginDanmuku?.load();
  };

  const handleResetAutoMatch = () => {
    clearDanmakuSelection(filmId);
    setHasManualSelection(false);
    setCandidatePanelOpen(false);
    (playerRef.current?.plugins as any)?.artplayerPluginDanmuku?.load();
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
      {autoSniffEnabled && (
        <DanmakuCandidatePanel
          open={candidatePanelOpen}
          loading={danmakuLoading}
          episode={episode}
          meta={danmakuResponseMeta}
          hasManualSelection={hasManualSelection}
          container={playerRoot}
          onSelect={handleSelectCandidate}
          onResetAuto={handleResetAutoMatch}
          onClose={() => setCandidatePanelOpen(false)}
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
              subTitle: styles.resultSubtitle,
              extra: styles.resultExtra,
            }}
            title="视频加载失败"
            subTitle="该视频源可能已失效或受到环境策略限制，请尝试切换播放源或重新加载。"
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
