import type Artplayer from "artplayer";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { DanmakuCanvasEngine, type DanmakuMode } from "./engine";
import {
  DEFAULT_FONT_SIZE,
  DEFAULT_MARGIN,
  effectiveFontSize,
  toDanmakuPlayItems,
  type DanmakuBase,
} from "./layout";
import {
  loadDanmakuSelection,
  resolveDanmakuSettings,
  saveDanmakuSettings,
  type DanmakuSettings,
  type ResolvedDanmakuSettings,
} from "./config";
import {
  DANMAKU_LOADING_STATUS,
  danmakuLoadedStatus,
  danmakuRequestFailedStatus,
  type DanmakuAnimeRef,
  type DanmakuMeta,
  type DanmakuStatus,
} from "./status";
import { currentPlayerWidthClass } from "../playerLayout";

export interface DanmakuFilmMeta {
  filmId?: string | number;
  filmTitle?: string;
  episode?: number;
  totalEpisodes?: number;
}

export interface DanmakuControllerState {
  loading: boolean;
  loadingTarget: DanmakuAnimeRef | null;
  hasManualSelection: boolean;
  meta: DanmakuMeta | null;
  status: DanmakuStatus | null;
  settings: ResolvedDanmakuSettings;
}

export interface CreateDanmakuControllerOptions {
  art: Artplayer;
  autoSniffEnabled: boolean;
  getFilmMeta: () => DanmakuFilmMeta;
  onStateChange: (state: DanmakuControllerState) => void;
}

export interface DanmakuController {
  reload: (options?: { refresh?: boolean }) => void;
  updateSettings: (patch: DanmakuSettings) => void;
  sendDanmaku: (input: { text: string; color: string; mode: DanmakuMode }) => Promise<boolean>;
  destroy: () => void;
}

/**
 * 弹幕业务控制器：串联接口拉取/发送、本地选片与显示设置持久化、尺寸适配以及 Canvas 引擎调度。
 */
