"use client";

import React, { useCallback, useEffect, useState } from "react";
import { ApiOutlined, SendOutlined } from "@ant-design/icons";
import { Button, Card, Divider, Flex, Form, Space, Spin, Switch, Tag, Typography } from "antd";
import type { FormInstance } from "antd";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { useManagePermission } from "@/lib/manage-permission";
import { useSiteConfig } from "@/components/common/SiteGuard";
import ManagePageHeader from "@/app/manage/components/page-header";
import ProxyOutletBanner, { type ProxyModuleType } from "@/app/manage/components/proxy-outlet-banner";
import UnsavedChangesBar from "@/app/manage/components/unsaved-changes-bar";
import { useFormDirtyTracker } from "@/lib/use-form-dirty";
import styles from "./style.module.css";

interface IntegrationConfigCardProps<T extends { enabled: boolean }> {
  embedded?: boolean;
  proxyModule?: ProxyModuleType;
  pageTitle: string;
  pageDescription?: string;
  cardTitle: string;
  switchTitle: string;
  sectionTitle: string;
  icon: React.ReactNode;
  activeTagColor?: string;
  endpoint: string;
  testEndpoint: string;
  testDescription?: string;
  testButtonLabel?: string;
  defaultValues: T;
  refreshSiteConfig?: boolean;
  normalize: (raw?: Partial<T> | null) => T;
  onData?: (raw?: (Partial<T> & Record<string, unknown>) | null) => void;
  validateBeforeSave?: (values: T) => string | null;
  onSaveResult?: (resp: { code: number; msg?: string; data?: unknown }) => void;
  buildTestPayload?: (values: T) => Record<string, unknown> | null;
  onTestResult?: (resp: { code: number; msg?: string; data?: unknown }) => void;
  renderTestAddon?: (canOperate: boolean) => React.ReactNode;
  renderFields: (
    form: FormInstance<T>,
    ctx: { canOperate: boolean; isDirty: boolean; syncDirty: () => void },
  ) => React.ReactNode;
}

