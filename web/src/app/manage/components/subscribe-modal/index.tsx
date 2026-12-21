"use client";

import React, { useEffect, useState } from "react";
import { Button, Empty, Flex, Modal, Space, Spin, Tag, Typography, theme } from "antd";
import { LinkOutlined } from "@ant-design/icons";
import dayjs from "dayjs";
import { ApiGet } from "@/lib/client-api";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { resolveSubscriptionMode, type SubscriptionModeConfig } from "@/lib/subscription-mode";
import { SubscriptionLink, useExpired, type Subscription } from "@/components/common/SubscriptionLink";

export interface SubscribeModalProps {
  open: boolean;
  onClose: () => void;
}

export default function SubscribeModal({ open, onClose }: SubscribeModalProps) {
  const { config: publicConfig } = useSiteConfig();
  const { token } = theme.useToken();
  const [adminConfig, setAdminConfig] = useState<
    ({ siteUrl?: string } & SubscriptionModeConfig) | null
  >(null);
  const [failed, setFailed] = useState(false);
  const [isAdmin, setIsAdmin] = useState(false);
  const [ownSub, setOwnSub] = useState<Subscription | null | undefined>(undefined);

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
            if (resolveSubscriptionMode(resp.data) === "account") {
              const sub = await ApiGet<{ subscription?: Subscription | null } | null>("/account/subscription");
              if (active) setOwnSub(sub.code === 0 ? (sub.data?.subscription ?? null) : null);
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

  const mode = resolveSubscriptionMode(adminConfig ?? publicConfig);
  const disabled = mode === "disabled";
  const usePersonalLink = mode === "account";
  const ownSubExpired = useExpired(ownSub?.expiresAt);
  const hasActivePersonal = usePersonalLink && Boolean(ownSub?.key && !ownSubExpired);

  const titleNode = (
    <Space size={8}>
      <LinkOutlined style={{ color: token.colorPrimary }} />
      <span>订阅地址</span>
      {adminConfig && usePersonalLink && <Tag color="success">个人专属</Tag>}
    </Space>
  );

  const waiting = !adminConfig || (usePersonalLink && ownSub === undefined);
  const showEmpty = !adminConfig || disabled || (usePersonalLink && !hasActivePersonal);

  return (
    <Modal
      open={open}
      centered
      onCancel={onClose}
      width={showEmpty ? 440 : 460}
      title={titleNode}
      footer={
        showEmpty
          ? waiting || failed || !isAdmin
            ? null
            : (
              <Button type="primary" href={usePersonalLink ? "/manage/system/users" : "/manage/system/website"}>
                {usePersonalLink ? "前往用户管理" : "前往网站配置"}
              </Button>
            )
          : usePersonalLink && ownSub
            ? (
              <Flex justify="space-between" align="center" style={{ width: "100%" }}>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  {ownSub.expiresAt
                    ? `到期于 ${dayjs(ownSub.expiresAt).format("YYYY-MM-DD HH:mm")}`
                    : "长期有效"}
                </Typography.Text>
              </Flex>
            )
            : null
      }
    >
      {showEmpty ? (
        failed ? (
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
        )
      ) : (
        <SubscriptionLink
          shared={!usePersonalLink}
          subscription={usePersonalLink ? ownSub ?? undefined : undefined}
        />
      )}
    </Modal>
  );
}
