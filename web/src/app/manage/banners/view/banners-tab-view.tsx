"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { Button, Empty, Space, Spin, Switch, Tag, Tooltip } from "antd";
import {
  DesktopOutlined,
  PlusOutlined,
  SyncOutlined,
} from "@ant-design/icons";

import { useAppMessage } from "@/lib/useAppMessage";
import { useTmdbEnabled } from "@/lib/useTmdbEnabled";
import { ContentSectionCard } from "@/app/manage/components/content-shell";
import UnsavedChangesBar from "@/app/manage/components/unsaved-changes-bar";
import BannerDrawer from "./banner-drawer";
import BannerQuickDrawer from "./banner-quick-drawer";
import BannerQuickModal from "./banner-quick-modal";
import BannerGrid from "./banner-grid";
import { QUICK_STRATEGY_LABEL, QuickConfigMemo, QuickStrategy } from "./banner-quick-config";
import { useBannerWorkspace } from "./use-banner-workspace";
import { BannerQuickQuota, BannerRecord, BannerSourceOption, EditorMode } from "./types";
import styles from "./index.module.less";

interface BannersTabViewProps {
  targetSourceId: string;
  primaryId: string;
  primaryLoading: boolean;
  onSourcesSync: (
    sources: BannerSourceOption[] | undefined,
    resolvedSourceId: string,
    primarySourceId?: string,
  ) => void;
  onDirtyChange: (dirty: boolean) => void;
  onBusyChange: (busy: boolean) => void;
  resetSignal: number;
}

