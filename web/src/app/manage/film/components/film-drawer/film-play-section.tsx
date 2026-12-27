"use client";

import React, { useState, useEffect, useMemo, useCallback } from "react";
import { Tag, Form, Input, Space, Tabs, Button, Switch, Tooltip, message } from "antd";
import {
  PlayCircleOutlined,
  CopyOutlined,
  SyncOutlined,
  EyeInvisibleOutlined,
} from "@ant-design/icons";
import type { PlayLine } from "./types";
import {
  formatEpisodesToPlayLink,
  isSourcePlayLine,
  isWebPlayableVideoUrl,
} from "./utils";
import styles from "./index.module.less";

const { TextArea } = Input;

interface FilmPlaySectionProps {
  lines?: PlayLine[];
  filmId?: string | number | null;
  editable?: boolean;
  ownerSourceId?: string;
  lineLinks?: Record<string, string>;
  lineNames?: Record<string, string>;
  onLineLinkChange?: (lineKey: string, newLink: string) => void;
  onLineNameChange?: (lineKey: string, newName: string) => void;
  importSyncControl?: {
    sourceName: string;
    sourceAvailable: boolean;
    autoSync: boolean;
    canWrite: boolean;
    syncing?: boolean;
    onAutoSyncChange?: (checked: boolean) => void;
    onManualSync?: () => void;
  };
}

