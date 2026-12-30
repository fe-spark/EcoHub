"use client";

import React, { useMemo } from "react";
import {
  Alert,
  Button,
  Flex,
  Input,
  Modal,
  Progress,
  Segmented,
  Space,
  Switch,
  Table,
  Tag,
  Typography,
} from "antd";
import type { ParsedTVBoxSite } from "@/lib/tvbox-import";
import { buildTVBoxPreviewColumns } from "./columns";
import { type TVBoxImportSummary, useTVBoxImport } from "./use-tvbox-import";
import styles from "./index.module.less";

export type { TVBoxImportSummary };

export interface TVBoxImportModalProps {
  open: boolean;
  /** collect: 采集站管理页；direct: 订阅页自定义直连源 */
  mode: "collect" | "direct";
  /** 当前页面已有站点的接口地址列表，用于查重标记 */
  existingApis: string[];
  canWrite: boolean;
  isAdmin?: boolean;
  /** 可选外部传入代理就绪状态；不传时在弹窗打开时按需拉取 */
  globalSpiderProxyReady?: boolean;
  onCancel: () => void;
  onImport: (
    items: ParsedTVBoxSite[],
    options: { useProxy: boolean },
  ) => Promise<TVBoxImportSummary>;
}

export default function TVBoxImportModal({
  open,
  mode,
  existingApis,
  canWrite,
  isAdmin = false,
  globalSpiderProxyReady,
  onCancel,
  onImport,
}: TVBoxImportModalProps) {
  const isCollectMode = mode === "collect";
  const state = useTVBoxImport({
    open,
    isCollectMode,
    existingApis,
    canWrite,
    isAdmin,
    globalSpiderProxyReady,
    onCancel,
    onImport,
  });

  const {
    inputMode,
    setInputMode,
    sourceUrl,
    setSourceUrl,
    fetchingUrl,
    fetchErrorMsg,
    setFetchErrorMsg,
    rawText,
    setRawText,
    parseResult,
    okItems,
    failItems,
    resultTab,
    setResultTab,
    selectedIds,
    setSelectedIds,
    selectedItems,
    effectiveProxyReady,
    useProxy,
    setUseProxy,
    probing,
    probeStopped,
    probeProgress,
    retestingIds,
    importing,
    importErrorMsg,
    invalidCollectNameCount,
    busy,
    resetParsedState,
    handleParse,
    handleFetchAndParse,
    handleRetestSingle,
    handleRetestAllFailed,
    handleNameChange,
    handleStopProbe,
    handleClose,
    handleConfirmImport,
  } = state;

  const columns = useMemo(
    () =>
      buildTVBoxPreviewColumns({
        activeTab: resultTab,
        isCollectMode,
        disabled: importing || probing,
        canRetest: canWrite,
        retestingIds,
        onNameChange: handleNameChange,
        onRetest: (item) => void handleRetestSingle(item),
      }),
    [resultTab, isCollectMode, importing, probing, canWrite, retestingIds, handleNameChange, handleRetestSingle],
  );

  const stats = parseResult?.stats;
  const showProgressPanel = fetchingUrl || probing || probeProgress.total > 0;
  const isPartialStopped = !probing && probeStopped && probeProgress.done < probeProgress.total;
  const progressPercent = fetchingUrl
    ? 100
    : probeProgress.total > 0
      ? Math.round((probeProgress.done / probeProgress.total) * 100)
      : 0;
  const progressStatus =
    fetchingUrl || probing
      ? "active"
      : isPartialStopped
        ? "normal"
        : okItems.length === 0
          ? "exception"
          : "success";
  const progressLabel = fetchingUrl
    ? "正在拉取订阅…"
    : probing
      ? `正在测速 ${probeProgress.done}/${probeProgress.total}`
      : isPartialStopped
        ? `已停止 ${probeProgress.done}/${probeProgress.total}`
        : okItems.length === 0
          ? "无可用源"
          : `完成 ${probeProgress.done}/${probeProgress.total}`;

  const currentTableData = resultTab === "ok" ? okItems : failItems;

  const tableEmptyText = probing
    ? resultTab === "ok"
      ? "正在测速，可用源将在此列出..."
      : "暂无失败源"
    : resultTab === "fail"
      ? "暂无失败源"
      : stats && stats.matched > 0 && stats.existingMatched === stats.matched
        ? "提取的站点均已存在"
        : stats && stats.matched === 0
          ? "未找到可导入的标准接口"
          : "暂无可用源";

  return (
    <Modal
      title={isCollectMode ? "导入 TVBox 订阅为采集站" : "导入 TVBox 订阅为自定义直连源"}
      open={open}
      width={880}
      onCancel={handleClose}
      maskClosable={!importing}
      destroyOnHidden
      footer={
        <Space>
          <Button disabled={importing} onClick={handleClose}>
            取消
          </Button>
          <Button
            type="primary"
            loading={importing}
            disabled={
              !canWrite ||
              fetchingUrl ||
              probing ||
              retestingIds.size > 0 ||
              selectedItems.length === 0 ||
              invalidCollectNameCount > 0
            }
            onClick={() => void handleConfirmImport()}
          >
            {`导入 (${selectedItems.length})`}
          </Button>
        </Space>
      }
    >
      <Space orientation="vertical" size={12} style={{ width: "100%" }}>
        <Space wrap style={{ justifyContent: "space-between", width: "100%" }}>
          <Segmented<"url" | "json">
            value={inputMode}
            disabled={busy}
            onChange={(val) => {
              setInputMode(val);
              setFetchErrorMsg(null);
            }}
            options={[
              { label: "网址拉取", value: "url" },
              { label: "粘贴 JSON", value: "json" },
            ]}
          />
          <Space size={6}>
            <span style={{ fontSize: 12 }}>走代理</span>
            {!effectiveProxyReady ? (
              <span
                style={{
                  fontSize: 12,
                  color: "var(--ant-color-text-tertiary, #8c8c8c)",
                }}
              >
                （系统网络代理未开启）
              </span>
            ) : null}
            <Switch
              size="small"
              checked={effectiveProxyReady && useProxy}
              disabled={busy || !effectiveProxyReady}
              onChange={setUseProxy}
            />
          </Space>
        </Space>

        {inputMode === "url" ? (
          <Space.Compact style={{ width: "100%" }}>
            <Input
              allowClear
              value={sourceUrl}
              disabled={busy}
              onChange={(e) => {
                const next = e.target.value;
                setSourceUrl(next);
                if (!next) {
                  resetParsedState(true);
                }
              }}
              onPressEnter={() => void handleFetchAndParse()}
              placeholder="请输入 TVBox 单仓订阅地址"
            />
            <Button
              type="primary"
              loading={fetchingUrl}
              disabled={!canWrite || !sourceUrl.trim() || probing || importing}
              onClick={() => void handleFetchAndParse()}
            >
              解析
            </Button>
          </Space.Compact>
        ) : (
          <>
            <Input.TextArea
              allowClear
              rows={5}
              value={rawText}
              disabled={busy}
              onChange={(e) => {
                const next = e.target.value;
                setRawText(next);
                if (!next) {
                  resetParsedState(false);
                }
              }}
              placeholder="粘贴 TVBox 单仓 JSON 配置内容（支持含 // 注释与尾逗号）"
            />
            <Button
              type="primary"
              disabled={!canWrite || !rawText.trim() || busy}
              onClick={handleParse}
            >
              解析
            </Button>
          </>
        )}

        {showProgressPanel ? (
          <div className={styles.progressPanel}>
            <Flex vertical gap={6}>
              <Flex align="center" justify="space-between" gap={8}>
                <Typography.Text className={styles.progressMeta} style={{ fontSize: 12 }}>
                  {progressLabel}
                </Typography.Text>
                <Space size={8} align="center" className={styles.progressMeta}>
                  {stats && stats.existingMatched > 0 ? (
                    <Tag color="warning" style={{ marginInlineEnd: 0 }}>
                      已存在 {stats.existingMatched}
                    </Tag>
                  ) : null}
                  {fetchingUrl || probing ? (
                    <Button size="small" onClick={handleStopProbe}>
                      停止
                    </Button>
                  ) : null}
                </Space>
              </Flex>
              <Progress
                percent={progressPercent}
                status={progressStatus}
                size="small"
                showInfo={false}
                style={{ margin: 0 }}
              />
            </Flex>
          </div>
        ) : null}

        {fetchErrorMsg ? <Alert type="error" showIcon title={fetchErrorMsg} /> : null}

        {parseResult?.error ? <Alert type="error" showIcon title={parseResult.error} /> : null}

        {!showProgressPanel && stats && !parseResult?.error && stats.existingMatched > 0 ? (
          <Space size={6} wrap>
            <Tag color="warning">已存在 {stats.existingMatched} 项</Tag>
          </Space>
        ) : null}

        {importErrorMsg ? <Alert type="warning" showIcon title={importErrorMsg} /> : null}

        {parseResult && !parseResult.error ? (
          <>
            {okItems.length > 0 || failItems.length > 0 ? (
              <Flex align="center" justify="space-between" gap={8} wrap>
                <Segmented<"ok" | "fail">
                  size="small"
                  value={resultTab}
                  onChange={setResultTab}
                  options={[
                    { label: `可用 (${okItems.length})`, value: "ok" },
                    { label: `失败 (${failItems.length})`, value: "fail" },
                  ]}
                />
                {resultTab === "fail" && failItems.length > 0 ? (
                  <Button
                    size="small"
                    disabled={!canWrite || busy || retestingIds.size > 0}
                    onClick={handleRetestAllFailed}
                  >
                    全部重测
                  </Button>
                ) : null}
              </Flex>
            ) : null}
            <Table<ParsedTVBoxSite>
              rowKey="id"
              size="small"
              pagination={false}
              scroll={{ y: 300 }}
              dataSource={currentTableData}
              columns={columns}
              rowSelection={
                resultTab === "ok"
                  ? {
                      selectedRowKeys: selectedIds,
                      onChange: (keys) => setSelectedIds(keys.map(String)),
                      getCheckboxProps: (record) => ({
                        disabled: probing || importing || retestingIds.has(record.id),
                      }),
                    }
                  : undefined
              }
              locale={{ emptyText: tableEmptyText }}
            />
          </>
        ) : null}
      </Space>
    </Modal>
  );
}
