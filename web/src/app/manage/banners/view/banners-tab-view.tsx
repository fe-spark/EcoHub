"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { Button, Empty, Space, Spin, Tag, Tooltip } from "antd";
import {
  DesktopOutlined,
  PlusOutlined,
  SettingOutlined,
  ThunderboltOutlined,
} from "@ant-design/icons";

import { useAppMessage } from "@/lib/useAppMessage";
import { useTmdbEnabled } from "@/lib/useTmdbEnabled";
import { ContentSectionCard } from "@/app/manage/components/content-shell";
import UnsavedChangesBar from "@/app/manage/components/unsaved-changes-bar";
import BannerDrawer from "./banner-drawer";
import BannerQuickDrawer from "./banner-quick-drawer";
import BannerQuickModal from "./banner-quick-modal";
import BannerGrid from "./banner-grid";
import { QUICK_STRATEGY_LABEL, QuickStrategy } from "./banner-quick-config";
import { useBannerWorkspace } from "./use-banner-workspace";
import { BannerRecord, BannerSourceOption, EditorMode } from "./types";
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

  const [settingsModalOpen, setSettingsModalOpen] = useState(false);
  const [quickDrawerOpen, setQuickDrawerOpen] = useState(false);
  const [quickDeck, setQuickDeck] = useState<BannerRecord[]>([]);
  const [quickRevision, setQuickRevision] = useState("");
  const [quickSourceId, setQuickSourceId] = useState("");
  const [quickStrategy, setQuickStrategy] = useState<QuickStrategy>("douban");

  // 手动添加/编辑弹窗状态
  const [editorVisible, setEditorVisible] = useState(false);
  const [editorMode, setEditorMode] = useState<EditorMode>("create");
  const [currentRow, setCurrentRow] = useState<BannerRecord | null>(null);
  const [editorSourceId, setEditorSourceId] = useState("");

  const resetModals = useCallback((warnMessage?: string) => {
    if (warnMessage) {
      messageRef.current.warning(warnMessage);
    }
    setSettingsModalOpen(false);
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
    generatingQuick,
    canWrite,
    refreshAfterWrite,
    handleSortList,
    handleMoveOrder,
    handleSaveOrder,
    handleDelete,
    handleGenerateQuick,
    updateQuickConfig,
    discardOrder,
    applyPublishedDeck,
  } = useBannerWorkspace({
    targetSourceId,
    primaryId,
    primaryLoading,
    onSourcesSync,
    hasPendingModal: editorVisible || quickDrawerOpen || settingsModalOpen,
    onResetModals: resetModals,
  });

  useEffect(() => {
    onDirtyChange(orderDirty);
  }, [onDirtyChange, orderDirty]);

  useEffect(() => {
    onBusyChange(loading || orderSaving || generatingQuick);
  }, [generatingQuick, loading, onBusyChange, orderSaving]);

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

  const runQuickGenerate = useCallback(async () => {
    const result = await handleGenerateQuick();
    if (!result) return;
    const targetSource = result.sourceId || sourceId;
    if (targetSource !== sourceId) return;
    const usedStrategy: QuickStrategy = quickConfig?.strategy || "douban";
    setQuickDeck(result.items);
    setQuickRevision(result.revision);
    setQuickSourceId(targetSource);
    setQuickStrategy(usedStrategy);
    setQuickDrawerOpen(true);
  }, [handleGenerateQuick, quickConfig?.strategy, sourceId]);

  const isCurrentPrimary = Boolean(sourceId && primaryId && sourceId === primaryId);
  const hasQuickConfig = Boolean(quickConfig && quickConfig.quotas.length > 0 && quickConfig.strategy);
  const strategyTitle = quickConfig?.strategy
    ? QUICK_STRATEGY_LABEL[quickConfig.strategy] || quickConfig.strategy
    : "";

  return (
    <div>
      <ContentSectionCard
        icon={<DesktopOutlined />}
        title="已排轮播"
        count={banners.length}
        extra={
          isCurrentPrimary || hasQuickConfig || Boolean(quickConfig) ? (
            <Space size={8} wrap>
              {isCurrentPrimary ? (
                <Tag color="gold" style={{ margin: 0 }}>
                  当前前台展示
                </Tag>
              ) : null}
              {hasQuickConfig ? (
                <Tooltip
                  title={
                    quickConfig?.autoSync
                      ? `已开启：每次采集完成后将按「${strategyTitle}」与已保存配额自动重新排片`
                      : `已关闭自动重排，可在「轮播设置」修改策略与配额`
                  }
                >
                  <Tag color={quickConfig?.autoSync ? "blue" : "default"} style={{ margin: 0 }}>
                    {strategyTitle} · {quickConfig?.autoSync ? "自动重排" : "仅手动"}
                  </Tag>
                </Tooltip>
              ) : null}
              {quickConfig ? (
                <Tooltip
                  title={
                    quickConfig.autoScrape
                      ? tmdbEnabled
                        ? quickConfig.filterUnscraped
                          ? "已开启：排片与首页展示仅保留并展示已刮削成功的影片"
                          : "已开启：排片后自动为未刮削影片补全 TMDB 数据"
                        : "已开启自动刮削，需先在系统设置启用并配置 TMDB 后生效"
                      : "已关闭：排片后不自动请求 TMDB 刮削"
                  }
                >
                  <Tag color={quickConfig.autoScrape ? "cyan" : "default"} style={{ margin: 0 }}>
                    {quickConfig.autoScrape
                      ? quickConfig.filterUnscraped
                        ? "自动刮削 · 仅展示已刮削"
                        : "自动刮削"
                      : "不自动刮削"}
                  </Tag>
                </Tooltip>
              ) : null}
            </Space>
          ) : null
        }
        actions={
          <Space size={8} wrap>
            <Button
              icon={<SettingOutlined />}
              disabled={!canWrite || !sourceId || generatingQuick}
              onClick={() => setSettingsModalOpen(true)}
            >
              轮播设置
            </Button>
            <Button
              icon={<PlusOutlined />}
              disabled={!canWrite || !sourceId || generatingQuick}
              onClick={openCreateEditor}
            >
              添加影片
            </Button>
            <Button
              type="primary"
              icon={<ThunderboltOutlined />}
              loading={generatingQuick}
              disabled={!canWrite || !sourceId}
              onClick={() => {
                if (!orderDirty) {
                  void runQuickGenerate();
                  return;
                }
                modal.confirm({
                  title: "放弃未保存的排序？",
                  content: "当前排片顺序尚未保存，发布一键排片将覆盖它。",
                  okText: "继续",
                  cancelText: "返回",
                  onOk: () => void runQuickGenerate(),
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
            filterUnscrapedActive={Boolean(quickConfig?.autoScrape && quickConfig?.filterUnscraped)}
            onSortList={handleSortList}
            onEdit={openEditEditor}
            onDelete={handleDelete}
            onMoveOrder={handleMoveOrder}
            onOpenCreate={openCreateEditor}
          />
        )}
      </ContentSectionCard>

      <BannerQuickModal
        open={settingsModalOpen}
        sourceId={sourceId}
        tmdbEnabled={tmdbEnabled}
        savedConfig={quickConfig}
        onClose={() => setSettingsModalOpen(false)}
        onSaved={(cfg) => {
          updateQuickConfig(cfg);
          setSettingsModalOpen(false);
        }}
      />

      <BannerQuickDrawer
        open={quickDrawerOpen}
        sourceId={quickSourceId}
        revision={quickRevision}
        deck={quickDeck}
        strategy={quickStrategy}
        redoing={generatingQuick}
        tmdbEnabled={tmdbEnabled}
        onClose={() => {
          setQuickDrawerOpen(false);
          setQuickDeck([]);
          setQuickSourceId("");
        }}
        onRedo={() => void runQuickGenerate()}
        onChange={setQuickDeck}
        onSuccess={(view) => {
          if (view.sourceId && view.sourceId !== sourceId) return;
          applyPublishedDeck(view);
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
