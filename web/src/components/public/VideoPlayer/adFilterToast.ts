const DEFAULT_DURATION_MS = 4000;

const OK_ICON_SVG = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10"/><path d="m9 12 2 2 4-4"/></svg>`;
const WARN_ICON_SVG = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><line x1="12" y1="8" x2="12" y2="12"/><line x1="12" y1="16" x2="12.01" y2="16"/></svg>`;

export type AdFilterToastTone = "ok" | "warn";

export interface AdFilterToastClasses {
  root: string;
  visible: string;
  warn: string;
  icon: string;
  text: string;
}

export interface AdFilterToastOptions {
  text: string;
  tone?: AdFilterToastTone;
  durationMs?: number;
  /** 首帧尚未起播时先排队，待 video:playing 后再展示，避免黑屏缓冲期闪过 */
  waitForPlaying?: boolean;
}

export interface AdFilterToastController {
  show: (options: AdFilterToastOptions) => void;
  markPlaying: () => void;
  destroy: () => void;
}

/**
 * 在播放器根节点内挂载独立广告过滤提示条，避免与 Artplayer 默认 2 秒左上角 notice 相互覆盖。
 */
export function createAdFilterToast(
  container: HTMLElement | null | undefined,
  classes: AdFilterToastClasses,
): AdFilterToastController {
  let destroyed = false;
  let hasStartedPlaying = false;
  let hideTimer: ReturnType<typeof setTimeout> | null = null;
  let pending: AdFilterToastOptions | null = null;

  const doc = container?.ownerDocument;
  const rootEl = doc ? doc.createElement("div") : null;
  const iconEl = doc ? doc.createElement("span") : null;
  const textEl = doc ? doc.createElement("span") : null;

  if (container && rootEl && iconEl && textEl) {
    rootEl.className = classes.root;
    rootEl.setAttribute("role", "status");
    rootEl.setAttribute("aria-live", "polite");

    iconEl.className = classes.icon;
    textEl.className = classes.text;

    rootEl.appendChild(iconEl);
    rootEl.appendChild(textEl);
    container.appendChild(rootEl);
  }

  const clearTimer = () => {
    if (hideTimer !== null) {
      clearTimeout(hideTimer);
      hideTimer = null;
    }
  };

  const renderNow = ({
    text,
    tone = "ok",
    durationMs = DEFAULT_DURATION_MS,
  }: AdFilterToastOptions) => {
    if (destroyed || !rootEl || !iconEl || !textEl) return;
    clearTimer();

    iconEl.innerHTML = tone === "warn" ? WARN_ICON_SVG : OK_ICON_SVG;
    textEl.textContent = text;
    rootEl.classList.toggle(classes.warn, tone === "warn");
    rootEl.classList.add(classes.visible);

    hideTimer = setTimeout(() => {
      hideTimer = null;
      if (!destroyed) {
        rootEl.classList.remove(classes.visible);
      }
    }, durationMs);
  };

  return {
    show: (options: AdFilterToastOptions) => {
      if (destroyed) return;
      if (options.waitForPlaying && !hasStartedPlaying) {
        pending = options;
        return;
      }
      pending = null;
      renderNow(options);
    },
    markPlaying: () => {
      if (destroyed) return;
      hasStartedPlaying = true;
      if (pending) {
        const next = pending;
        pending = null;
        renderNow(next);
      }
    },
    destroy: () => {
      destroyed = true;
      pending = null;
      clearTimer();
      rootEl?.remove();
    },
  };
}
