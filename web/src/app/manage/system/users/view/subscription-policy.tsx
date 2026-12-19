import { useEffect, useState } from "react";
import { Switch } from "antd";
import { ApiGet, ApiPut } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";

export function SubscriptionPolicy() {
  const { message } = useAppMessage();
  const [enabled, setEnabled] = useState<boolean>();
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    ApiGet("/manage/viewer/settings", undefined, undefined, { signal: controller.signal })
      .then((r) => {
        if (!controller.signal.aborted && !r.code) setEnabled(!!r.data.allowOwnSubscription);
      })
      .catch(() => {
        if (!controller.signal.aborted) message.error("读取订阅设置失败");
      });
    return () => controller.abort();
  }, [message]);
  async function save(allowOwnSubscription: boolean) {
    setSaving(true);
    try {
      const result = await ApiPut("/manage/viewer/subscription-policy", { allowOwnSubscription });
      if (result.code) throw Error(result.msg);
      setEnabled(allowOwnSubscription);
      message.success("订阅设置已更新");
    } catch {
      message.error("保存订阅设置失败");
    } finally {
      setSaving(false);
    }
  }
  return (
    <label
      style={{
        display: "inline-flex",
        alignItems: "center",
        gap: 8,
        fontSize: 13,
        color: "var(--ant-color-text-secondary)",
        cursor: "pointer",
        userSelect: "none",
        whiteSpace: "nowrap",
      }}
    >
      <span>允许用户查看本人订阅</span>
      <Switch
        size="small"
        aria-label="允许用户查看本人订阅"
        checked={enabled ?? false}
        disabled={enabled === undefined}
        loading={saving}
        onChange={save}
      />
    </label>
  );
}
