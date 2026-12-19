"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Button, Popconfirm, Space, Switch, Table, Tag, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import {
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  ReloadOutlined,
  SyncOutlined,
  UnorderedListOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { ApiDelete, ApiGet, ApiPost } from "@/lib/client-api";
import { buildProvideSubscribeUrl, copyTextToClipboard } from "@/lib/provide-url";
import { useAppMessage } from "@/lib/useAppMessage";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { useManagePermission } from "@/lib/manage-permission";
import { ContentPageShell, ContentSectionCard } from "@/app/manage/components/content-shell";
import SourceModal, { type LiveSourceFormValues, type LiveSourceRecord } from "./source-modal";
import ChannelsDrawer from "./channels-drawer";

const KIND_LABELS: Record<string, string> = {
  m3u: "M3U",
  txt: "TXT",
  manual: "手动",
};

export default function ManageLivePageView() {
  const { message } = useAppMessage();
  const { config: publicConfig } = useSiteConfig();
  const { canWrite, isAdmin } = useManagePermission();
  const [loading, setLoading] = useState(true);
  const [sources, setSources] = useState<LiveSourceRecord[]>([]);
  const [globalProxyReady, setGlobalProxyReady] = useState(false);
  const [adminBasicConfig, setAdminBasicConfig] = useState<{
    siteUrl?: string;
    provideKey?: string;
    privateAccess?: boolean;
  } | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [syncingId, setSyncingId] = useState<number | null>(null);
  const [editing, setEditing] = useState<LiveSourceRecord | null>(null);
  const [drawerSource, setDrawerSource] = useState<LiveSourceRecord | null>(null);

  const loadSources = useCallback(async () => {
    setLoading(true);
    try {
      const resp = await ApiGet<LiveSourceRecord[]>("/manage/live/sources");
      if (resp.code === 0) {
        setSources(Array.isArray(resp.data) ? resp.data : []);
      } else {
        message.error(resp.msg || "加载直播源失败");
      }
    } catch {
      message.error("加载直播源失败");
    } finally {
      setLoading(false);
    }
  }, [message]);

  const loadProxyStatus = useCallback(async () => {
    if (!isAdmin) {
      setGlobalProxyReady(false);
      return;
    }
    try {
      const resp = await ApiGet<{ enabled?: boolean; proxyUrl?: string }>("/manage/proxy/config");
      if (resp.code === 0 && resp.data) {
        setGlobalProxyReady(Boolean(resp.data.enabled && String(resp.data.proxyUrl || "").trim()));
        return;
      }
      setGlobalProxyReady(false);
    } catch {
      setGlobalProxyReady(false);
    }
  }, [isAdmin]);

  const loadBasicConfig = useCallback(async () => {
    try {
      const resp = await ApiGet<{
        siteUrl?: string;
        provideKey?: string;
        privateAccess?: boolean;
      }>("/manage/config/basic");
      if (resp.code === 0 && resp.data) {
        setAdminBasicConfig(resp.data);
        return resp.data;
      }
    } catch {
      // 忽略异常，复制时兜底使用公开站点配置
    }
    return null;
  }, []);

  useEffect(() => {
    void loadSources();
    void loadProxyStatus();
    void loadBasicConfig();
  }, [loadBasicConfig, loadProxyStatus, loadSources]);

  const handleSave = async (values: LiveSourceFormValues) => {
    setSaving(true);
    try {
      const resp = await ApiPost<LiveSourceRecord>("/manage/live/sources", values);
      if (resp.code === 0) {
        message.success(resp.msg || "保存成功");
        setModalOpen(false);
        setEditing(null);
        await loadSources();
      } else {
        message.error(resp.msg || "保存失败");
      }
    } catch {
      message.error("保存失败");
    } finally {
      setSaving(false);
    }
  };

  const handleSync = async (id: number) => {
    setSyncingId(id);
    try {
      const resp = await ApiPost<LiveSourceRecord>(`/manage/live/sources/${id}/sync`);
      if (resp.code === 0) {
        message.success(resp.msg || "同步成功");
      } else {
        message.error(resp.msg || "同步失败");
      }
      await loadSources();
    } catch {
      message.error("同步失败");
    } finally {
      setSyncingId(null);
    }
  };

  const handleStateChange = async (id: number, enabled: boolean) => {
    try {
      const resp = await ApiPost(`/manage/live/sources/${id}/state`, { enabled });
      if (resp.code === 0) {
        message.success(enabled ? "已启用" : "已停用");
        setSources((prev) =>
          prev.map((item) => (item.id === id ? { ...item, enabled } : item)),
        );
      } else {
        message.error(resp.msg || "状态更新失败");
      }
    } catch {
      message.error("状态更新失败");
    }
  };

  const handleDelete = async (id: number) => {
    try {
      const resp = await ApiDelete(`/manage/live/sources/${id}`);
      if (resp.code === 0) {
        message.success("已删除");
        await loadSources();
      } else {
        message.error(resp.msg || "删除失败");
      }
    } catch {
      message.error("删除失败");
    }
  };

  const handleCopyProvideURL = async () => {
    if (typeof window === "undefined") return;
    const latestAdminCfg = adminBasicConfig ?? (await loadBasicConfig());
    const url = buildProvideSubscribeUrl("/api/provide/live", {
      siteUrl: latestAdminCfg?.siteUrl || publicConfig?.siteUrl,
      privateAccess: Boolean(
        latestAdminCfg ? latestAdminCfg.privateAccess : publicConfig?.privateAccess,
      ),
      provideKey: latestAdminCfg?.provideKey || publicConfig?.provideKey,
      withKey: true,
    });
    const copied = await copyTextToClipboard(url);
    if (copied) {
      message.success("已复制直播订阅地址");
    } else {
      message.error("复制失败");
    }
  };

  const columns: ColumnsType<LiveSourceRecord> = [
    {
      title: "名称",
      dataIndex: "name",
      width: 180,
      fixed: "left",
      ellipsis: true,
      render: (val: string, record: LiveSourceRecord) => (
        <Space size={6}>
          <Typography.Text
            strong={record.enabled}
            type={record.enabled ? undefined : "secondary"}
          >
            {val}
          </Typography.Text>
          {!record.enabled && <Tag color="default">已禁用</Tag>}
        </Space>
      ),
    },
    {
      title: "类型",
      dataIndex: "kind",
      width: 80,
      render: (val: string) => <Tag>{KIND_LABELS[val] || val}</Tag>,
    },
    {
      title: "来源",
      dataIndex: "uri",
      width: 260,
      ellipsis: true,
      render: (_: string, record: LiveSourceRecord) =>
        record.kind === "manual" ? <Tag color="default">本地文本</Tag> : record.uri,
    },
    {
      title: "频道数",
      dataIndex: "channelCount",
      width: 88,
      render: (val: number) => <Tag color={val > 0 ? "blue" : "default"}>{val}</Tag>,
    },
    {
      title: "同步状态",
      width: 160,
      ellipsis: true,
      render: (_: unknown, record: LiveSourceRecord) => {
        if (record.lastError) {
          return <Tag color="error">{record.lastError}</Tag>;
        }
        if (record.lastSyncAt > 0) {
          return dayjs.unix(record.lastSyncAt).format("YYYY-MM-DD HH:mm");
        }
        return "-";
      },
    },
    {
      title: "排序",
      dataIndex: "sort",
      width: 68,
    },
    {
      title: "状态",
      dataIndex: "enabled",
      width: 84,
      render: (val: boolean, record: LiveSourceRecord) => (
        <Switch
          size="small"
          checked={val}
          checkedChildren="启用"
          unCheckedChildren="禁用"
          disabled={!canWrite}
          onChange={(checked) => void handleStateChange(record.id, checked)}
        />
      ),
    },
    {
      title: "操作",
      key: "action",
      width: 290,
      fixed: "right",
      align: "center",
      render: (_: unknown, record: LiveSourceRecord) => (
        <Space size={4} wrap={false}>
          <Button
            type="link"
            size="small"
            style={{ paddingInline: 4 }}
            icon={<SyncOutlined spin={syncingId === record.id} />}
            disabled={!canWrite || record.kind === "manual"}
            onClick={() => void handleSync(record.id)}
          >
            同步
          </Button>
          <Button
            type="link"
            size="small"
            style={{ paddingInline: 4 }}
            icon={<UnorderedListOutlined />}
            onClick={() => setDrawerSource(record)}
          >
            频道
          </Button>
          <Button
            type="link"
            size="small"
            style={{ paddingInline: 4 }}
            icon={<EditOutlined />}
            disabled={!canWrite}
            onClick={() => {
              setEditing(record);
              setModalOpen(true);
            }}
          >
            编辑
          </Button>
          <Popconfirm
            title="确认删除该直播源？"
            onConfirm={() => void handleDelete(record.id)}
            okText="删除"
            cancelText="取消"
            disabled={!canWrite}
          >
            <Button
              type="link"
              size="small"
              danger
              style={{ paddingInline: 4 }}
              icon={<DeleteOutlined />}
              disabled={!canWrite}
            >
              删除
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  return (
    <ContentPageShell
      title="电视直播"
      headerActions={
        <Space wrap>
          <Button icon={<CopyOutlined />} onClick={() => void handleCopyProvideURL()}>
            复制订阅地址
          </Button>
          <Button icon={<ReloadOutlined />} onClick={() => void loadSources()}>
            刷新
          </Button>
          <Button
            type="primary"
            icon={<PlusOutlined />}
            disabled={!canWrite}
            onClick={() => {
              setEditing(null);
              setModalOpen(true);
            }}
          >
            新增直播源
          </Button>
        </Space>
      }
    >
      <ContentSectionCard
        icon={<UnorderedListOutlined />}
        title="直播源列表"
        count={sources.length}
      >
        <Table
          rowKey="id"
          size="middle"
          loading={loading}
          columns={columns}
          dataSource={sources}
          pagination={false}
          scroll={{ x: "max-content" }}
        />
      </ContentSectionCard>

      <SourceModal
        open={modalOpen}
        saving={saving}
        globalProxyReady={globalProxyReady}
        editing={editing}
        onCancel={() => {
          setModalOpen(false);
          setEditing(null);
        }}
        onSubmit={handleSave}
      />

      <ChannelsDrawer source={drawerSource} onClose={() => setDrawerSource(null)} />
    </ContentPageShell>
  );
}
