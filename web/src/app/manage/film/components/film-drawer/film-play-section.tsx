"use client";

import React, { useState, useEffect, useMemo, useCallback } from "react";
import { Tag, Form, Input, Space, Tabs, Button, Switch, message } from "antd";
import { PlayCircleOutlined, CopyOutlined, SyncOutlined } from "@ant-design/icons";
import type { PlayLine } from "./types";
import { formatEpisodesToPlayLink, isSourcePlayLine } from "./utils";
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
  const canEditActiveLine = editable && !isAutoSyncLocked && (!filmId || isOwnerLine);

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
    if (!activeLine) return;
    const k = activeLine.id || activeLine.name;
    const lineText =
      lineLinks?.[k] !== undefined
        ? lineLinks[k]
        : internalLinks[k] !== undefined
        ? internalLinks[k]
        : formatEpisodesToPlayLink(activeLine.linkList || []);
    const lineName =
      lineNames?.[k] !== undefined ? lineNames[k] : activeLine.name || activeLine.id || "";
    form.setFieldsValue({
      playLink: lineText,
      playForm: lineName,
    });
  }, [activeLineKey, activeLine, canEditActiveLine, form]); // eslint-disable-line react-hooks/exhaustive-deps

  const handleCopy = useCallback(() => {
    const content =
      (isOwnerLine ? form?.getFieldValue("playLink") || currentLineText : currentLineText) || "";
    if (!content) {
      message.info("暂无可复制的链接");
      return;
    }
    navigator.clipboard
      .writeText(content)
      .then(() => message.success("已复制到剪贴板"))
      .catch(() => message.error("复制失败"));
  }, [form, isOwnerLine, currentLineText]);

  const tabItems = useMemo(() => {
    return lines.map((l) => {
      const isOwner = isLineOwner(l);
      return {
        key: l.id || l.name,
        label: (
          <span>
            {l.name || l.id} ({l.linkList?.length || 0})
            {isOwner && (
              <Tag
                color="orange"
                style={{
                  marginLeft: 4,
                  borderRadius: 3,
                  fontSize: 11,
                  padding: "0 4px",
                }}
              >
                当前源
              </Tag>
            )}
          </span>
        ),
      };
    });
  }, [lines, isLineOwner]);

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

      {tabItems.length > 1 && (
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

      {canEditActiveLine ? (
        <>
          <div className={styles.playFieldBlock}>
            <div className={styles.playLinkHeader}>
              <span>线路名称</span>
            </div>
            <Form.Item
              key={`${activeLineKey}-form`}
              name="playForm"
              noStyle
            >
              <Input
                placeholder="线路名称（默认使用采集站名）"
                onChange={(e) => {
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
              <span>播放直链</span>
              <Button
                size="small"
                type="link"
                icon={<CopyOutlined />}
                onClick={handleCopy}
                style={{ padding: 0, height: "auto" }}
              >
                复制直链
              </Button>
            </div>
            <Form.Item
              key={activeLineKey}
              name="playLink"
              noStyle
              rules={[{ required: !filmId, message: "请输入播放地址" }]}
            >
              <TextArea
                rows={5}
                placeholder="格式: 第01集$https://example.com/play/1.m3u8#第02集$https://example.com/play/2.m3u8"
                className={styles.editableTextArea}
                onChange={(e) => {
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
      ) : (
        <div className={styles.playFieldBlock}>
          <div className={styles.playLinkHeader}>
            <Space size={6}>
              <span>播放直链</span>
              <Tag color="default" style={{ margin: 0, borderRadius: 4 }}>
                {isAutoSyncLocked ? "追更只读" : isOwnerLine ? "采集只读" : "聚合线路"}
              </Tag>
            </Space>
            <Button
              size="small"
              type="link"
              icon={<CopyOutlined />}
              onClick={handleCopy}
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
    </div>
  );
}
