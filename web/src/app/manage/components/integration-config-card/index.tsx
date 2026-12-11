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
  proxyModule: ProxyModuleType;
  pageTitle: string;
  cardTitle: string;
  switchTitle: string;
  sectionTitle: string;
  icon: React.ReactNode;
  activeTagColor?: string;
  endpoint: string;
  testEndpoint: string;
  defaultValues: T;
  normalize: (raw?: Partial<T> | null) => T;
  renderFields: (form: FormInstance<T>) => React.ReactNode;
}

/** 第三方服务集成通用单页表单骨架：对齐 TMDB / Notify 的代理横幅、卡片结构、测试条与悬浮保存条。 */
export default function IntegrationConfigCard<T extends { enabled: boolean }>({
  embedded = false,
  proxyModule,
  pageTitle,
  cardTitle,
  switchTitle,
  sectionTitle,
  icon,
  activeTagColor = "processing",
  endpoint,
  testEndpoint,
  defaultValues,
  normalize,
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
  const { isDirty, setBaseline, resetToBaseline, onValuesChange } = useFormDirtyTracker<T>(
    form,
    baseline,
  );

  const fetchConfig = useCallback(async () => {
    setLoading(true);
    try {
      const resp = await ApiGet<T>(endpoint);
      const next = resp.code === 0 && resp.data ? normalize(resp.data) : defaultValues;
      form.setFieldsValue(next as never);
      setBaselineState(next);
      setBaseline(next);
    } catch {
      form.setFieldsValue(defaultValues as never);
      setBaselineState(defaultValues);
      setBaseline(defaultValues);
    } finally {
      setLoading(false);
    }
  }, [defaultValues, endpoint, form, normalize, setBaseline]);

  useEffect(() => {
    void fetchConfig();
  }, [fetchConfig]);

  const handleSave = async () => {
    if (!canOperate) return;
    try {
      const values = normalize(await form.validateFields());
      setSaving(true);
      const resp = await ApiPost<T>(endpoint, values);
      if (resp.code === 0) {
        const saved = normalize(resp.data || values);
        form.setFieldsValue(saved as never);
        setBaselineState(saved);
        setBaseline(saved);
        void refreshSiteConfig();
        message.success(resp.msg || "配置已保存");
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
    setTesting(true);
    try {
      const values = normalize(form.getFieldsValue(true) as Partial<T>);
      const resp = await ApiPost(testEndpoint, values);
      if (resp.code === 0) {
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
      {embedded ? null : <ManagePageHeader title={pageTitle} />}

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
              <ProxyOutletBanner module={proxyModule} />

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

                {renderFields(form)}

                <div className={styles.testFooter}>
                  <Space size={8} align="center">
                    <SendOutlined style={{ color: "var(--ant-color-primary)" }} />
                    <Typography.Text type="secondary" style={{ fontSize: 13 }}>
                      发送测试事件
                    </Typography.Text>
                  </Space>
                  <Button
                    icon={<SendOutlined />}
                    loading={testing}
                    disabled={!canOperate}
                    onClick={() => void handleTest()}
                  >
                    发送测试
                  </Button>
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
