"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ReloadOutlined, SyncOutlined, UnorderedListOutlined } from "@ant-design/icons";
import { Button, Input, Pagination, Popconfirm, Select, Space, Table } from "antd";
import {
  ContentFilterBar,
  ContentSectionCard,
} from "@/app/manage/components/content-shell";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import StreamEditModal from "./stream-edit-modal";
import StreamSubTable, {
  buildChannelColumns,
  type LiveChannelGroupItem,
  type LiveStreamItem,
} from "./stream-sub-table";

interface LiveGroupItem {
  name: string;
  count: number;
}

interface LiveEpgStats {
  channelCount: number;
  programCount: number;
  sourceCount: number;
  updatedAt: number;
  lastError: string;
}

interface ManageChannelsResp {
  groups: LiveGroupItem[];
  items: LiveChannelGroupItem[];
  total: number;
  page: number;
  pageSize: number;
  epgStats: LiveEpgStats;
}

interface ChannelsTabProps {
  canOperate: boolean;
  canSync: boolean;
  syncing: boolean;
  onSync: () => void;
  refreshKey: number;
  onEpgStats?: (stats: LiveEpgStats) => void;
}

const ENABLED_OPTIONS = [
  { label: "全部状态", value: "all" },
  { label: "已启用", value: "true" },
  { label: "已停用", value: "false" },
];

