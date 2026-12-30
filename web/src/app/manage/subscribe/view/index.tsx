"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Button,
  Card,
  ConfigProvider,
  Divider,
  Empty,
  Flex,
  Form,
  Space,
  Spin,
  Switch,
  Tag,
} from "antd";
import {
  ApiOutlined,
  DesktopOutlined,
  FilterOutlined,
} from "@ant-design/icons";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { useManagePermission } from "@/lib/manage-permission";
import { usePrimarySource } from "@/lib/manage-primary";
import { useFormDirtyTracker } from "@/lib/use-form-dirty";
import ManagePageHeader from "@/app/manage/components/page-header";
import UnsavedChangesBar from "@/app/manage/components/unsaved-changes-bar";
import TVBoxImportModal, {
  type TVBoxImportSummary,
} from "@/app/manage/components/tvbox-import-modal";
import { buildApiDedupeKey, type ParsedTVBoxSite } from "@/lib/tvbox-import";
import DirectSitesSection from "./direct-sites-section";
import SourceCheckboxGrid, {
  normalizeIdList,
  SourceOption,
} from "./source-checkbox-grid";
import styles from "./index.module.less";

interface TVBoxDirectSite {
  key?: string;
  name: string;
  type: number;
  api: string;
  searchable: boolean;
  enabled: boolean;
}

interface SubscribeConfigValues {
  sourceId?: string;
  filterSources: boolean;
  allowedSourceIds: string[];
  includeManual: boolean;
  directSourceIds: string[];
  customDirectSites: TVBoxDirectSite[];
}

const DEFAULT_CONFIG: SubscribeConfigValues = {
  sourceId: "",
  filterSources: false,
  allowedSourceIds: [],
  includeManual: true,
  directSourceIds: [],
  customDirectSites: [],
};

function normalizeConfig(
  raw?: Partial<SubscribeConfigValues> | null,
): SubscribeConfigValues {
  return {
    sourceId: String(raw?.sourceId ?? "").trim(),
    filterSources: Boolean(raw?.filterSources),
    allowedSourceIds: normalizeIdList(raw?.allowedSourceIds),
    includeManual:
      raw?.includeManual === undefined ? true : Boolean(raw.includeManual),
    directSourceIds: normalizeIdList(raw?.directSourceIds),
    customDirectSites: Array.isArray(raw?.customDirectSites)
      ? raw.customDirectSites.map((s) => ({
          key: String(s?.key ?? ""),
          name: String(s?.name ?? ""),
          type: s?.type === 0 ? 0 : 1,
          api: String(s?.api ?? ""),
          searchable:
            s?.searchable === undefined ? true : Boolean(s.searchable),
          enabled: s?.enabled === undefined ? true : Boolean(s.enabled),
        }))
      : [],
  };
}

