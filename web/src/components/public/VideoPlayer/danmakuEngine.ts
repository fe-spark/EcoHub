import {
  danmakuScrollDuration,
  type DanmakuPlayItem,
  type Size,
} from "./danmakuLayout";
import {
  compareDanmakuEmitPriority,
  danmakuDepthAlpha,
  danmakuDepthLayer,
  normalizeFontScale,
  parallaxSpeedFactor,
} from "./danmakuParallax";
import type { DanmakuMode } from "./danmakuPlacement";
import {
  advanceActiveDanmakus,
  applyEmittedDanmaku,
  buildVisibleMetrics,
  collectWindowDanmakus,
  countActiveLayers,
  createActiveDanmaku,
  drawSortedDanmakus,
  insertDanmakuByTime,
  pickStalledRefillCandidate,
  placeDanmakuInViewport,
  rebalanceActiveDanmakus,
  resolveViewportBounds,
  shiftScrollBoundsOnResize,
  toVisibleDanmakuMetric,
  type ActiveDanmaku,
} from "./danmakuQueue";
import { DanmakuSpritePool, measureDanmakuText } from "./danmakuSprite";

export type { DanmakuMode } from "./danmakuPlacement";

export interface DanmakuEngineConfig {
  visible: boolean;
  opacity: number;
  fontSize: number;
  speed: number;
  margin: [Size, Size];
  modes: DanmakuMode[];
  antiOverlap: boolean;
  synchronousPlayback: boolean;
}

export interface DanmakuCanvasEngineOptions {
  container: HTMLElement;
  getCurrentTime: () => number;
  getPlaybackRate: () => number;
  config: DanmakuEngineConfig;
}

const MAX_DPR = 2;
const LARGE_VIEWPORT_MAX_DPR = 1.5;
const MAX_EMITS_PER_FRAME = 4;
const MAX_READY_QUEUE = 24;

/**
 * 纯 Canvas 弹幕渲染引擎：
 * - 单 HiDPI `<canvas>` + 离屏位图精灵池（每条弹幕入场仅光栅化一次）
 * - 分层视差：大字前景快且实、小字远景慢且柔，同层避让而跨层交错
 * - 绘制序：白色 < 彩色 < 自己发送的带边框弹幕，同层内字号升序
 */
export class DanmakuCanvasEngine {
  private container: HTMLElement;
  private canvas: HTMLCanvasElement;
  private ctx: CanvasRenderingContext2D | null;
  private measureCtx: CanvasRenderingContext2D | null = null;
  private spritePool = new DanmakuSpritePool();
  private getCurrentTime: () => number;
  private getPlaybackRate: () => number;
  private cfg: DanmakuEngineConfig;

  private waitList: ActiveDanmaku[] = [];
  private readyList: ActiveDanmaku[] = [];
  private emitList: ActiveDanmaku[] = [];
  private stopList: ActiveDanmaku[] = [];
  private drawList: ActiveDanmaku[] = [];

  private rafId: number | null = null;
  private lastFrameTime = 0;
  private lastScanTime = -1;
  private lastVideoTime = -1;
  private stalledSec = 0;
  private stalledCooldown = 0;
  private stalledCursor = 0;
  private stopped = false;
  private disposed = false;
  private hasDrawn = false;
  private cw = 0;
  private ch = 0;
  private dpr = 1;

  constructor(opts: DanmakuCanvasEngineOptions) {
    this.container = opts.container;
    this.getCurrentTime = opts.getCurrentTime;
    this.getPlaybackRate = opts.getPlaybackRate;
    this.cfg = { ...opts.config };

    this.canvas = document.createElement("canvas");
    this.canvas.style.cssText =
      "position:absolute;inset:0;width:100%;height:100%;pointer-events:none;display:block;transform:translateZ(0);will-change:transform;";
    this.canvas.style.opacity = String(this.cfg.opacity);
    this.container.style.contain = "layout paint style";
    this.container.textContent = "";
    this.container.appendChild(this.canvas);
    this.ctx = this.canvas.getContext("2d");
  }

  setDanmakus(items: DanmakuPlayItem[]): void {
    this.waitList = [];
    for (let i = 0; i < items.length; i++) {
      this.enqueue(items[i], false);
    }
    this.waitList.sort((a, b) => a.time - b.time);
    this.reset();
  }

