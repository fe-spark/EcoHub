import { useCallback, useEffect, useRef, useState } from "react";
import axios from "axios";
import { API_CONFLICT, ApiDelete, ApiGet, ApiPatch, ApiPost, ApiPut } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { useManagePermission } from "@/lib/manage-permission";
import { useBannerDeck } from "./use-banner-deck";
import {
  BannerGenerateResult,
  BannerListView,
  BannerQuickConfigData,
  BannerRecord,
  BannerSourceOption,
} from "./types";

interface UseBannerWorkspaceOptions {
  targetSourceId: string;
  primaryId: string;
  primaryLoading: boolean;
  onSourcesSync: (
    sources: BannerSourceOption[] | undefined,
    resolvedSourceId: string,
    primarySourceId?: string,
  ) => void;
  hasPendingModal: boolean;
  onResetModals: (warnMessage?: string) => void;
}

/** 首页轮播工作区状态：消费外层统一传入的采集站 ID，并维护排序暂存与保存。 */
export function useBannerWorkspace({
  targetSourceId,
  primaryId,
  primaryLoading,
  onSourcesSync,
  hasPendingModal,
  onResetModals,
}: UseBannerWorkspaceOptions) {
  const { canWrite } = useManagePermission();
  const { message } = useAppMessage();

  const {
    banners,
    bannersRef,
    orderDirty,
    setBanners,
    replaceList,
    absorbServerList,
    discardOrder,
  } = useBannerDeck();

  const [resolvedSourceId, setResolvedSourceId] = useState(targetSourceId);
  const [quickConfig, setQuickConfig] = useState<BannerQuickConfigData | null>(null);
  const [loading, setLoading] = useState(false);
  const [orderSaving, setOrderSaving] = useState(false);
  const [generatingQuick, setGeneratingQuick] = useState(false);
  const [switchingManualMode, setSwitchingManualMode] = useState(false);

  const revisionRef = useRef("");
  const sourceIdRef = useRef(resolvedSourceId);
  const primaryIdRef = useRef(primaryId);
  const requestSeqRef = useRef(0);
  const listAbortRef = useRef<AbortController | null>(null);
  const generateAbortRef = useRef<AbortController | null>(null);
  const onSourcesSyncRef = useRef(onSourcesSync);
  const onResetModalsRef = useRef(onResetModals);
  const messageRef = useRef(message);

  sourceIdRef.current = resolvedSourceId;
  primaryIdRef.current = primaryId;
  onSourcesSyncRef.current = onSourcesSync;
  onResetModalsRef.current = onResetModals;
  messageRef.current = message;

  const fetchBanners = useCallback(
    async (sid: string) => {
      listAbortRef.current?.abort();
      const controller = new AbortController();
      listAbortRef.current = controller;
      const requestSeq = ++requestSeqRef.current;
      const prevSelected = sourceIdRef.current;
      setLoading(true);
      try {
        const resp = await ApiGet<BannerListView>(
          "/manage/banners",
          sid ? { sourceId: sid } : undefined,
          undefined,
          { signal: controller.signal },
        );
        if (controller.signal.aborted || requestSeq !== requestSeqRef.current) return;
        if (resp.code === 0 && resp.data) {
          const nextId = resp.data.sourceId || sid;
          onSourcesSyncRef.current(resp.data.sources, nextId, resp.data.primarySourceId);
          sourceIdRef.current = nextId;
          setResolvedSourceId(nextId);
          revisionRef.current = resp.data.revision || "";
          setQuickConfig(resp.data.quickConfig ?? null);
          if (nextId !== prevSelected) {
            replaceList(resp.data.items || []);
          } else {
            absorbServerList(resp.data.items || []);
          }
        } else {
          messageRef.current.error(resp.msg || "获取轮播列表失败");
        }
      } catch (err) {
        if (controller.signal.aborted || axios.isCancel(err)) return;
        messageRef.current.error("网络异常，获取轮播列表失败");
      } finally {
        if (listAbortRef.current === controller) {
          listAbortRef.current = null;
        }
        if (requestSeq === requestSeqRef.current) {
          setLoading(false);
        }
      }
    },
    [absorbServerList, replaceList],
  );

  useEffect(() => {
    if (primaryLoading) return;
    if (hasPendingModal) {
      onResetModalsRef.current();
    }
    void fetchBanners(targetSourceId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fetchBanners, primaryLoading, targetSourceId]);

  useEffect(() => {
    return () => {
      listAbortRef.current?.abort();
      generateAbortRef.current?.abort();
    };
  }, []);

  const refreshAfterWrite = useCallback(
    (sourceAtWrite: string, primaryAtWrite: string) => {
      if (!sourceAtWrite || sourceIdRef.current !== sourceAtWrite) return;
      if (primaryIdRef.current !== primaryAtWrite) return;
      void fetchBanners(sourceAtWrite);
    },
    [fetchBanners],
  );

  const handleSortList = useCallback(
    (nextList: BannerRecord[]) => {
      setBanners(nextList);
    },
    [setBanners],
  );

  const handleMoveOrder = useCallback(
    (index: number, direction: "up" | "down") => {
      const current = bannersRef.current;
      const targetIndex = direction === "up" ? index - 1 : index + 1;
      if (targetIndex < 0 || targetIndex >= current.length) return;
      const updated = [...current];
      const temp = updated[index];
      updated[index] = updated[targetIndex];
      updated[targetIndex] = temp;
      setBanners(updated);
    },
    [bannersRef, setBanners],
  );

  const handleSaveOrder = useCallback(async () => {
    const activeSourceId = sourceIdRef.current;
    const activePrimaryId = primaryIdRef.current;
    if (!canWrite || !activeSourceId) return;
    const draft = bannersRef.current;
    setOrderSaving(true);
    try {
      const resp = await ApiPut<BannerListView>("/manage/banners/order", {
        sourceId: activeSourceId,
        revision: revisionRef.current,
        ids: draft.map((item) => item.id),
      });
      const stillHere =
        sourceIdRef.current === activeSourceId && primaryIdRef.current === activePrimaryId;
      if (resp.code === 0 && resp.data) {
        if (stillHere) {
          revisionRef.current = resp.data.revision;
          replaceList(resp.data.items || []);
        }
        message.success(resp.msg || "排片顺序已保存");
        return;
      }
      if (resp.code === API_CONFLICT) {
        message.warning(
          stillHere
            ? "轮播已被修改，已刷新为最新数据，请确认顺序后再保存"
            : "轮播已被修改，当前站点已切换，请回到原站点后再保存",
        );
        if (stillHere) refreshAfterWrite(activeSourceId, activePrimaryId);
        return;
      }
      message.error(resp.msg || "排序保存失败");
    } catch {
      message.error("网络异常，排序保存失败");
    } finally {
      setOrderSaving(false);
    }
  }, [bannersRef, canWrite, message, refreshAfterWrite, replaceList]);

  const handleDelete = useCallback(
    async (id: string) => {
      const activeSourceId = sourceIdRef.current;
      const activePrimaryId = primaryIdRef.current;
      if (!activeSourceId) return;
      try {
        const querySource = `?sourceId=${encodeURIComponent(activeSourceId)}`;
        const resp = await ApiDelete(
          `/manage/banners/${encodeURIComponent(String(id))}${querySource}`,
        );
        if (resp.code === 0) {
          message.success("删除成功");
          refreshAfterWrite(activeSourceId, activePrimaryId);
        } else {
          message.error(resp.msg || "删除失败");
        }
      } catch {
        message.error("网络异常，删除失败");
      }
    },
    [message, refreshAfterWrite],
  );

  const applyPublishedDeck = useCallback(
    (view: BannerListView) => {
      revisionRef.current = view.revision;
      setQuickConfig(view.quickConfig ?? null);
      replaceList(view.items || []);
    },
    [replaceList],
  );

  const updateQuickConfig = useCallback((cfg: BannerQuickConfigData) => {
    setQuickConfig(cfg);
  }, []);

  const handleToggleManualMode = useCallback(
    async (nextManual: boolean): Promise<BannerQuickConfigData | null> => {
      const activeSourceId = sourceIdRef.current;
      const activePrimaryId = primaryIdRef.current;
      if (!canWrite || !activeSourceId) return null;
      setSwitchingManualMode(true);
      try {
        const resp = await ApiPatch<BannerQuickConfigData>("/manage/banners/quick-config", {
          sourceId: activeSourceId,
          manualMode: nextManual,
        });
        if (sourceIdRef.current !== activeSourceId || primaryIdRef.current !== activePrimaryId) {
          return null;
        }
        if (resp.code === 0 && resp.data) {
          setQuickConfig(resp.data);
          message.success(nextManual ? "已切换为手动排片" : "已切换为自动排片");
          return resp.data;
        }
        message.error(resp.msg || "切换排片模式失败");
        return null;
      } catch {
        message.error("网络异常，切换排片模式失败");
        return null;
      } finally {
        setSwitchingManualMode(false);
      }
    },
    [canWrite, message],
  );

  const handleClearBanners = useCallback(async (): Promise<boolean> => {
    const activeSourceId = sourceIdRef.current;
    const activePrimaryId = primaryIdRef.current;
    if (!canWrite || !activeSourceId) return false;
    try {
      const resp = await ApiDelete(
        `/manage/banners?sourceId=${encodeURIComponent(activeSourceId)}`,
      );
      if (sourceIdRef.current !== activeSourceId || primaryIdRef.current !== activePrimaryId) {
        return false;
      }
      if (resp.code === 0) {
        discardOrder();
        replaceList([]);
        message.success("轮播已清空");
        refreshAfterWrite(activeSourceId, activePrimaryId);
        return true;
      }
      message.error(resp.msg || "清空轮播失败");
      return false;
    } catch {
      message.error("网络异常，清空轮播失败");
      return false;
    }
  }, [canWrite, discardOrder, message, refreshAfterWrite, replaceList]);

  const handleGenerateQuick = useCallback(async (): Promise<BannerGenerateResult | null> => {
    const activeSourceId = sourceIdRef.current;
    const activePrimaryId = primaryIdRef.current;
    if (!canWrite || !activeSourceId) return null;

    generateAbortRef.current?.abort();
    const controller = new AbortController();
    generateAbortRef.current = controller;
    setGeneratingQuick(true);
    try {
      const resp = await ApiPost<BannerGenerateResult>(
        "/manage/banners/generate",
        { sourceId: activeSourceId },
        { signal: controller.signal },
      );
      if (
        controller.signal.aborted ||
        sourceIdRef.current !== activeSourceId ||
        primaryIdRef.current !== activePrimaryId
      ) {
        return null;
      }
      if (resp.code !== 0 || !resp.data) {
        message.error(resp.msg || "排片失败");
        return null;
      }
      const result = resp.data;
      if (result.skipped?.length) {
        const text = result.skipped
          .map((item) => {
            const label = item.categoryName || item.categoryId;
            return item.reason === "not_site_category"
              ? `${label}（不是该站分类）`
              : `${label}（要 ${item.requested} 部，只有 ${item.got} 部）`;
          })
          .join("、");
        message.warning(`部分分类没有排满：${text}`);
      }
      return { ...result, items: result.items || [], skipped: result.skipped || [] };
    } catch (err) {
      if (controller.signal.aborted || axios.isCancel(err)) return null;
      message.error("网络异常，排片失败");
      return null;
    } finally {
      if (generateAbortRef.current === controller) {
        generateAbortRef.current = null;
        setGeneratingQuick(false);
      }
    }
  }, [canWrite, message]);

  const handleAutoSyncQuick = useCallback(async (reset = false): Promise<boolean> => {
    const activeSourceId = sourceIdRef.current;
    const activePrimaryId = primaryIdRef.current;
    if (!canWrite || !activeSourceId) return false;

    setGeneratingQuick(true);
    try {
      const resp = await ApiPost<{ accepted?: boolean }>("/manage/banners/sync", {
        sourceId: activeSourceId,
        async: true,
        reset,
      });
      if (sourceIdRef.current !== activeSourceId || primaryIdRef.current !== activePrimaryId) {
        return false;
      }
      if (resp.code === 0) {
        return true;
      }
      message.error(resp.msg || "排片失败");
      return false;
    } catch {
      message.error("网络异常，排片失败");
      return false;
    } finally {
      setGeneratingQuick(false);
    }
  }, [canWrite, message]);

  return {
    sourceId: resolvedSourceId || targetSourceId,
    banners,
    quickConfig,
    orderDirty,
    loading,
    orderSaving,
    generatingQuick,
    switchingManualMode,
    canWrite,
    refreshAfterWrite,
    handleSortList,
    handleMoveOrder,
    handleSaveOrder,
    handleDelete,
    handleClearBanners,
    handleGenerateQuick,
    handleAutoSyncQuick,
    handleToggleManualMode,
    updateQuickConfig,
    discardOrder,
    applyPublishedDeck,
  };
}