export default function SubscribePageView() {
  const [form] = Form.useForm<SubscribeConfigValues>();
  const [fetching, setFetching] = useState(true);
  const [saving, setSaving] = useState(false);
  const [primarySourceId, setPrimarySourceId] = useState("");
  const [serverData, setServerData] =
    useState<SubscribeConfigValues>(DEFAULT_CONFIG);
  const [sources, setSources] = useState<SourceOption[]>([]);
  const [importModalOpen, setImportModalOpen] = useState(false);

  const { message } = useAppMessage();
  const { canWrite, isAdmin } = useManagePermission();
  const {
    primary,
    loading: primaryLoading,
    refresh: refreshPrimary,
  } = usePrimarySource();
  const activePrimaryId = primary?.id || "";
  const loadedPrimaryRef = useRef<string | undefined>(undefined);
  const canOperate = canWrite && Boolean(primarySourceId);

  const filterSources = Form.useWatch("filterSources", form) ?? false;
  const directSourceIds = Form.useWatch("directSourceIds", form) ?? [];
  const watchedCustomDirectSites = Form.useWatch("customDirectSites", form);
  const customDirectSites = useMemo(
    () => watchedCustomDirectSites ?? [],
    [watchedCustomDirectSites],
  );
  const primarySource = useMemo(
    () => sources.find((s) => s.isPrimary) ?? null,
    [sources],
  );
  const extraSources = useMemo(
    () => sources.filter((s) => !s.isPrimary),
    [sources],
  );

  const {
    isDirty,
    onValuesChange: trackFormChange,
    setBaseline,
    resetToBaseline,
  } = useFormDirtyTracker(form, serverData);

  const handleFormValuesChange = useCallback(
    (changedValues: unknown, allValues: SubscribeConfigValues) => {
      trackFormChange(changedValues, normalizeConfig(allValues));
    },
    [trackFormChange],
  );

  const fetchConfig = useCallback(async () => {
    setFetching(true);
    try {
      const resp = await ApiGet("/manage/tvbox/config");
      if (resp.code === 0 && resp.data) {
        const latestPrimaryId = String(resp.data.primarySourceId ?? "").trim();
        const actualSourceId = String(
          resp.data.sourceId ?? latestPrimaryId,
        ).trim();
        const normalized = normalizeConfig({
          ...resp.data.config,
          sourceId: actualSourceId,
        });
        const sourceList = Array.isArray(resp.data.sources)
          ? resp.data.sources
          : [];
        loadedPrimaryRef.current = actualSourceId;
        setPrimarySourceId(actualSourceId);
        setServerData(normalized);
        setSources(sourceList);
        form.setFieldsValue(normalized);
        setBaseline(normalized);
        if (latestPrimaryId !== activePrimaryId) {
          void refreshPrimary();
        }
      } else {
        message.error(resp.msg || "加载订阅配置失败");
      }
    } catch {
      message.error("加载订阅配置失败");
    } finally {
      setFetching(false);
    }
  }, [activePrimaryId, form, message, refreshPrimary, setBaseline]);

  useEffect(() => {
    if (primaryLoading) return;
    if (loadedPrimaryRef.current === activePrimaryId) return;
    void fetchConfig();
  }, [activePrimaryId, fetchConfig, primaryLoading]);

  const handleSave = async () => {
    if (!canOperate) return;
    let values: SubscribeConfigValues;
    try {
      values = await form.validateFields();
    } catch {
      return;
    }
    setSaving(true);
    try {
      const payload = normalizeConfig({
        ...serverData,
        ...values,
        sourceId: primarySourceId,
      });
      const resp = await ApiPost("/manage/tvbox/config", payload);
      if (resp.code === 0) {
        message.success(resp.msg || "订阅配置已保存");
        const savedSourceId = String(
          resp.data?.sourceId ?? primarySourceId,
        ).trim();
        const saved = normalizeConfig({
          ...(resp.data ?? payload),
          sourceId: savedSourceId,
        });
        setServerData(saved);
        form.setFieldsValue(saved);
        setBaseline(saved);
        return;
      }
      message.error(resp.msg || "保存失败");
    } catch {
      message.error("保存失败");
    } finally {
      setSaving(false);
    }
  };

  const selectAllExtraAllowed = () => {
    const ids = normalizeIdList(extraSources.map((s) => s.id));
    form.setFieldValue("allowedSourceIds", ids);
    handleFormValuesChange(
      { allowedSourceIds: ids },
      form.getFieldsValue(true),
    );
  };

  const selectAllDirect = () => {
    const ids = normalizeIdList(
      sources.filter((s) => s.state).map((s) => s.id),
    );
    form.setFieldValue("directSourceIds", ids);
    handleFormValuesChange({ directSourceIds: ids }, form.getFieldsValue(true));
  };

  const clearField = (field: "allowedSourceIds" | "directSourceIds") => {
    form.setFieldValue(field, []);
    handleFormValuesChange({ [field]: [] }, form.getFieldsValue(true));
  };

  const existingDirectApis = useMemo(
    () => customDirectSites.map((s) => s?.api || "").filter(Boolean),
    [customDirectSites],
  );

  const handleImportDirectSites = useCallback(
    async (items: ParsedTVBoxSite[]): Promise<TVBoxImportSummary> => {
      const current = normalizeConfig(form.getFieldsValue(true)).customDirectSites;
      const existingKeys = new Set(
        current.map((s) => buildApiDedupeKey(s.api)).filter(Boolean),
      );
      const additions: TVBoxDirectSite[] = [];
      const failed: { id: string; name: string; reason: string }[] = [];
      for (const item of items) {
        const key = buildApiDedupeKey(item.api);
        if (key && existingKeys.has(key)) {
          failed.push({ id: item.id, name: item.name, reason: "已存在相同接口地址" });
          continue;
        }
        if (key) existingKeys.add(key);
        additions.push({
          key: item.key,
          name: item.name,
          type: item.type,
          api: item.api,
          searchable: item.searchable,
          enabled: true,
        });
      }
      if (additions.length > 0) {
        const nextSites = [...current, ...additions];
        form.setFieldValue("customDirectSites", nextSites);
        handleFormValuesChange({ customDirectSites: nextSites }, form.getFieldsValue(true));
        message.success(`已追加 ${additions.length} 条自定义直连源，请点击保存生效`);
      }
      return { imported: additions.length, failed };
    },
    [form, handleFormValuesChange, message],
  );

  const readonlyTag = !canWrite ? (
    <Tag color="default">访客只读</Tag>
  ) : null;

  return (
    <div className={styles.page}>
      <ManagePageHeader title="多端订阅" />

      <Spin spinning={fetching}>
        <Form
          form={form}
          layout="vertical"
          initialValues={DEFAULT_CONFIG}
          disabled={!canOperate}
          onValuesChange={handleFormValuesChange}
        >
          <Flex vertical gap={16}>
            {/* 卡片 1：播放源过滤（App / Web / MacCMS） */}
            <Card
              className={styles.card}
              variant="borderless"
              title={
                <Space size={8} wrap>
                  <FilterOutlined style={{ color: "#13c2c2" }} />
                  <span>播放源过滤</span>
                  <Tag color={filterSources ? "processing" : "default"}>
                    {filterSources ? "按勾选保留" : "全部下发"}
                  </Tag>
                  <Tag color={primarySourceId ? "blue" : "warning"}>
                    {primarySourceId
                      ? `当前主站：${primarySource?.name || primarySourceId}`
                      : "未设置主站"}
                  </Tag>
                </Space>
              }
              extra={
                <Space size={12} wrap>
                  {readonlyTag}
                  <Space size={8}>
                    <span>过滤附加源</span>
                    <Form.Item
                      name="filterSources"
                      valuePropName="checked"
                      noStyle
                    >
                      <Switch size="small" />
                    </Form.Item>
                  </Space>
                </Space>
              }
            >
              {!filterSources && (
                <Empty
                  image={Empty.PRESENTED_IMAGE_SIMPLE}
                  description="默认全部下发"
                />
              )}

              <div
                className={`${styles.sectionBlock}${filterSources ? "" : ` ${styles.hiddenBlock}`}`}
              >
                <div className={styles.switchRow}>
                  <div className={styles.switchGroup}>
                    <div className={styles.switchItem}>
                      <span>保留自建线路</span>
                      <Form.Item
                        name="includeManual"
                        valuePropName="checked"
                        noStyle
                      >
                        <Switch disabled={!canOperate} />
                      </Form.Item>
                    </div>
                  </div>
                  <Space size={8}>
                    <Button
                      size="small"
                      disabled={!canOperate || extraSources.length === 0}
                      onClick={selectAllExtraAllowed}
                    >
                      全选附加源
                    </Button>
                    <Button
                      size="small"
                      disabled={!canOperate}
                      onClick={() => clearField("allowedSourceIds")}
                    >
                      清空附加源
                    </Button>
                  </Space>
                </div>

                {sources.length === 0 ? (
                  <Empty
                    image={Empty.PRESENTED_IMAGE_SIMPLE}
                    description="暂无采集源"
                  />
                ) : (
                  <Form.Item name="allowedSourceIds" noStyle>
                    <SourceCheckboxGrid
                      options={extraSources}
                      lockedPrimary={primarySource}
                      disabled={!canOperate}
                    />
                  </Form.Item>
                )}
              </div>
            </Card>

            {/* 卡片 3：TVBox 订阅（直连采集站 + 自定义直连源） */}
            <Card
              className={styles.card}
              variant="borderless"
              title={
                <Space size={8}>
                  <DesktopOutlined style={{ color: "#722ed1" }} />
                  <span>TVBox 订阅</span>
                </Space>
              }
              extra={readonlyTag}
            >
              <Flex vertical gap={8}>
                <div className={styles.sectionBlock}>
                  <div className={styles.sectionHeader}>
                    <div className={styles.sectionTitle}>
                      <ApiOutlined style={{ color: "#722ed1" }} />
                      <span>直连采集站</span>
                      <Tag
                        color={
                          directSourceIds.length > 0 ? "purple" : "default"
                        }
                      >
                        已选 {directSourceIds.length} 项
                      </Tag>
                    </div>
                    <Space size={8}>
                      <Button
                        size="small"
                        disabled={!canOperate || sources.length === 0}
                        onClick={selectAllDirect}
                      >
                        全选启用源
                      </Button>
                      <Button
                        size="small"
                        disabled={!canOperate}
                        onClick={() => clearField("directSourceIds")}
                      >
                        清空
                      </Button>
                    </Space>
                  </div>

                  {sources.length === 0 ? (
                    <Empty
                      image={Empty.PRESENTED_IMAGE_SIMPLE}
                      description="暂无采集源"
                    />
                  ) : (
                    <Form.Item name="directSourceIds" noStyle>
                      <SourceCheckboxGrid
                        options={sources}
                        disabled={!canOperate}
                        showFormat
                        showPrimaryTag
                      />
                    </Form.Item>
                  )}
                </div>

                <Divider style={{ margin: "16px 0" }} />

                <ConfigProvider componentDisabled={!canOperate}>
                  <DirectSitesSection
                    count={customDirectSites.length}
                    onOpenImport={() => setImportModalOpen(true)}
                  />
                </ConfigProvider>
              </Flex>
            </Card>
          </Flex>
        </Form>
      </Spin>

      <TVBoxImportModal
        open={importModalOpen}
        mode="direct"
        existingApis={existingDirectApis}
        canWrite={canOperate}
        isAdmin={isAdmin}
        onCancel={() => setImportModalOpen(false)}
        onImport={handleImportDirectSites}
      />

      <UnsavedChangesBar
        visible={isDirty}
        saving={saving}
        onDiscard={resetToBaseline}
        onSave={() => void handleSave()}
      />
    </div>
  );
}
