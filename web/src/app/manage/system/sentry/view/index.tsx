"use client";

import React from "react";
import { BugOutlined } from "@ant-design/icons";
import { Col, Form, Input, InputNumber, Row } from "antd";
import IntegrationConfigCard from "@/app/manage/components/integration-config-card";

interface SentryFormValues {
  enabled: boolean;
  dsn: string;
  environment: string;
  tracesSampleRate: number;
}

const DEFAULT_VALUES: SentryFormValues = {
  enabled: false,
  dsn: "",
  environment: "production",
  tracesSampleRate: 0.1,
};

function normalizeSentryForm(raw?: Partial<SentryFormValues> | null): SentryFormValues {
  return {
    enabled: Boolean(raw?.enabled),
    dsn: String(raw?.dsn ?? "").trim(),
    environment: String(raw?.environment || "production").trim() || "production",
    tracesSampleRate: typeof raw?.tracesSampleRate === "number" ? raw.tracesSampleRate : 0.1,
  };
}

export default function SentryConfigPageView({ embedded = false }: { embedded?: boolean }) {
  return (
    <IntegrationConfigCard<SentryFormValues>
      embedded={embedded}
      proxyModule="sentry"
      pageTitle="Sentry 监控"
      cardTitle="Sentry 错误与性能监控配置"
      switchTitle="启用 Sentry 错误与性能监控"
      sectionTitle="连接凭证与采样策略"
      icon={<BugOutlined style={{ color: "var(--ant-color-primary)" }} />}
      activeTagColor="processing"
      endpoint="/manage/integrations/sentry"
      testEndpoint="/manage/integrations/sentry/test"
      defaultValues={DEFAULT_VALUES}
      normalize={normalizeSentryForm}
      renderFields={() => (
        <Row gutter={[24, 16]}>
          <Col xs={24}>
            <Form.Item
              label="DSN"
              name="dsn"
              rules={[
                ({ getFieldValue }) => ({
                  validator(_, value) {
                    if (!getFieldValue("enabled") || String(value || "").trim()) {
                      return Promise.resolve();
                    }
                    return Promise.reject(new Error("请输入 Sentry DSN"));
                  },
                }),
              ]}
            >
              <Input placeholder="https://key@o0.ingest.sentry.io/0" allowClear />
            </Form.Item>
          </Col>
          <Col xs={24} md={12}>
            <Form.Item label="环境标识" name="environment">
              <Input placeholder="production" />
            </Form.Item>
          </Col>
          <Col xs={24} md={12}>
            <Form.Item label="慢请求采样率 (0 ~ 1)" name="tracesSampleRate">
              <InputNumber min={0} max={1} step={0.1} style={{ width: "100%" }} />
            </Form.Item>
          </Col>
        </Row>
      )}
    />
  );
}
