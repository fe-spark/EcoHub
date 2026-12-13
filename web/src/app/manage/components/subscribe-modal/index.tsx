"use client";

import React, { useEffect, useMemo, useState } from "react";
import { Button, Input, Modal, QRCode, Space, Tag, Tooltip, Typography } from "antd";
import { CopyOutlined, LinkOutlined, QrcodeOutlined } from "@ant-design/icons";
import { ApiGet } from "@/lib/client-api";
import { buildProvideSubscribeUrl, copyTextToClipboard, resolveProvideOrigin } from "@/lib/provide-url";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { useAppMessage } from "@/lib/useAppMessage";
import {resolveSubscriptionMode,type SubscriptionModeConfig} from "@/lib/subscription-mode";
import styles from "./index.module.less";

interface SubscribeItem {
  key: string;
  title: string;
  tag: string;
  path: string;
  withKey?: boolean;
}

export interface SubscribeModalProps {
  open: boolean;
  onClose: () => void;
}

export default function SubscribeModal({ open, onClose }: SubscribeModalProps) {
  const { config: publicConfig } = useSiteConfig();
  const { message } = useAppMessage();
  const [adminConfig, setAdminConfig] = useState<SubscriptionModeConfig & {
    siteUrl?: string;
    provideKey?: string;
    privateAccess?: boolean;
  } | null>(null);
  const [failed,setFailed]=useState(false);
  const [activeQrKey, setActiveQrKey] = useState<string | null>("client");

  // 后台工作台弹窗拉取具备管理员鉴权的 /manage/config/basic，以获取完整 provideKey
  useEffect(() => {
    if (!open) {setFailed(false);setAdminConfig(null);return;}
    let active = true;
    ApiGet("/manage/config/basic")
      .then((resp) => {
        if (active && resp.code === 0 && resp.data) {
          setAdminConfig(resp.data);
        } else if(active) setFailed(true);
      })
      .catch(() => {if(active)setFailed(true);});
    return () => {
      active = false;
    };
  }, [open]);

  const activeSiteUrl = adminConfig?.siteUrl || publicConfig?.siteUrl;
  const currentKey = (adminConfig?.provideKey || publicConfig?.provideKey)?.trim();
  const isPrivate = Boolean(
    adminConfig ? adminConfig.privateAccess : publicConfig?.privateAccess,
  );

  // 基础 Origin：优先使用配置的 siteUrl，兜底使用当前浏览器 location.origin
  const origin = useMemo(
    () => resolveProvideOrigin(activeSiteUrl),
    [activeSiteUrl],
  );

  const getUrl = (item: SubscribeItem) =>
    buildProvideSubscribeUrl(item.path, {
      siteUrl: activeSiteUrl,
      privateAccess: isPrivate,
      provideKey: currentKey,
      withKey: item.withKey,
    });

  const handleCopy = async (text: string, label: string, inputEl?: HTMLInputElement | null) => {
    if (!text) return;
    const copied = await copyTextToClipboard(text, inputEl);
    if (copied) {
      message.success(`${label}已复制`);
    } else {
      message.error("复制失败，请手动选中文本复制");
    }
  };

  const items: SubscribeItem[] = [
    {
      key: "tvbox",
      title: "TVBox / 影视仓配置",
      tag: "推荐",
      path: "/api/provide/tvbox",
      withKey: true,
    },
    {
      key: "live",
      title: "直播源订阅",
      tag: "IPTV",
      path: "/api/provide/live",
      withKey: true,
    },
    {
      key: "vod",
      title: "MacCMS V10 接口",
      tag: "API",
      path: "/api/provide/vod",
      withKey: true,
    },
    {
      key: "client",
      title: "EcoHub 客户端软件源",
      tag: "App",
      path: "/api/provide/app",
      withKey: true,
    },
  ];

  const activeQrItem = useMemo(
    () => items.find((item) => item.key === activeQrKey) ?? null,
    // items 静态定义，仅随 activeQrKey 变化
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [activeQrKey],
  );
  const mode=resolveSubscriptionMode(adminConfig ?? publicConfig);
  if(!adminConfig || mode!=="legacy") {
    const account=mode==="account";
    return <Modal open={open} title="订阅地址" onCancel={onClose} footer={null}>
      {!adminConfig ? <Typography.Text>{failed?"读取订阅设置失败，请关闭后重试":"正在确认订阅设置…"}</Typography.Text> :
        <Space orientation="vertical">
          <Typography.Text>{account?"本站使用账号专属链接，请在用户账号中选择订阅人。":"站点已关闭第三方订阅。"}</Typography.Text>
          <Button type="primary" href={account?"/manage/system/users":"/manage/system/website"}>{account?"前往用户账号":"前往网站配置"}</Button>
        </Space>}
    </Modal>;
  }
  const activeQrUrl = activeQrItem ? getUrl(activeQrItem) : "";

  return (
    <Modal
      open={open}
      onCancel={onClose}
      width={560}
      footer={null}
      title={
        <Space size={8}>
          <LinkOutlined style={{ color: "var(--ant-color-primary)" }} />
          <Typography.Text strong style={{ fontSize: 15 }}>
            订阅地址
          </Typography.Text>
        </Space>
      }
    >
      <div className={styles.modalContent}>
        {items.map((item) => {
          const fullUrl = getUrl(item);
          const isQrActive = activeQrKey === item.key;

          return (
            <div key={item.key} className={styles.itemRow}>
              <div className={styles.itemLabel}>
                <span>{item.title}</span>
                <Tag variant="filled" style={{ margin: 0 }}>
                  {item.tag}
                </Tag>
              </div>

              <Space.Compact style={{ width: "100%" }}>
                <Tooltip title="点击输入框快速复制">
                  <Input
                    readOnly
                    value={fullUrl}
                    className={styles.urlInput}
                    style={{ cursor: "pointer" }}
                    onClick={(e) => {
                      e.currentTarget.select();
                      void handleCopy(fullUrl, item.title, e.currentTarget);
                    }}
                  />
                </Tooltip>
                <Button
                  type={isQrActive ? "primary" : "default"}
                  icon={<QrcodeOutlined />}
                  onClick={() =>
                    setActiveQrKey((prev) => (prev === item.key ? null : item.key))
                  }
                >
                  二维码
                </Button>
                <Button
                  type="primary"
                  icon={<CopyOutlined />}
                  onClick={(e) => {
                    const prevInput = e.currentTarget.parentElement?.querySelector("input");
                    void handleCopy(fullUrl, item.title, prevInput);
                  }}
                >
                  复制
                </Button>
              </Space.Compact>
            </div>
          );
        })}

        {activeQrItem && activeQrUrl && (
          <div className={styles.qrPanel}>
            <div className={styles.qrHeader}>
              <span>{activeQrItem.title}</span>
              <Tag variant="filled" style={{ margin: 0 }}>
                {activeQrItem.tag}
              </Tag>
            </div>
            <div className={styles.qrBox}>
              <QRCode
                value={activeQrUrl}
                size={156}
                bordered={false}
                bgColor="#ffffff"
                color="#000000"
              />
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}
