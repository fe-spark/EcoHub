import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useAppMessage } from "@/lib/useAppMessage";
import {
  type ParsedTVBoxSite,
  parseTVBoxSitesJson,
  type TVBoxParseResult,
  utf8ByteLength,
} from "@/lib/tvbox-import";
import {
  type FailedTVBoxSite,
  fetchSpiderProxyReady,
  fetchTVBoxUrlContent,
  MAX_NAME_BYTES,
  probeSingleTVBoxSite,
  probeTVBoxSites,
} from "./probe";

export interface TVBoxImportSummary {
  imported: number;
  failed: { id: string; name: string; reason: string }[];
}

export interface ProbeProgress {
  done: number;
  total: number;
  ok: number;
  fail: number;
}

const EMPTY_PROBE_PROGRESS: ProbeProgress = {
  done: 0,
  total: 0,
  ok: 0,
  fail: 0,
};

export interface UseTVBoxImportOptions {
  open: boolean;
  isCollectMode: boolean;
  existingApis: string[];
  canWrite: boolean;
  isAdmin: boolean;
  globalSpiderProxyReady?: boolean;
  onCancel: () => void;
  onImport: (
    items: ParsedTVBoxSite[],
    options: { useProxy: boolean },
  ) => Promise<TVBoxImportSummary>;
}