export default function ChannelsTab({
  canOperate,
  canSync,
  syncing,
  onSync,
  refreshKey,
  onEpgStats,
}: ChannelsTabProps) {
  const { message } = useAppMessage();
  const [loading, setLoading] = useState(false);
  const [batching, setBatching] = useState(false);
  const [data, setData] = useState<ManageChannelsResp | null>(null);
  const [group, setGroup] = useState<string>("");
  const [enabledFilter, setEnabledFilter] = useState<string>("all");
  const [keywordInput, setKeywordInput] = useState<string>("");
  const [keyword, setKeyword] = useState<string>("");
  const [page, setPage] = useState<number>(1);
  const [pageSize, setPageSize] = useState<number>(10);
  const [selectedRowKeys, setSelectedRowKeys] = useState<React.Key[]>([]);
  const [expandedRowKeys, setExpandedRowKeys] = useState<React.Key[]>([]);
  const [editing, setEditing] = useState<LiveStreamItem | null>(null);
  const onEpgStatsRef = useRef(onEpgStats);
  const fetchSeqRef = useRef(0);

  useEffect(() => {
    onEpgStatsRef.current = onEpgStats;
  }, [onEpgStats]);

  useEffect(() => {
    const trimmed = keywordInput.trim();
    if (trimmed === keyword) return;
    const timer = window.setTimeout(() => {
      setKeyword(trimmed);
      setPage(1);
      setSelectedRowKeys([]);
    }, 300);
    return () => window.clearTimeout(timer);
  }, [keywordInput, keyword]);

  const fetchChannels = useCallback(async () => {
    const seq = ++fetchSeqRef.current;
    setLoading(true);
    try {
      const qs = new URLSearchParams();
      if (group) qs.set("group", group);
      if (keyword) qs.set("keyword", keyword);
      if (enabledFilter !== "all") qs.set("enabled", enabledFilter);
      qs.set("page", String(page));
      qs.set("pageSize", String(pageSize));
      const resp = await ApiGet<ManageChannelsResp>(`/manage/live/channels?${qs.toString()}`);
      if (seq !== fetchSeqRef.current) return;
      if (resp.code === 0 && resp.data) {
        setData(resp.data);
        onEpgStatsRef.current?.(resp.data.epgStats);
      } else {
        message.error(resp.msg || "获取失败");
      }
    } catch {
      if (seq === fetchSeqRef.current) {
        message.error("获取失败");
      }
    } finally {
      if (seq === fetchSeqRef.current) {
        setLoading(false);
      }
    }
  }, [group, keyword, enabledFilter, page, pageSize, message]);

  useEffect(() => {
    void fetchChannels();
  }, [fetchChannels, refreshKey]);

  // 切换整台频道（联动旗下全部线路）
  const handleToggleChannel = useCallback(
    async (record: LiveChannelGroupItem, checked: boolean) => {
      const ids = record.streams.map((s) => s.id);
      if (ids.length === 0) return;
      try {
        const resp = await ApiPost<{ affected: number }>("/manage/live/channels/batch-enabled", {
          ids,
          enabled: checked,
        });
        if (resp.code === 0) {
          if ((resp.data?.affected ?? 0) === 0) {
            message.info("状态已变化，已刷新列表");
            await fetchChannels();
            return;
          }
          message.success(checked ? "已启用" : "已停用");
          if (enabledFilter !== "all") {
            await fetchChannels();
            return;
          }
          setData((prev) =>
            prev
              ? {
                  ...prev,
                  items: prev.items.map((it) =>
                    it.key === record.key
                      ? {
                          ...it,
                          enabled: checked,
                          enabledCount: checked ? it.totalCount : 0,
                          streams: it.streams.map((st) => ({
                            ...st,
                            enabled: checked,
                          })),
                        }
                      : it,
                  ),
                }
              : prev,
          );
        } else {
          message.error(resp.msg || "更新失败");
        }
      } catch {
        message.error("更新失败");
      }
    },
    [enabledFilter, fetchChannels, message],
  );

  // 切换展开行中的单条线路（仅变更启停状态，不标记已维护）
  const handleToggleStream = useCallback(
    async (channelKey: string, stream: LiveStreamItem, checked: boolean) => {
      try {
        const resp = await ApiPost<{ affected: number }>("/manage/live/channels/batch-enabled", {
          ids: [stream.id],
          enabled: checked,
        });
        if (resp.code === 0) {
          if ((resp.data?.affected ?? 0) === 0) {
            message.info("状态已变化，已刷新列表");
            await fetchChannels();
            return;
          }
          message.success(checked ? "已启用" : "已停用");
          if (enabledFilter !== "all") {
            await fetchChannels();
            return;
          }
          setData((prev) =>
            prev
              ? {
                  ...prev,
                  items: prev.items.map((it) => {
                    if (it.key !== channelKey) return it;
                    const nextStreams = it.streams.map((st) =>
                      st.id === stream.id ? { ...st, enabled: checked } : st,
                    );
                    const enabledCount = nextStreams.filter((st) => st.enabled).length;
                    return {
                      ...it,
                      streams: nextStreams,
                      enabledCount,
                      enabled: enabledCount > 0,
                    };
                  }),
                }
              : prev,
          );
        } else {
          message.error(resp.msg || "更新失败");
        }
      } catch {
        message.error("更新失败");
      }
    },
    [enabledFilter, fetchChannels, message],
  );

  const handleBatchEnabled = async (
    payload: { mergeKeys?: string[]; group?: string },
    enabled: boolean,
  ) => {
    setBatching(true);
    try {
      const resp = await ApiPost<{ affected: number }>("/manage/live/channels/batch-enabled", {
        ...payload,
        enabled,
      });
      if (resp.code === 0) {
        message.success(resp.msg || (enabled ? "已批量启用" : "已批量停用"));
        setSelectedRowKeys([]);
        await fetchChannels();
      } else {
        message.error(resp.msg || "操作失败");
      }
    } catch {
      message.error("操作失败");
    } finally {
      setBatching(false);
    }
  };

  const handleResetCustomized = useCallback(
    async (payload: { ids?: number[]; mergeKeys?: string[] }) => {
      setBatching(true);
      try {
        const resp = await ApiPost<{ affected: number; syncWarning?: string }>(
          "/manage/live/channels/reset-customized",
          payload,
        );
        if (resp.code === 0) {
          if (resp.data?.syncWarning) {
            message.warning(resp.msg || `还原失败: ${resp.data.syncWarning}`);
          } else {
            message.success(resp.msg || "已还原");
          }
          setSelectedRowKeys([]);
          await fetchChannels();
        } else {
          message.error(resp.msg || "还原失败");
        }
      } catch {
        message.error("还原失败");
      } finally {
        setBatching(false);
      }
    },
    [fetchChannels, message],
  );

  const openEdit = useCallback((record: LiveStreamItem) => {
    setEditing(record);
  }, []);

  const toggleExpand = useCallback((key: string) => {
    setExpandedRowKeys((prev) =>
      prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key],
    );
  }, []);

  const groupOptions = useMemo(
    () => [
      { label: "全部分组", value: "" },
      ...(data?.groups ?? []).map((g) => ({
        label: `${g.name} (${g.count})`,
        value: g.name,
      })),
    ],
    [data?.groups],
  );

  const columns = useMemo(
    () =>
      buildChannelColumns({
        canOperate,
        expandedRowKeys,
        onToggleChannel: (r, next) => void handleToggleChannel(r, next),
        onEditStream: openEdit,
        onToggleExpand: toggleExpand,
        onResetChannel: (r) => void handleResetCustomized({ ids: r.streams.map((s) => s.id) }),
      }),
    [canOperate, expandedRowKeys, handleResetCustomized, handleToggleChannel, openEdit, toggleExpand],
  );

  const renderExpandedStreams = useCallback(
    (record: LiveChannelGroupItem) => (
      <StreamSubTable
        channelKey={record.key}
        streams={record.streams}
        canOperate={canOperate}
        onToggleStream={(key, st, next) => void handleToggleStream(key, st, next)}
        onEditStream={openEdit}
        onResetStream={(st) => void handleResetCustomized({ ids: [st.id] })}
      />
    ),
    [canOperate, handleResetCustomized, handleToggleStream, openEdit],
  );

  const selectedKeys = selectedRowKeys.map((k) => String(k));
  const hasSelectedCustomized = useMemo(
    () => (data?.items ?? []).some((it) => selectedKeys.includes(it.key) && it.customized),
    [data?.items, selectedKeys],
  );
  const total = data?.total ?? 0;

  return (
    <>
      <ContentFilterBar
        lead={
          <>
            <Select
              style={{ width: 180 }}
              value={group}
              options={groupOptions}
              onChange={(v) => {
                setGroup(v);
                setPage(1);
                setSelectedRowKeys([]);
              }}
            />
            <Select
              style={{ width: 120 }}
              value={enabledFilter}
              options={ENABLED_OPTIONS}
              onChange={(v) => {
                setEnabledFilter(v);
                setPage(1);
                setSelectedRowKeys([]);
              }}
            />
            <Input.Search
              allowClear
              placeholder="搜索频道 / 分组 / 地址"
              style={{ width: 220 }}
              value={keywordInput}
              onChange={(e) => {
                setKeywordInput(e.target.value);
              }}
              onSearch={(val) => {
                const trimmed = val.trim();
                setKeywordInput(val);
                setKeyword(trimmed);
                setPage(1);
                setSelectedRowKeys([]);
              }}
            />
          </>
        }
        actions={
          <Space size={8}>
            {selectedKeys.length > 0 ? (
              <>
                <Button
                  loading={batching}
                  disabled={!canOperate}
                  onClick={() => void handleBatchEnabled({ mergeKeys: selectedKeys }, true)}
                >
                  启用所选 ({selectedKeys.length})
                </Button>
                <Button
                  loading={batching}
                  disabled={!canOperate}
                  onClick={() => void handleBatchEnabled({ mergeKeys: selectedKeys }, false)}
                >
                  停用所选 ({selectedKeys.length})
                </Button>
                {hasSelectedCustomized ? (
                  <Popconfirm
                    title="还原所选？"
                    okText="确定"
                    cancelText="取消"
                    onConfirm={() => void handleResetCustomized({ mergeKeys: selectedKeys })}
                  >
                    <Button loading={batching} disabled={!canOperate}>
                      还原
                    </Button>
                  </Popconfirm>
                ) : null}
              </>
            ) : group ? (
              <>
                <Button
                  loading={batching}
                  disabled={!canOperate}
                  onClick={() => void handleBatchEnabled({ group }, true)}
                >
                  启用本组
                </Button>
                <Button
                  loading={batching}
                  disabled={!canOperate}
                  onClick={() => void handleBatchEnabled({ group }, false)}
                >
                  停用本组
                </Button>
              </>
            ) : null}
            <Button icon={<ReloadOutlined spin={loading} />} onClick={() => void fetchChannels()}>
              刷新
            </Button>
            <Button
              type="primary"
              icon={<SyncOutlined spin={syncing} />}
              loading={syncing}
              disabled={!canSync}
              onClick={onSync}
            >
              立即同步
            </Button>
          </Space>
        }
      />

      <ContentSectionCard
        icon={<UnorderedListOutlined />}
        title="直播频道"
        count={total}
        footer={
          total > 0 ? (
            <Pagination
              current={page}
              pageSize={pageSize}
              total={total}
              showSizeChanger
              pageSizeOptions={[10, 20, 50, 100]}
              showTotal={(t) => `共 ${t} 个频道`}
              onChange={(p, ps) => {
                setPage(p);
                setPageSize(ps);
                setSelectedRowKeys([]);
              }}
            />
          ) : null
        }
      >
        <Table<LiveChannelGroupItem>
          rowKey="key"
          loading={loading}
          columns={columns}
          dataSource={data?.items ?? []}
          scroll={{ x: 760 }}
          pagination={false}
          expandable={{
            expandedRowKeys,
            onExpandedRowsChange: (keys) => setExpandedRowKeys([...keys]),
            expandedRowRender: renderExpandedStreams,
          }}
          rowSelection={
            canOperate
              ? {
                  selectedRowKeys,
                  onChange: setSelectedRowKeys,
                }
              : undefined
          }
        />
      </ContentSectionCard>

      <StreamEditModal
        stream={editing}
        onClose={() => setEditing(null)}
        onSaved={fetchChannels}
      />
    </>
  );
}
