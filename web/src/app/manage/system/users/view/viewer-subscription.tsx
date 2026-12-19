"use client";

import { useEffect, useState } from "react";
import { Alert, Button, Modal, Popconfirm, Select, Space, Spin, Tag } from "antd";
import { ApiDelete, ApiGet, ApiPut, ApiPost } from "@/lib/client-api";
import { SubscriptionLink, useExpired, type Subscription } from "@/components/common/SubscriptionLink";
import { useAppMessage } from "@/lib/useAppMessage";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { resolveSubscriptionMode } from "@/lib/subscription-mode";

const DAYS = { week: 7, month: 30, quarter: 90 };

export function ViewerSubscription({
  user,
  onClose,
}: {
  user: { id: number; userName: string; status: number };
  onClose: () => void;
}) {
  const { config } = useSiteConfig();
  const mode = resolveSubscriptionMode(config);
  const { message } = useAppMessage();
  const [subscription, setSubscription] = useState<Subscription | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  const [error, setError] = useState("");
  const [expiry, setExpiry] = useState<keyof typeof DAYS | "never">("month");
  const api = `/manage/viewer/subscriptions/${user.id}`;

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError("");
    ApiGet<Subscription | null>(api, undefined, undefined, { signal: controller.signal })
      .then((response) => {
        if (controller.signal.aborted) return;
        if (response.code === 0) setSubscription(response.data);
        else setError(response.msg);
      })
      .catch(() => {
        if (!controller.signal.aborted) setError("无法读取订阅，请重试");
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [api, reload]);

  async function update(action: "issue" | "renew" | "revoke") {
    const remove = action === "revoke";
    const renew = action === "renew";
    setBusy(true);
    setError("");
    try {
      const expiresAt = expiry === "never" ? null : new Date(Date.now() + DAYS[expiry] * 86400000).toISOString();
      const result = remove
        ? await ApiDelete(api)
        : renew
          ? await ApiPost<Subscription>(api + "/renew", {
              previousExpiry: subscription?.expiresAt,
              permanent: expiry === "never",
              days: expiry === "never" ? 0 : DAYS[expiry],
            })
          : await ApiPut<Subscription>(api, { expiresAt });
      if (result.code !== 0) throw new Error(result.msg);
      setSubscription(remove ? null : result.data);
      message.success(remove ? "订阅链接已撤销" : renew ? "续期成功，原链接继续有效" : "订阅链接已生成");
    } catch (err) {
      setError(err instanceof Error ? err.message : "无法保存，请重试");
    } finally {
      setBusy(false);
    }
  }

  const expired = useExpired(subscription?.expiresAt);
  const status =
    user.status !== 0
      ? "账号已停用"
      : expired
        ? "已过期"
        : !subscription?.key
          ? "需要换新"
          : mode === "account"
            ? "生效中"
            : mode === "disabled"
              ? "订阅已关闭"
              : "待启用";

  return (
    <Modal
      open
      title={`${user.userName} 的订阅链接`}
      width={485}
      onCancel={() => !busy && onClose()}
      footer={
        <Button disabled={busy} onClick={onClose}>
          完成
        </Button>
      }
    >
      <Space orientation="vertical" size="middle" style={{ display: "flex" }}>
        {mode !== "account" && (
          <Alert
            showIcon
            type="info"
            title={mode === "disabled" ? "站点已关闭第三方订阅" : "当前使用站点共享订阅，个人链接尚未生效"}
            description="可提前生成个人链接。在「网站配置 → 运行与访问控制」切换为「仅账号专属订阅」后，个人链接生效，站点共享链接停用。"
          />
        )}
        {mode === "account" && (
          <Alert
            type="info"
            showIcon
            title="个人链接查看位置"
            description="开启「允许用户查看本人订阅」并生成有效链接后，用户可在前台右上角头像菜单中打开「我的订阅」。"
          />
        )}
        {error && (
          <Alert
            type="error"
            title={error}
            action={
              <Button size="small" onClick={() => setReload((n) => n + 1)}>
                重试
              </Button>
            }
          />
        )}
        {loading ? (
          <Spin description="正在读取订阅…" />
        ) : (
          <>
            {subscription?.requiresReissue && (
              <Alert type="warning" showIcon title="原订阅密钥已失效，请换新链接并重新分发。" />
            )}
            {subscription && (
              <Space wrap>
                <Tag>{status}</Tag>
                <span>
                  {subscription.expiresAt
                    ? `到期于 ${new Date(subscription.expiresAt).toLocaleString()}`
                    : "长期有效"}
                </span>
              </Space>
            )}
            {subscription?.key && user.status === 0 && !expired && (
              <SubscriptionLink subscription={subscription} />
            )}
            {(!error || subscription) && (
              <Space wrap>
                {user.status === 0 && <span>{subscription?.expiresAt && !subscription.requiresReissue ? "续期或换新时长" : "新链接有效期"}</span>}
                {user.status === 0 && (
                  <Select
                    aria-label="新链接有效期"
                    value={expiry}
                    onChange={setExpiry}
                    disabled={busy}
                    options={[
                      { value: "week", label: "7 天" },
                      { value: "month", label: "30 天" },
                      { value: "quarter", label: "90 天" },
                      { value: "never", label: "长期有效" },
                    ]}
                  />
                )}
                {subscription?.expiresAt && !subscription.requiresReissue && user.status === 0 && (
                  <Popconfirm
                    title="保留当前链接并续期？"
                    description="从当前到期时间或今天起算，取较晚者。"
                    onConfirm={() => update("renew")}
                  >
                    <Button disabled={busy}>续期</Button>
                  </Popconfirm>
                )}
                {subscription ? (
                  <>
                    {user.status === 0 && (
                      <Popconfirm title="换新后，旧订阅链接会立即失效" onConfirm={() => update("issue")}>
                        <Button loading={busy}>换新链接</Button>
                      </Popconfirm>
                    )}
                    <Popconfirm title="撤销这个账号的订阅链接？" onConfirm={() => update("revoke")}>
                      <Button danger disabled={busy}>
                        撤销链接
                      </Button>
                    </Popconfirm>
                  </>
                ) : (
                  user.status === 0 && (
                    <Button type="primary" loading={busy} onClick={() => void update("issue")}>
                      生成链接
                    </Button>
                  )
                )}
              </Space>
            )}
          </>
        )}
      </Space>
    </Modal>
  );
}