/** 管理 TVBox 导入弹窗的状态流：自动测活、可用/失败分组、单条或批量重测。 */
export function useTVBoxImport({
  open,
  isCollectMode,
  existingApis,
  canWrite,
  isAdmin,
  globalSpiderProxyReady,
  onCancel,
  onImport,
}: UseTVBoxImportOptions) {
  const { message } = useAppMessage();

  const [inputMode, setInputMode] = useState<"url" | "json">("url");
  const [sourceUrl, setSourceUrl] = useState("");
  const [fetchingUrl, setFetchingUrl] = useState(false);
  const [fetchErrorMsg, setFetchErrorMsg] = useState<string | null>(null);
  const [rawText, setRawText] = useState("");
  const [parseResult, setParseResult] = useState<TVBoxParseResult | null>(null);
  const [okItems, setOkItems] = useState<ParsedTVBoxSite[]>([]);
  const [failItems, setFailItems] = useState<FailedTVBoxSite[]>([]);
  const [resultTab, setResultTab] = useState<"ok" | "fail">("ok");
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [proxyReadyState, setProxyReadyState] = useState(false);
  const [useProxy, setUseProxy] = useState(false);
  const [probing, setProbing] = useState(false);
  const [probeStopped, setProbeStopped] = useState(false);
  const [probeProgress, setProbeProgress] = useState<ProbeProgress>(EMPTY_PROBE_PROGRESS);
  const [retestingIds, setRetestingIds] = useState<Set<string>>(() => new Set());
  const [importing, setImporting] = useState(false);
  const [importErrorMsg, setImportErrorMsg] = useState<string | null>(null);

  // 单调递增的任务 ID，确保关窗/停止/重新拉取后在途请求不会写回旧状态
  const probeRunIdRef = useRef(0);
  const effectiveProxyReady =
    globalSpiderProxyReady !== undefined ? globalSpiderProxyReady : proxyReadyState;

  useEffect(() => {
    if (open) {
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
    probeRunIdRef.current += 1;
    setInputMode("url");
    setSourceUrl("");
    setFetchingUrl(false);
    setFetchErrorMsg(null);
    setRawText("");
    setParseResult(null);
    setOkItems([]);
    setFailItems([]);
    setResultTab("ok");
    setSelectedIds([]);
    setUseProxy(false);
    setProbing(false);
    setProbeStopped(false);
    setProbeProgress(EMPTY_PROBE_PROGRESS);
    setRetestingIds(new Set());
    setImporting(false);
    setImportErrorMsg(null);
  }, [open, globalSpiderProxyReady, isAdmin]);

  const resetParsedState = (clearRawText = false) => {
    probeRunIdRef.current += 1;
    setProbing(false);
    setProbeStopped(false);
    setFetchErrorMsg(null);
    if (clearRawText) {
      setRawText("");
    }
    setParseResult(null);
    setOkItems([]);
    setFailItems([]);
    setResultTab("ok");
    setSelectedIds([]);
    setRetestingIds(new Set());
    setImportErrorMsg(null);
    setProbeProgress(EMPTY_PROBE_PROGRESS);
  };

  /** 执行批量测活，将结果流式分流到可用或失败列表。 */
  const runProbeBatch = async (
    candidates: ParsedTVBoxSite[],
    proxyEnabled: boolean,
    mode: "initial" | "retest-fail",
  ) => {
    const runId = ++probeRunIdRef.current;
    const isCancelled = () => probeRunIdRef.current !== runId;
    const candidateById = new Map(candidates.map((item) => [item.id, item]));

    setProbing(true);
    setProbeStopped(false);
    setProbeProgress({ done: 0, total: candidates.length, ok: 0, fail: 0 });

    let okCount = 0;
    let failCount = 0;
    try {
      const summary = await probeTVBoxSites({
        items: candidates,
        useProxy: proxyEnabled,
        isCancelled,
        onItemUpdate: (id, state) => {
          const matched = candidateById.get(id);
          if (!matched) return;
          if (state.status === "ok") {
            okCount += 1;
            setFailItems((prev) => prev.filter((item) => item.id !== id));
            setOkItems((prev) =>
              prev.some((item) => item.id === id) ? prev : [...prev, matched],
            );
            setSelectedIds((prev) => (prev.includes(id) ? prev : [...prev, id]));
          } else {
            failCount += 1;
            const failedEntry: FailedTVBoxSite = {
              ...matched,
              reason: state.message || "测速失败",
            };
            if (mode === "retest-fail") {
              setFailItems((prev) =>
                prev.map((item) => (item.id === id ? failedEntry : item)),
              );
            } else {
              setFailItems((prev) => [...prev, failedEntry]);
            }
          }
        },
        onProgress: (done, total) => {
          setProbeProgress({ done, total, ok: okCount, fail: failCount });
        },
      });
      if (!isCancelled()) {
        if (mode === "retest-fail") {
          if (summary.ok > 0) {
            message.success(`重测完成：恢复可用 ${summary.ok} 条，仍失败 ${summary.fail} 条`);
          } else {
            message.warning(`重测完成：${summary.fail} 条仍不可用`);
          }
        } else if (summary.ok === 0) {
          message.warning(`测速完成：共检测 ${summary.total} 条，均不可用`);
          setResultTab("fail");
        } else {
          message.success(`测速完成：可用 ${summary.ok} 条，失败 ${summary.fail} 条`);
        }
      }
    } finally {
      if (!isCancelled()) {
        setProbing(false);
      }
    }
  };

  /** 解析 JSON 后自动对非已存在站点并发测活。 */
  const parseAndAutoProbe = async (text: string, proxyEnabled: boolean) => {
    const result = parseTVBoxSitesJson(text, {
      existingApis,
      maxNameBytes: isCollectMode ? MAX_NAME_BYTES : undefined,
    });
    setParseResult(result);
    setOkItems([]);
    setFailItems([]);
    setResultTab("ok");
    setSelectedIds([]);
    setRetestingIds(new Set());
    setImportErrorMsg(null);
    setProbeStopped(false);

    if (result.error) {
      probeRunIdRef.current += 1;
      setProbing(false);
      setProbeProgress(EMPTY_PROBE_PROGRESS);
      return;
    }

    const candidates = result.items.filter((item) => !item.alreadyExists);
    if (candidates.length === 0) {
      probeRunIdRef.current += 1;
      setProbing(false);
      setProbeProgress(EMPTY_PROBE_PROGRESS);
      return;
    }

    await runProbeBatch(candidates, proxyEnabled, "initial");
  };

  const handleParse = () => {
    if (!canWrite || !rawText.trim() || fetchingUrl || probing || importing) return;
    setFetchErrorMsg(null);
    void parseAndAutoProbe(rawText, Boolean(effectiveProxyReady && useProxy));
  };

  const handleFetchAndParse = async () => {
    const trimmed = sourceUrl.trim();
    if (!canWrite || !trimmed || fetchingUrl || probing || importing) return;
    const proxyEnabled = Boolean(effectiveProxyReady && useProxy);
    setFetchingUrl(true);
    resetParsedState(false);
    const fetchRunId = probeRunIdRef.current;
    try {
      const res = await fetchTVBoxUrlContent(trimmed, proxyEnabled);
      // 关窗或清空后再返回时直接丢弃结果，避免在后台误触发测活
      if (probeRunIdRef.current !== fetchRunId) return;
      if (res.error || res.content === undefined) {
        setFetchErrorMsg(res.error || "拉取订阅地址失败");
        return;
      }
      setRawText(res.content);
      setFetchingUrl(false);
      await parseAndAutoProbe(res.content, proxyEnabled);
    } finally {
      if (probeRunIdRef.current === fetchRunId) {
        setFetchingUrl(false);
      }
    }
  };

  const handleRetestSingle = useCallback(
    async (target: ParsedTVBoxSite) => {
      if (!canWrite || fetchingUrl || probing || importing) return;
      if (retestingIds.has(target.id)) return;
      const runId = probeRunIdRef.current;
      const proxyEnabled = Boolean(effectiveProxyReady && useProxy);

      setRetestingIds((prev) => new Set(prev).add(target.id));
      try {
        const state = await probeSingleTVBoxSite(target, proxyEnabled);
        if (probeRunIdRef.current !== runId) return;
        const cleanItem: ParsedTVBoxSite = {
          id: target.id,
          key: target.key,
          name: target.name,
          rawName: target.rawName,
          type: target.type,
          format: target.format,
          api: target.api,
          dedupeKey: target.dedupeKey,
          searchable: target.searchable,
          alreadyExists: target.alreadyExists,
        };
        if (state.status === "ok") {
          setFailItems((prev) => prev.filter((item) => item.id !== target.id));
          setOkItems((prev) =>
            prev.some((item) => item.id === target.id)
              ? prev.map((item) => (item.id === target.id ? cleanItem : item))
              : [...prev, cleanItem],
          );
          setSelectedIds((prev) =>
            prev.includes(target.id) ? prev : [...prev, target.id],
          );
          message.success(`「${target.name}」测速可用`);
        } else {
          const failedEntry: FailedTVBoxSite = {
            ...cleanItem,
            reason: state.message || "测速失败",
          };
          setOkItems((prev) => prev.filter((item) => item.id !== target.id));
          setSelectedIds((prev) => prev.filter((id) => id !== target.id));
          setFailItems((prev) =>
            prev.some((item) => item.id === target.id)
              ? prev.map((item) => (item.id === target.id ? failedEntry : item))
              : [...prev, failedEntry],
          );
          message.warning(`「${target.name}」测速失败：${failedEntry.reason}`);
        }
      } finally {
        if (probeRunIdRef.current === runId) {
          setRetestingIds((prev) => {
            const next = new Set(prev);
            next.delete(target.id);
            return next;
          });
        }
      }
    },
    [canWrite, effectiveProxyReady, fetchingUrl, importing, message, probing, retestingIds, useProxy],
  );

  const handleRetestAllFailed = () => {
    if (!canWrite || fetchingUrl || probing || importing || failItems.length === 0) return;
    void runProbeBatch(
      failItems,
      Boolean(effectiveProxyReady && useProxy),
      "retest-fail",
    );
  };

  const handleNameChange = useCallback((id: string, nextName: string) => {
    setOkItems((prev) =>
      prev.map((item) => (item.id === id ? { ...item, name: nextName } : item)),
    );
    setFailItems((prev) =>
      prev.map((item) => (item.id === id ? { ...item, name: nextName } : item)),
    );
  }, []);

  const selectedItems = useMemo(() => {
    const idSet = new Set(selectedIds);
    return okItems.filter((item) => idSet.has(item.id));
  }, [okItems, selectedIds]);

  const invalidCollectNameCount = useMemo(() => {
    if (!isCollectMode) return 0;
    return selectedItems.filter((item) => {
      const name = item.name.trim();
      const bytes = utf8ByteLength(name);
      return bytes === 0 || bytes > MAX_NAME_BYTES;
    }).length;
  }, [isCollectMode, selectedItems]);

  const handleStopProbe = () => {
    probeRunIdRef.current += 1;
    if (fetchingUrl) {
      setFetchingUrl(false);
      return;
    }
    setProbing(false);
    setProbeStopped(true);
  };

  const handleClose = () => {
    if (importing) return;
    probeRunIdRef.current += 1;
    setFetchingUrl(false);
    setProbing(false);
    onCancel();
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
      setOkItems((prev) => prev.filter((item) => !importedIdSet.has(item.id)));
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

  return {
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
    busy: fetchingUrl || probing || importing,
    resetParsedState,
    handleParse,
    handleFetchAndParse,
    handleRetestSingle,
    handleRetestAllFailed,
    handleNameChange,
    handleStopProbe,
    handleClose,
    handleConfirmImport,
  };
}
