"use client";

import React from "react";
import { Button, Popconfirm, Space, Switch, Table, Tag, Tooltip } from "antd";
import type { ColumnsType } from "antd/es/table";
import styles from "./index.module.less";

export interface LiveStreamItem {
  id: number;
  groupName: string;
  name: string;
  logo: string;
  tvgId: string;
  tvgName: string;
  streamUrl: string;
  sort: number;
  enabled: boolean;
  customized: boolean;
}

export interface LiveChannelGroupItem {
  key: string;
  name: string;
  groupName: string;
  logo: string;
  sort: number;
  enabled: boolean;
  enabledCount: number;
  totalCount: number;
  customized: boolean;
  streams: LiveStreamItem[];
}

interface StreamSubTableProps {
  channelKey: string;
  streams: LiveStreamItem[];
  canOperate: boolean;
  onToggleStream: (channelKey: string, stream: LiveStreamItem, checked: boolean) => void;
  onEditStream: (stream: LiveStreamItem) => void;
  onResetStream: (stream: LiveStreamItem) => void;
}

export interface BuildChannelColumnsOptions {
  canOperate: boolean;
  expandedRowKeys: React.Key[];
  onToggleChannel: (record: LiveChannelGroupItem, checked: boolean) => void;
  onEditStream: (stream: LiveStreamItem) => void;
  onToggleExpand: (key: string) => void;
  onResetChannel: (record: LiveChannelGroupItem) => void;
}

export function buildChannelColumns({
  canOperate,
  expandedRowKeys,
  onToggleChannel,
  onEditStream,
  onToggleExpand,
  onResetChannel,
}: BuildChannelColumnsOptions): ColumnsType<LiveChannelGroupItem> {
  return [
    {
      title: "频道",
      dataIndex: "name",
      key: "name",
      width: 240,
      render: (name: string, r) => (
        <Space size={6} wrap>
          <span>{name}</span>
          {r.customized ? (
            <Tag color="gold" variant="filled" style={{ margin: 0 }}>
              已自定义
            </Tag>
          ) : null}
        </Space>
      ),
    },
    {
      title: "分组",
      dataIndex: "groupName",
      key: "groupName",
      width: 160,
      align: "center",
      ellipsis: true,
    },
    {
      title: "线路",
      key: "streams",
      width: 120,
      align: "center",
      render: (_, r) => (
        <Tag
          color={r.enabledCount > 0 ? "blue" : "default"}
          variant="filled"
          style={{ margin: 0, cursor: "pointer" }}
          onClick={() => onToggleExpand(r.key)}
        >
          {r.enabledCount}/{r.totalCount} 线
        </Tag>
      ),
    },
    {
      title: "排序",
      dataIndex: "sort",
      key: "sort",
      width: 90,
      align: "center",
    },
    {
      title: "状态",
      dataIndex: "enabled",
      key: "enabled",
      width: 90,
      align: "center",
      render: (checked: boolean, r) => (
        <Switch
          size="small"
          checked={checked}
          disabled={!canOperate}
          onChange={(next) => onToggleChannel(r, next)}
        />
      ),
    },
    {
      title: "操作",
      key: "action",
      align: "center",
      fixed: "right",
      width: 136,
      render: (_, r) => {
        const expanded = expandedRowKeys.includes(r.key);
        return (
          <Space size={4}>
            {r.streams.length === 1 ? (
              <Button
                type="link"
                size="small"
                disabled={!canOperate}
                onClick={() => onEditStream(r.streams[0])}
              >
                编辑
              </Button>
            ) : (
              <Button type="link" size="small" onClick={() => onToggleExpand(r.key)}>
                {expanded ? "收起" : "线路"}
              </Button>
            )}
            {r.customized ? (
              <Popconfirm
                title="还原？"
                okText="确定"
                cancelText="取消"
                onConfirm={() => onResetChannel(r)}
              >
                <Button type="link" size="small" disabled={!canOperate}>
                  还原
                </Button>
              </Popconfirm>
            ) : null}
          </Space>
        );
      },
    },
  ];
}

export default function StreamSubTable({
  channelKey,
  streams,
  canOperate,
  onToggleStream,
  onEditStream,
  onResetStream,
}: StreamSubTableProps) {
  const columns: ColumnsType<LiveStreamItem> = [
    {
      title: "线路",
      key: "index",
      width: 140,
      render: (_, st, idx) => (
        <Space size={6}>
          <span>线路 {idx + 1}</span>
          {st.customized ? (
            <Tag color="gold" variant="filled" style={{ margin: 0 }}>
              已自定义
            </Tag>
          ) : null}
        </Space>
      ),
    },
    {
      title: "线路地址",
      dataIndex: "streamUrl",
      key: "streamUrl",
      render: (u: string) => (
        <Tooltip title={u}>
          <span className={styles.urlText}>{u}</span>
        </Tooltip>
      ),
    },
    {
      title: "排序",
      dataIndex: "sort",
      key: "sort",
      width: 80,
      align: "center",
    },
    {
      title: "状态",
      dataIndex: "enabled",
      key: "enabled",
      width: 90,
      align: "center",
      render: (checked: boolean, st) => (
        <Switch
          size="small"
          checked={checked}
          disabled={!canOperate}
          onChange={(next) => onToggleStream(channelKey, st, next)}
        />
      ),
    },
    {
      title: "操作",
      key: "action",
      width: 130,
      align: "center",
      render: (_, st) => (
        <Space size={4}>
          <Button
            type="link"
            size="small"
            disabled={!canOperate}
            onClick={() => onEditStream(st)}
          >
            编辑
          </Button>
          {st.customized ? (
            <Popconfirm
              title="还原？"
              okText="确定"
              cancelText="取消"
              onConfirm={() => onResetStream(st)}
            >
              <Button type="link" size="small" disabled={!canOperate}>
                还原
              </Button>
            </Popconfirm>
          ) : null}
        </Space>
      ),
    },
  ];

  return (
    <div className={styles.streamSubTable}>
      <Table<LiveStreamItem>
        rowKey="id"
        size="small"
        columns={columns}
        dataSource={streams}
        pagination={false}
      />
    </div>
  );
}
