"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  Alert,
  Button,
  Input,
  Modal,
  Segmented,
  Space,
  Switch,
  Table,
  Tag,
} from "antd";
import { useAppMessage } from "@/lib/useAppMessage";
import {
  type ParsedTVBoxSite,
  parseTVBoxSitesJson,
  type TVBoxParseResult,
  utf8ByteLength,
} from "@/lib/tvbox-import";
import {
  fetchSpiderProxyReady,
  fetchTVBoxUrlContent,
  MAX_NAME_BYTES,
  type ProbeState,
  probeTVBoxSites,
} from "./probe";
import { buildTVBoxPreviewColumns } from "./columns";

export interface TVBoxImportSummary {
  imported: number;
  failed: { id: string; name: string; reason: string }[];
}

export interface TVBoxImportModalProps {
  open: boolean;
  /** collect: 采集站管理页（默认禁用入库）；direct: 订阅页自定义直连源 */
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
  const { message } = useAppMessage();
  const isCollectMode = mode === "collect";

  const [inputMode, setInputMode] = useState<"url" | "json">("url");
  const [sourceUrl, setSourceUrl] = useState("");
  const [fetchingUrl, setFetchingUrl] = useState(false);
  const [fetchErrorMsg, setFetchErrorMsg] = useState<string | null>(null);
  const [rawText, setRawText] = useState("");
  const [parseResult, setParseResult] = useState<TVBoxParseResult | null>(null);
  const [items, setItems] = useState<ParsedTVBoxSite[]>([]);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [proxyReadyState, setProxyReadyState] = useState(false);
  const [useProxy, setUseProxy] = useState(false);
  const [probeMap, setProbeMap] = useState<Record<string, ProbeState>>({});
  const [probing, setProbing] = useState(false);
  const [probeProgress, setProbeProgress] = useState<{ done: number; total: number }>({
    done: 0,
    total: 0,
  });
  const [importing, setImporting] = useState(false);
  const [importErrorMsg, setImportErrorMsg] = useState<string | null>(null);

  const probeCancelRef = useRef(false);
  const effectiveProxyReady =
    globalSpiderProxyReady !== undefined ? globalSpiderProxyReady : proxyReadyState;

  useEffect(() => {
    if (open) {
      probeCancelRef.current = false;
      if (globalSpiderProxyReady === undefined && isAdmin) {
        let active = true;
        void fetchSpiderProxyReady(true).then((ready) => {
          if (active) setProxyReadyState(ready);
        });
        return () => {
          active = false;
        };
      }
      return;
    }
    probeCancelRef.current = true;
    setInputMode("url");
    setSourceUrl("");
    setFetchingUrl(false);
    setFetchErrorMsg(null);
    setRawText("");
    setParseResult(null);
    setItems([]);
    setSelectedIds([]);
    setUseProxy(false);
    setProbeMap({});
    setProbing(false);
    setProbeProgress({ done: 0, total: 0 });
    setImporting(false);
    setImportErrorMsg(null);
  }, [open, globalSpiderProxyReady, isAdmin]);

  const applyParsedRaw = (text: string) => {
    const result = parseTVBoxSitesJson(text, {
      existingApis,
      maxNameBytes: isCollectMode ? MAX_NAME_BYTES : undefined,
    });
    setParseResult(result);
    setItems(result.items);
    setProbeMap({});
    setImportErrorMsg(null);
    setProbeProgress({ done: 0, total: 0 });
    setSelectedIds(result.items.filter((item) => !item.alreadyExists).map((item) => item.id));
  };

  const handleParse = () => {
    setFetchErrorMsg(null);
    applyParsedRaw(rawText);
  };

  const handleFetchAndParse = async () => {
    const trimmed = sourceUrl.trim();
    if (!trimmed || fetchingUrl || probing || importing) return;
    setFetchingUrl(true);
    setFetchErrorMsg(null);
    setParseResult(null);
    setItems([]);
    setSelectedIds([]);
    setProbeMap({});
    setImportErrorMsg(null);
    try {
      const res = await fetchTVBoxUrlContent(
        trimmed,
        Boolean(effectiveProxyReady && useProxy),
      );
      if (res.error || res.content === undefined) {
        setFetchErrorMsg(res.error || "拉取订阅地址失败");
        return;
      }
      setRawText(res.content);
      applyParsedRaw(res.content);
    } finally {
      setFetchingUrl(false);
    }
  };

  const handleClear = () => {
    setSourceUrl("");
    setFetchErrorMsg(null);
    setRawText("");
    setParseResult(null);
    setItems([]);
    setSelectedIds([]);
    setProbeMap({});
    setImportErrorMsg(null);
    setProbeProgress({ done: 0, total: 0 });
  };

