"use client";

import React, { useEffect, useState } from "react";
import { Button, Empty, Flex, Input, Modal, QRCode, Segmented, Space, Spin, Tag, Tooltip, Typography, theme } from "antd";
import { CopyOutlined, LinkOutlined } from "@ant-design/icons";
import { ApiGet } from "@/lib/client-api";
import { buildProvideSubscribeUrl, copyTextToClipboard } from "@/lib/provide-url";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { useAppMessage } from "@/lib/useAppMessage";
import { useExpired, type Subscription } from "@/components/common/SubscriptionLink";

interface SubscribeItem {
  key: string;
  label: string;
  title: string;
  path: string;
  withKey?: boolean;
}

const ALL_ITEMS: SubscribeItem[] = [
  { key: "tvbox", label: "TVBox", title: "TVBox / 影视仓配置", path: "/api/provide/tvbox", withKey: true },
  { key: "live", label: "直播", title: "直播源订阅", path: "/api/provide/live", withKey: true },
  { key: "vod", label: "MacCMS", title: "MacCMS V10 接口", path: "/api/provide/vod", withKey: true },
  { key: "client", label: "App 源", title: "EcoHub 客户端软件源", path: "/api/provide/app", withKey: true },
];

export interface SubscribeModalProps {
  open: boolean;
  onClose: () => void;
}

