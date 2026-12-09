"use client";

import React, { useCallback, useEffect, useState } from "react";
import { Drawer, Input, Table, Tag } from "antd";
import type { ColumnsType } from "antd/es/table";
import { ApiGet } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import type { LiveSourceRecord } from "./source-modal";
import styles from "./index.module.less";

interface LiveChannelRecord {
  id: number;
  groupName: string;
  name: string;
  streamUrl: string;
  enabled: boolean;
}

interface ChannelsDrawerProps {
  source: LiveSourceRecord | null;
  onClose: () => void;
}

export default function ChannelsDrawer({ source, onClose }: ChannelsDrawerProps) {
  const { message } = useAppMessage();
  const [loading, setLoading] = useState(false);
  const [keyword, setKeyword] = useState("");
  const [list, setList] = useState<LiveChannelRecord[]>([]);

  const loadChannels = useCallback(
    async (sourceId: number, kw: string) => {
      setLoading(true);
      try {
        const resp = await ApiGet<LiveChannelRecord[]>("/manage/live/channels", {
          sourceId,
          keyword: kw || undefined,
        });
        if (resp.code === 0) {
          setList(Array.isArray(resp.data) ? resp.data : []);
        } else {
          message.error(resp.msg || "加载频道失败");
        }
      } catch {
        message.error("加载频道失败");
      } finally {
        setLoading(false);
      }
    },
    [message],
  );

  useEffect(() => {
    if (!source) {
      setKeyword("");
      setList([]);
      return;
    }
    void loadChannels(source.id, "");
  }, [loadChannels, source]);

  const columns: ColumnsType<LiveChannelRecord> = [
    {
      title: "分组",
      dataIndex: "groupName",
      width: 130,
      render: (val: string) => <Tag>{val}</Tag>,
    },
    {
      title: "频道",
      dataIndex: "name",
      width: 160,
      ellipsis: true,
    },
    {
      title: "播放地址",
      dataIndex: "streamUrl",
      width: 340,
      ellipsis: true,
    },
  ];

  return (
    <Drawer
      open={Boolean(source)}
      title={source ? `${source.name} · 频道列表` : "频道列表"}
      onClose={onClose}
      size={720}
    >
      <div className={styles.drawerToolbar}>
        <Input.Search
          allowClear
          placeholder="搜索分组或频道"
          value={keyword}
          onChange={(e) => setKeyword(e.target.value)}
          onSearch={(val) => {
            if (source) {
              void loadChannels(source.id, val);
            }
          }}
        />
      </div>
      <Table
        rowKey="id"
        size="middle"
        loading={loading}
        columns={columns}
        dataSource={list}
        pagination={{ pageSize: 20 }}
        scroll={{ x: "max-content" }}
      />
    </Drawer>
  );
}
