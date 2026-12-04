const FONT_FAMILY = 'SimHei, "Microsoft JhengHei", Arial, Helvetica, sans-serif';
const MAX_SPRITE_POOL = 80;

export interface PaintedDanmakuSprite {
  canvas: HTMLCanvasElement;
  pad: number;
  spriteW: number;
  spriteH: number;
  srcW: number;
  srcH: number;
}

/** 测量弹幕文本渲染尺寸（用于轨道分配与碰撞检测） */
export function measureDanmakuText(
  ctx: CanvasRenderingContext2D | null,
  text: string,
  fontPx: number,
  border?: boolean,
): { width: number; height: number } {
  if (!ctx) return { width: 0, height: 0 };
  const font = `${fontPx}px ${FONT_FAMILY}`;
  if (ctx.font !== font) ctx.font = font;
  return {
    width: Math.ceil(ctx.measureText(text).width) + (border ? 2 : 0),
    height: Math.ceil(fontPx * 1.125),
  };
}

/** 管理离屏弹幕位图池：按桶复用底层画布尺寸，避免频繁重分配 GPU 纹理 */
export class DanmakuSpritePool {
  private pool: HTMLCanvasElement[] = [];

  paint(params: {
    text: string;
    color: string;
    fontPx: number;
    boxW: number;
    boxH: number;
    dpr: number;
    border?: boolean;
  }): PaintedDanmakuSprite {
    const { text, color, fontPx, boxW, boxH, dpr, border } = params;
    const pad = Math.ceil(Math.max(2, fontPx * 0.12)) + (border ? 2 : 0);
    const spriteW = Math.ceil(boxW + pad * 2);
    const spriteH = Math.ceil(boxH + pad * 2);
    const pxW = Math.max(1, Math.ceil(spriteW * dpr));
    const pxH = Math.max(1, Math.ceil(spriteH * dpr));
    const allocW = Math.max(64, Math.ceil(pxW / 64) * 64);
    const allocH = Math.max(32, Math.ceil(pxH / 16) * 16);

    const canvas = this.pool.pop() || document.createElement("canvas");
    const sctx = canvas.getContext("2d");

    if (
      canvas.width < pxW ||
      canvas.height < pxH ||
      canvas.width > allocW * 2 ||
      canvas.height > allocH * 2
    ) {
      canvas.width = allocW;
      canvas.height = allocH;
    } else if (sctx) {
      sctx.setTransform(1, 0, 0, 1, 0, 0);
      sctx.clearRect(0, 0, canvas.width, canvas.height);
    }

    if (sctx) {
      sctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      if (border) {
        sctx.fillStyle = "rgba(0, 0, 0, 0.5)";
        sctx.fillRect(1, 1, spriteW - 2, spriteH - 2);
        sctx.strokeStyle = color;
        sctx.lineWidth = 1;
        sctx.strokeRect(1.5, 1.5, spriteW - 3, spriteH - 3);
      }
      sctx.font = `${fontPx}px ${FONT_FAMILY}`;
      sctx.textBaseline = "middle";
      sctx.lineJoin = "round";
      sctx.miterLimit = 2;
      sctx.lineWidth = Math.max(2, Math.round(fontPx * 0.1));
      sctx.strokeStyle = "rgba(0, 0, 0, 0.85)";
      const textX = pad + (border ? 1 : 0);
      const textY = pad + boxH / 2;
      sctx.strokeText(text, textX, textY);
      sctx.fillStyle = color;
      sctx.fillText(text, textX, textY);
    }

    return { canvas, pad, spriteW, spriteH, srcW: pxW, srcH: pxH };
  }

  release(canvas: HTMLCanvasElement | null): void {
    if (canvas && this.pool.length < MAX_SPRITE_POOL) {
      this.pool.push(canvas);
    }
  }

  clear(): void {
    this.pool.length = 0;
  }
}
