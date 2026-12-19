"use client";

import { useEffect, useState } from "react";
import { Alert, Button, Flex, Modal, Popconfirm, Segmented, Space, Spin, Tag, Typography } from "antd";
import dayjs from "dayjs";
import { ApiDelete, ApiGet, ApiPut } from "@/lib/client-api";
import { SubscriptionLink, useExpired, type Subscription } from "@/components/common/SubscriptionLink";
import { useAppMessage } from "@/lib/useAppMessage";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { resolveSubscriptionMode } from "@/lib/subscription-mode";

const { Text } = Typography;
const DAYS = { week: 7, month: 30, quarter: 90 };
type ExpiryChoice = keyof typeof DAYS | "never" | "keep";
const CREATE_EXPIRY_OPTIONS: { value: ExpiryChoice; label: string }[] = [
  { value: "week", label: "7 天" },
  { value: "month", label: "30 天" },
  { value: "quarter", label: "90 天" },
  { value: "never", label: "长期" },
];
const ROTATE_EXPIRY_OPTIONS: { value: ExpiryChoice; label: string }[] = [
  { value: "keep", label: "保留原期限" },
  ...CREATE_EXPIRY_OPTIONS,
];

export function ViewerSubscription({
  user,
  onClose,
}: {
  user: { id: number; userName: string; status: number; isAdmin?: boolean };
  onClose: () => void;
}) {
  const { config } = useSiteConfig();
  const mode = resolveSubscriptionMode(config);
  const disabled = mode === "disabled";
  const { message } = useAppMessage();
  const [subscription, setSubscription] = useState<Subscription | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  const defaultExpiry: ExpiryChoice = user.isAdmin ? "never" : "month";
  const [error, setError] = useState("");
  const [expiry, setExpiry] = useState<ExpiryChoice>(defaultExpiry);
  const [rotateOpen, setRotateOpen] = useState(false);
  const [rotateExpiry, setRotateExpiry] = useState<ExpiryChoice>("keep");
  const api = `/manage/viewer/subscriptions/${user.id}`;

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError("");
    ApiGet<Subscription | null>(api, undefined, undefined, { signal: controller.signal })
      .then((response) => {
        if (controller.signal.aborted) return;
        if (response.code === 0) {
          setSubscription(response.data);
          setExpiry(defaultExpiry);
        } else {
          setError(response.msg);
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) setError("无法读取订阅，请重试");
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [api, reload, defaultExpiry]);

  function resolveExpiresAt(choice: ExpiryChoice): string | null {
    if (choice === "keep") return subscription?.expiresAt ?? null;
    if (choice === "never") return null;
    return dayjs().add(DAYS[choice] + 1, "day").startOf("day").toISOString();
  }

  async function update(action: "issue" | "revoke", choice: ExpiryChoice = expiry) {
    const remove = action === "revoke";
    setBusy(true);
    setError("");
    try {
      const expiresAt = resolveExpiresAt(choice);
      const result = remove ? await ApiDelete(api) : await ApiPut<Subscription>(api, { expiresAt });
      if (result.code !== 0) throw new Error(result.msg);
      setSubscription(remove ? null : result.data);
      setRotateOpen(false);
      message.success(remove ? "订阅链接已撤销" : "已生成订阅链接");
    } catch (err) {
      setError(err instanceof Error ? err.message : "操作失败，请重试");
    } finally {
      setBusy(false);
    }
  }

  const expired = useExpired(subscription?.expiresAt);
  const canEdit = user.status === 0;
  const showQR = Boolean(subscription?.key && canEdit && !expired);
  const status =
    !canEdit
      ? { label: "账号已停用", color: "error" }
      : expired
        ? { label: "已过期", color: "error" }
        : subscription?.requiresReissue
          ? { label: "无法读取原链接", color: "warning" }
          : disabled
            ? { label: "订阅已关闭", color: "error" }
            : mode === "legacy"
              ? { label: "未切至专属模式", color: "default" }
              : { label: "生效中", color: "success" };

  const manageControls = subscription && (
    <Flex justify="space-between" align="center" gap={8} style={{ marginTop: "auto" }}>
      <Popconfirm title="撤销该账号的订阅链接？" okText="撤销" cancelText="取消" onConfirm={() => update("revoke")}>
        <Button type="text" danger disabled={busy} style={{ paddingInline: 4 }}>
          撤销链接
        </Button>
      </Popconfirm>
      {canEdit && (
        <Button
          loading={busy}
          onClick={() => {
            setRotateExpiry(!expired ? "keep" : defaultExpiry);
            setRotateOpen(true);
          }}
        >
          换新链接
        </Button>
      )}
    </Flex>
  );

  return (
    <Modal
      open
      centered
      width={showQR ? 620 : 440}
      onCancel={() => !busy && onClose()}
      title={
        <Flex align="center" gap={8} wrap="wrap" style={{ paddingRight: 28 }}>
          <span>{user.userName} 的订阅链接</span>
          {!loading && subscription && <Tag color={status.color}>{status.label}</Tag>}
          {!loading && !subscription && disabled && <Tag color="error">订阅已关闭</Tag>}
          {!loading && subscription && (
            <Text type="secondary" style={{ fontSize: 12, fontWeight: 400, marginLeft: "auto" }}>
              {subscription.expiresAt
                ? `到期于 ${new Date(subscription.expiresAt).toLocaleString()}`
                : "长期有效"}
            </Text>
          )}
        </Flex>
      }
      footer={
        !loading && !subscription ? (
          <Space>
            <Button disabled={busy} onClick={onClose}>
              取消
            </Button>
            {canEdit && (!error || subscription) && (
              <Button type="primary" loading={busy} onClick={() => void update("issue")}>
                生成链接
              </Button>
            )}
          </Space>
        ) : null
      }
    >
      <Flex vertical gap={14} style={{ paddingTop: 8 }}>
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
          <Flex justify="center" style={{ padding: "36px 0" }}>
            <Spin />
          </Flex>
        ) : subscription ? (
          showQR ? (
            <SubscriptionLink subscription={subscription}>{manageControls}</SubscriptionLink>
          ) : (
            manageControls
          )
        ) : (
          canEdit && (
            <Flex vertical gap={8}>
              <Text type="secondary" style={{ fontSize: 12 }}>
                有效期
              </Text>
              <Segmented<ExpiryChoice> block value={expiry} onChange={setExpiry} disabled={busy} options={CREATE_EXPIRY_OPTIONS} />
            </Flex>
          )
        )}
      </Flex>
      <Modal
        open={rotateOpen}
        centered
        width={420}
        title="换新订阅链接"
        okText="确认换新"
        cancelText="取消"
        confirmLoading={busy}
        onCancel={() => !busy && setRotateOpen(false)}
        onOk={() => void update("issue", rotateExpiry)}
      >
        <Flex vertical gap={12} style={{ paddingTop: 8 }}>
          <Text type="secondary">换新后旧链接立即失效，请选择新链接有效期：</Text>
          <Segmented<ExpiryChoice>
            block
            value={rotateExpiry}
            onChange={setRotateExpiry}
            disabled={busy}
            options={!expired ? ROTATE_EXPIRY_OPTIONS : CREATE_EXPIRY_OPTIONS}
          />
        </Flex>
      </Modal>
    </Modal>
  );
}