export default function BannersTabView({
  targetSourceId,
  primaryId,
  primaryLoading,
  onSourcesSync,
  onDirtyChange,
  onBusyChange,
  resetSignal,
}: BannersTabViewProps) {
  const tmdbEnabled = useTmdbEnabled();
  const { message, modal } = useAppMessage();
  const messageRef = useRef(message);
  useEffect(() => {
    messageRef.current = message;
  }, [message]);

  const [quickModalOpen, setQuickModalOpen] = useState(false);
  const [quickDrawerOpen, setQuickDrawerOpen] = useState(false);
  const [quickConfigMap, setQuickConfigMap] = useState<Record<string, QuickConfigMemo>>({});
  const [quickDeck, setQuickDeck] = useState<BannerRecord[]>([]);
  const [quickRevision, setQuickRevision] = useState("");
  const [quickSourceId, setQuickSourceId] = useState("");
  const [quickStrategy, setQuickStrategy] = useState<QuickStrategy>("hot");
  const [quickQuotas, setQuickQuotas] = useState<BannerQuickQuota[]>([]);
  const [quickAutoSync, setQuickAutoSync] = useState(true);

  // 手动添加/编辑弹窗状态
  const [editorVisible, setEditorVisible] = useState(false);
  const [editorMode, setEditorMode] = useState<EditorMode>("create");
  const [currentRow, setCurrentRow] = useState<BannerRecord | null>(null);
  const [editorSourceId, setEditorSourceId] = useState("");

  const resetModals = useCallback((warnMessage?: string) => {
    if (warnMessage) {
      messageRef.current.warning(warnMessage);
    }
    setQuickModalOpen(false);
    setQuickDrawerOpen(false);
    setQuickDeck([]);
    setQuickSourceId("");
    setEditorVisible(false);
    setCurrentRow(null);
  }, []);

  useEffect(() => {
    if (resetSignal > 0) {
      resetModals();
    }
  }, [resetModals, resetSignal]);

  const {
    sourceId,
    banners,
    quickConfig,
    orderDirty,
    loading,
    orderSaving,
    syncingQuick,
    togglingAutoSync,
    canWrite,
    refreshAfterWrite,
    handleSortList,
    handleMoveOrder,
    handleSaveOrder,
    handleDelete,
    handleSyncQuick,
    handleToggleAutoSync,
    discardOrder,
    applyPublishedDeck,
  } = useBannerWorkspace({
    targetSourceId,
    primaryId,
    primaryLoading,
    onSourcesSync,
    hasPendingModal: editorVisible || quickDrawerOpen || quickModalOpen,
    onResetModals: resetModals,
  });

  useEffect(() => {
    onDirtyChange(orderDirty);
  }, [onDirtyChange, orderDirty]);

  useEffect(() => {
    onBusyChange(loading || orderSaving || syncingQuick || togglingAutoSync);
  }, [loading, onBusyChange, orderSaving, syncingQuick, togglingAutoSync]);

  useEffect(() => {
    if (!orderDirty) return;
    const handleBeforeUnload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", handleBeforeUnload);
    return () => window.removeEventListener("beforeunload", handleBeforeUnload);
  }, [orderDirty]);

  const openCreateEditor = () => {
    setCurrentRow(null);
    setEditorMode("create");
    setEditorSourceId(sourceId);
    setEditorVisible(true);
  };

  const openEditEditor = useCallback(
    (record: BannerRecord) => {
      setCurrentRow(record);
      setEditorMode("edit");
      setEditorSourceId(sourceId);
      setEditorVisible(true);
    },
    [sourceId],
  );

  const isCurrentPrimary = Boolean(sourceId && primaryId && sourceId === primaryId);
  const hasQuickConfig = Boolean(quickConfig && quickConfig.quotas.length > 0);
  const strategyTitle = quickConfig
    ? QUICK_STRATEGY_LABEL[quickConfig.strategy] || quickConfig.strategy
    : "";
  const serverQuickMemo: QuickConfigMemo | undefined = quickConfig
    ? {
        strategy: quickConfig.strategy,
        autoSync: quickConfig.autoSync,
        counts: Object.fromEntries(quickConfig.quotas.map((q) => [q.categoryId, q.count])),
      }
    : undefined;
  const effectiveQuickMemo = (sourceId ? quickConfigMap[sourceId] : undefined) ?? serverQuickMemo;

  return (
    <div>
      <ContentSectionCard
        icon={<DesktopOutlined />}
        title="已排轮播"
        count={banners.length}
        extra={
          isCurrentPrimary || hasQuickConfig ? (
            <Space size={8} wrap>
              {isCurrentPrimary ? (
                <Tag color="gold" style={{ margin: 0 }}>
                  当前前台展示
                </Tag>
              ) : null}
              {hasQuickConfig ? (
                <Space size={6} align="center">
                  <Tooltip
                    title={
                      quickConfig?.autoSync
                        ? `已开启：每次采集完成后将按「${strategyTitle}」与已保存配额自动重新排片`
                        : `已关闭自动重排，当前保留「${strategyTitle}」手动重排配置`
                    }
                  >
                    <Tag color={quickConfig?.autoSync ? "blue" : "default"} style={{ margin: 0 }}>
                      {strategyTitle} · {quickConfig?.autoSync ? "自动重排" : "仅手动"}
                    </Tag>
                  </Tooltip>
                  <Tooltip title="开关：采集完成后按当前策略与配额自动重新排片">
                    <Switch
                      size="small"
                      checked={Boolean(quickConfig?.autoSync)}
                      loading={togglingAutoSync}
                      disabled={!canWrite || !sourceId || syncingQuick}
                      onChange={(checked) => void handleToggleAutoSync(checked)}
                    />
                  </Tooltip>
                </Space>
              ) : null}
            </Space>
          ) : null
        }
        actions={
          <Space size={8} wrap>
            {hasQuickConfig ? (
              <Button
                icon={<SyncOutlined />}
                loading={syncingQuick}
                disabled={!canWrite || !sourceId || togglingAutoSync}
                onClick={() => {
                  if (!orderDirty) {
                    void handleSyncQuick();
                    return;
                  }
                  modal.confirm({
                    title: "放弃未保存的排序？",
                    content: "当前排片顺序尚未保存，按配置重排将覆盖它。",
                    okText: "继续",
                    cancelText: "返回",
                    onOk: () => void handleSyncQuick(),
                  });
                }}
              >
                按配置重排
              </Button>
            ) : null}
            <Button
              icon={<PlusOutlined />}
              disabled={!canWrite || !sourceId || syncingQuick}
              onClick={openCreateEditor}
            >
              添加影片
            </Button>
            <Button
              type="primary"
              disabled={!canWrite || !sourceId || syncingQuick}
              onClick={() => {
                if (!orderDirty) {
                  setQuickModalOpen(true);
                  return;
                }
                modal.confirm({
                  title: "放弃未保存的排序？",
                  content: "当前排片顺序尚未保存，发布一键排片将覆盖它。",
                  okText: "继续",
                  cancelText: "返回",
                  onOk: () => setQuickModalOpen(true),
                });
              }}
            >
              一键排片
            </Button>
          </Space>
        }
        bodyPadding
      >
        {loading && banners.length === 0 ? (
          <div className={styles.emptyCard}>
            <Spin description="加载中..." />
          </div>
        ) : banners.length === 0 ? (
          <div className={styles.emptyCard}>
            <Empty
              description={sourceId ? "当前采集站暂无轮播" : "暂无可用采集站"}
              image={Empty.PRESENTED_IMAGE_SIMPLE}
            >
              <Button
                type="primary"
                disabled={!canWrite || !sourceId}
                onClick={openCreateEditor}
              >
                添加影片
              </Button>
            </Empty>
          </div>
        ) : (
          <BannerGrid
            banners={banners}
            canWrite={canWrite && !orderSaving}
            onSortList={handleSortList}
            onEdit={openEditEditor}
            onDelete={handleDelete}
            onMoveOrder={handleMoveOrder}
            onOpenCreate={openCreateEditor}
          />
        )}
      </ContentSectionCard>

      <BannerQuickModal
        open={quickModalOpen}
        sourceId={sourceId}
        lastConfig={effectiveQuickMemo}
        onRemember={(config) => {
          if (!sourceId) return;
          setQuickConfigMap((prev) => ({ ...prev, [sourceId]: config }));
        }}
        onClose={() => setQuickModalOpen(false)}
        onGenerated={(result, strategy, quotas, autoSync) => {
          const targetSource = result.sourceId || sourceId;
          if (targetSource !== sourceId) return;
          setQuickDeck(result.items);
          setQuickRevision(result.revision);
          setQuickSourceId(targetSource);
          setQuickStrategy(strategy);
          setQuickQuotas(quotas);
          setQuickAutoSync(autoSync);
          setQuickModalOpen(false);
          setQuickDrawerOpen(true);
        }}
      />

      <BannerQuickDrawer
        open={quickDrawerOpen}
        sourceId={quickSourceId}
        revision={quickRevision}
        deck={quickDeck}
        strategy={quickStrategy}
        quotas={quickQuotas}
        autoSync={quickAutoSync}
        tmdbEnabled={tmdbEnabled}
        onClose={() => {
          setQuickDrawerOpen(false);
          setQuickDeck([]);
          setQuickSourceId("");
        }}
        onRedo={() => {
          setQuickDrawerOpen(false);
          setQuickDeck([]);
          setQuickSourceId("");
          setQuickModalOpen(true);
        }}
        onChange={setQuickDeck}
        onSuccess={(view) => {
          if (view.sourceId && view.sourceId !== sourceId) return;
          applyPublishedDeck(view);
          if (sourceId) {
            setQuickConfigMap((prev) => {
              const next = { ...prev };
              delete next[sourceId];
              return next;
            });
          }
          setQuickDrawerOpen(false);
          setQuickDeck([]);
          setQuickSourceId("");
        }}
      />

      <BannerDrawer
        open={editorVisible}
        mode={editorMode}
        sourceId={editorSourceId}
        isPrimary={Boolean(editorSourceId && primaryId && editorSourceId === primaryId)}
        currentRow={currentRow}
        tmdbEnabled={tmdbEnabled}
        onClose={() => setEditorVisible(false)}
        onSuccess={() => refreshAfterWrite(editorSourceId || sourceId, primaryId)}
      />

      <UnsavedChangesBar
        visible={orderDirty && canWrite}
        saving={orderSaving}
        message="排片顺序未保存"
        onDiscard={discardOrder}
        onSave={() => void handleSaveOrder()}
      />
    </div>
  );
}
