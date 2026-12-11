"use client";

import React from "react";
import { LineChartOutlined } from "@ant-design/icons";
import { Col, Form, Input, Row } from "antd";
import IntegrationConfigCard from "@/app/manage/components/integration-config-card";

interface UmamiFormValues {
  enabled: boolean;
  host: string;
  websiteId: string;
}

const DEFAULT_VALUES: UmamiFormValues = {
  enabled: false,
  host: "https://cloud.umami.is",
  websiteId: "",
};

function normalizeUmamiForm(raw?: Partial<UmamiFormValues> | null): UmamiFormValues {
  return {
    enabled: Boolean(raw?.enabled),
    host: String(raw?.host || "https://cloud.umami.is").trim() || "https://cloud.umami.is",
    websiteId: String(raw?.websiteId ?? "").trim(),
  };
}

export default function UmamiConfigPageView({ embedded = false }: { embedded?: boolean }) {
  return (
    <IntegrationConfigCard<UmamiFormValues>
      embedded={embedded}
      proxyModule="umami"
      pageTitle="Umami 统计"
      cardTitle="Umami 行为与流量统计配置"
      switchTitle="启用 Umami 访问与行为统计"
      sectionTitle="站点连接配置"
      icon={<LineChartOutlined style={{ color: "var(--ant-color-primary)" }} />}
      activeTagColor="cyan"
      endpoint="/manage/integrations/umami"
      testEndpoint="/manage/integrations/umami/test"
      defaultValues={DEFAULT_VALUES}
      normalize={normalizeUmamiForm}
      renderFields={() => (
        <Row gutter={[24, 16]}>
          <Col xs={24} md={12}>
            <Form.Item label="服务地址" name="host">
              <Input placeholder="https://cloud.umami.is" allowClear />
            </Form.Item>
          </Col>
          <Col xs={24} md={12}>
            <Form.Item
              label="Website ID"
              name="websiteId"
              rules={[
                ({ getFieldValue }) => ({
                  validator(_, value) {
                    if (!getFieldValue("enabled") || String(value || "").trim()) {
                      return Promise.resolve();
                    }
                    return Promise.reject(new Error("请输入 Umami Website ID"));
                  },
                }),
              ]}
            >
              <Input placeholder="00000000-0000-0000-0000-000000000000" allowClear />
            </Form.Item>
          </Col>
        </Row>
      )}
    />
  );
}
