"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { Alert, Button, Empty, Progress, Space, Spin, Switch, Tag, Tooltip } from "antd";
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
import { useBannerProgress } from "./use-banner-progress";
import { BannerQuickConfigData, BannerRecord, BannerSourceOption, EditorMode } from "./types";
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
    onBusyChange(loading || orderSaving || generatingQuick || switchingManualMode);
  }, [generatingQuick, loading, onBusyChange, orderSaving, switchingManualMode]);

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
  const manualMode = Boolean(quickConfig?.manualMode);
  const bannerProgress = useBannerProgress({
    sourceId,
    enabled: Boolean(sourceId && !manualMode),
    onRefresh: () => refreshAfterWrite(sourceId, primaryId),
  });
  const hasQuickConfig = Boolean(quickConfig && quickConfig.quotas.length > 0 && quickConfig.strategy);
  const strategyTitle = quickConfig?.strategy
    ? QUICK_STRATEGY_LABEL[quickConfig.strategy] || quickConfig.strategy
    : "";

  const promptAfterConfigSave = useCallback(
    (savedCfg: BannerQuickConfigData) => {
      const nextManual = Boolean(savedCfg.manualMode);
      const canAutoRearrange =
        !nextManual && Boolean(savedCfg.strategy) && (savedCfg.quotas?.length || 0) > 0;

      if (banners.length === 0) {
        if (canAutoRearrange) {
          void handleAutoSyncQuick();
        }
        return;
      }

      if (nextManual || !canAutoRearrange) {
        modal.confirm({
          title: "是否清空当前轮播？",
          okText: "清空轮播",
          okButtonProps: { danger: true },
          cancelText: "暂不",
          onOk: () => {
            discardOrder();
            void handleClearBanners();
          },
        });
        return;
      }

      modal.confirm({
        title: "是否清空并重新排片？",
        okText: "清空重排",
        cancelText: "暂不",
        onOk: () => {
          discardOrder();
          void handleAutoSyncQuick(true);
        },
      });
    },
    [banners.length, discardOrder, handleAutoSyncQuick, handleClearBanners, modal],
  );

  const handleManualModeChange = async (checked: boolean) => {
    if (checked) {
      setSettingsModalOpen(false);
    }
    const saved = await handleToggleManualMode(checked);
    if (saved) {
      promptAfterConfigSave(saved);
    }
  };

  const handleQuickGenerateClick = () => {
    const run = () => {
      if (manualMode) {
        void runQuickGenerate();
        return;
      }
      if (!hasQuickConfig) {
        messageRef.current.warning("请先保存轮播设置");
        setSettingsModalOpen(true);
        return;
      }
      discardOrder();
      void handleAutoSyncQuick();
    };
    if (!orderDirty) {
      run();
      return;
    }
    modal.confirm({
      title: "放弃未保存的排序？",
      content: "当前排片顺序尚未保存，继续排片将覆盖它。",
      okText: "继续",
      cancelText: "返回",
      onOk: run,
    });
  };

  const openQuickSettings = () => {
    setSettingsModalOpen(true);
  };

  return (
    <div>
      <ContentSectionCard
        icon={<DesktopOutlined />}
        title="已排轮播"
        count={banners.length}
        extra={
          isCurrentPrimary || manualMode || hasQuickConfig || (tmdbEnabled && Boolean(quickConfig)) ? (
            <Space size={8} wrap>
              {isCurrentPrimary ? (
                <Tag color="gold" style={{ margin: 0 }}>
                  当前前台展示
                </Tag>
              ) : null}
              {manualMode ? (
                <Tag color="default" style={{ margin: 0 }}>
                  手动排片
                </Tag>
              ) : (
                <>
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
                  {tmdbEnabled && quickConfig ? (
                    <Tooltip
                      title={
                        quickConfig.autoScrape
                          ? quickConfig.filterUnscraped
                            ? "已开启：排片仅保留已刮削成功的影片"
                            : "已开启：排片后自动为未刮削影片补全 TMDB 数据"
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
                </>
              )}
            </Space>
          ) : null
        }
        actions={
          <Space size={12} wrap>
            <Space size={6}>
              <span style={{ fontSize: 13, color: "var(--ant-color-text-secondary)" }}>
                手动排片
              </span>
              <Switch
                size="small"
                checked={manualMode}
                loading={switchingManualMode}
                disabled={!canWrite || !sourceId || generatingQuick || orderSaving}
                onChange={(checked) => void handleManualModeChange(checked)}
              />
            </Space>
            <Button
              icon={<SettingOutlined />}
              disabled={!canWrite || !sourceId || generatingQuick || switchingManualMode}
              onClick={openQuickSettings}
            >
              轮播设置
            </Button>
            <Button
              type="primary"
              icon={<ThunderboltOutlined />}
              loading={generatingQuick}
              disabled={!canWrite || !sourceId || switchingManualMode}
              onClick={handleQuickGenerateClick}
            >
              一键排片
            </Button>
          </Space>
        }
        bodyPadding
      >
        {!manualMode && bannerProgress && bannerProgress.phase !== "idle" ? (
          <div className={styles.progressBannerWrap}>
            <Alert
              showIcon
              closable={bannerProgress.phase === "error"}
              className={styles.progressBanner}
              type={
                bannerProgress.phase === "done"
                  ? "success"
                  : bannerProgress.phase === "error"
                    ? "error"
                    : "info"
              }
              title={
                bannerProgress.phase === "arranging"
                  ? "排片中..."
                  : bannerProgress.phase === "scraping"
                    ? `TMDB 刮削中 (${bannerProgress.current}/${bannerProgress.total})`
                    : bannerProgress.phase === "done"
                      ? bannerProgress.total > 0
                        ? `排片与刮削完成（${bannerProgress.scraped + bannerProgress.linked}/${bannerProgress.total}）`
                        : "排片完成"
                      : bannerProgress.message || "排片失败"
              }
              description={
                bannerProgress.phase === "arranging" ? (
                  <Progress percent={100} status="active" showInfo={false} size="small" />
                ) : bannerProgress.phase === "scraping" ? (
                  <Progress
                    percent={
                      bannerProgress.total > 0
                        ? Math.min(
                            100,
                            Math.round((bannerProgress.current / bannerProgress.total) * 100),
                          )
                        : 0
                    }
                    status="active"
                    size="small"
                  />
                ) : undefined
              }
            />
          </div>
        ) : null}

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
              <Space size={8}>
                {manualMode ? (
                  <Button
                    icon={<PlusOutlined />}
                    disabled={!canWrite || !sourceId || generatingQuick || switchingManualMode}
                    onClick={openCreateEditor}
                  >
                    添加影片
                  </Button>
                ) : null}
                <Button
                  type="primary"
                  loading={generatingQuick}
                  disabled={!canWrite || !sourceId || switchingManualMode}
                  onClick={handleQuickGenerateClick}
                >
                  一键排片
                </Button>
              </Space>
            </Empty>
          </div>
        ) : (
          <BannerGrid
            banners={banners}
            canWrite={canWrite && !orderSaving}
            canAdd={manualMode}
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
        manualMode={manualMode}
        tmdbEnabled={tmdbEnabled}
        savedConfig={quickConfig}
        onClose={() => setSettingsModalOpen(false)}
        onSaved={(cfg) => {
          updateQuickConfig(cfg);
          setSettingsModalOpen(false);
          promptAfterConfigSave(cfg);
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
