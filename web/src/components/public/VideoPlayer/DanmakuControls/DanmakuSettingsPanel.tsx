"use client";

import React, { useRef } from "react";
import { createPortal } from "react-dom";
import { CloseOutlined } from "@ant-design/icons";
import type { DanmakuMode } from "../danmaku/engine";
import type { Size } from "../danmaku/layout";
import type { DanmakuSettings, ResolvedDanmakuSettings } from "../danmaku/config";
import { usePlayerPopover } from "../usePlayerPopover";
import styles from "./index.module.less";

const MODE_OPTIONS: { label: string; value: DanmakuMode }[] = [
  { label: "滚动", value: 0 },
  { label: "顶部", value: 1 },
  { label: "底部", value: 2 },
];

const MARGIN_STEPS: { name: string; value: [Size, Size] }[] = [
  { name: "1/4", value: [10, "75%"] },
  { name: "半屏", value: [10, "50%"] },
  { name: "3/4", value: [10, "25%"] },
  { name: "满屏", value: [10, 10] },
];

const SPEED_STEPS: { name: string; value: number }[] = [
  { name: "极慢", value: 10 },
  { name: "较慢", value: 7.5 },
  { name: "适中", value: 5 },
  { name: "较快", value: 2.5 },
  { name: "极快", value: 1 },
];

interface DanmakuSettingsPanelProps {
  open: boolean;
  settings: ResolvedDanmakuSettings;
  container: HTMLElement | null;
  anchorEl: HTMLElement | null;
  onChange: (patch: DanmakuSettings) => void;
  onClose: () => void;
  onHoverChange?: (hovered: boolean) => void;
}

/** 弹幕显示设置浮层：统一采用点击展开、主题橙高亮，与弹幕作品面板互斥 */
const DanmakuSettingsPanel: React.FC<DanmakuSettingsPanelProps> = ({
  open,
  settings,
  container,
  anchorEl,
  onChange,
  onClose,
  onHoverChange,
}) => {
  const panelRef = useRef<HTMLDivElement>(null);
  const pos = usePlayerPopover({
    open,
    container,
    anchorEl,
    panelRef,
    maxWidth: 320,
    onClose,
  });

  if (!open || !container) return null;

  const opacityPct = Math.round(settings.opacity * 100);
  const marginIdx = Math.max(
    0,
    MARGIN_STEPS.findIndex(
      (s) => s.value[0] === settings.margin[0] && s.value[1] === settings.margin[1],
    ),
  );
  const speedIdx = Math.max(
    0,
    SPEED_STEPS.findIndex((s) => s.value === settings.speed),
  );
  const fontSizeNum = typeof settings.fontSize === "number" ? settings.fontSize : 25;

  const toggleMode = (mode: DanmakuMode) => {
    const exists = settings.modes.includes(mode);
    const next = exists
      ? settings.modes.filter((m) => m !== mode)
      : [...settings.modes, mode];
    onChange({ modes: next });
  };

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
      aria-label="弹幕设置"
      onMouseEnter={() => onHoverChange?.(true)}
      onMouseLeave={() => onHoverChange?.(false)}
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
      onMouseDown={(e) => e.stopPropagation()}
      onTouchStart={(e) => e.stopPropagation()}
    >
      <div className={styles.popoverHeader}>
        <span className={styles.popoverTitle}>弹幕设置</span>
        <button type="button" className={styles.closeBtn} aria-label="关闭" onClick={onClose}>
          <CloseOutlined />
        </button>
      </div>

      <div className={styles.popoverBody}>
        <div className={styles.section}>
          <div className={styles.sectionLabel}>按类型屏蔽</div>
          <div className={styles.chipRow}>
            {MODE_OPTIONS.map((item) => {
              const enabled = settings.modes.includes(item.value);
              return (
                <button
                  key={item.value}
                  type="button"
                  className={`${styles.chipBtn} ${enabled ? styles.chipActive : ""}`}
                  onClick={() => toggleMode(item.value)}
                >
                  {item.label}
                </button>
              );
            })}
          </div>
        </div>

        <div className={styles.toggleRow}>
          <button
            type="button"
            className={`${styles.switchBtn} ${settings.antiOverlap ? styles.switchOn : ""}`}
            onClick={() => onChange({ antiOverlap: !settings.antiOverlap })}
          >
            <span className={styles.switchDot} />
            <span>防重叠</span>
          </button>
          <button
            type="button"
            className={`${styles.switchBtn} ${settings.synchronousPlayback ? styles.switchOn : ""}`}
            onClick={() => onChange({ synchronousPlayback: !settings.synchronousPlayback })}
          >
            <span className={styles.switchDot} />
            <span>同步倍速</span>
          </button>
        </div>

        <label className={styles.sliderRow}>
          <span className={styles.sliderLabel}>透明度</span>
          <input
            type="range"
            className={styles.slider}
            min={0}
            max={100}
            step={5}
            value={opacityPct}
            onChange={(e) => onChange({ opacity: Number(e.target.value) / 100 })}
          />
          <span className={styles.sliderValue}>{opacityPct}%</span>
        </label>

        <label className={styles.sliderRow}>
          <span className={styles.sliderLabel}>显示区</span>
          <input
            type="range"
            className={styles.slider}
            min={0}
            max={MARGIN_STEPS.length - 1}
            step={1}
            value={marginIdx}
            onChange={(e) => {
              const step = MARGIN_STEPS[Number(e.target.value)];
              if (step) onChange({ margin: step.value });
            }}
          />
          <span className={styles.sliderValue}>{MARGIN_STEPS[marginIdx]?.name}</span>
        </label>

        <label className={styles.sliderRow}>
          <span className={styles.sliderLabel}>字号</span>
          <input
            type="range"
            className={styles.slider}
            min={14}
            max={45}
            step={1}
            value={Math.min(45, Math.max(14, Math.round(fontSizeNum)))}
            onChange={(e) => onChange({ fontSize: Number(e.target.value) })}
          />
          <span className={styles.sliderValue}>{Math.round(fontSizeNum)}px</span>
        </label>

        <label className={styles.sliderRow}>
          <span className={styles.sliderLabel}>速度</span>
          <input
            type="range"
            className={styles.slider}
            min={0}
            max={SPEED_STEPS.length - 1}
            step={1}
            value={speedIdx}
            onChange={(e) => {
              const step = SPEED_STEPS[Number(e.target.value)];
              if (step) onChange({ speed: step.value });
            }}
          />
          <span className={styles.sliderValue}>{SPEED_STEPS[speedIdx]?.name}</span>
        </label>
      </div>
    </div>,
    container,
  );
};

export default DanmakuSettingsPanel;
