"use client";
import { useEffect, useState, type ReactNode } from "react";
import { Button, Flex, Input, QRCode, Segmented, Space, theme } from "antd";
import { CopyOutlined } from "@ant-design/icons";
import { useSiteConfig } from "./SiteGuard";
import { copyTextToClipboard } from "@/lib/provide-url";
import { useAppMessage } from "@/lib/useAppMessage";

export type Subscription = { requiresReissue?: boolean; key: string; expiresAt: string | null; createdAt: string };
type SubscriptionFormat = "tvbox" | "vod" | "live" | "app";
const PERSONAL_FORMATS: { value: SubscriptionFormat; label: string }[] = [
  { value: "tvbox", label: "TVBox" },
  { value: "vod", label: "MacCMS" },
  { value: "live", label: "直播" },
];
const SHARED_FORMATS: { value: SubscriptionFormat; label: string }[] = [
  ...PERSONAL_FORMATS,
  { value: "app", label: "App 源" },
];

export function useExpired(expiresAt?: string | null) {
  const [now, setNow] = useState(Date.now);
  const target = expiresAt ? Date.parse(expiresAt) : NaN;
  const hasValidTarget = Number.isFinite(target);
  useEffect(() => {
    if (!hasValidTarget || now >= target) return;
    const remaining = target - Date.now();
    const timer = setTimeout(() => setNow(Date.now()), Math.min(2147483647, Math.max(1, remaining)));
    return () => clearTimeout(timer);
  }, [hasValidTarget, target, now]);
  return hasValidTarget && target <= now;
}

export function SubscriptionLink({
  subscription,
  shared = false,
  children,
}: {
  subscription?: Subscription;
  shared?: boolean;
  children?: ReactNode;
}) {
  const { config } = useSiteConfig();
  const { message } = useAppMessage();
  const { token } = theme.useToken();
  const [format, setFormat] = useState<SubscriptionFormat>("tvbox");
  const formats = shared ? SHARED_FORMATS : PERSONAL_FORMATS;
  const activeFormat = formats.some((item) => item.value === format) ? format : "tvbox";
  let link = "";
  if ((shared || subscription?.key) && typeof window !== "undefined") {
    const relative = `/api/provide/${activeFormat}`;
    let url: URL;
    try {
      url = new URL(relative, config?.siteUrl || window.location.origin);
      if (url.protocol !== "https:" && url.protocol !== "http:") throw new Error("invalid site URL");
    } catch {
      url = new URL(relative, window.location.origin);
    }
    if (!shared && subscription?.key) {
      url.searchParams.set("key", subscription.key);
    }
    link = url.toString();
  }

  const controls = (
    <Flex vertical gap={12} style={{ flex: 1, minWidth: 0, alignSelf: children ? "stretch" : undefined }}>
      <Segmented block value={activeFormat} onChange={setFormat} options={formats} />
      <Space.Compact style={{ width: "100%" }}>
        <Input
          aria-label="订阅链接"
          value={link}
          readOnly
          style={{ fontFamily: "monospace", fontSize: 12 }}
          onFocus={(event) => event.target.select()}
        />
        <Button
          type="primary"
          icon={<CopyOutlined />}
          onClick={async () => {
            if (await copyTextToClipboard(link)) message.success("链接已复制");
            else message.info("请选中链接后手动复制");
          }}
        >
          复制
        </Button>
      </Space.Compact>
      {children}
    </Flex>
  );

  const qr = link ? (
    <Flex align="center" justify="center" style={{ flexShrink: 0 }}>
      <QRCode
        value={link}
        size={148}
        bgColor={token.colorBgContainer}
        style={{
          border: `1px solid ${token.colorBorderSecondary}`,
          borderRadius: token.borderRadiusLG,
          padding: 10,
        }}
      />
    </Flex>
  ) : null;

  if (children) {
    return (
      <Flex gap={20} align="flex-start" wrap="wrap">
        {controls}
        {qr}
      </Flex>
    );
  }

  return (
    <Flex vertical gap={12}>
      {controls}
      {qr}
    </Flex>
  );
}