  emitLive(item: DanmakuPlayItem & { border?: boolean }): void {
    this.enqueue(item, true);
  }

  updateConfig(patch: Partial<DanmakuEngineConfig>): void {
    const prevFontSize = this.cfg.fontSize;
    const prevVisible = this.cfg.visible;
    const prevMargin = this.cfg.margin;
    this.cfg = { ...this.cfg, ...patch };
    this.canvas.style.opacity = String(this.cfg.opacity);
    const marginChanged =
      patch.margin !== undefined &&
      (patch.margin[0] !== prevMargin[0] || patch.margin[1] !== prevMargin[1]);
    // 关闭弹幕时停止 rAF 并清空在途精灵；重新开启时恢复调度
    if (!this.cfg.visible) {
      this.cancelTick();
      if (prevVisible) this.reset();
      else this.renderFrame();
      return;
    }
    if (!prevVisible && !this.stopped && !this.disposed) {
      this.lastFrameTime = performance.now();
      if (this.rafId === null) this.scheduleTick();
    }
    if (patch.fontSize !== undefined && patch.fontSize !== prevFontSize) {
      this.reset();
    } else {
      if (marginChanged) this.rebalanceMargin();
      this.renderFrame();
    }
  }

  start(): void {
    if (this.disposed) return;
    this.stopped = false;
    this.transferStateList(this.stopList, this.emitList, "emit");
    this.lastFrameTime = performance.now();
    if (this.cfg.visible && this.rafId === null) {
      this.scheduleTick();
    }
  }

  stop(): void {
    this.stopped = true;
    this.transferStateList(this.emitList, this.stopList, "stop");
    this.cancelTick();
    this.renderFrame();
  }

  private cancelTick(): void {
    if (this.rafId !== null) {
      window.cancelAnimationFrame(this.rafId);
      this.rafId = null;
    }
  }

  private transferStateList(
    from: ActiveDanmaku[],
    to: ActiveDanmaku[],
    state: "emit" | "stop",
  ): void {
    if (from.length === 0) return;
    for (let i = 0; i < from.length; i++) {
      from[i].$state = state;
      to.push(from[i]);
    }
    from.length = 0;
  }

  reset(): void {
    for (let i = 0; i < this.waitList.length; i++) {
      const d = this.waitList[i];
      this.recycleSprite(d);
      d.$state = "wait";
      d.$restTime = 0;
      d.$span = 0;
    }
    this.readyList.length = 0;
    this.emitList.length = 0;
    this.stopList.length = 0;
    this.lastScanTime = -1;
    this.lastVideoTime = -1;
    this.stalledSec = 0;
    this.stalledCooldown = 0;
    this.stalledCursor = 0;
    this.renderFrame();
  }

  resize(): void {
    const prevW = this.cw;
    const prevH = this.ch;
    this.syncCanvasSize(true);
    if (this.cw > 0 && prevW > 0 && this.cw !== prevW) {
      shiftScrollBoundsOnResize(this.emitList, this.cw);
      shiftScrollBoundsOnResize(this.stopList, this.cw);
    }
    if (this.ch > 0 && prevH > 0 && this.ch !== prevH) {
      this.rebalanceMargin();
    }
    this.renderFrame();
  }

  destroy(): void {
    this.disposed = true;
    this.stop();
    this.waitList.length = 0;
    this.readyList.length = 0;
    this.emitList.length = 0;
    this.stopList.length = 0;
    this.spritePool.clear();
    this.drawList.length = 0;
    this.canvas.remove();
  }

  private enqueue(item: DanmakuPlayItem & { border?: boolean }, binaryInsert: boolean): void {
    const d = createActiveDanmaku(item, this.getCurrentTime() + 0.4);
    if (!d) return;
    if (!binaryInsert) {
      this.waitList.push(d);
      return;
    }
    insertDanmakuByTime(this.waitList, d);
  }

  private scheduleTick(): void {
    this.rafId = window.requestAnimationFrame(() => {
      this.rafId = null;
      if (this.stopped || this.disposed || !this.cfg.visible) return;

      const now = performance.now();
      const dt = this.lastFrameTime ? Math.min(0.05, Math.max(0, (now - this.lastFrameTime) / 1000)) : 0;
      this.lastFrameTime = now;

      this.step(dt);

      if (!this.stopped && !this.disposed && this.cfg.visible) {
        this.scheduleTick();
      }
    });
  }

