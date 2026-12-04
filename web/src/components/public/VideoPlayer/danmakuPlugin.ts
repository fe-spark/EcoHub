import type Artplayer from "artplayer";
import artplayerPluginDanmuku from "artplayer-plugin-danmuku";
import { ApiGet, ApiPost } from "@/lib/client-api";
import {
  DEFAULT_FONT_SIZE,
  DEFAULT_MARGIN,
  computeDanmakuLayout,
  smallPlayerScrollOnly,
  toDanmakuPlayItems,
  type DanmakuBase,
} from "./danmakuLayout";
import { loadDanmakuSelection } from "./danmakuSelection";
import { loadDanmakuSettings } from "./danmakuSettings";
import {
  DANMAKU_LOADING_STATUS,
  danmakuLoadedStatus,
  danmakuRequestFailedStatus,
  type DanmakuMeta,
  type DanmakuStatus,
} from "./danmakuStatus";
import { currentPlayerWidthClass } from "./playerLayout";

type DanmakuMode = 0 | 1 | 2;

export interface DanmakuFilmMeta {
  filmId?: string | number;
  filmTitle?: string;
  episode?: number;
}

export interface CreateDanmakuControllerOptions {
  playerWidth: number;
  playerHeight: number;
  autoSniffEnabled: boolean;
  getFilmMeta: () => DanmakuFilmMeta;
  isDisposed: () => boolean;
  getArt: () => Artplayer | null;
  renderStatusDom: ($player: HTMLElement | null | undefined, status: DanmakuStatus | null) => void;
  onLoadingChange: (loading: boolean) => void;
  onManualSelectionChange: (hasManual: boolean) => void;
  onResponseMeta: (meta: DanmakuMeta | null) => void;
}

export function createDanmakuController(opts: CreateDanmakuControllerOptions) {
  const toMode = (m?: number): DanmakuMode => (m === 1 ? 1 : m === 2 ? 2 : 0);
  const sentBeforeLoad: { text: string; time: number; color: string; mode: DanmakuMode }[] = [];
  let listLoaded = false;
  let loadSeq = 0;
  let statusState: DanmakuStatus | null = null;

  const savedDanmaku = loadDanmakuSettings();
  const danmakuBase: DanmakuBase = {
    fontSize: savedDanmaku.fontSize ?? DEFAULT_FONT_SIZE,
    margin: savedDanmaku.margin ?? DEFAULT_MARGIN,
  };
  const initialLayout = computeDanmakuLayout(danmakuBase, opts.playerWidth, opts.playerHeight);

  const renderStatus = () => opts.renderStatusDom(opts.getArt()?.template?.$player, statusState);

  const showStatus = (next: DanmakuStatus) => {
    statusState = next;
    renderStatus();
    const art = opts.getArt();
    if (art && next.tone === "error" && currentPlayerWidthClass(art) === "compact") {
      art.notice.show = next.title;
    }
  };

  const plugin = artplayerPluginDanmuku({
    ...savedDanmaku,
    fontSize: initialLayout.fontSize,
    margin: initialLayout.margin,
    beforeVisible: smallPlayerScrollOnly(() => opts.getArt()?.template?.$player),
    antiOverlap: savedDanmaku.antiOverlap ?? false,
    synchronousPlayback: true,
    width: 0,
    emitter: true,
    danmuku: async () => {
      await Promise.resolve();
      const art = opts.getArt();
      if (!art || opts.isDisposed() || art.isDestroy) return [];

      const seq = ++loadSeq;
      const meta = opts.getFilmMeta();
      let list: ReturnType<typeof toDanmakuPlayItems> = [];
      if (meta.filmId != null && meta.filmId !== "") {
        const selection = loadDanmakuSelection(meta.filmId);
        opts.onManualSelectionChange(Boolean(selection));
        opts.onLoadingChange(true);
        showStatus(DANMAKU_LOADING_STATUS);

        let status: DanmakuStatus;
        try {
          const params: Record<string, string | number> = {
            mid: meta.filmId,
            episode: meta.episode || 1,
            title: meta.filmTitle || "",
          };
          if (selection?.animeId) params.animeId = selection.animeId;
          if (selection?.animeTitle) params.animeTitle = selection.animeTitle;

          const resp = await ApiGet<{ text: string; time: number; color?: string; mode?: number; local?: boolean }[]>(
            "/film/danmaku",
            params,
          );
          if (opts.isDisposed() || art.isDestroy || seq !== loadSeq) return [];
          if (resp.code === 0 && Array.isArray(resp.data)) {
            const respMeta = (resp as { meta?: DanmakuMeta }).meta ?? null;
            opts.onResponseMeta(respMeta);
            list = toDanmakuPlayItems(resp.data);
            status = danmakuLoadedStatus(list.length, respMeta);
            if (
              opts.autoSniffEnabled &&
              respMeta?.networkStatus === "empty" &&
              (respMeta.candidates?.length ?? 0) > 1 &&
              respMeta.networkReason?.includes("多个同名候选")
            ) {
              art.notice.show = "存在多个同名候选，请点击弹幕切换按钮";
            }
          } else {
            status = danmakuRequestFailedStatus(resp.msg);
          }
        } catch (e) {
          if (opts.isDisposed() || art.isDestroy || seq !== loadSeq) return [];
          console.error("加载弹幕失败", e);
          status = danmakuRequestFailedStatus();
        } finally {
          if (!opts.isDisposed() && !art.isDestroy && seq === loadSeq) {
            opts.onLoadingChange(false);
          }
        }
        showStatus(status);
      }

      listLoaded = true;
      const sent = sentBeforeLoad.splice(0);
      return sent.length ? list.concat(sent.map((d) => ({ ...d, time: Math.max(d.time, art.currentTime) }))) : list;
    },
    beforeEmit: async (danmu) => {
      const art = opts.getArt();
      if (!art) return false;
      const meta = opts.getFilmMeta();
      const mid = Number(meta.filmId);
      if (meta.filmId == null || meta.filmId === "" || Number.isNaN(mid)) {
        art.notice.show = "缺少影片信息，无法发送弹幕";
        return false;
      }
      try {
        const resp = await ApiPost("/film/danmaku", {
          mid,
          episode: meta.episode || 1,
          time: danmu.time || 0,
          text: danmu.text,
          color: danmu.color || "#ffffff",
          mode: danmu.mode || 0,
        });
        if (resp.code !== 0) {
          art.notice.show = resp.msg || "发送弹幕失败";
          return false;
        }
        if (!listLoaded) {
          sentBeforeLoad.push({
            text: danmu.text,
            time: danmu.time || art.currentTime,
            color: danmu.color || "#ffffff",
            mode: toMode(danmu.mode),
          });
        }
        return true;
      } catch (e: unknown) {
        const msg = e instanceof Error ? e.message : String(e);
        art.notice.show = "发送弹幕失败: " + msg;
        return false;
      }
    },
  });

  return { plugin, danmakuBase, renderStatus };
}
