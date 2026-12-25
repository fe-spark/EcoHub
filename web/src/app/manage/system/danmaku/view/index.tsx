"use client";

import React, { useCallback, useState } from "react";
import { CommentOutlined } from "@ant-design/icons";
import { Col, Flex, Form, Input, Row, Switch } from "antd";
import IntegrationConfigCard from "@/app/manage/components/integration-config-card";
import { useAppMessage } from "@/lib/useAppMessage";

interface DanmakuFormValues {
  enabled: boolean;
  autoSniff: boolean;
  apiUrl: string;
  appId: string;
  appSecret: string;
}

const DEFAULT_VALUES: DanmakuFormValues = {
  enabled: false,
  autoSniff: false,
  apiUrl: "",
  appId: "",
  appSecret: "",
};

function normalizeDanmakuForm(raw?: Partial<DanmakuFormValues> | null): DanmakuFormValues {
  return {
    enabled: Boolean(raw?.enabled),
    autoSniff: Boolean(raw?.autoSniff),
    apiUrl: String(raw?.apiUrl ?? "").trim(),
    appId: String(raw?.appId ?? "").trim(),
    appSecret: String(raw?.appSecret ?? "").trim(),
  };
}

export default function DanmakuConfigPageView({ embedded = false }: { embedded?: boolean }) {
  const { message } = useAppMessage();
  const [hasSavedSecret, setHasSavedSecret] = useState(false);
  const [testTitle, setTestTitle] = useState("");

  const handleData = useCallback((raw?: (Partial<DanmakuFormValues> & Record<string, unknown>) | null) => {
    setHasSavedSecret(Boolean(raw && String(raw.appSecret ?? "").trim()));
  }, []);

  return (
    <IntegrationConfigCard<DanmakuFormValues>
      embedded={embedded}
      proxyModule="danmaku"
      pageTitle="弹幕服务"
      cardTitle="弹幕服务配置"
      switchTitle="启用弹幕服务"
      sectionTitle="全网嗅探与接口凭证"
      icon={<CommentOutlined style={{ color: "var(--ant-color-primary)" }} />}
      endpoint="/manage/config/danmaku"
      testEndpoint="/manage/config/danmaku/test"
      testDescription="弹幕连通性测试"
      testButtonLabel="发送测试"
      defaultValues={DEFAULT_VALUES}
      normalize={normalizeDanmakuForm}
      onData={handleData}
      validateBeforeSave={(values) => {
        if (values.enabled && values.autoSniff && !values.apiUrl) {
          if (!values.appId) return "请输入 AppId";
          if (!values.appSecret && !hasSavedSecret) return "请输入 AppSecret";
        }
        return null;
      }}
      buildTestPayload={(values) => {
        const title = testTitle.trim();
        if (!title) {
          message.warning("请输入测试片名");
          return null;
        }
        return { config: values, title, episode: 1 };
      }}
      onTestResult={(resp) => {
        const data = resp.data as
          | { status?: string; count?: number; reason?: string; animeTitle?: string; episodeTitle?: string }
          | undefined;
        if (resp.code !== 0 || !data) {
          message.error(resp.msg || "测试失败");
          return;
        }
        const matched = data.animeTitle
          ? `${data.animeTitle}${data.episodeTitle ? ` ${data.episodeTitle}` : ""} · `
          : "";
        if (data.status === "ok") {
          message.success(`${matched}${data.count ?? 0} 条弹幕`);
        } else if (data.status === "empty") {
          message.warning(`${matched}${data.reason || "未匹配到弹幕"}`);
        } else {
          message.error(data.reason || "测试失败");
        }
      }}
      renderTestAddon={(canOperate) => (
        <Input
          value={testTitle}
          onChange={(e) => setTestTitle(e.target.value)}
          placeholder="测试片名"
          disabled={!canOperate}
          style={{ width: 220 }}
        />
      )}
      renderFields={(form) => (
        <Form.Item noStyle shouldUpdate={(prev, cur) => prev.autoSniff !== cur.autoSniff || prev.apiUrl !== cur.apiUrl}>
          {() => {
            const autoSniff = Boolean(form.getFieldValue("autoSniff"));
            const hasCustomApi = Boolean(String(form.getFieldValue("apiUrl") ?? "").trim());
            return (
              <Row gutter={[24, 16]}>
                <Col xs={24}>
                  <Flex align="center" justify="space-between" gap={12}>
                    <span>自动嗅探全网弹幕</span>
                    <Form.Item name="autoSniff" valuePropName="checked" noStyle>
                      <Switch size="small" />
                    </Form.Item>
                  </Flex>
                </Col>
                {autoSniff && (
                  <>
                    <Col xs={24}>
                      <Form.Item label="自定义 API 地址（选填）" name="apiUrl" style={{ marginBottom: 0 }}>
                        <Input placeholder="http://192.168.1.100:9321/api/v2" allowClear />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                      <Form.Item
                        label={hasCustomApi ? "弹弹play AppId（选填）" : "弹弹play AppId"}
                        name="appId"
                        style={{ marginBottom: 0 }}
                      >
                        <Input placeholder="AppId" allowClear />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={12}>
                      <Form.Item
                        label={hasCustomApi ? "弹弹play AppSecret（选填）" : "弹弹play AppSecret"}
                        name="appSecret"
                        style={{ marginBottom: 0 }}
                      >
                        <Input.Password
                          placeholder={hasSavedSecret ? "留空保持不变" : "AppSecret"}
                          allowClear
                        />
                      </Form.Item>
                    </Col>
                  </>
                )}
              </Row>
            );
          }}
        </Form.Item>
      )}
    />
  );
}