  private step(dt: number): void {
    advanceActiveDanmakus(this.emitList, dt, (d) => this.recycleSprite(d));

    if (this.syncCanvasSize() && this.cw > 0 && this.ch > 0) {
      const currentTime = this.getCurrentTime();
      if (Math.abs(currentTime - this.lastVideoTime) > 0.02) {
        this.lastVideoTime = currentTime;
        this.stalledSec = 0;
        this.stalledCooldown = 0;
      } else {
        this.stalledSec += dt;
      }

      const candidates = collectWindowDanmakus(
        this.waitList,
        this.readyList,
        currentTime,
        this.lastScanTime,
      );
      this.lastScanTime = currentTime;

      let bounds: ReturnType<typeof resolveViewportBounds> | null = null;
      let layerCounts: [number, number, number, number] | null = null;
      if (candidates.length === 0 && this.stalledSec >= 0.6) {
        this.stalledCooldown -= dt;
        if (this.stalledCooldown <= 0) {
          bounds = resolveViewportBounds(this.cw, this.ch, this.cfg.margin);
          layerCounts = countActiveLayers(this.emitList);
          const refill = pickStalledRefillCandidate({
            waitList: this.waitList,
            emitList: this.emitList,
            currentTime,
            cursor: this.stalledCursor,
            enabledModes: this.cfg.modes,
            layerCounts,
            layerCaps: bounds.layerCaps,
          });
          if (refill) {
            this.stalledCursor = refill.nextCursor;
            this.stalledCooldown = refill.intervalSec;
            candidates.push(refill.item);
          } else {
            this.stalledCooldown = 0.5;
          }
        }
      }
      if (candidates.length > 0) {
        const { scrollOnly, marginTop, marginBottom, layerCaps } =
          bounds ?? resolveViewportBounds(this.cw, this.ch, this.cfg.margin);
        const rate = this.getPlaybackRate();
        const scrollDuration = danmakuScrollDuration(
          this.cfg.speed,
          this.cw,
          rate,
          this.cfg.synchronousPlayback,
        );
        const fixedDuration = Math.min(
          this.cfg.speed / (this.cfg.synchronousPlayback && rate > 0 ? rate : 1),
          5,
        );

        // 同帧内按前景/彩色优先排序，并按各景深层独立配额限流，防止大字挤占小字空间
        if (candidates.length > 1) candidates.sort(compareDanmakuEmitPriority);
        if (!layerCounts) layerCounts = countActiveLayers(this.emitList);
        const baseVelocity = (this.cw + this.cfg.fontSize * 8) / Math.max(0.5, scrollDuration);
        const visibles = buildVisibleMetrics(this.emitList, this.cw);

        let emittedThisFrame = 0;
        for (let i = 0; i < candidates.length; i++) {
          const d = candidates[i];
          if (!d.border && !this.cfg.modes.includes(d.mode)) {
            d.$state = "done";
            continue;
          }
          if (!d.border && emittedThisFrame >= MAX_EMITS_PER_FRAME) {
            if (Math.abs(currentTime - d.time) <= 0.5 && this.readyList.length < MAX_READY_QUEUE) {
              d.$state = "ready";
              this.readyList.push(d);
            } else {
              d.$state = "done";
            }
            continue;
          }
          d.renderMode = scrollOnly && d.mode !== 0 ? 0 : d.mode;
          const scale = normalizeFontScale(d.fontScale);
          const layer = danmakuDepthLayer(scale);
          if (!d.border && layerCounts[layer] >= layerCaps[layer]) {
            d.$state = "done";
            continue;
          }
          const fontPx = Math.max(14, Math.round(this.cfg.fontSize * scale));
          if (!this.measureCtx) {
            this.measureCtx = document.createElement("canvas").getContext("2d");
          }
          const box = measureDanmakuText(this.measureCtx, d.text, fontPx, d.border);
          if (box.width <= 0) {
            d.$state = "done";
            continue;
          }
          const distance = this.cw + box.width;
          const velocity = baseVelocity * parallaxSpeedFactor(scale);
          const restTime =
            d.renderMode === 0 ? distance / Math.max(1, velocity) : Math.max(0.5, fixedDuration);
          const top = placeDanmakuInViewport({
            danmu: d,
            layer,
            height: box.height,
            speed: distance / Math.max(0.001, restTime),
            visibles,
            cw: this.cw,
            ch: this.ch,
            baseFontSize: this.cfg.fontSize,
            marginTop,
            marginBottom,
            antiOverlap: this.cfg.antiOverlap,
          });

          if (top !== undefined) {
            const painted = this.spritePool.paint({
              text: d.text,
              color: d.color,
              fontPx,
              boxW: box.width,
              boxH: box.height,
              dpr: this.dpr || 1,
              border: d.border,
            });
            applyEmittedDanmaku({
              danmu: d,
              cw: this.cw,
              boxW: box.width,
              boxH: box.height,
              restTime,
              top,
              fontPx,
              layer,
              alpha: danmakuDepthAlpha({ border: d.border, color: d.color, fontScale: scale }),
              painted,
            });
            this.emitList.push(d);
            emittedThisFrame += 1;
            layerCounts[layer] += 1;
            visibles.push(toVisibleDanmakuMetric(d, this.cw));
          } else if (Math.abs(currentTime - d.time) > 0.3 || this.readyList.length >= MAX_READY_QUEUE) {
            d.$state = "done";
          } else {
            d.$state = "ready";
            this.readyList.push(d);
          }
        }
      }
    }

    this.renderFrame();
  }

