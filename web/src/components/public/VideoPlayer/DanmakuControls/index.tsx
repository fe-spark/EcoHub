"use client";

import React, { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { BgColorsOutlined, ReloadOutlined, SettingOutlined } from "@ant-design/icons";
import type { DanmakuMode } from "../danmaku/engine";
import type { DanmakuSettings, ResolvedDanmakuSettings } from "../danmaku/config";
import { DEFAULT_DANMAKU_PLACEHOLDER, type DanmakuStatus } from "../danmaku/status";
import type { PlayerWidthClass } from "../playerLayout";
import DanmakuSettingsPanel from "./DanmakuSettingsPanel";
import DanmakuStylePanel from "./DanmakuStylePanel";
import styles from "./index.module.less";

export type DanmakuPopoverKind = "settings" | "style" | "picker" | null;

interface DanmakuControlsProps {
  controlsContainer: HTMLElement | null;
  popoverContainer: HTMLElement | null;
  widthClass: PlayerWidthClass;
  isFullscreen: boolean;
  autoSniffEnabled: boolean;
  status: DanmakuStatus | null;
  settings: ResolvedDanmakuSettings;
  activePopover: DanmakuPopoverKind;
  onTogglePopover: (kind: Exclude<DanmakuPopoverKind, null>) => void;
  onClosePopover: () => void;
  onUpdateSettings: (patch: DanmakuSettings) => void;
  onSend: (input: { text: string; color: string; mode: DanmakuMode }) => Promise<boolean>;
  onRetry: () => void;
  onSourceAnchorChange?: (el: HTMLElement | null) => void;
  onPopoverHoverChange?: (hovered: boolean) => void;
}

const LOCK_SECONDS = 5;
const MAX_LENGTH = 200;

const DanmakuToggleIcon: React.FC<{ on: boolean }> = ({ on }) =>
  on ? (
    <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
      <path
        fill="currentColor"
        fillRule="evenodd"
        d="M11.989 4.828c-.47 0-.975.004-1.515.012l-1.71-2.566a1.008 1.008 0 0 0-1.678 1.118l.999 1.5c-.681.018-1.403.04-2.164.068a4.013 4.013 0 0 0-3.83 3.44c-.165 1.15-.245 2.545-.245 4.185 0 1.965.115 3.67.35 5.116a4.012 4.012 0 0 0 3.763 3.363c1.903.094 3.317.141 5.513.141h1.04c2.196 0 3.61-.047 5.513-.141a4.012 4.012 0 0 0 3.763-3.363c.235-1.446.35-3.151.35-5.116 0-1.64-.08-3.035-.245-4.184a4.013 4.013 0 0 0-3.83-3.44c-.761-.027-1.483-.05-2.164-.069l1-1.5a1.008 1.008 0 0 0-1.678-1.118l-1.71 2.566c-.54-.008-1.045-.012-1.515-.012Zm0 1.976c1.598 0 3.62.044 6.064.13.985.035 1.805.771 1.945 1.748.15 1.04.225 2.341.225 3.904 0 1.874-.11 3.474-.325 4.798-.154.949-.95 1.66-1.91 1.708a97.58 97.58 0 0 1-5.416.139h-1.146a97.58 97.58 0 0 1-5.416-.139 2.037 2.037 0 0 1-1.91-1.708c-.216-1.324-.325-2.924-.325-4.798 0-1.563.076-2.864.225-3.904.14-.977.96-1.713 1.945-1.747 2.444-.087 4.465-.13 6.063-.131Z"
        clipRule="evenodd"
      />
      <circle cx="17.5" cy="18" r="3.4" fill="var(--art-theme, #fa8c16)" />
      <path
        fill="none"
        stroke="#fff"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
        d="M16 18.1l1.1 1.1 2-2.1"
      />
    </svg>
  ) : (
    <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
      <path
        fill="currentColor"
        fillRule="evenodd"
        d="M8.085 4.891l-.999-1.499a1.008 1.008 0 0 1 1.679-1.118l1.709 2.566c.54-.008 1.045-.012 1.515-.012h.13c.345 0 .707.003 1.088.007l1.862-2.59a1.008 1.008 0 0 1 1.637 1.177l-1.049 1.46c.788.02 1.631.046 2.53.078 1.958.069 3.468 1.6 3.74 3.507.088.613.13 2.158.16 3.276l.026.883a.987.987 0 0 1-1.974.069l-.025-.883c-.028-1.103-.066-2.541-.142-3.065-.143-1.004-.895-1.78-1.854-1.813-2.444-.087-4.466-.13-6.064-.131-1.598 0-3.619.044-6.063.13a2.037 2.037 0 0 0-1.945 1.748c-.15 1.04-.225 2.341-.225 3.904 0 1.874.11 3.474.325 4.798.154.949.95 1.66 1.91 1.708a97.58 97.58 0 0 0 5.416.139.988.988 0 0 1 0 1.975c-2.196 0-3.61-.047-5.513-.141A4.012 4.012 0 0 1 2.197 17.7c-.236-1.446-.351-3.151-.351-5.116 0-1.64.08-3.035.245-4.184A4.013 4.013 0 0 1 5.92 4.96c.761-.027 1.483-.05 2.164-.069Z"
        clipRule="evenodd"
      />
      <path
        fill="none"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinecap="round"
        d="M15.5 16l4 4m0-4l-4 4"
      />
    </svg>
  );

const DanmakuSourceIcon: React.FC = () => (
  <svg viewBox="0 0 24 24" width="22" height="22" aria-hidden="true">
    <path
      fill="currentColor"
      fillRule="evenodd"
      d="M11.989 4.828c-.47 0-.975.004-1.515.012l-1.71-2.566a1.008 1.008 0 0 0-1.678 1.118l.999 1.5c-.681.018-1.403.04-2.164.068a4.013 4.013 0 0 0-3.83 3.44c-.165 1.15-.245 2.545-.245 4.185 0 1.965.115 3.67.35 5.116a4.012 4.012 0 0 0 3.763 3.363c1.903.094 3.317.141 5.513.141h1.04c2.196 0 3.61-.047 5.513-.141a4.012 4.012 0 0 0 3.763-3.363c.235-1.446.35-3.151.35-5.116 0-1.64-.08-3.035-.245-4.184a4.013 4.013 0 0 0-3.83-3.44c-.761-.027-1.483-.05-2.164-.069l1-1.5a1.008 1.008 0 0 0-1.678-1.118l-1.71 2.566c-.54-.008-1.045-.012-1.515-.012Zm0 1.976c1.598 0 3.62.044 6.064.13.985.035 1.805.771 1.945 1.748.15 1.04.225 2.341.225 3.904 0 1.874-.11 3.474-.325 4.798-.154.949-.95 1.66-1.91 1.708a97.58 97.58 0 0 1-5.416.139h-1.146a97.58 97.58 0 0 1-5.416-.139 2.037 2.037 0 0 1-1.91-1.708c-.216-1.324-.325-2.924-.325-4.798 0-1.563.076-2.864.225-3.904.14-.977.96-1.713 1.945-1.747 2.444-.087 4.465-.13 6.063-.131Z"
      clipRule="evenodd"
    />
    <path
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      d="M7.5 10.5h8.8M14.2 8.7l2.1 1.8-2.1 1.8M16.5 15.5H7.7M9.8 13.7l-2.1 1.8 2.1 1.8"
    />
  </svg>
);

/**
 * 播放器控制条内的弹幕操作区（开关 / 设置 / 选片 / 发送输入），与设置/样式浮层完全由 React 统一管理。
 */
const DanmakuControls: React.FC<DanmakuControlsProps> = ({
  controlsContainer,
  popoverContainer,
  widthClass,
  isFullscreen,
  autoSniffEnabled,
  status,
  settings,
  activePopover,
  onTogglePopover,
  onClosePopover,
  onUpdateSettings,
  onSend,
  onRetry,
  onSourceAnchorChange,
  onPopoverHoverChange,
}) => {
  const [text, setText] = useState("");
  const [emitMode, setEmitMode] = useState<DanmakuMode>(0);
  const [emitColor, setEmitColor] = useState("#FFFFFF");
  const [sending, setSending] = useState(false);
  const [cooldown, setCooldown] = useState(0);

  const [settingsBtnEl, setSettingsBtnEl] = useState<HTMLButtonElement | null>(null);
  const [styleBtnEl, setStyleBtnEl] = useState<HTMLButtonElement | null>(null);

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = window.setTimeout(() => setCooldown((c) => Math.max(0, c - 1)), 1000);
    return () => window.clearTimeout(timer);
  }, [cooldown]);

  if (!controlsContainer) return null;

  const isError = status?.tone === "error";
  const tone = status?.tone ?? "none";

  const handleEmit = async () => {
    const trimmed = text.trim();
    if (!trimmed || sending || cooldown > 0) return;
    setSending(true);
    try {
      const ok = await onSend({ text: trimmed, color: emitColor, mode: emitMode });
      if (ok) {
        setText("");
        setCooldown(LOCK_SECONDS);
      }
    } finally {
      setSending(false);
    }
  };

  return (
    <>
      {createPortal(
        <div
          className={styles.controlsRoot}
          data-tone={tone}
          data-width={widthClass}
          data-fullscreen={isFullscreen ? "1" : "0"}
          onClick={(e) => e.stopPropagation()}
          onDoubleClick={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            className={styles.iconBtn}
            aria-label={settings.visible ? "关闭弹幕" : "打开弹幕"}
            title={status?.title || (settings.visible ? "关闭弹幕" : "打开弹幕")}
            onClick={() => onUpdateSettings({ visible: !settings.visible })}
          >
            <DanmakuToggleIcon on={settings.visible} />
            {!autoSniffEnabled && <span className={styles.compactDot} />}
          </button>

          <button
            ref={setSettingsBtnEl}
            type="button"
            className={`${styles.iconBtn} ${activePopover === "settings" ? styles.iconBtnActive : ""}`}
            aria-label="弹幕设置"
            title="弹幕设置"
            onClick={() => onTogglePopover("settings")}
          >
            <SettingOutlined style={{ fontSize: 17 }} />
          </button>

          {autoSniffEnabled && (
            <button
              ref={onSourceAnchorChange}
              type="button"
              className={`${styles.iconBtn} ${activePopover === "picker" ? styles.iconBtnActive : ""}`}
              aria-label="弹幕作品"
              title={status?.title || "弹幕作品"}
              onClick={() => onTogglePopover("picker")}
            >
              <DanmakuSourceIcon />
              <span className={styles.sourceDot} />
            </button>
          )}

          {!autoSniffEnabled && isError && (
            <button
              type="button"
              className={styles.compactRetryBtn}
              aria-label="重试加载弹幕"
              title={status?.title ? `${status.title}，点击重试` : "弹幕加载失败，点击重试"}
              onClick={onRetry}
            >
              <ReloadOutlined />
            </button>
          )}

          <div className={styles.emitter}>
            <span className={styles.inputDot} />
            <input
              type="text"
              className={styles.input}
              maxLength={MAX_LENGTH}
              value={text}
              placeholder={status?.placeholder || DEFAULT_DANMAKU_PLACEHOLDER}
              title={status?.title || ""}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  void handleEmit();
                }
              }}
            />
            <button
              ref={setStyleBtnEl}
              type="button"
              className={`${styles.styleBtn} ${activePopover === "style" ? styles.styleBtnActive : ""}`}
              aria-label="弹幕样式"
              title="弹幕样式"
              onClick={() => onTogglePopover("style")}
            >
              <BgColorsOutlined style={{ color: emitColor }} />
            </button>
            {isError && (
              <button
                type="button"
                className={styles.retryBtn}
                aria-label="重试加载弹幕"
                title={status?.title ? `${status.title}，点击重试` : "点击重试加载弹幕"}
                onClick={onRetry}
              >
                <ReloadOutlined />
                <span>重试</span>
              </button>
            )}
            <button
              type="button"
              className={styles.sendBtn}
              disabled={sending || cooldown > 0 || !text.trim()}
              onClick={() => void handleEmit()}
            >
              {cooldown > 0 ? `${cooldown}s` : "发送"}
            </button>
          </div>
        </div>,
        controlsContainer,
      )}

      <DanmakuSettingsPanel
        open={activePopover === "settings"}
        settings={settings}
        container={popoverContainer}
        anchorEl={settingsBtnEl}
        onChange={onUpdateSettings}
        onClose={onClosePopover}
        onHoverChange={onPopoverHoverChange}
      />

      <DanmakuStylePanel
        open={activePopover === "style"}
        mode={emitMode}
        color={emitColor}
        container={popoverContainer}
        anchorEl={styleBtnEl}
        onModeChange={setEmitMode}
        onColorChange={setEmitColor}
        onClose={onClosePopover}
        onHoverChange={onPopoverHoverChange}
      />
    </>
  );
};

export default DanmakuControls;
