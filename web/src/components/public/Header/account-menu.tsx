"use client";

import { notifyAuthChange } from "@/lib/auth-change";
import { useEffect, useState } from "react";
import type { MenuProps } from "antd";
import {
  DashboardOutlined,
  DesktopOutlined,
  EditOutlined,
  HistoryOutlined,
  LinkOutlined,
  LockOutlined,
  LogoutOutlined,
  StarOutlined,
} from "@ant-design/icons";
import { useRouter } from "next/navigation";
import { ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { Modal } from "antd";
import { SubscriptionLink, useExpired, type Subscription } from "@/components/common/SubscriptionLink";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { accountRequest, needsRecovery, type ViewerAccount } from "@/lib/viewer-account";
import { AccountDialogs } from "../AccountDialogs";
import { HeaderAccountDropdown } from "@/components/common/HeaderAccountDropdown";
import { ViewerDevices } from "@/components/common/ViewerDevices";

export function AccountMenu({ account }: { account: ViewerAccount }) {
  const router = useRouter();
  const { message } = useAppMessage();
  const [panel, setPanel] = useState<"profile" | "password" | "devices" | null>(null);
  const { config } = useSiteConfig();
  const [summary, setSummary] = useState<{ expiresAt: string | null } | null>(null);
  const [subscription, setSubscription] = useState<Subscription | null>();
  const [showLink, setShowLink] = useState(false);
  const expired = useExpired(summary?.expiresAt);
  const enabled = !config?.subscriptionsDisabled;
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    accountRequest<Subscription | null>({ id: account.id }, "/subscription?summary=1", {
      signal: controller.signal,
    })
      .then((value) => {
        if (!controller.signal.aborted) setSummary(value);
      })
      .catch(() => {
        if (!controller.signal.aborted) setSummary(null);
      });
    return () => controller.abort();
  }, [account.id, enabled]);
  const available = enabled && summary && !expired;
  const [loggingOut, setLoggingOut] = useState(false);

  async function openLink() {
    setSubscription(undefined);
    setShowLink(true);
    try {
      const value = await accountRequest<Subscription | null>(account, "/subscription");
      setSubscription(value);
      setSummary(value);
    } catch (error) {
      setShowLink(false);
      if (!needsRecovery(error)) message.error("无法读取订阅，请重试");
    }
  }

  async function logout() {
    setLoggingOut(true);
    try {
      const response = await ApiPost("/logout");
      if (response.code === 0) {
        notifyAuthChange();
        if (config?.privateAccess) {
          const target = window.location.pathname + window.location.search + window.location.hash;
          window.location.assign(`/login?redirect=${encodeURIComponent(target)}`);
        } else {
          window.location.reload();
        }
      }
      else message.error(response.msg || "退出失败，请重试");
    } catch {
      message.error("退出失败，请重试");
    } finally {
      setLoggingOut(false);
    }
  }

  const items: MenuProps["items"] = [
    { key: "/history", icon: <HistoryOutlined aria-hidden />, label: "观看历史" },
    { key: "/favorites", icon: <StarOutlined aria-hidden />, label: "我的收藏" },
    { type: "divider" },
    { key: "profile", icon: <EditOutlined aria-hidden />, label: "编辑资料" },
    { key: "password", icon: <LockOutlined aria-hidden />, label: "修改密码" },
    { key: "devices", icon: <DesktopOutlined aria-hidden />, label: "登录设备" },
    ...(available ? [{ key: "subscription", icon: <LinkOutlined aria-hidden />, label: "我的订阅" }] : []),
    ...(account.isAdmin || account.isVisitor ? [{ key: "/manage", icon: <DashboardOutlined aria-hidden />, label: "管理后台" }] : []),
    { type: "divider" },
    { key: "logout", icon: <LogoutOutlined aria-hidden />, label: "退出登录", danger: true, disabled: loggingOut },
  ];

  const select: MenuProps["onClick"] = ({ key }) => {
    if (key === "profile" || key === "password" || key === "devices") setPanel(key);
    else if (key === "subscription") void openLink();
    else if (key === "logout") void logout();
    else if (key.startsWith("/")) router.push(key);
  };

  return (
    <>
      {showLink && (
        <Modal
          title="我的订阅"
          open
          onCancel={() => {
            setShowLink(false);
            setSubscription(null);
          }}
          footer={null}
        >
          {subscription === undefined ? (
            "正在加载…"
          ) : subscription?.requiresReissue ? (
            "无法读取原链接"
          ) : available && subscription?.key ? (
            <SubscriptionLink subscription={subscription} />
          ) : (
            "链接已失效"
          )}
        </Modal>
      )}
      <HeaderAccountDropdown
        name={account.nickName || account.userName}
        subtitle={account.isAdmin ? "管理员" : account.isVisitor ? "访客" : `@${account.userName}`}
        avatar={account.avatar}
        menu={{ items, onClick: select }}
        popupZIndex={1210}
      />
      {panel === "devices" ? (
        <ViewerDevices account={account} onClose={() => setPanel(null)} />
      ) : (
        panel && <AccountDialogs account={account} panel={panel} onClose={() => setPanel(null)} />
      )}
    </>
  );
}