  /** 显示区或视口高度变更时，立即将已在屏（含暂停态）弹幕重排至新区域并裁剪超额条目 */
  private rebalanceMargin(): void {
    if (!this.syncCanvasSize(true) || this.cw <= 0 || this.ch <= 0) return;
    const list = this.stopped ? this.stopList : this.emitList;
    if (list.length === 0) return;
    const kept = rebalanceActiveDanmakus({
      list,
      cw: this.cw,
      ch: this.ch,
      baseFontSize: this.cfg.fontSize,
      margin: this.cfg.margin,
      antiOverlap: this.cfg.antiOverlap,
      onDrop: (d) => {
        d.$state = "done";
        this.recycleSprite(d);
      },
    });
    if (this.stopped) this.stopList = kept;
    else this.emitList = kept;
  }

  private recycleSprite(d: ActiveDanmaku): void {
    if (d.$sprite) {
      this.spritePool.release(d.$sprite);
      d.$sprite = null;
    }
  }

  private syncCanvasSize(forceMeasure = false): boolean {
    if (!forceMeasure && this.cw > 0 && this.ch > 0) return true;
    const w = this.container.clientWidth || 0;
    const h = this.container.clientHeight || 0;
    const rawDpr = typeof window !== "undefined" ? window.devicePixelRatio || 1 : 1;
    const dprCap = w * h > 1_000_000 ? LARGE_VIEWPORT_MAX_DPR : MAX_DPR;
    const dpr = Math.min(rawDpr, dprCap);
    if (w <= 0 || h <= 0) return false;
    if (w !== this.cw || h !== this.ch || dpr !== this.dpr) {
      this.cw = w;
      this.ch = h;
      this.dpr = dpr;
      this.canvas.width = Math.round(w * dpr);
      this.canvas.height = Math.round(h * dpr);
      this.hasDrawn = false;
    }
    return true;
  }

  private clearCanvas(): void {
    if (!this.hasDrawn || !this.ctx) return;
    this.ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    this.ctx.clearRect(0, 0, this.cw, this.ch);
    this.hasDrawn = false;
  }

  private renderFrame(): void {
    if (!this.syncCanvasSize() || !this.ctx) return;
    if (!this.cfg.visible) {
      this.clearCanvas();
      return;
    }

    const list = this.stopped ? this.stopList : this.emitList;
    this.drawList.length = 0;
    for (let i = 0; i < list.length; i++) {
      const d = list[i];
      if (d.$sprite && this.cfg.modes.includes(d.mode)) {
        this.drawList.push(d);
      }
    }
    if (this.drawList.length === 0) {
      this.clearCanvas();
      return;
    }

    this.ctx.setTransform(this.dpr, 0, 0, this.dpr, 0, 0);
    this.ctx.clearRect(0, 0, this.cw, this.ch);
    this.hasDrawn = true;
    drawSortedDanmakus(this.ctx, this.drawList, this.cw, this.dpr);
  }
}