  const handleNameChange = (id: string, nextName: string) => {
    setItems((prev) =>
      prev.map((item) => (item.id === id ? { ...item, name: nextName } : item)),
    );
  };

  const selectedItems = useMemo(() => {
    const idSet = new Set(selectedIds);
    return items.filter((item) => idSet.has(item.id));
  }, [items, selectedIds]);

  const okProbeIds = useMemo(
    () => items.filter((item) => probeMap[item.id]?.status === "ok").map((item) => item.id),
    [items, probeMap],
  );

  const invalidCollectNameCount = useMemo(() => {
    if (!isCollectMode) return 0;
    return selectedItems.filter((item) => {
      const name = item.name.trim();
      const bytes = utf8ByteLength(name);
      return bytes === 0 || bytes > MAX_NAME_BYTES;
    }).length;
  }, [isCollectMode, selectedItems]);

  const handleBatchProbe = async () => {
    if (!canWrite || probing || selectedItems.length === 0) return;
    const targets = selectedItems;

    probeCancelRef.current = false;
    setProbing(true);
    setProbeProgress({ done: 0, total: targets.length });
    setProbeMap((prev) => {
      const next = { ...prev };
      for (const item of targets) {
        next[item.id] = { status: "testing" };
      }
      return next;
    });

    try {
      const result = await probeTVBoxSites({
        items: targets,
        useProxy: Boolean(effectiveProxyReady && useProxy),
        isCancelled: () => probeCancelRef.current,
        onItemUpdate: (id, state) =>
          setProbeMap((prev) => ({ ...prev, [id]: state })),
        onProgress: (done, total) => setProbeProgress({ done, total }),
      });
      if (!probeCancelRef.current) {
        message.info(`测活完成：可用 ${result.ok} 条，失败 ${result.total - result.ok} 条`);
      }
    } finally {
      if (!probeCancelRef.current) {
        setProbing(false);
      }
    }
  };

  const handleStopProbe = () => {
    probeCancelRef.current = true;
    setProbing(false);
    setProbeMap((prev) => {
      const next = { ...prev };
      for (const id of Object.keys(next)) {
        if (next[id]?.status === "testing") {
          delete next[id];
        }
      }
      return next;
    });
  };

  const handleSelectOnlyOk = () => {
    setSelectedIds(okProbeIds);
  };

  const handleConfirmImport = async () => {
    if (!canWrite || importing || probing || selectedItems.length === 0) return;
    if (invalidCollectNameCount > 0) {
      message.warning(`有 ${invalidCollectNameCount} 条选中站点名称为空或超过 ${MAX_NAME_BYTES} 字节`);
      return;
    }

    setImporting(true);
    setImportErrorMsg(null);
    try {
      const cleaned = selectedItems.map((item) => ({
        ...item,
        name: item.name.trim(),
      }));
      const summary = await onImport(cleaned, {
        useProxy: Boolean(effectiveProxyReady && useProxy),
      });
      if (summary.failed.length === 0) {
        onCancel();
        return;
      }
      const failedIdSet = new Set(summary.failed.map((f) => f.id));
      const importedIdSet = new Set(
        cleaned.filter((item) => !failedIdSet.has(item.id)).map((item) => item.id),
      );
      setItems((prev) =>
        prev.map((item) =>
          importedIdSet.has(item.id) ? { ...item, alreadyExists: true } : item,
        ),
      );
      setSelectedIds(summary.failed.map((f) => f.id));
      const preview = summary.failed
        .slice(0, 5)
        .map((f) => `${f.name}（${f.reason}）`)
        .join("；");
      setImportErrorMsg(
        `成功导入 ${summary.imported} 条，失败 ${summary.failed.length} 条：${preview}${summary.failed.length > 5 ? "…" : ""}`,
      );
    } finally {
      setImporting(false);
    }
  };

  const columns = useMemo(
    () =>
      buildTVBoxPreviewColumns({
        isCollectMode,
        disabled: importing || probing,
        probeMap,
        onNameChange: handleNameChange,
      }),
    [isCollectMode, importing, probing, probeMap],
  );

  const stats = parseResult?.stats;

  const busy = fetchingUrl || probing || importing;

