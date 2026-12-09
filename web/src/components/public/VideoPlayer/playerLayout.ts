/**
 * 播放器按自身显示宽度（不是浏览器标识、也不是窗口宽度）分三档排版。
 *
 * - compact  < 560px：手机竖屏（360–430px）和很窄的窗口。控制条放下播放、音量、时间、弹幕开关/设置、
 *   设置、全屏后，输入框只剩不到 110px（480px 宽时约 30px，发送按钮还会伸出播放器）：
 *   收起弹幕输入框和网页全屏按钮，加载状态改为弹幕开关上的小圆点（悬停看说明），
 *   失败时再用一次简短提示。
 * - medium   560–767px：手机横屏、平板竖屏、窄窗口。收起网页全屏按钮、按钮收窄，输入框约 110–300px，
 *   随控制条收窄；画面半屏只有五到八行，顶部/底部固定弹幕按滚动显示，统一避让。
 * - wide     ≥ 768px：桌面完整布局。
 *
 * 768 与播放页本身切换移动端排版的断点一致；560 是按钮收窄后输入框还能留出约 110px 的最窄宽度。
 * 尺寸变化（拖窗口、旋转、全屏、网页全屏、侧栏开合）时实时重算。
 */
export type PlayerWidthClass = "compact" | "medium" | "wide";

export const COMPACT_BELOW = 560;
export const WIDE_FROM = 768;

export function playerWidthClass(width: number): PlayerWidthClass {
  if (width > 0 && width < COMPACT_BELOW) return "compact";
  if (width > 0 && width < WIDE_FROM) return "medium";
  return "wide";
}

interface ArtLike {
  template: { $player?: HTMLElement };
  on(name: string, fn: (...args: any[]) => void): unknown;
}

/**
 * 把档位写到播放器根节点的 data-ecohub-width 上（样式按它切换），档位变了时回调。
 * 返回取消监听的函数。
 */
export function bindPlayerWidthClass(
  art: ArtLike,
  onChange?: (cls: PlayerWidthClass, prev: PlayerWidthClass | null) => void,
): () => void {
  let current: PlayerWidthClass | null = null;
  const update = () => {
    const $p = art.template.$player;
    if (!$p) return;
    // 播放器高度跟着视频比例变（超宽视频最低只有 180px），弹幕设置面板按它限制最大高度
    $p.style.setProperty("--ecohub-player-height", `${$p.clientHeight}px`);
    const next = playerWidthClass($p.clientWidth);
    if (next === current) return;
    const prev = current;
    current = next;
    $p.dataset.ecohubWidth = next;
    onChange?.(next, prev);
  };
  for (const name of ["ready", "resize", "fullscreen", "fullscreenWeb"]) art.on(name, update);
  let ro: ResizeObserver | null = null;
  if (typeof ResizeObserver !== "undefined" && art.template.$player) {
    ro = new ResizeObserver(update);
    ro.observe(art.template.$player);
    art.on("destroy", () => ro?.disconnect());
  }
  update();
  return () => ro?.disconnect();
}

export function currentPlayerWidthClass(art: ArtLike): PlayerWidthClass {
  return playerWidthClass(art.template.$player?.clientWidth || 0);
}

interface MiniArtLike {
  fullscreen: boolean;
  fullscreenWeb: boolean;
  mini: boolean;
  playing: boolean;
}

/**
 * 监听滚动与容器可视区域变化，在宽屏页面滚出视口时自动切换迷你小窗，并返回清理函数。
 */
export function bindMiniPlayer(
  container: HTMLElement | null | undefined,
  art: MiniArtLike,
): () => void {
  if (!container) return () => {};

  let miniRafId = 0;
  const updateMiniState = () => {
    // 小窗只在宽屏页面上用：窄窗口、手机上小窗会盖住大半页面。按当前窗口宽度实时判断
    if (art.fullscreen || art.fullscreenWeb || window.innerWidth < WIDE_FROM) {
      if (art.mini) art.mini = false;
      return;
    }
    const rect = container.getBoundingClientRect();
    if (rect.bottom < 100) {
      if (art.playing && !art.mini) art.mini = true;
    } else if (rect.top > -50) {
      if (art.mini) art.mini = false;
    }
  };

  const scheduleMiniCheck = () => {
    if (miniRafId) return;
    miniRafId = requestAnimationFrame(() => {
      miniRafId = 0;
      updateMiniState();
    });
  };

  window.addEventListener("scroll", scheduleMiniCheck, { passive: true });
  window.addEventListener("resize", scheduleMiniCheck);

  let miniObserver: IntersectionObserver | null = null;
  if (typeof IntersectionObserver !== "undefined") {
    miniObserver = new IntersectionObserver(scheduleMiniCheck, {
      root: null,
      rootMargin: "100px 0px 100px 0px",
      threshold: [0, 0.01, 1],
    });
    miniObserver.observe(container);
  }
  scheduleMiniCheck();

  return () => {
    if (miniRafId) cancelAnimationFrame(miniRafId);
    window.removeEventListener("scroll", scheduleMiniCheck);
    window.removeEventListener("resize", scheduleMiniCheck);
    miniObserver?.disconnect();
  };
}

interface LiveArtLike {
  fullscreen: boolean;
  controls: {
    playAndPause?: HTMLElement;
    remove: (name: string) => void;
  };
  setting?: {
    show: boolean;
  };
  template: {
    $video?: HTMLVideoElement;
  };
  emit: (name: string, ...args: any[]) => unknown;
}

export interface LiveModeOptions {
  dbclickTime?: number;
  dbclickFullscreen?: boolean;
}

/**
 * 纯直播模式：移除底部播放/暂停按钮，拦截起播后的画面单击暂停（保留双击全屏与显隐控制条）。
 */
export function bindLivePlaybackMode(
  art: LiveArtLike,
  options?: LiveModeOptions,
): () => void {
  if (art.controls.playAndPause) {
    art.controls.remove("playAndPause");
  }

  const video = art.template.$video;
  if (!video) return () => {};

  const dbclickTime = options?.dbclickTime ?? 300;
  const dbclickFullscreen = options?.dbclickFullscreen ?? true;
  let clickTimes: number[] = [];

  const onVideoClickCapture = (event: MouseEvent) => {
    // 尚未起播（如自动播放被浏览器策略拦截）时放行，保留点击画面直接起播能力
    if (video.paused) return;
    event.stopImmediatePropagation();
    const now = Date.now();
    clickTimes = clickTimes.filter((t) => now - t <= dbclickTime);
    clickTimes.push(now);
    if (clickTimes.length >= 2) {
      clickTimes = [];
      art.emit("dblclick", event);
      const isCoarsePointer =
        typeof window !== "undefined" &&
        typeof window.matchMedia === "function" &&
        window.matchMedia("(pointer: coarse)").matches;
      if (dbclickFullscreen && !isCoarsePointer) {
        art.fullscreen = !art.fullscreen;
      }
      return;
    }
    art.emit("click", event);
    if (art.setting?.show) {
      art.setting.show = false;
    }
  };

  video.addEventListener("click", onVideoClickCapture, true);
  return () => {
    video.removeEventListener("click", onVideoClickCapture, true);
  };
}
