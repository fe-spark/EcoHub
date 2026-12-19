"use client";
import { useEffect, useState } from "react";
import { Button, Form, Input, QRCode, Select, Space } from "antd";
import { useSiteConfig } from "./SiteGuard";
import { copyTextToClipboard } from "@/lib/provide-url";
import { useAppMessage } from "@/lib/useAppMessage";

export type Subscription = { requiresReissue?: boolean; key: string; expiresAt: string | null; createdAt: string };
const FORMATS = { tvbox: "TVBox / 影视仓", vod: "MacCMS", live: "直播" };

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

export function SubscriptionLink({ subscription }: { subscription: Subscription }) {
  const { config } = useSiteConfig();
  const { message } = useAppMessage();
  const [format, setFormat] = useState<keyof typeof FORMATS>("tvbox");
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

  return (
    <>
      <Form layout="vertical">
        <Form.Item label="订阅格式">
          <Select
            aria-label="订阅格式"
            value={format}
            onChange={setFormat}
            options={Object.entries(FORMATS).map(([value, label]) => ({ value, label }))}
          />
        </Form.Item>
        <Space.Compact style={{ width: "100%" }}>
          <Input aria-label="订阅链接" value={link} readOnly onFocus={(event) => event.target.select()} />
          <Button
            type="primary"
            onClick={async () => {
              if (await copyTextToClipboard(link)) message.success("链接已复制");
              else message.info("请选中链接后手动复制");
            }}
          >
            复制
          </Button>
        </Space.Compact>
      </Form>

      {link && <QRCode value={link} size={164} style={{ margin: "12px auto 0" }} />}
    </>
  );
}
