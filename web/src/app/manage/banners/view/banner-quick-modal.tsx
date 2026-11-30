"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import { Button, Modal, Space, Spin } from "antd";
import { SettingOutlined } from "@ant-design/icons";
import { ApiGet, ApiPatch } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { BannerQuickConfigData } from "./types";
import BannerQuickConfig, { CategoryQuotaItem, QUOTA_MAX, QuickStrategy } from "./banner-quick-config";
import { positiveQuotas } from "./banner-quick-recipe";

interface BannerQuickModalProps {
  open: boolean;
  sourceId: string;
  manualMode?: boolean;
  tmdbEnabled?: boolean;
  savedConfig?: BannerQuickConfigData | null;
  onClose: () => void;
  onSaved: (cfg: BannerQuickConfigData) => void;
}

const DEFAULT_STRATEGY: QuickStrategy = "douban";
const DEFAULT_COUNT = 1;

/** 轮播设置弹窗：统一管理排序策略、分类数量配额、采集后自动重排与自动 TMDB 刮削开关。 */
export default function BannerQuickModal({
  open,
  sourceId,
  manualMode = false,
  tmdbEnabled = false,
  savedConfig,
  onClose,
  onSaved,
}: BannerQuickModalProps) {
  const [loadingCategories, setLoadingCategories] = useState(false);
  const [saving, setSaving] = useState(false);
  const [strategy, setStrategy] = useState<QuickStrategy>(DEFAULT_STRATEGY);
  const [autoSync, setAutoSync] = useState(true);
  const [autoScrape, setAutoScrape] = useState(true);
  const [filterUnscraped, setFilterUnscraped] = useState(false);
  const [categories, setCategories] = useState<CategoryQuotaItem[]>([]);
  const { message } = useAppMessage();
  const messageRef = useRef(message);
  useEffect(() => {
    messageRef.current = message;
  }, [message]);
  const savedConfigRef = useRef(savedConfig);
  useEffect(() => {
    savedConfigRef.current = savedConfig;
  }, [savedConfig]);
  const tmdbEnabledRef = useRef(tmdbEnabled);
  useEffect(() => {
    tmdbEnabledRef.current = tmdbEnabled;
  }, [tmdbEnabled]);

  useEffect(() => {
    if (!open || !sourceId) {
      setSaving(false);
      return;
    }

    let cancelled = false;
    const saved = savedConfigRef.current;
    const initStrategy: QuickStrategy = saved?.strategy || DEFAULT_STRATEGY;
    const savedCounts: Record<number, number> = Object.fromEntries(
      (saved?.quotas || []).map((q) => [q.categoryId, q.count]),
    );
    const hasSavedQuotas = (saved?.quotas?.length || 0) > 0;

    const tmdbReady = tmdbEnabledRef.current;
    const initAutoScrape = tmdbReady ? (saved ? Boolean(saved.autoScrape) : true) : false;
    setStrategy(initStrategy);
    setAutoSync(saved ? Boolean(saved.autoSync) : true);
    setAutoScrape(initAutoScrape);
    setFilterUnscraped(tmdbReady && initAutoScrape && Boolean(saved?.filterUnscraped));
    setCategories([]);
    setLoadingCategories(true);

    ApiGet("/manage/banners/categories", { sourceId })
      .then((resp) => {
        if (cancelled) return;
        const nav: CategoryQuotaItem[] =
          resp.code === 0 && Array.isArray(resp.data)
            ? resp.data
                .map((item: { id?: number; name?: string }) => ({
                  id: Number(item.id),
                  name: String(item.name || ""),
                  count: Math.min(
                    hasSavedQuotas ? (savedCounts[Number(item.id)] ?? 0) : DEFAULT_COUNT,
                    QUOTA_MAX,
                  ),
                }))
                .filter((item: CategoryQuotaItem) => item.id > 0)
            : [];
        setCategories(nav);
        if (resp.code !== 0) {
          messageRef.current.error(resp.msg || "读取分类失败");
        }
      })
      .catch(() => {
        if (!cancelled) messageRef.current.error("读取分类失败");
      })
      .finally(() => {
        if (!cancelled) setLoadingCategories(false);
      });

    return () => {
      cancelled = true;
    };
  }, [open, sourceId]);

  const quotas = useMemo(() => positiveQuotas(categories), [categories]);

  const handleSave = async () => {
    if (!sourceId) {
      messageRef.current.warning("请先选择采集站");
      return;
    }
    if (quotas.length === 0) {
      messageRef.current.warning("请至少为一个分类设置排片数量");
      return;
    }
    setSaving(true);
    try {
      const payload: Record<string, unknown> = {
        sourceId,
        strategy,
        quotas,
      };
      if (!manualMode) {
        payload.autoSync = autoSync;
        if (tmdbEnabled) {
          payload.autoScrape = autoScrape;
          payload.filterUnscraped = autoScrape ? filterUnscraped : false;
        }
      }
      const resp = await ApiPatch<BannerQuickConfigData>("/manage/banners/quick-config", payload);
      if (resp.code === 0 && resp.data) {
        if (resp.data.rearranged) {
          messageRef.current.success("轮播设置已保存并重新排片");
        } else if (resp.data.syncWarning) {
          messageRef.current.warning(`轮播设置已保存，未重排：${resp.data.syncWarning}`);
        } else {
          messageRef.current.success("轮播设置已保存");
        }
        onSaved(resp.data);
        return;
      }
      messageRef.current.error(resp.msg || "保存轮播设置失败");
    } catch {
      messageRef.current.error("网络异常，保存轮播设置失败");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open={open}
      title={
        <Space size={8}>
          <SettingOutlined style={{ color: "var(--ant-color-primary)" }} />
          <span>轮播设置</span>
        </Space>
      }
      width={640}
      centered
      mask={{ closable: false }}
      closable={!saving}
      onCancel={onClose}
      destroyOnHidden
      footer={
        <Space size={8}>
          <Button disabled={saving} onClick={onClose}>
            取消
          </Button>
          <Button
            type="primary"
            loading={saving}
            disabled={loadingCategories || quotas.length === 0}
            onClick={() => void handleSave()}
          >
            保存设置
          </Button>
        </Space>
      }
    >
      {loadingCategories ? (
        <div style={{ padding: "32px 0", textAlign: "center" }}>
          <Spin description="读取分类..." />
        </div>
      ) : (
        <BannerQuickConfig
          strategy={strategy}
          onStrategyChange={setStrategy}
          categories={categories}
          onCategoriesChange={setCategories}
          autoSync={autoSync}
          onAutoSyncChange={!manualMode ? setAutoSync : undefined}
          autoScrape={autoScrape}
          onAutoScrapeChange={
            !manualMode
              ? (checked) => {
                  setAutoScrape(checked);
                  if (!checked) {
                    setFilterUnscraped(false);
                  }
                }
              : undefined
          }
          filterUnscraped={filterUnscraped}
          onFilterUnscrapedChange={!manualMode ? setFilterUnscraped : undefined}
          tmdbEnabled={tmdbEnabled}
          disabled={saving}
        />
      )}
    </Modal>
  );
}
