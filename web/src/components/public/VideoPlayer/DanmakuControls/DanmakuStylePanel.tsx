"use client";

import React, { useRef } from "react";
import { createPortal } from "react-dom";
import { CloseOutlined } from "@ant-design/icons";
import type { DanmakuMode } from "../danmaku/engine";
import { usePlayerPopover } from "../usePlayerPopover";
import styles from "./index.module.less";

const EMIT_MODES: { label: string; value: DanmakuMode }[] = [
  { label: "滚动", value: 0 },
  { label: "顶部", value: 1 },
  { label: "底部", value: 2 },
];

const EMIT_COLORS = [
  "#FE0302",
  "#FF7204",
  "#FFAA02",
  "#FFD302",
  "#FFFF00",
  "#A0EE00",
  "#00CD00",
  "#019899",
  "#4266BE",
  "#89D5FF",
  "#CC0273",
  "#FFFFFF",
];

interface DanmakuStylePanelProps {
  open: boolean;
  mode: DanmakuMode;
  color: string;
  container: HTMLElement | null;
  anchorEl: HTMLElement | null;
  onModeChange: (mode: DanmakuMode) => void;
  onColorChange: (color: string) => void;
  onClose: () => void;
  onHoverChange?: (hovered: boolean) => void;
}

/** 发送弹幕样式浮层：选择位置（滚动/顶部/底部）与颜色 */
const DanmakuStylePanel: React.FC<DanmakuStylePanelProps> = ({
  open,
  mode,
  color,
  container,
  anchorEl,
  onModeChange,
  onColorChange,
  onClose,
  onHoverChange,
}) => {
  const panelRef = useRef<HTMLDivElement>(null);
  const pos = usePlayerPopover({
    open,
    container,
    anchorEl,
    panelRef,
    maxWidth: 236,
    onClose,
  });

  if (!open || !container) return null;

  return createPortal(
    <div
      ref={panelRef}
      className={styles.popover}
      style={
        pos
          ? {
              left: `${pos.left}px`,
              bottom: `${pos.bottom}px`,
              width: `${pos.width}px`,
              maxHeight: `${pos.maxHeight}px`,
            }
          : undefined
      }
      role="dialog"
      aria-label="弹幕样式"
      onMouseEnter={() => onHoverChange?.(true)}
      onMouseLeave={() => onHoverChange?.(false)}
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
      onMouseDown={(e) => e.stopPropagation()}
      onTouchStart={(e) => e.stopPropagation()}
    >
      <div className={styles.popoverHeader}>
        <span className={styles.popoverTitle}>弹幕样式</span>
        <button type="button" className={styles.closeBtn} aria-label="关闭" onClick={onClose}>
          <CloseOutlined />
        </button>
      </div>

      <div className={styles.popoverBody}>
        <div className={styles.section}>
          <div className={styles.sectionLabel}>位置</div>
          <div className={styles.chipRow}>
            {EMIT_MODES.map((item) => (
              <button
                key={item.value}
                type="button"
                className={`${styles.chipBtn} ${mode === item.value ? styles.chipActive : ""}`}
                onClick={() => onModeChange(item.value)}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>

        <div className={styles.section}>
          <div className={styles.sectionLabel}>颜色</div>
          <div className={styles.colorGrid}>
            {EMIT_COLORS.map((c) => (
              <button
                key={c}
                type="button"
                aria-label={`颜色 ${c}`}
                className={`${styles.colorCell} ${color === c ? styles.colorActive : ""}`}
                style={{ backgroundColor: c }}
                onClick={() => onColorChange(c)}
              />
            ))}
          </div>
        </div>
      </div>
    </div>,
    container,
  );
};

export default DanmakuStylePanel;