export function createDanmakuController(opts: CreateDanmakuControllerOptions): DanmakuController {
  const { art, autoSniffEnabled, getFilmMeta, onStateChange } = opts;
  const sentBeforeLoad: { text: string; time: number; color: string; mode: DanmakuMode }[] = [];

  let disposed = false;
  let listLoaded = false;
  let isLoading = false;
  let loadSeq = 0;
  let settings = resolveDanmakuSettings();
  const baseLayout: DanmakuBase = {
    fontSize: settings.fontSize ?? DEFAULT_FONT_SIZE,
    margin: settings.margin ?? DEFAULT_MARGIN,
  };

  let state: DanmakuControllerState = {
    loading: false,
    loadingTarget: null,
    hasManualSelection: Boolean(loadDanmakuSelection(getFilmMeta().filmId)),
    meta: null,
    status: null,
    settings,
  };

  const emitState = (patch: Partial<DanmakuControllerState>) => {
    if (disposed) return;
    state = { ...state, ...patch };
    onStateChange(state);
  };

  const playerSize = () => {
    const $p = art.template?.$player;
    return { w: $p?.clientWidth || 0, h: $p?.clientHeight || 0 };
  };

  const initialSize = playerSize();
  const engine = new DanmakuCanvasEngine({
    container: art.template.$danmuku,
    getCurrentTime: () => art.currentTime || 0,
    getPlaybackRate: () => Number(art.playbackRate) || 1,
    config: {
      visible: settings.visible,
      opacity: settings.opacity,
      fontSize: effectiveFontSize(baseLayout.fontSize, initialSize.w, initialSize.h),
      speed: settings.speed,
      margin: baseLayout.margin,
      modes: settings.modes,
      antiOverlap: settings.antiOverlap,
      synchronousPlayback: settings.synchronousPlayback,
    },
  });

  let lastSizeKey = `${initialSize.w}x${initialSize.h}`;
  const syncLayout = () => {
    if (disposed || art.isDestroy) return;
    const { w, h } = playerSize();
    if (!w || !h) return;
    const sizeKey = `${w}x${h}`;
    if (lastSizeKey !== sizeKey) {
      lastSizeKey = sizeKey;
      engine.resize();
    }
    engine.updateConfig({ fontSize: effectiveFontSize(baseLayout.fontSize, w, h) });
  };

  const onSeeking = () => engine.reset();
  const onResize = () => syncLayout();

  art.on("video:seeking", onSeeking);
  for (const ev of ["ready", "resize", "fullscreen", "fullscreenWeb"]) {
    art.on(ev, onResize);
  }

  let ro: ResizeObserver | null = null;
  let layoutRaf = 0;
  if (typeof ResizeObserver !== "undefined" && art.template.$player) {
    ro = new ResizeObserver(() => {
      if (layoutRaf) return;
      layoutRaf = requestAnimationFrame(() => {
        layoutRaf = 0;
        syncLayout();
      });
    });
    ro.observe(art.template.$player);
  }

  let lastFilmId: string | number | undefined;
  let lastResponseMeta: DanmakuMeta | null = null;
  let lastHadSelection = state.hasManualSelection;

  const load = async (refresh = false) => {
    if (disposed || art.isDestroy) return;
    const seq = ++loadSeq;
    const meta = getFilmMeta();
    let list: ReturnType<typeof toDanmakuPlayItems> = [];

    if (meta.filmId != null && meta.filmId !== "") {
      const sameFilm = lastFilmId === meta.filmId;
      lastFilmId = meta.filmId;
      const prevMeta = sameFilm ? lastResponseMeta : null;
      const selection = loadDanmakuSelection(meta.filmId);
      const loadingTarget: DanmakuAnimeRef | null = selection
        ? { animeId: selection.animeId, animeTitle: selection.animeTitle }
        : !lastHadSelection && (prevMeta?.matchedAnimeId || prevMeta?.matchedAnime)
          ? { animeId: prevMeta.matchedAnimeId, animeTitle: prevMeta.matchedAnime }
          : null;
      lastHadSelection = Boolean(selection);
      isLoading = true;
      emitState({
        loading: true,
        loadingTarget,
        hasManualSelection: lastHadSelection,
        status: DANMAKU_LOADING_STATUS,
      });

      const markRequestError = (reason?: string): DanmakuStatus => {
        const message = reason || "未知原因";
        const errMeta: DanmakuMeta = {
          local: 0,
          network: 0,
          networkStatus: "error",
          networkReason: message,
          candidates: prevMeta?.candidates,
          matchedAnime: prevMeta?.matchedAnime,
          matchedAnimeId: prevMeta?.matchedAnimeId,
        };
        lastResponseMeta = errMeta;
        emitState({ meta: errMeta });
        return danmakuRequestFailedStatus(message);
      };

      let nextStatus: DanmakuStatus;
      try {
        const params: Record<string, string | number> = {
          mid: meta.filmId,
          episode: meta.episode || 1,
          title: meta.filmTitle || "",
        };
        if (meta.totalEpisodes && meta.totalEpisodes > 0) {
          params.totalEpisodes = meta.totalEpisodes;
        }
        if (selection?.animeId) params.animeId = selection.animeId;
        if (selection?.animeTitle) params.animeTitle = selection.animeTitle;
        if (refresh) params.refresh = 1;

        const resp = await ApiGet<
          { text: string; time: number; color?: string; mode?: number; local?: boolean }[]
        >("/film/danmaku", params);

        if (disposed || art.isDestroy || seq !== loadSeq) return;
        if (resp.code === 0 && Array.isArray(resp.data)) {
          const respMeta = (resp as { meta?: DanmakuMeta }).meta ?? null;
          lastResponseMeta = respMeta;
          emitState({ meta: respMeta });
          list = toDanmakuPlayItems(resp.data);
          nextStatus = danmakuLoadedStatus(list.length, respMeta);
          if (
            autoSniffEnabled &&
            respMeta?.networkStatus === "empty" &&
            (respMeta.candidates?.length ?? 0) > 1 &&
            respMeta.networkReason?.includes("多个同名候选")
          ) {
            art.notice.show = "存在多个同名候选，请点击弹幕切换按钮";
          }
        } else {
          nextStatus = markRequestError(resp.msg);
        }
      } catch (e) {
        if (disposed || art.isDestroy || seq !== loadSeq) return;
        console.error("加载弹幕失败", e);
        nextStatus = markRequestError(e instanceof Error ? e.message : "");
      } finally {
        if (!disposed && !art.isDestroy && seq === loadSeq) {
          isLoading = false;
        }
      }

      if (nextStatus.tone === "error" && currentPlayerWidthClass(art) === "compact") {
        art.notice.show = nextStatus.title;
      }
      emitState({ loading: false, loadingTarget: null, status: nextStatus });
    }

    listLoaded = true;
    const sent = sentBeforeLoad.splice(0);
    const merged = sent.length
      ? list.concat(sent.map((d) => ({ ...d, time: Math.max(d.time, art.currentTime || 0) })))
      : list;
    engine.setDanmakus(merged);
    engine.start();
  };

  const reload = (options?: { refresh?: boolean }) => {
    if (disposed || art.isDestroy || isLoading) return;
    void load(Boolean(options?.refresh));
  };

  const updateSettings = (patch: DanmakuSettings) => {
    if (disposed) return;
    saveDanmakuSettings(patch);
    settings = resolveDanmakuSettings({ ...settings, ...patch });
    if (patch.fontSize !== undefined) baseLayout.fontSize = settings.fontSize;
    if (patch.margin !== undefined) baseLayout.margin = settings.margin;

    const { w, h } = playerSize();
    engine.updateConfig({
      visible: settings.visible,
      opacity: settings.opacity,
      fontSize: effectiveFontSize(baseLayout.fontSize, w, h),
      speed: settings.speed,
      margin: baseLayout.margin,
      modes: settings.modes,
      antiOverlap: settings.antiOverlap,
      synchronousPlayback: settings.synchronousPlayback,
    });
    emitState({ settings });
  };

  const sendDanmaku = async (input: {
    text: string;
    color: string;
    mode: DanmakuMode;
  }): Promise<boolean> => {
    const text = input.text.trim();
    if (!text || disposed || art.isDestroy) return false;
    const meta = getFilmMeta();
    const mid = Number(meta.filmId);
    if (meta.filmId == null || meta.filmId === "" || Number.isNaN(mid)) {
      art.notice.show = "缺少影片信息，无法发送弹幕";
      return false;
    }

    const currentTime = art.currentTime || 0;
    try {
      const resp = await ApiPost("/film/danmaku", {
        mid,
        episode: meta.episode || 1,
        time: currentTime,
        text,
        color: input.color || "#ffffff",
        mode: input.mode,
      });
      if (disposed || art.isDestroy) return false;
      if (resp.code !== 0) {
        art.notice.show = resp.msg || "发送弹幕失败";
        return false;
      }
      if (!listLoaded) {
        sentBeforeLoad.push({ text, time: currentTime, color: input.color, mode: input.mode });
      } else {
        engine.emitLive({
          text,
          time: currentTime,
          color: input.color || "#ffffff",
          mode: input.mode,
          border: true,
        });
      }
      return true;
    } catch (e: unknown) {
      if (disposed || art.isDestroy) return false;
      art.notice.show = `发送弹幕失败: ${e instanceof Error ? e.message : String(e)}`;
      return false;
    }
  };

  const destroy = () => {
    if (disposed) return;
    disposed = true;
    if (layoutRaf) cancelAnimationFrame(layoutRaf);
    ro?.disconnect();
    art.off("video:seeking", onSeeking);
    for (const ev of ["ready", "resize", "fullscreen", "fullscreenWeb"]) {
      art.off(ev, onResize);
    }
    engine.destroy();
  };

  onStateChange(state);
  void load();

  return { reload, updateSettings, sendDanmaku, destroy };
}