export default function SubscribeModal({ open, onClose }: SubscribeModalProps) {
  const { config: publicConfig } = useSiteConfig();
  const { message } = useAppMessage();
  const { token } = theme.useToken();
  const [adminConfig, setAdminConfig] = useState<
    { siteUrl?: string; provideKey?: string; privateAccess?: boolean; subscriptionsDisabled?: boolean } | null
  >(null);
  const [failed, setFailed] = useState(false);
  const [isAdmin, setIsAdmin] = useState(false);
  const [ownSub, setOwnSub] = useState<Subscription | null | undefined>(undefined);
  const [activeKey, setActiveKey] = useState<string>("tvbox");

  useEffect(() => {
    if (!open) {
      setFailed(false);
      setIsAdmin(false);
      setAdminConfig(null);
      setOwnSub(undefined);
      return;
    }
    let active = true;
    ApiGet("/manage/config/basic")
      .then(async (resp) => {
        if (!active) return;
        if (resp.code === 0 && resp.data) {
          setAdminConfig(resp.data);
          try {
            const me = await ApiGet<{ id: number; isAdmin?: boolean }>("/manage/user/info");
            if (!active) return;
            const admin = me.code === 0 && Boolean(me.data?.isAdmin);
            setIsAdmin(admin);
            if (!admin && resp.data.privateAccess && !resp.data.subscriptionsDisabled) {
              const sub = await ApiGet<Subscription | null>("/account/subscription");
              if (active) setOwnSub(sub.code === 0 ? sub.data : null);
            } else {
              setOwnSub(null);
            }
          } catch {
            if (active) setOwnSub(null);
          }
        } else {
          setFailed(true);
        }
      })
      .catch(() => {
        if (active) setFailed(true);
      });
    return () => {
      active = false;
    };
  }, [open]);

  const disabled = Boolean((adminConfig ?? publicConfig)?.subscriptionsDisabled);
  const isPrivate = Boolean(adminConfig ? adminConfig.privateAccess : publicConfig?.privateAccess);
  const usePersonalLink = !isAdmin && isPrivate && !disabled;
  const ownSubExpired = useExpired(ownSub?.expiresAt);
  const ownSubKey = usePersonalLink && ownSub?.key && !ownSubExpired ? ownSub.key : "";
  const effectiveKey = usePersonalLink ? ownSubKey : (adminConfig?.provideKey || publicConfig?.provideKey)?.trim();
  const activeSiteUrl = adminConfig?.siteUrl || publicConfig?.siteUrl;

  const visibleItems = usePersonalLink ? ALL_ITEMS.filter((item) => item.key !== "client") : ALL_ITEMS;
  const activeItem = visibleItems.find((item) => item.key === activeKey) ?? visibleItems[0];
  const activeUrl = buildProvideSubscribeUrl(activeItem.path, {
    siteUrl: activeSiteUrl,
    privateAccess: isPrivate,
    provideKey: effectiveKey,
    withKey: activeItem.withKey,
  });

  const handleCopy = async (text: string, label: string, inputEl?: HTMLInputElement | null) => {
    if (!text) return;
    if (await copyTextToClipboard(text, inputEl)) message.success(`${label}已复制`);
    else message.error("复制失败，请手动选中文本复制");
  };

  const titleNode = (
    <Space size={8}>
      <LinkOutlined style={{ color: token.colorPrimary }} />
      <span>订阅地址</span>
      {adminConfig && usePersonalLink && <Tag color="success">个人专属</Tag>}
    </Space>
  );

  const waiting = !adminConfig || (usePersonalLink && ownSub === undefined);
  if (!adminConfig || disabled || (usePersonalLink && !ownSubKey)) {
    return (
      <Modal
        open={open}
        title={titleNode}
        width={440}
        onCancel={onClose}
        footer={
          waiting || failed || !isAdmin ? null : (
            <Button type="primary" href="/manage/system/website">
              前往网站配置
            </Button>
          )
        }
      >
        {failed ? (
          <Typography.Text type="danger">读取订阅设置失败</Typography.Text>
        ) : waiting ? (
          <Flex justify="center" style={{ padding: "28px 0" }}>
            <Spin />
          </Flex>
        ) : (
          <Empty
            image={<LinkOutlined style={{ fontSize: 32, opacity: 0.45 }} />}
            styles={{ image: { height: 40, marginBottom: 4 } }}
            description={
              <Typography.Text type="secondary">
                {usePersonalLink
                  ? ownSub?.requiresReissue
                    ? "无法读取原链接"
                    : ownSubExpired
                      ? "当前账号订阅已过期"
                      : "当前账号暂无订阅链接"
                  : "第三方订阅已关闭"}
              </Typography.Text>
            }
            style={{ margin: "12px 0 4px" }}
          />
        )}
      </Modal>
    );
  }

  return (
    <Modal
      open={open}
      onCancel={onClose}
      width={460}
      title={titleNode}
      footer={
        usePersonalLink ? (
          <Flex justify="space-between" align="center" style={{ width: "100%" }}>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {ownSub?.expiresAt
                ? `到期于 ${new Date(ownSub.expiresAt).toLocaleString()}`
                : "长期有效"}
            </Typography.Text>
          </Flex>
        ) : null
      }
    >
      <Flex vertical gap={14} style={{ paddingTop: 8 }}>
        <Segmented
          block
          value={activeItem.key}
          onChange={setActiveKey}
          options={visibleItems.map((item) => ({ value: item.key, label: item.label }))}
        />
        <Space.Compact style={{ width: "100%" }}>
          <Tooltip title="点击复制">
            <Input
              readOnly
              aria-label={activeItem.title}
              value={activeUrl}
              style={{ fontFamily: "monospace", fontSize: 12, cursor: "pointer" }}
              onClick={(event) => {
                event.currentTarget.select();
                void handleCopy(activeUrl, activeItem.title, event.currentTarget);
              }}
            />
          </Tooltip>
          <Button
            type="primary"
            icon={<CopyOutlined />}
            onClick={(event) => {
              const input = event.currentTarget.parentElement?.querySelector("input");
              void handleCopy(activeUrl, activeItem.title, input);
            }}
          >
            复制
          </Button>
        </Space.Compact>
        {activeUrl && (
          <Flex justify="center" style={{ paddingTop: 6 }}>
            <QRCode
              value={activeUrl}
              size={168}
              bgColor={token.colorBgContainer}
              style={{
                border: `1px solid ${token.colorBorderSecondary}`,
                borderRadius: token.borderRadiusLG,
                padding: 10,
              }}
            />
          </Flex>
        )}
      </Flex>
    </Modal>
  );
}
