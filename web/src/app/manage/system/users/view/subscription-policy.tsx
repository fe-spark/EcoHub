import { useEffect, useState } from "react";
import { Switch, Tooltip } from "antd";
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
    <Tooltip title="仅账号专属订阅模式下，持有有效链接的用户可通过前台头像菜单 → 我的订阅查看。">
      <label>
        允许用户查看本人订阅{" "}
        <Switch
          aria-label="允许用户查看本人订阅"
          checked={enabled ?? false}
          disabled={enabled === undefined}
          loading={saving}
          onChange={save}
        />
      </label>
    </Tooltip>
  );
}