/** 第三方服务集成通用单页表单骨架：对齐 TMDB / Notify 的代理横幅、卡片结构、测试条与悬浮保存条。 */
export default function IntegrationConfigCard<T extends { enabled: boolean }>({
  embedded = false,
  proxyModule,
  pageTitle,
  pageDescription,
  cardTitle,
  switchTitle,
  sectionTitle,
  icon,
  activeTagColor = "processing",
  endpoint,
  testEndpoint,
  testDescription = "发送测试事件",
  testButtonLabel = "发送测试",
  defaultValues,
  refreshSiteConfig: shouldRefreshSiteConfig = true,
  normalize,
  onData,
  validateBeforeSave,
  onSaveResult,
  buildTestPayload,
  onTestResult,
  renderTestAddon,
  renderFields,
}: IntegrationConfigCardProps<T>) {
  const { message } = useAppMessage();
  const { canWrite, isAdmin } = useManagePermission();
  const { refresh: refreshSiteConfig } = useSiteConfig();
  const canOperate = canWrite && isAdmin;

  const [form] = Form.useForm<T>();
  const [baseline, setBaselineState] = useState<T>(defaultValues);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);

  const enabled = Boolean(Form.useWatch("enabled" as never, form));
  const { isDirty, syncDirty, setBaseline, resetToBaseline, onValuesChange } = useFormDirtyTracker<T>(
    form,
    baseline,
  );

  const fetchConfig = useCallback(async () => {
    setLoading(true);
    try {
      const resp = await ApiGet<T>(endpoint);
      const rawData = resp.code === 0 ? (resp.data as (Partial<T> & Record<string, unknown>) | null) : null;
      const next = rawData ? normalize(rawData) : defaultValues;
      onData?.(rawData);
      form.setFieldsValue(next as never);
      setBaselineState(next);
      setBaseline(next);
    } catch {
      onData?.(null);
      form.setFieldsValue(defaultValues as never);
      setBaselineState(defaultValues);
      setBaseline(defaultValues);
    } finally {
      setLoading(false);
    }
  }, [defaultValues, endpoint, form, normalize, onData, setBaseline]);

  useEffect(() => {
    void fetchConfig();
  }, [fetchConfig]);

  const handleSave = async () => {
    if (!canOperate) return;
    try {
      await form.validateFields();
      const values = normalize(form.getFieldsValue(true) as Partial<T>);
      const validationErr = validateBeforeSave?.(values);
      if (validationErr) {
        message.error(validationErr);
        return;
      }
      setSaving(true);
      const resp = await ApiPost<T>(endpoint, values);
      if (resp.code === 0) {
        let rawData: (Partial<T> & Record<string, unknown>) | null =
          resp.data && typeof resp.data === "object"
            ? (resp.data as Partial<T> & Record<string, unknown>)
            : null;
        if (!rawData) {
          try {
            const fresh = await ApiGet<T>(endpoint);
            if (fresh.code === 0 && fresh.data && typeof fresh.data === "object") {
              rawData = fresh.data as Partial<T> & Record<string, unknown>;
            }
          } catch {
            // 回拉失败时回退使用刚提交的值
          }
        }
        const saved = normalize((rawData || values) as Partial<T> & Record<string, unknown>);
        if (rawData) {
          onData?.(rawData);
        }
        form.setFieldsValue(saved as never);
        setBaselineState(saved);
        setBaseline(saved);
        if (shouldRefreshSiteConfig) void refreshSiteConfig();
        if (onSaveResult) {
          onSaveResult(resp);
        } else {
          message.success(resp.msg || "配置已保存");
        }
      } else {
        message.error(resp.msg || "保存失败");
      }
    } catch (err: unknown) {
      if (err && typeof err === "object" && "errorFields" in err) return;
      message.error("保存失败");
    } finally {
      setSaving(false);
    }
  };

  const handleTest = async () => {
    if (!canOperate) return;
    const values = normalize(form.getFieldsValue(true) as Partial<T>);
    const payload = buildTestPayload ? buildTestPayload(values) : values;
    if (payload === null) return;
    setTesting(true);
    try {
      const resp = await ApiPost(testEndpoint, payload);
      if (onTestResult) {
        onTestResult(resp);
      } else if (resp.code === 0) {
        message.success(resp.msg || "测试事件已发送");
      } else {
        message.error(resp.msg || "测试上报失败");
      }
    } catch {
      message.error("测试上报失败");
    } finally {
      setTesting(false);
    }
  };

  return (
    <div className={styles.page}>
      {embedded ? null : <ManagePageHeader title={pageTitle} description={pageDescription} />}

      <Card
        className={styles.card}
        styles={{
          header: {
            borderBottom: "1px solid var(--ant-color-border-secondary, rgba(0, 0, 0, 0.06))",
            padding: "0 24px",
            minHeight: 54,
          },
          body: {
            padding: "26px 30px",
          },
        }}
        title={
          <Space size={8} align="center">
            {icon}
            <span>{cardTitle}</span>
          </Space>
        }
        extra={!isAdmin ? <Tag color="default">仅超级管理员可操作</Tag> : null}
      >
        <Spin spinning={loading}>
          <Form
            form={form}
            layout="vertical"
            initialValues={defaultValues as never}
            disabled={!canOperate}
            onValuesChange={onValuesChange}
          >
            <Flex vertical gap={0} className={styles.contentStack}>
              {proxyModule ? <ProxyOutletBanner module={proxyModule} /> : null}

              <div className={styles.masterSwitchBlock}>
                <Flex align="center" justify="space-between" gap={20}>
                  <Space size={8} align="center">
                    <span className={styles.masterSwitchTitle}>{switchTitle}</span>
                    <Tag color={enabled ? activeTagColor : "default"} style={{ margin: 0 }}>
                      {enabled ? "已开启" : "已关闭"}
                    </Tag>
                  </Space>
                  <Form.Item name="enabled" valuePropName="checked" noStyle>
                    <Switch checkedChildren="开启" unCheckedChildren="关闭" />
                  </Form.Item>
                </Flex>
              </div>

              <Divider style={{ margin: "28px 0" }} />

              <div className={styles.sectionBlock}>
                <div className={styles.sectionHeader}>
                  <ApiOutlined style={{ color: "var(--ant-color-primary)" }} />
                  <span>{sectionTitle}</span>
                </div>

                {renderFields(form, { canOperate, isDirty, syncDirty })}

                <div className={styles.testFooter}>
                  <Space size={8} align="center">
                    <SendOutlined style={{ color: "var(--ant-color-primary)" }} />
                    <Typography.Text type="secondary" style={{ fontSize: 13 }}>
                      {testDescription}
                    </Typography.Text>
                  </Space>
                  <Flex gap={8} align="center" wrap>
                    {renderTestAddon?.(canOperate)}
                    <Button
                      icon={<SendOutlined />}
                      loading={testing}
                      disabled={!canOperate}
                      onClick={() => void handleTest()}
                    >
                      {testButtonLabel}
                    </Button>
                  </Flex>
                </div>
              </div>
            </Flex>
          </Form>
        </Spin>
      </Card>

      <UnsavedChangesBar
        visible={isDirty}
        saving={saving}
        onDiscard={resetToBaseline}
        onSave={() => void handleSave()}
      />
    </div>
  );
}
