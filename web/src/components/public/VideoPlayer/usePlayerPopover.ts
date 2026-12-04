import { useEffect, useLayoutEffect, useState, type RefObject } from "react";

export interface PopoverPosition {
  left: number;
  bottom: number;
  width: number;
  maxHeight: number;
}

interface UsePlayerPopoverOptions {
  open: boolean;
  container: HTMLElement | null;
  anchorEl: HTMLElement | null;
  panelRef: RefObject<HTMLElement | null>;
  maxWidth?: number;
  onClose: () => void;
}

/**
 * 计算播放器内弹层的位置与边界（避开底部进度条与控制栏），并统一处理点击外部与 Escape 关闭。
 */
export function usePlayerPopover({
  open,
  container,
  anchorEl,
  panelRef,
  maxWidth = 320,
  onClose,
}: UsePlayerPopoverOptions): PopoverPosition | null {
  const [pos, setPos] = useState<PopoverPosition | null>(null);

  useLayoutEffect(() => {
    if (!open || !container) {
      setPos(null);
      return;
    }

    const updatePosition = () => {
      const pRect = container.getBoundingClientRect();
      if (!pRect.width || !pRect.height) return;

      const horizontalPad = 10;
      const width = Math.max(160, Math.min(maxWidth, pRect.width - horizontalPad * 2));

      const progressEl = container.querySelector(".art-progress") as HTMLElement | null;
      const controlsEl = container.querySelector(".art-controls") as HTMLElement | null;
      const progressRect = progressEl?.getBoundingClientRect();
      const controlsRect = controlsEl?.getBoundingClientRect();
      const barTop =
        progressRect && progressRect.height > 0
          ? progressRect.top
          : controlsRect && controlsRect.height > 0
            ? controlsRect.top
            : pRect.bottom - 46;
      const bottom = Math.max(46, Math.round(pRect.bottom - barTop + 6));
      const maxHeight = Math.max(120, Math.round(pRect.height - bottom - 10));

      const bRect = anchorEl?.getBoundingClientRect();
      if (!bRect || bRect.width === 0) {
        setPos({
          left: Math.round(Math.max(horizontalPad, (pRect.width - width) / 2)),
          bottom,
          width: Math.round(width),
          maxHeight,
        });
        return;
      }

      const btnCenter = bRect.left - pRect.left + bRect.width / 2;
      const maxLeft = Math.max(horizontalPad, pRect.width - width - horizontalPad);
      const left = Math.min(Math.max(horizontalPad, btnCenter - width / 2), maxLeft);
      setPos({
        left: Math.round(left),
        bottom,
        width: Math.round(width),
        maxHeight,
      });
    };

    updatePosition();
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(updatePosition) : null;
    ro?.observe(container);
    if (anchorEl) ro?.observe(anchorEl);
    window.addEventListener("resize", updatePosition);
    return () => {
      ro?.disconnect();
      window.removeEventListener("resize", updatePosition);
    };
  }, [open, container, anchorEl, maxWidth]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (e: PointerEvent) => {
      const target = e.target as HTMLElement | null;
      if (!target) return;
      if (panelRef.current?.contains(target)) return;
      if (anchorEl?.contains(target)) return;
      onClose();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    document.addEventListener("pointerdown", onPointerDown, true);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown, true);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open, panelRef, anchorEl, onClose]);

  return pos;
}