  return (
    <Modal
      title={isCollectMode ? "导入 TVBox 订阅为采集站" : "导入 TVBox 订阅为自定义直连源"}
      open={open}
      width={860}
      onCancel={() => {
        if (importing) return;
        probeCancelRef.current = true;
        setProbing(false);
        onCancel();
      }}
      maskClosable={!importing}
      destroyOnHidden
      footer={
        <Space>
          <Button
            disabled={importing}
            onClick={() => {
              probeCancelRef.current = true;
              setProbing(false);
              onCancel();
            }}
          >
            取消
          </Button>
          <Button
            type="primary"
            loading={importing}
            disabled={!canWrite || fetchingUrl || probing || selectedItems.length === 0 || invalidCollectNameCount > 0}
            onClick={() => void handleConfirmImport()}
          >
            {isCollectMode
              ? `禁用状态导入 (${selectedItems.length})`
              : `导入到直连源 (${selectedItems.length})`}
          </Button>
        </Space>
      }
    >
      <Space orientation="vertical" size={12} style={{ width: "100%" }}>
        <Alert
          type="info"
          showIcon
          title={
            isCollectMode
              ? "支持直接输入订阅网址或粘贴 JSON；仅提取 type 为 0（XML）或 1（JSON）的标准接口并默认禁用导入。"
              : "支持直接输入订阅网址或粘贴 JSON；仅提取 type 为 0（XML）或 1（JSON）的标准直连源，需点击页面保存生效。"
          }
        />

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
          {effectiveProxyReady ? (
            <Space size={6}>
              <span style={{ fontSize: 12 }}>走采集代理（拉取/测活）</span>
              <Switch size="small" checked={useProxy} disabled={busy} onChange={setUseProxy} />
            </Space>
          ) : null}
        </Space>

        {inputMode === "url" ? (
          <Space.Compact style={{ width: "100%" }}>
            <Input
              value={sourceUrl}
              disabled={busy}
              onChange={(e) => setSourceUrl(e.target.value)}
              onPressEnter={() => void handleFetchAndParse()}
              placeholder="请输入 TVBox 单仓订阅地址"
            />
            <Button
              type="primary"
              loading={fetchingUrl}
              disabled={!canWrite || !sourceUrl.trim() || probing || importing}
              onClick={() => void handleFetchAndParse()}
            >
              拉取并解析
            </Button>
            <Button disabled={busy || (!sourceUrl && !parseResult && !fetchErrorMsg)} onClick={handleClear}>
              清空
            </Button>
          </Space.Compact>
        ) : (
          <>
            <Input.TextArea
              rows={5}
              value={rawText}
              disabled={busy}
              onChange={(e) => setRawText(e.target.value)}
              placeholder="粘贴 TVBox 单仓 JSON 配置内容（支持含 // 注释与尾逗号）"
            />
            <Space wrap>
              <Button type="primary" disabled={!rawText.trim() || busy} onClick={handleParse}>
                解析 JSON
              </Button>
              <Button disabled={busy || (!rawText && !parseResult)} onClick={handleClear}>
                清空
              </Button>
            </Space>
          </>
        )}

        {items.length > 0 ? (
          <Space wrap>
            <Button
              loading={probing}
              disabled={!canWrite || fetchingUrl || importing || selectedItems.length === 0}
              onClick={() => void handleBatchProbe()}
            >
              {probing
                ? `测活中 (${probeProgress.done}/${probeProgress.total})`
                : `批量测活 (${selectedItems.length})`}
            </Button>
            {probing ? (
              <Button onClick={handleStopProbe}>停止测活</Button>
            ) : null}
            <Button disabled={busy || okProbeIds.length === 0} onClick={handleSelectOnlyOk}>
              仅选可用项 ({okProbeIds.length})
            </Button>
          </Space>
        ) : null}

        {fetchErrorMsg ? <Alert type="error" showIcon title={fetchErrorMsg} /> : null}

        {parseResult?.error ? <Alert type="error" showIcon title={parseResult.error} /> : null}

        {stats && !parseResult?.error ? (
          <Space size={6} wrap>
            <Tag>共 {stats.total} 项</Tag>
            <Tag color="blue">提取 {stats.matched} 项</Tag>
            {stats.filteredPlugin > 0 ? <Tag>过滤插件源 {stats.filteredPlugin} 项</Tag> : null}
            {stats.filteredInvalidApi > 0 ? (
              <Tag>过滤无效地址 {stats.filteredInvalidApi} 项</Tag>
            ) : null}
            {stats.dedupedInPayload > 0 ? <Tag>内部去重 {stats.dedupedInPayload} 项</Tag> : null}
            {stats.existingMatched > 0 ? (
              <Tag color="warning">已存在 {stats.existingMatched} 项</Tag>
            ) : null}
          </Space>
        ) : null}

        {importErrorMsg ? (
          <Alert type="warning" showIcon title={importErrorMsg} />
        ) : null}

        {parseResult && !parseResult.error ? (
          <Table<ParsedTVBoxSite>
            rowKey="id"
            size="small"
            pagination={false}
            scroll={{ y: 300 }}
            dataSource={items}
            columns={columns}
            rowSelection={{
              selectedRowKeys: selectedIds,
              onChange: (keys) => setSelectedIds(keys.map(String)),
              getCheckboxProps: () => ({ disabled: probing || importing }),
            }}
            locale={{ emptyText: "未找到可导入的 type: 0 / 1 标准接口" }}
          />
        ) : null}
      </Space>
    </Modal>
  );
}
