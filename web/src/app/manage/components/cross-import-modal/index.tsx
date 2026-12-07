"use client";

import React, { useEffect, useMemo, useState } from "react";
import {
  Modal,
  Space,
  Tag,
  Typography,
  Image as AntImage,
  Checkbox,
  Button,
  Spin,
  Flex,
} from "antd";
import {
  ExclamationCircleFilled,
  CloseCircleFilled,
  InfoCircleFilled,
} from "@ant-design/icons";
import { FALLBACK_IMG } from "@/lib/fallbackImg";
import type { FilmImportDuplicate, FilmImportLine, FilmImportPreviewResp } from "./types";
import styles from "./index.module.less";

const { Text } = Typography;

interface CrossImportModalProps {
  open: boolean;
  loading?: boolean;
  submitting?: boolean;
  preview: FilmImportPreviewResp | null;
  onCancel: () => void;
  /** 确认导入预填：返回选中的线路及是否强制新建 */
  onConfirmPrefill?: (lines: FilmImportLine[], forceCreate: boolean) => void;
  /** 复用主站已有档案（跳编辑） */
  onUseDuplicate?: (dup: FilmImportDuplicate) => void;
}

export default function CrossImportModal({
  open,
  loading = false,
  submitting = false,
  preview,
  onCancel,
  onConfirmPrefill,
  onUseDuplicate,
}: CrossImportModalProps) {
  const [selectedIndices, setSelectedIndices] = useState<number[]>([]);

  useEffect(() => {
    if (!open || !preview) {
      setSelectedIndices([]);
      return;
    }
    setSelectedIndices(preview.lines.map((l) => l.groupIndex));
  }, [open, preview]);

  const exactDups = useMemo(
    () => (preview?.duplicates || []).filter((d) => d.matchLevel === "exact"),
    [preview],
  );
  const hasVisibleExact = useMemo(() => exactDups.some((d) => d.visible), [exactDups]);
  const hasHiddenExact = useMemo(
    () => exactDups.length > 0 && exactDups.every((d) => !d.visible),
    [exactDups],
  );

  const totalLines = preview?.lines.length || 0;
  const allSelected = totalLines > 0 && selectedIndices.length === totalLines;
  const indeterminate = selectedIndices.length > 0 && selectedIndices.length < totalLines;

  const canConfirm =
    !loading &&
    !submitting &&
    Boolean(preview) &&
    selectedIndices.length > 0 &&
    !hasHiddenExact;

  const toggleLine = (groupIndex: number) => {
    setSelectedIndices((prev) =>
      prev.includes(groupIndex)
        ? prev.filter((idx) => idx !== groupIndex)
        : [...prev, groupIndex],
    );
  };

  const handleToggleAll = () => {
    if (!preview) return;
    setSelectedIndices(allSelected ? [] : preview.lines.map((l) => l.groupIndex));
  };

  const handlePrimaryConfirm = () => {
    if (!preview || !canConfirm) return;
    const picked = preview.lines.filter((l) => selectedIndices.includes(l.groupIndex));
    onConfirmPrefill?.(picked, hasVisibleExact);
  };

  const dupVariant = hasHiddenExact
    ? {
        panelClass: styles.dupPanelError,
        icon: <CloseCircleFilled className={styles.dupIconError} />,
        title: "主站已有同片（分类已隐藏）",
      }
    : exactDups.length > 0
      ? {
          panelClass: styles.dupPanelWarning,
          icon: <ExclamationCircleFilled className={styles.dupIconWarning} />,
          title: "主站已有同片",
        }
      : {
          panelClass: styles.dupPanelInfo,
          icon: <InfoCircleFilled className={styles.dupIconInfo} />,
          title: "主站存在同名档案",
        };

  const sourceMetaParts = preview
    ? [
        preview.sourceName || preview.sourceId,
        preview.detail.sourceCategoryName,
        preview.detail.year,
      ].filter(Boolean)
    : [];

  return (
    <Modal
      open={open}
      onCancel={() => {
        if (!submitting) onCancel();
      }}
      title="确认导入"
      width={540}
      centered
      destroyOnHidden
      footer={
        <div className={styles.footerRow}>
          <span className={styles.footerSummary}>
            {preview ? `已选 ${selectedIndices.length}/${totalLines} 条线路` : ""}
          </span>
          <Space size={8}>
            <Button onClick={onCancel} disabled={submitting}>
              取消
            </Button>
            <Button
              type="primary"
              disabled={!canConfirm}
              loading={submitting}
              onClick={handlePrimaryConfirm}
            >
              {hasVisibleExact && !hasHiddenExact ? "忽略同片并带入" : "带入表单"}
            </Button>
          </Space>
        </div>
      }
    >
      {loading ? (
        <Flex justify="center" style={{ padding: "40px 0" }}>
          <Spin />
        </Flex>
      ) : preview ? (
        <div className={styles.body}>
          <div className={styles.filmCard}>
            <div className={styles.poster}>
              <AntImage
                src={preview.detail.picture || FALLBACK_IMG}
                width={52}
                height={74}
                style={{ objectFit: "cover", display: "block" }}
                fallback={FALLBACK_IMG}
                preview={false}
              />
            </div>
            <div className={styles.filmMeta}>
              <div className={styles.filmTitleRow}>
                <Text strong ellipsis={{ tooltip: preview.detail.name }} className={styles.filmTitle}>
                  {preview.detail.name}
                </Text>
                {preview.detail.remarks ? (
                  <Tag color="blue" style={{ margin: 0, flexShrink: 0 }}>
                    {preview.detail.remarks}
                  </Tag>
                ) : null}
              </div>
              <div className={styles.filmSubMeta}>
                <span>{sourceMetaParts.join(" · ")}</span>
              </div>
            </div>
          </div>

          {preview.duplicates.length > 0 ? (
            <div className={`${styles.dupPanel} ${dupVariant.panelClass}`}>
              <div className={styles.dupPanelHeader}>
                {dupVariant.icon}
                <span>{dupVariant.title}</span>
              </div>
              <div className={styles.dupList}>
                {preview.duplicates.map((dup) => {
                  const meta = [dup.year > 0 ? String(dup.year) : "", dup.cName, dup.remarks]
                    .filter(Boolean)
                    .join(" · ");
                  return (
                    <div key={dup.mid} className={styles.dupRow}>
                      <div className={styles.dupRowInfo}>
                        <div className={styles.dupNameLine}>
                          <Text strong ellipsis={{ tooltip: dup.name }}>
                            {dup.name}
                          </Text>
                          {!dup.visible ? (
                            <Tag color="red" style={{ margin: 0, flexShrink: 0 }}>
                              已隐藏
                            </Tag>
                          ) : null}
                        </div>
                        {meta ? <span className={styles.dupMetaText}>{meta}</span> : null}
                      </div>
                      {onUseDuplicate ? (
                        <Button
                          size="small"
                          type={dup.matchLevel === "exact" ? "primary" : "default"}
                          ghost={dup.matchLevel === "exact"}
                          onClick={() => onUseDuplicate(dup)}
                        >
                          编辑已有
                        </Button>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            </div>
          ) : null}

          <div className={styles.sectionBlock}>
            <div className={styles.sectionHeader}>
              <span className={styles.sectionTitle}>导入播放线路</span>
              {totalLines > 1 ? (
                <Checkbox
                  checked={allSelected}
                  indeterminate={indeterminate}
                  onChange={handleToggleAll}
                >
                  全选
                </Checkbox>
              ) : null}
            </div>
            <div className={styles.lineList}>
              {preview.lines.map((line) => {
                const checked = selectedIndices.includes(line.groupIndex);
                const lineMeta = [`${line.episodeCount} 集`, line.lastEpisode]
                  .filter(Boolean)
                  .join(" · ");
                return (
                  <div
                    key={line.groupIndex}
                    className={`${styles.lineItem} ${checked ? styles.lineItemSelected : ""}`}
                    onClick={() => toggleLine(line.groupIndex)}
                  >
                    <div className={styles.lineItemLeft}>
                      <Checkbox
                        checked={checked}
                        onClick={(e) => e.stopPropagation()}
                        onChange={() => toggleLine(line.groupIndex)}
                      />
                      <Text strong ellipsis={{ tooltip: line.groupName }}>
                        {line.groupName}
                      </Text>
                    </div>
                    <span className={styles.lineMeta}>{lineMeta}</span>
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      ) : null}
    </Modal>
  );
}
