"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  Alert,
  Button,
  Flex,
  Input,
  Modal,
  Pagination,
  Segmented,
  Space,
  Table,
  Tag,
  Typography,
} from "antd";
import { AuditOutlined, ReloadOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import dayjs from "dayjs";
import { ContentFilterBar, ContentSectionCard } from "@/app/manage/components/content-shell";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import styles from "./index.module.less";

export type SubscriptionRequestRow = {
  userId: number;
  userName: string;
  nickName: string;
  email: string;
  userStatus: number;
  reason: string;
  status: "pending" | "approved" | "rejected";
  rejectReason: string;
  createdAt: string;
  reviewedAt: string | null;
  expiresAt: string | null;
  hasSubscription: boolean;
};

type DurationChoice = 7 | 30 | 90 | 0;
const DURATION_OPTIONS: { value: DurationChoice; label: string }[] = [
  { value: 7, label: "7 天" },
  { value: 30, label: "30 天" },
  { value: 90, label: "90 天" },
  { value: 0, label: "长期" },
];

const STATUS_FILTER_OPTIONS = [
  { value: "pending", label: "待审核" },
  { value: "approved", label: "已通过" },
  { value: "rejected", label: "已拒绝" },
  { value: "", label: "全部" },
];

const STATUS_META: Record<SubscriptionRequestRow["status"], { label: string; color: string }> = {
  pending: { label: "待审核", color: "processing" },
  approved: { label: "已通过", color: "success" },
  rejected: { label: "已拒绝", color: "error" },
};

export function SubscriptionRequestsTab({
  onPendingChange,
  onReviewed,
}: {
  onPendingChange?: (count: number) => void;
  onReviewed?: () => void;
}) {
  const { message } = useAppMessage();
  const [statusFilter, setStatusFilter] = useState<string>("pending");
  const [page, setPage] = useState(1);
  const [rows, setRows] = useState<SubscriptionRequestRow[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState(false);

  const [approveTarget, setApproveTarget] = useState<SubscriptionRequestRow | null>(null);
  const [duration, setDuration] = useState<DurationChoice>(30);
  const [rejectTarget, setRejectTarget] = useState<SubscriptionRequestRow | null>(null);
  const [rejectReason, setRejectReason] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const requestAbortRef = useRef<AbortController | null>(null);

  const loadList = useCallback(async () => {
    requestAbortRef.current?.abort();
    const controller = new AbortController();
    requestAbortRef.current = controller;
    setLoading(true);
    setError(false);
    try {
      const resp = await ApiGet<{
        list: SubscriptionRequestRow[];
        total: number;
        pendingCount: number;
      }>(
        "/manage/viewer/subscription-requests",
        {
          status: statusFilter,
          current: page,
          pageSize: 20,
        },
        undefined,
        { signal: controller.signal },
      );
      if (controller.signal.aborted) return;
      if (resp.code !== 0) throw new Error(resp.msg);
      setRows(resp.data.list ?? []);
      setTotal(resp.data.total ?? 0);
      onPendingChange?.(resp.data.pendingCount ?? 0);
    } catch {
      if (!controller.signal.aborted) setError(true);
    } finally {
      if (requestAbortRef.current === controller) {
        requestAbortRef.current = null;
        setLoading(false);
      }
    }
  }, [statusFilter, page, onPendingChange]);

  useEffect(() => {
    void loadList();
    return () => {
      requestAbortRef.current?.abort();
    };
  }, [loadList]);

  async function submitApprove() {
    if (!approveTarget) return;
    setSubmitting(true);
    try {
      const resp = await ApiPost(
        `/manage/viewer/subscription-requests/${approveTarget.userId}/review`,
        duration === 0 ? { action: "approve", permanent: true } : { action: "approve", days: duration },
      );
      if (resp.code !== 0) throw new Error(resp.msg);
      message.success("已通过并签发订阅");
      setApproveTarget(null);
      await loadList();
      onReviewed?.();
    } catch (err) {
      message.error(err instanceof Error ? err.message : "操作失败，请重试");
    } finally {
      setSubmitting(false);
    }
  }

  async function submitReject() {
    if (!rejectTarget) return;
    setSubmitting(true);
    try {
      const resp = await ApiPost(
        `/manage/viewer/subscription-requests/${rejectTarget.userId}/review`,
        { action: "reject", rejectReason: rejectReason.trim() },
      );
      if (resp.code !== 0) throw new Error(resp.msg);
      message.success("已拒绝该申请");
      setRejectTarget(null);
      setRejectReason("");
      await loadList();
    } catch (err) {
      message.error(err instanceof Error ? err.message : "操作失败，请重试");
    } finally {
      setSubmitting(false);
    }
  }

  const columns: ColumnsType<SubscriptionRequestRow> = [
    {
      title: "用户",
      width: 180,
      render: (_, row) => (
        <Flex vertical gap={2}>
          <Typography.Text strong>{row.nickName || row.userName}</Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            @{row.userName} · #{row.userId}
          </Typography.Text>
        </Flex>
      ),
    },
    {
      title: "申请类型",
      width: 100,
      render: (_, row) => (
        <Tag color={row.hasSubscription ? "blue" : "default"}>
          {row.hasSubscription ? "续期申请" : "首次申请"}
        </Tag>
      ),
    },
    {
      title: "申请理由",
      dataIndex: "reason",
      ellipsis: true,
    },
    {
      title: "当前到期",
      width: 150,
      render: (_, row) =>
        !row.hasSubscription
          ? "—"
          : row.expiresAt
            ? dayjs(row.expiresAt).format("YYYY-MM-DD HH:mm")
            : "长期有效",
    },
    {
      title: "申请时间",
      width: 150,
      render: (_, row) => dayjs(row.createdAt).format("YYYY-MM-DD HH:mm"),
    },
    {
      title: "状态",
      width: 96,
      render: (_, row) => {
        const meta = STATUS_META[row.status];
        return <Tag color={meta.color}>{meta.label}</Tag>;
      },
    },
    {
      title: "操作",
      width: 150,
      render: (_, row) =>
        row.status === "pending" ? (
          <Space size={4}>
            <Button
              type="link"
              size="small"
              disabled={row.userStatus !== 0}
              onClick={() => {
                setDuration(30);
                setApproveTarget(row);
              }}
            >
              通过
            </Button>
            <Button
              type="link"
              size="small"
              danger
              onClick={() => {
                setRejectReason("");
                setRejectTarget(row);
              }}
            >
              拒绝
            </Button>
          </Space>
        ) : row.status === "rejected" && row.rejectReason ? (
          <Typography.Text type="secondary" ellipsis={{ tooltip: row.rejectReason }}>
            {row.rejectReason}
          </Typography.Text>
        ) : (
          <Typography.Text type="secondary">—</Typography.Text>
        ),
    },
  ];

  return (
    <Flex vertical gap={16}>
      <ContentFilterBar
        lead={
          <Segmented
            value={statusFilter}
            options={STATUS_FILTER_OPTIONS}
            onChange={(val) => {
              setStatusFilter(String(val));
              setPage(1);
            }}
          />
        }
        actions={
          <Button icon={<ReloadOutlined />} onClick={() => void loadList()} loading={loading}>
            刷新
          </Button>
        }
      />

      <ContentSectionCard
        icon={<AuditOutlined />}
        title="订阅申请"
        count={total}
        footer={
          total > 0 ? (
            <Pagination
              size="small"
              current={page}
              pageSize={20}
              total={total}
              showSizeChanger={false}
              showTotal={(count) => `共 ${count} 条`}
              onChange={setPage}
            />
          ) : null
        }
      >
        {error ? (
          <div className={styles.errorBlock}>
            <Alert
              type="error"
              showIcon
              title="加载失败"
              action={
                <Button size="small" onClick={() => void loadList()}>
                  重试
                </Button>
              }
            />
          </div>
        ) : (
          <Table<SubscriptionRequestRow>
            rowKey="userId"
            dataSource={rows}
            columns={columns}
            loading={loading}
            size="middle"
            pagination={false}
            scroll={{ x: "max-content" }}
            locale={{ emptyText: "暂无申请记录" }}
          />
        )}
      </ContentSectionCard>

      <Modal
        open={approveTarget !== null}
        centered
        title={approveTarget ? `通过申请 · ${approveTarget.userName}` : "通过申请"}
        width={420}
        onCancel={() => !submitting && setApproveTarget(null)}
        onOk={() => void submitApprove()}
        okText="通过"
        confirmLoading={submitting}
      >
        <Flex vertical gap={12} style={{ paddingTop: 8 }}>
          <Typography.Text strong>有效期</Typography.Text>
          <Segmented<DurationChoice>
            block
            value={duration}
            options={DURATION_OPTIONS}
            onChange={setDuration}
            disabled={submitting}
          />
        </Flex>
      </Modal>

      <Modal
        open={rejectTarget !== null}
        centered
        title={rejectTarget ? `拒绝申请 · ${rejectTarget.userName}` : "拒绝申请"}
        width={420}
        onCancel={() => !submitting && setRejectTarget(null)}
        onOk={() => void submitReject()}
        okText="拒绝"
        okButtonProps={{ danger: true }}
        confirmLoading={submitting}
      >
        <Flex vertical gap={8} style={{ paddingTop: 8 }}>
          <Input.TextArea
            rows={3}
            maxLength={200}
            showCount
            placeholder="拒绝原因（选填）"
            value={rejectReason}
            onChange={(e) => setRejectReason(e.target.value)}
            disabled={submitting}
            style={{ marginBottom: 20 }}
          />
        </Flex>
      </Modal>
    </Flex>
  );
}
