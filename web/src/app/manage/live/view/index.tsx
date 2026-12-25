"use client";

import React, { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { SettingOutlined, SyncOutlined } from "@ant-design/icons";
import { Alert, Button, Empty, Space, Spin, Tag, Typography } from "antd";
import dayjs from "dayjs";
import { ContentPageShell } from "@/app/manage/components/content-shell";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { useManagePermission } from "@/lib/manage-permission";
import ChannelsTab from "./channels-tab";
import styles from "./index.module.less";

interface IPTVApiMeta {
  enabled: boolean;
  baseUrl: string;
  channelCount: number;
  epgCount: number;
  lastSyncAt: number;
  lastError: string;
}

export default function LiveManagePageView() {
  const { message } = useAppMessage();
  const { canWrite, isAdmin } = useManagePermission();
  const canOperate = canWrite && isAdmin;

  const [meta, setMeta] = useState<IPTVApiMeta | null>(null);
  const [metaLoading, setMetaLoading] = useState(true);
  const [metaError, setMetaError] = useState<string | null>(null);
  const [epgProgramCount, setEpgProgramCount] = useState<number | null>(null);
  const [syncing, setSyncing] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);

  const loadMeta = useCallback(async () => {
    setMetaLoading(true);
    setMetaError(null);
    try {
      const resp = await ApiGet<IPTVApiMeta>("/manage/live/iptv-api");
      if (resp.code === 0 && resp.data) {
        setMeta(resp.data);
      } else {
        setMetaError(resp.msg || "加载失败");
      }
    } catch {
      setMetaError("加载失败");
    } finally {
      setMetaLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadMeta();
  }, [loadMeta]);

  const handleSyncNow = async () => {
    setSyncing(true);
    try {
      const resp = await ApiPost<IPTVApiMeta>("/manage/live/iptv-api/sync");
      if (resp.code === 0) {
        if (resp.data) setMeta(resp.data);
        setRefreshKey((k) => k + 1);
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

  const handleEpgStats = useCallback((s: { programCount: number }) => {
    setEpgProgramCount(s.programCount);
  }, []);

  const epgCount = epgProgramCount ?? meta?.epgCount ?? 0;
  const hasData = Boolean(meta?.enabled && meta.channelCount > 0);

  return (
    <ContentPageShell
      title="电视直播"
      description={
        hasData && meta ? (
          <Space size={8} wrap>
            <Typography.Text type="secondary">
              线路 {meta.channelCount} · EPG {epgCount} · 最近同步{" "}
              {meta.lastSyncAt ? dayjs.unix(meta.lastSyncAt).format("MM-DD HH:mm") : "-"}
            </Typography.Text>
            {meta.lastError ? (
              <Tag color="error" style={{ margin: 0 }}>
                {meta.lastError}
              </Tag>
            ) : null}
          </Space>
        ) : undefined
      }
    >
      {metaLoading ? (
        <div className={styles.emptyCard}>
          <Spin />
        </div>
      ) : metaError ? (
        <div className={styles.emptyCard}>
          <Alert
            type="error"
            showIcon
            title={metaError}
            action={
              <Button size="small" onClick={() => void loadMeta()}>
                重试
              </Button>
            }
          />
        </div>
      ) : !hasData ? (
        <div className={styles.emptyCard}>
          <Empty
            description={meta?.enabled ? "暂无直播数据" : "未启用 IPTV-API"}
            image={Empty.PRESENTED_IMAGE_SIMPLE}
          />
          {meta?.enabled && meta.lastError ? (
            <Alert type="error" showIcon title={meta.lastError} />
          ) : null}
          <Space size={8}>
            <Link href="/manage/system/iptv-api">
              <Button type={meta?.enabled && meta?.baseUrl ? "default" : "primary"} icon={<SettingOutlined />}>
                前往配置 IPTV-API
              </Button>
            </Link>
            {meta?.enabled && meta?.baseUrl ? (
              <Button
                type="primary"
                icon={<SyncOutlined spin={syncing} />}
                loading={syncing}
                disabled={!canOperate}
                onClick={() => void handleSyncNow()}
              >
                立即同步
              </Button>
            ) : null}
          </Space>
        </div>
      ) : (
        <ChannelsTab
          canOperate={canOperate}
          canSync={Boolean(canOperate && meta?.enabled && meta?.baseUrl)}
          syncing={syncing}
          onSync={() => void handleSyncNow()}
          refreshKey={refreshKey}
          onEpgStats={handleEpgStats}
        />
      )}
    </ContentPageShell>
  );
}
