"use client";

import React, { useCallback, useState } from "react";
import { DesktopOutlined, SyncOutlined } from "@ant-design/icons";
import { Button, Col, Form, Input, Row, Space, Switch, Tag, Flex } from "antd";
import dayjs from "dayjs";
import IntegrationConfigCard from "@/app/manage/components/integration-config-card";
import Link from "next/link";
import { ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";

interface IPTVApiFormValues {
  enabled: boolean;
  baseUrl: string;
  listPath: string;
  epgPath: string;
  authToken: string;
  clearAuthToken: boolean;
  allowPrivateNet: boolean;
}

interface IPTVApiSyncState {
  enabled: boolean;
  baseUrl: string;
  authTokenConfigured: boolean;
  channelCount: number;
  epgCount: number;
  lastSyncAt: number;
  lastError: string;
}

const DEFAULT_VALUES: IPTVApiFormValues = {
  enabled: false,
  baseUrl: "",
  listPath: "/m3u",
  epgPath: "/epg/epg.xml",
  authToken: "",
  clearAuthToken: false,
  allowPrivateNet: true,
};

const EMPTY_STATE: IPTVApiSyncState = {
  enabled: false,
  baseUrl: "",
  authTokenConfigured: false,
  channelCount: 0,
  epgCount: 0,
  lastSyncAt: 0,
  lastError: "",
};

function normalizeIPTVApiForm(raw?: Partial<IPTVApiFormValues> | null): IPTVApiFormValues {
  return {
    enabled: Boolean(raw?.enabled),
    baseUrl: String(raw?.baseUrl ?? "").trim(),
    listPath: String(raw?.listPath ?? "/m3u").trim() || "/m3u",
    epgPath: String(raw?.epgPath ?? "").trim(),
    authToken: String(raw?.authToken ?? "").trim(),
    clearAuthToken: Boolean(raw?.clearAuthToken),
    allowPrivateNet: raw?.allowPrivateNet !== undefined ? Boolean(raw.allowPrivateNet) : true,
  };
}

export default function IPTVApiConfigPageView({ embedded = false }: { embedded?: boolean }) {
  const { message } = useAppMessage();
  const [syncState, setSyncState] = useState<IPTVApiSyncState>(EMPTY_STATE);
  const [syncing, setSyncing] = useState(false);

  const handleData = useCallback((raw?: (Partial<IPTVApiFormValues> & Record<string, unknown>) | null) => {
    if (!raw) {
      setSyncState(EMPTY_STATE);
      return;
    }
    setSyncState({
      enabled: Boolean(raw.enabled),
      baseUrl: String(raw.baseUrl ?? "").trim(),
      authTokenConfigured: Boolean(raw.authTokenConfigured),
      channelCount: Number(raw.channelCount ?? 0),
      epgCount: Number(raw.epgCount ?? 0),
      lastSyncAt: Number(raw.lastSyncAt ?? 0),
      lastError: String(raw.lastError ?? ""),
    });
  }, []);

  const handleSyncNow = async () => {
    setSyncing(true);
    try {
      const resp = await ApiPost<Partial<IPTVApiFormValues> & Record<string, unknown>>("/manage/live/iptv-api/sync");
      if (resp.code === 0) {
        handleData(resp.data);
        const ch = Number(resp.data?.channelCount ?? 0);
        const epg = Number(resp.data?.epgCount ?? 0);
        message.success(resp.msg || `同步完成 · ${ch} 条频道 · ${epg} 条 EPG`);
      } else {
        message.error(resp.msg || "同步失败");
      }
    } catch {
      message.error("同步失败");
    } finally {
      setSyncing(false);
    }
  };

  return (
    <IntegrationConfigCard<IPTVApiFormValues>
      embedded={embedded}
      proxyModule="live"
      pageTitle="IPTV-API"
      cardTitle="IPTV-API 服务配置"
      switchTitle="启用 IPTV-API"
      sectionTitle="连接与凭证"
      icon={<DesktopOutlined style={{ color: "var(--ant-color-primary)" }} />}
      endpoint="/manage/live/iptv-api"
      testEndpoint="/manage/live/iptv-api/test"
      testDescription="连通性测试"
      testButtonLabel="测试连接"
      refreshSiteConfig
      defaultValues={DEFAULT_VALUES}
      normalize={normalizeIPTVApiForm}
      onData={handleData}
      validateBeforeSave={(values) => {
        if (values.enabled && !values.baseUrl) {
          return "请输入服务地址";
        }
        return null;
      }}
      onSaveResult={(resp) => {
        const data = resp.data as { syncWarning?: string } | undefined;
        if (data?.syncWarning) {
          message.warning(resp.msg || `配置已保存，同步失败: ${data.syncWarning}`);
        } else {
          message.success(resp.msg || "配置已保存");
        }
      }}
      buildTestPayload={(values) => {
        if (!values.baseUrl) {
          message.warning("请输入服务地址");
          return null;
        }
        return { ...values };
      }}
      onTestResult={(resp) => {
        const data = resp.data as
          | { channelCount?: number; epgAvailable?: boolean; latencyMs?: number }
          | undefined;
        if (resp.code !== 0 || !data) {
          message.error(resp.msg || "连接失败");
          return;
        }
        const epgLabel = data.epgAvailable ? "EPG 可用" : "无 EPG";
        message.success(`连接正常 · ${data.channelCount ?? 0} 条频道 · ${epgLabel} · ${data.latencyMs ?? 0}ms`);
      }}
      renderFields={(form, { canOperate, isDirty, syncDirty }) => (
        <>
          <Form.Item name="clearAuthToken" hidden>
            <Input />
          </Form.Item>
          <Row gutter={[24, 16]}>
            <Col xs={24}>
              <Flex align="center" justify="space-between" gap={12} wrap>
                <Space size={[8, 8]} wrap>
                  <Tag color={syncState.channelCount > 0 ? "success" : "default"} style={{ margin: 0 }}>
                    频道：{syncState.channelCount}
                  </Tag>
                  <Tag color={syncState.epgCount > 0 ? "blue" : "default"} style={{ margin: 0 }}>
                    EPG：{syncState.epgCount}
                  </Tag>
                  <Tag style={{ margin: 0 }}>
                    最近同步：{syncState.lastSyncAt > 0 ? dayjs.unix(syncState.lastSyncAt).format("MM-DD HH:mm") : "-"}
                  </Tag>
                  {syncState.lastError ? (
                    <Tag color="error" style={{ margin: 0 }}>{syncState.lastError}</Tag>
                  ) : null}
                </Space>
                <Space size={8}>
                  {syncState.enabled ? (
                    <Link href="/manage/live">
                      <Button size="small">管理频道</Button>
                    </Link>
                  ) : null}
                  <Button
                    size="small"
                    icon={<SyncOutlined spin={syncing} />}
                    loading={syncing}
                    disabled={!canOperate || !syncState.enabled || !syncState.baseUrl || isDirty}
                    onClick={() => void handleSyncNow()}
                  >
                    立即同步
                  </Button>
                </Space>
              </Flex>
            </Col>
            <Col xs={24}>
              <Form.Item label="服务地址" name="baseUrl" style={{ marginBottom: 0 }}>
                <Input placeholder="http://iptv-api:8080" maxLength={512} allowClear />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item label="列表路径" name="listPath" style={{ marginBottom: 0 }}>
                <Input placeholder="/m3u" maxLength={256} allowClear />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item label="EPG 路径（选填）" name="epgPath" style={{ marginBottom: 0 }}>
                <Input placeholder="/epg/epg.xml" maxLength={256} allowClear />
              </Form.Item>
            </Col>
            <Col xs={24}>
              <Form.Item noStyle shouldUpdate={(prev, cur) => prev.clearAuthToken !== cur.clearAuthToken}>
                {() => {
                  const clearToken = Boolean(form.getFieldValue("clearAuthToken"));
                  return (
                    <Form.Item
                      name="authToken"
                      style={{ marginBottom: 0 }}
                      label={
                        <Space size={8} align="center">
                          <span>访问 Token（选填）</span>
                          {clearToken ? (
                            <Tag color="warning" style={{ margin: 0 }}>待清除</Tag>
                          ) : syncState.authTokenConfigured ? (
                            <Tag color="success" style={{ margin: 0 }}>已配置</Tag>
                          ) : null}
                          {syncState.authTokenConfigured && !clearToken && (
                            <Button
                              type="link"
                              size="small"
                              danger
                              style={{ paddingInline: 4, height: "auto" }}
                              onClick={() => {
                                form.setFieldsValue({ authToken: "", clearAuthToken: true });
                                syncDirty();
                              }}
                            >
                              清除
                            </Button>
                          )}
                        </Space>
                      }
                    >
                      <Input.Password
                        placeholder={
                          clearToken
                            ? "保存后清除"
                            : syncState.authTokenConfigured
                              ? "留空保持不变"
                              : "Bearer Token"
                        }
                        onChange={() => {
                          if (clearToken) {
                            form.setFieldValue("clearAuthToken", false);
                            syncDirty();
                          }
                        }}
                      />
                    </Form.Item>
                  );
                }}
              </Form.Item>
            </Col>
            <Col xs={24}>
              <Flex align="center" justify="space-between" gap={12}>
                <span>允许内网地址</span>
                <Form.Item name="allowPrivateNet" valuePropName="checked" noStyle>
                  <Switch size="small" />
                </Form.Item>
              </Flex>
            </Col>
          </Row>
        </>
      )}
    />
  );
}