export default function FilmPlaySection({
  lines = [],
  filmId,
  editable = false,
  ownerSourceId = "",
  lineLinks,
  lineNames,
  onLineLinkChange,
  onLineNameChange,
  importSyncControl,
}: FilmPlaySectionProps) {
  const form = Form.useFormInstance();
  const [activeLineKey, setActiveLineKey] = useState<string>("");
  const [internalLinks, setInternalLinks] = useState<Record<string, string>>({});

  useEffect(() => {
    if (lines.length > 0) {
      const initialMap: Record<string, string> = {};
      lines.forEach((l) => {
        const k = l.id || l.name;
        initialMap[k] = formatEpisodesToPlayLink(l.linkList || []);
      });
      setInternalLinks(initialMap);
    }
  }, [lines]);

  useEffect(() => {
    if (lines.length > 0) {
      const exists = lines.some((l) => (l.id || l.name) === activeLineKey);
      if (!exists) {
        const ownerLine = lines.find((l) => ownerSourceId && isSourcePlayLine(l, ownerSourceId));
        setActiveLineKey(
          ownerLine
            ? ownerLine.id || ownerLine.name || ""
            : lines[0].id || lines[0].name || "",
        );
      }
    } else {
      setActiveLineKey("");
    }
  }, [lines, activeLineKey, ownerSourceId]);

  const activeLine = useMemo(() => {
    if (!lines || lines.length === 0) return null;
    return lines.find((l) => (l.id || l.name) === activeLineKey) || lines[0];
  }, [lines, activeLineKey]);

  const isLineOwner = useCallback(
    (line?: PlayLine | null) => {
      if (!line) return false;
      if (!ownerSourceId) return true;
      return isSourcePlayLine(line, ownerSourceId);
    },
    [ownerSourceId],
  );

  const isOwnerLine = useMemo(() => {
    return isLineOwner(activeLine);
  }, [activeLine, isLineOwner]);
  const isAutoSyncLocked = Boolean(importSyncControl?.autoSync);
  const hasOwnerLine = useMemo(() => lines.some((l) => isLineOwner(l)), [lines, isLineOwner]);
  const showManualNewEditor = editable && !isAutoSyncLocked && !filmId && !hasOwnerLine;
  const canEditActiveLine = editable && !isAutoSyncLocked && isOwnerLine;
  const shouldShowEditor = canEditActiveLine || showManualNewEditor;
  const shouldShowReadonly = Boolean(activeLine) && !canEditActiveLine;

  const currentLineText = useMemo(() => {
    if (!activeLine) return "";
    const k = activeLine.id || activeLine.name;
    if (lineLinks && lineLinks[k] !== undefined) {
      return lineLinks[k];
    }
    if (internalLinks[k] !== undefined) {
      return internalLinks[k];
    }
    return formatEpisodesToPlayLink(activeLine.linkList || []);
  }, [activeLine, lineLinks, internalLinks]);

  useEffect(() => {
    if (!activeLine || !isOwnerLine) return;
    const k = activeLine.id || activeLine.name;
    const lineText =
      lineLinks?.[k] !== undefined
        ? lineLinks[k]
        : internalLinks[k] !== undefined
        ? internalLinks[k]
        : formatEpisodesToPlayLink(activeLine.linkList || []);
    const lineName =
      lineNames?.[k] !== undefined
        ? lineNames[k]
        : activeLine.rawName || activeLine.name || activeLine.id || "";
    form.setFieldsValue({
      playLink: lineText,
      playForm: lineName,
    });
  }, [activeLineKey, activeLine, canEditActiveLine, form]); // eslint-disable-line react-hooks/exhaustive-deps

  const copyText = useCallback((content: string) => {
    if (!content) {
      message.info("暂无可复制的链接");
      return;
    }
    navigator.clipboard
      .writeText(content)
      .then(() => message.success("已复制到剪贴板"))
      .catch(() => message.error("复制失败"));
  }, []);

  const handleCopyEditor = useCallback(() => {
    const content =
      (form?.getFieldValue("playLink") || (canEditActiveLine ? currentLineText : "")) || "";
    copyText(content);
  }, [canEditActiveLine, copyText, currentLineText, form]);

  const handleCopyReadonly = useCallback(() => {
    copyText(currentLineText || "");
  }, [copyText, currentLineText]);

  const getHiddenLabel = useCallback((line?: PlayLine | null) => {
    if (!line || line.webPlayable !== false) return "";
    const hasDirectLink = Boolean(line.linkList?.some((ep) => isWebPlayableVideoUrl(ep.link)));
    return hasDirectLink ? "白名单已隐藏" : "非直链，已屏蔽";
  }, []);

  const tabItems = useMemo(() => {
    return lines.map((l) => {
      const isOwner = isLineOwner(l);
      const hiddenLabel = getHiddenLabel(l);
      return {
        key: l.id || l.name,
        label: (
          <span className={styles.playTabLabel}>
            <span className={hiddenLabel ? styles.playTabHiddenText : undefined}>
              {l.name || l.id} ({l.linkList?.length || 0})
            </span>
            {isOwner && (
              <Tag color="orange" bordered={false} className={styles.playTabOwnerTag}>
                当前源
              </Tag>
            )}
            {hiddenLabel && (
              <Tooltip title={hiddenLabel}>
                <EyeInvisibleOutlined className={styles.playTabHiddenIcon} />
              </Tooltip>
            )}
          </span>
        ),
      };
    });
  }, [lines, isLineOwner, getHiddenLabel]);

  const activeHiddenLabel = useMemo(() => getHiddenLabel(activeLine), [activeLine, getHiddenLabel]);

  const episodeCount = activeLine?.linkList?.length || 0;

  return (
    <div className={styles.drawerSectionCard}>
      <div className={styles.drawerSectionTitle}>
        <div className={styles.titleLeft}>
          <PlayCircleOutlined className={styles.sectionIcon} />
          <span>播放资源</span>
        </div>
        <Space size={6}>
          {lines.length > 1 && (
            <Tag color="cyan" style={{ margin: 0, borderRadius: 4 }}>
              {lines.length} 条线路
            </Tag>
          )}
          {episodeCount > 0 && (
            <Tag color="blue" style={{ margin: 0, borderRadius: 4 }}>
              当前共 {episodeCount} 集
            </Tag>
          )}
        </Space>
      </div>

      {importSyncControl ? (
        <div className={styles.importSyncBar}>
          <Tag color={importSyncControl.sourceAvailable ? "cyan" : "red"} style={{ margin: 0, borderRadius: 4 }}>
            {importSyncControl.sourceAvailable
              ? `来源：${importSyncControl.sourceName}`
              : `${importSyncControl.sourceName}（不可用）`}
          </Tag>
          <div className={styles.importSyncActions}>
            <Space size={6}>
              <span className={styles.importSyncLabel}>自动追更</span>
              <Switch
                size="small"
                checked={importSyncControl.autoSync}
                disabled={!importSyncControl.canWrite || !importSyncControl.sourceAvailable}
                onChange={importSyncControl.onAutoSyncChange}
              />
            </Space>
            {importSyncControl.onManualSync ? (
              <Button
                size="small"
                icon={<SyncOutlined />}
                loading={importSyncControl.syncing}
                disabled={!importSyncControl.canWrite || !importSyncControl.sourceAvailable}
                onClick={importSyncControl.onManualSync}
              >
                源站同步
              </Button>
            ) : null}
          </div>
        </div>
      ) : null}

      {(tabItems.length > 1 || (showManualNewEditor && tabItems.length > 0)) && (
        <Tabs
          activeKey={activeLineKey}
          items={tabItems}
          onChange={setActiveLineKey}
          size="small"
          tabBarStyle={{ marginBottom: 0 }}
        />
      )}

      {activeLine && activeLine.linkList && activeLine.linkList.length > 0 && (
        <div className={styles.episodeList}>
          {activeLine.linkList.map((ep, idx) => (
            <Tag
              key={`${ep.episode}-${idx}`}
              className={styles.episodeTagItem}
              color={isOwnerLine ? "blue" : "default"}
            >
              {ep.episode}
            </Tag>
          ))}
        </div>
      )}

      {shouldShowReadonly && (
        <div className={styles.playFieldBlock}>
          <div className={styles.playLinkHeader}>
            <Space size={6}>
              <span>播放直链</span>
              <Tag color="default" style={{ margin: 0, borderRadius: 4 }}>
                {!isOwnerLine ? "聚合线路" : isAutoSyncLocked ? "追更只读" : "采集只读"}
              </Tag>
              {activeHiddenLabel && (
                <Tag
                  color="default"
                  bordered={false}
                  icon={<EyeInvisibleOutlined />}
                  className={styles.playHiddenTag}
                >
                  {activeHiddenLabel}
                </Tag>
              )}
            </Space>
            <Button
              size="small"
              type="link"
              icon={<CopyOutlined />}
              onClick={handleCopyReadonly}
              style={{ padding: 0, height: "auto" }}
            >
              复制直链
            </Button>
          </div>
          <TextArea
            key={activeLineKey}
            rows={5}
            value={currentLineText}
            readOnly
            className={styles.readonlyTextArea}
          />
        </div>
      )}

      {shouldShowEditor && (
        <>
          <div className={styles.playFieldBlock}>
            <div className={styles.playLinkHeader}>
              <span>线路名称</span>
            </div>
            <Form.Item
              key={showManualNewEditor ? "manual-new-form" : `${activeLineKey}-form`}
              name="playForm"
              noStyle
            >
              <Input
                placeholder="线路名称（默认使用采集站名）"
                onChange={(e) => {
                  if (!canEditActiveLine) return;
                  const k = activeLine?.id || activeLine?.name;
                  if (k) {
                    onLineNameChange?.(k, e.target.value);
                  }
                }}
              />
            </Form.Item>
          </div>
          <div className={styles.playFieldBlock}>
            <div className={styles.playLinkHeader}>
              <Space size={6}>
                <span>播放直链</span>
                {canEditActiveLine && activeHiddenLabel && (
                  <Tag
                    color="default"
                    bordered={false}
                    icon={<EyeInvisibleOutlined />}
                    className={styles.playHiddenTag}
                  >
                    {activeHiddenLabel}
                  </Tag>
                )}
              </Space>
              <Button
                size="small"
                type="link"
                icon={<CopyOutlined />}
                onClick={handleCopyEditor}
                style={{ padding: 0, height: "auto" }}
              >
                复制直链
              </Button>
            </div>
            <Form.Item
              key={showManualNewEditor ? "manual-new-link" : activeLineKey}
              name="playLink"
              noStyle
              rules={[{ required: !filmId, message: "请输入播放地址" }]}
            >
              <TextArea
                rows={5}
                placeholder="格式: 第01集$https://example.com/play/1.m3u8#第02集$https://example.com/play/2.m3u8"
                className={styles.editableTextArea}
                onChange={(e) => {
                  if (!canEditActiveLine) return;
                  const val = e.target.value;
                  const k = activeLine?.id || activeLine?.name;
                  if (k) {
                    setInternalLinks((prev) => ({ ...prev, [k]: val }));
                    onLineLinkChange?.(k, val);
                  }
                }}
              />
            </Form.Item>
          </div>
        </>
      )}
    </div>
  );
}
