"use client";
import { useEffect, useState, type ReactNode } from "react";
import { Button, Flex, Input, QRCode, Segmented, Space, theme } from "antd";
import { CopyOutlined } from "@ant-design/icons";
import { useSiteConfig } from "./SiteGuard";
import { copyTextToClipboard } from "@/lib/provide-url";
import { useAppMessage } from "@/lib/useAppMessage";

export type Subscription = { requiresReissue?: boolean; key: string; expiresAt: string | null; createdAt: string };
const FORMATS: { value: "tvbox" | "vod" | "live"; label: string }[] = [
  { value: "tvbox", label: "TVBox" },
  { value: "vod", label: "MacCMS" },
  { value: "live", label: "直播" },
];

export function useExpired(expiresAt?: string | null) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!expiresAt || now >= Date.parse(expiresAt)) return;
    const remaining = Date.parse(expiresAt) - Date.now();
    const timer = setTimeout(() => setNow(Date.now()), Math.min(2147483647, Math.max(1, remaining)));
    return () => clearTimeout(timer);
  }, [expiresAt, now]);
  return !!expiresAt && Date.parse(expiresAt) <= now;
}

export function SubscriptionLink({
  subscription,
  children,
}: {
  subscription: Subscription;
  children?: ReactNode;
}) {
  const { config } = useSiteConfig();
  const { message } = useAppMessage();
  const { token } = theme.useToken();
  const [format, setFormat] = useState<"tvbox" | "vod" | "live">("tvbox");
  let link = "";
  if (subscription?.key && typeof window !== "undefined") {
    const relative = `/api/provide/${format}`;
    let url: URL;
    try {
      url = new URL(relative, config?.siteUrl || window.location.origin);
      if (url.protocol !== "https:" && url.protocol !== "http:") throw new Error("invalid site URL");
    } catch {
      url = new URL(relative, window.location.origin);
    }
    url.searchParams.set("key", subscription.key);
    link = url.toString();
  }

  const controls = (
    <Flex vertical gap={12} style={{ flex: 1, minWidth: 0, alignSelf: children ? "stretch" : undefined }}>
      <Segmented block value={format} onChange={setFormat} options={FORMATS} />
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
