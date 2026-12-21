"use client";

import { useEffect, useState } from "react";
import { Alert, Button, Divider, Flex, Input, Modal, Tag, Typography } from "antd";
import dayjs from "dayjs";
import { SubscriptionLink, useExpired, type Subscription } from "@/components/common/SubscriptionLink";
import { useAppMessage } from "@/lib/useAppMessage";
import { accountRequest, needsRecovery, type ViewerAccount } from "@/lib/viewer-account";

export type SubscriptionRequest = {
  status: "pending" | "approved" | "rejected";
  reason: string;
  rejectReason: string;
  createdAt: string;
  reviewedAt: string | null;
};

export type OwnSubscriptionPayload = {
  subscription: Subscription | null;
  request: SubscriptionRequest | null;
};

export function AccountSubscriptionModal({
  account,
  shared,
  open,
  onClose,
}: {
  account: ViewerAccount;
  shared: boolean;
  open: boolean;
  onClose: () => void;
}) {
  const { message } = useAppMessage();
  const [data, setData] = useState<OwnSubscriptionPayload | null>(null);
  const [loading, setLoading] = useState(false);
  const [reason, setReason] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [showRenewForm, setShowRenewForm] = useState(false);

  const isAdmin = Boolean(account.isAdmin);
  const subscription = data?.subscription ?? null;
  const request = data?.request ?? null;
  const subExpired = useExpired(subscription?.expiresAt);
  const hasActiveSub = Boolean(subscription?.key && !subExpired);

  useEffect(() => {
    if (!open || shared) return;
    let active = true;
    setLoading(true);
    setData(null);
    setShowRenewForm(false);
    setReason("");
    accountRequest<OwnSubscriptionPayload | null>(account, "/subscription")
      .then((value) => {
        if (active) setData(value ?? { subscription: null, request: null });
      })
      .catch((error) => {
        if (active && !needsRecovery(error)) {
          message.error("无法读取订阅信息，请重试");
          onClose();
        }
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, shared, account.id]);

  async function submitRequest() {
    const trimmed = reason.trim();
    if (!trimmed) {
      message.warning("请填写申请理由");
      return;
    }
    setSubmitting(true);
    try {
      const created = await accountRequest<SubscriptionRequest>(account, "/subscription/request", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ reason: trimmed }),
      });
      setData((prev) => ({ subscription: prev?.subscription ?? null, request: created }));
      setReason("");
      setShowRenewForm(false);
      message.success("申请已提交，请等待管理员审核");
    } catch (error) {
      if (!needsRecovery(error)) {
        message.error(error instanceof Error ? error.message : "提交失败，请重试");
      }
    } finally {
      setSubmitting(false);
    }
  }

  const renderRequestForm = (buttonText: string) => (
    <Flex vertical gap={10}>
      {request?.status === "rejected" && (
        <Alert
          type="warning"
          showIcon
          title="上次申请未通过"
          description={request.rejectReason || undefined}
        />
      )}
      <Input.TextArea
        rows={3}
        maxLength={200}
        showCount
        placeholder="请填写使用申请"
        value={reason}
        onChange={(e) => setReason(e.target.value)}
        style={{ marginBottom: 20 }}
      />
      <Flex justify="flex-end" gap={8}>
        {hasActiveSub && (
          <Button onClick={() => setShowRenewForm(false)} disabled={submitting}>
            取消
          </Button>
        )}
        <Button type="primary" loading={submitting} onClick={() => void submitRequest()}>
          {buttonText}
        </Button>
      </Flex>
    </Flex>
  );

  const renderPendingCard = (label: string) => (
    <Flex vertical gap={6}>
      <Flex align="center" gap={8}>
        <Tag color="processing">{label}</Tag>
        {request?.createdAt && (
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {dayjs(request.createdAt).format("YYYY-MM-DD HH:mm")}
          </Typography.Text>
        )}
      </Flex>
      <Typography.Text type="secondary">理由：{request?.reason}</Typography.Text>
    </Flex>
  );

  return (
    <Modal
      title={shared ? "订阅地址" : "我的订阅"}
      open={open}
      centered
      onCancel={onClose}
      footer={null}
      destroyOnHidden
    >
      {shared ? (
        <SubscriptionLink shared />
      ) : loading || !data ? (
        <Typography.Text type="secondary">正在加载…</Typography.Text>
      ) : hasActiveSub && subscription ? (
        <Flex vertical gap={12}>
          <SubscriptionLink subscription={subscription} />
          <Flex justify="space-between" align="center" gap={8} wrap>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {subscription.expiresAt
                ? `到期于 ${dayjs(subscription.expiresAt).format("YYYY-MM-DD HH:mm")}`
                : "长期有效"}
            </Typography.Text>
            {!isAdmin && subscription.expiresAt && request?.status !== "pending" && !showRenewForm && (
              <Button size="small" onClick={() => setShowRenewForm(true)}>
                申请续期
              </Button>
            )}
          </Flex>
          {!isAdmin && subscription.expiresAt && request?.status === "pending" && (
            <>
              <Divider style={{ margin: "4px 0" }} />
              {renderPendingCard("续期申请待审核")}
            </>
          )}
          {!isAdmin && subscription.expiresAt && request?.status !== "pending" && showRenewForm && (
            <>
              <Divider style={{ margin: "4px 0" }} />
              {renderRequestForm("提交续期申请")}
            </>
          )}
          {!isAdmin && subscription.expiresAt && request?.status === "rejected" && !showRenewForm && (
            <Alert
              type="warning"
              showIcon
              title="上次续期申请未通过"
              description={request.rejectReason || undefined}
            />
          )}
        </Flex>
      ) : isAdmin ? (
        <Flex vertical align="center" gap={12} style={{ padding: "12px 0" }}>
          <Typography.Text type="secondary">
            {subscription?.requiresReissue
              ? "无法读取原链接，请前往管理后台重新签发"
              : subExpired
                ? "当前订阅链接已过期，请前往管理后台重新签发或续期"
                : "暂无个人订阅链接，请前往管理后台生成"}
          </Typography.Text>
          <Button type="primary" href="/manage/system/users">
            前往用户账号
          </Button>
        </Flex>
      ) : request?.status === "pending" ? (
        renderPendingCard("待管理员审核")
      ) : (
        <Flex vertical gap={14}>
          <Flex vertical gap={8}>
            <Typography.Text type="secondary" style={{ fontSize: 13, lineHeight: 1.6 }}>
              用于将本站片源导入第三方播放器观看，仅在网页观看无需申请。
            </Typography.Text>
            <Flex align="center" gap={6} wrap>
              {["TVBox", "MacCMS", "直播"].map((label) => (
                <Tag key={label} style={{ margin: 0, fontSize: 12 }}>
                  {label}
                </Tag>
              ))}
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                通过后可在此复制链接或扫码导入
              </Typography.Text>
            </Flex>
          </Flex>
          {subscription?.requiresReissue ? (
            <Alert type="warning" showIcon title="无法读取原链接，请重新申请签发" />
          ) : subExpired ? (
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              当前订阅链接已过期，可重新提交申请
            </Typography.Text>
          ) : null}
          {renderRequestForm(request?.status === "rejected" ? "重新申请" : "提交申请")}
        </Flex>
      )}
    </Modal>
  );
}
