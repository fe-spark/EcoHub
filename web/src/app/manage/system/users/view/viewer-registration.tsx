"use client";

import { useCallback, useEffect, useState } from "react";
import {
  Alert,
  Button,
  Drawer,
  Flex,
  InputNumber,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from "antd";
import {
  CopyOutlined,
  DeleteOutlined,
  PlusOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { ApiDelete, ApiGet, ApiPost } from "@/lib/client-api";
import { copyTextToClipboard } from "@/lib/provide-url";
import { useAppMessage } from "@/lib/useAppMessage";

type Mode = "closed" | "public" | "invite";
type Expiry = "day" | "week" | "month" | "never";
type Invite = {
  id: number;
  code: string;
  maxUses: number;
  uses: number;
  status: keyof typeof INVITE_STATUS;
  expiresAt: string | null;
};

const PAGE_SIZE = 10;
const EXPIRY_OPTIONS: { value: Expiry; label: string }[] = [
  { value: "day", label: "24 小时" },
  { value: "week", label: "7 天" },
  { value: "month", label: "30 天" },
  { value: "never", label: "长期" },
];
const INVITE_STATUS = {
  active: "可用",
  used: "已用完",
  expired: "已过期",
  revoked: "已失效",
};

export function ViewerRegistration({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { message } = useAppMessage();
  const [mode, setMode] = useState<Mode | null>(null);

  const [expiry, setExpiry] = useState<Expiry>("week");
  const [maxUses, setMaxUses] = useState<number>(1);
  const [generating, setGenerating] = useState(false);

  const [page, setPage] = useState(1);
  const [invites, setInvites] = useState<{ list: Invite[]; total: number }>({ list: [], total: 0 });
  const [loadingList, setLoadingList] = useState(false);
  const [listError, setListError] = useState(false);
  const [deletingId, setDeletingId] = useState<number | null>(null);

  const loadMode = useCallback(async () => {
    try {
      const response = await ApiGet<{ registrationMode: Mode }>("/manage/viewer/settings");
      if (response.code === 0) setMode(response.data.registrationMode);
    } catch {
      // 仅用于状态标签提示，失败不阻断邀请码管理
    }
  }, []);

  const loadInvites = useCallback(async (current: number) => {
    setLoadingList(true);
    setListError(false);
    try {
      const response = await ApiGet<{ list: Invite[]; total: number }>("/manage/viewer/invites", {
        current,
        pageSize: PAGE_SIZE,
      });
      if (response.code !== 0) throw new Error(response.msg);
      setInvites(response.data);
    } catch {
      setListError(true);
    } finally {
      setLoadingList(false);
    }
  }, []);

  useEffect(() => {
    if (!open) return;
    void loadMode();
    void loadInvites(page);
  }, [open, page, loadMode, loadInvites]);

  async function copyCode(code: string) {
    if (await copyTextToClipboard(code)) message.success("邀请码已复制");
    else message.warning("复制失败，请手动复制");
  }

  async function generateInvite() {
    if (generating) return;
    setGenerating(true);
    try {
      const days: Record<Exclude<Expiry, "never">, number> = { day: 1, week: 7, month: 30 };
      const expiresAt = expiry === "never" ? null : dayjs().add(days[expiry], "day").toISOString();
      const result = await ApiPost<Invite>("/manage/viewer/invites", {
        maxUses: maxUses || 1,
        expiresAt,
      });
      if (result.code !== 0) throw new Error(result.msg);
      if (page === 1) void loadInvites(1);
      else setPage(1);
      message.success("已生成");
    } catch (error) {
      message.error(error instanceof Error ? error.message : "生成失败");
    } finally {
      setGenerating(false);
    }
  }

  async function removeInvite(id: number) {
    setDeletingId(id);
    try {
      const response = await ApiDelete(`/manage/viewer/invites/${id}`);
      if (response.code !== 0) throw new Error(response.msg);
      if (invites.list.length === 1 && page > 1) setPage(page - 1);
      else void loadInvites(page);
      message.success("已删除");
    } catch (error) {
      message.error(error instanceof Error ? error.message : "删除失败");
    } finally {
      setDeletingId(null);
    }
  }

  return (
    <Drawer title="邀请码" open={open} onClose={onClose} size={560}>
      <Flex vertical gap={16}>
        {mode && mode !== "invite" && (
          <Flex align="center" justify="space-between">
            <Tag color="warning">未开启邀请码注册</Tag>
            <Button type="link" size="small" href="/manage/system/website">
              前往配置
            </Button>
          </Flex>
        )}

        <Flex align="center" justify="space-between" gap={8} wrap>
          <Typography.Text type="secondary">生成新邀请码</Typography.Text>
          <Space size={8} wrap>
            <Select<Expiry>
              value={expiry}
              options={EXPIRY_OPTIONS}
              onChange={setExpiry}
              style={{ width: 96 }}
            />
            <InputNumber
              min={1}
              max={1000}
              precision={0}
              value={maxUses}
              onChange={(value) => setMaxUses(value ?? 1)}
              suffix="次"
              style={{ width: 96 }}
            />
            <Button
              type="primary"
              icon={<PlusOutlined />}
              loading={generating}
              onClick={() => void generateInvite()}
            >
              生成
            </Button>
          </Space>
        </Flex>

        {listError ? (
          <Alert
            type="error"
            title="读取失败"
            action={
              <Button size="small" onClick={() => void loadInvites(page)}>
                重试
              </Button>
            }
          />
        ) : (
          <Table<Invite>
            rowKey="id"
            dataSource={invites.list}
            loading={loadingList}
            locale={{ emptyText: "暂无邀请码" }}
            pagination={{
              current: page,
              pageSize: PAGE_SIZE,
              total: invites.total,
              onChange: setPage,
              showSizeChanger: false,
              hideOnSinglePage: true,
            }}
            size="small"
            columns={[
              {
                title: "邀请码",
                render: (_, invite) =>
                  invite.code ? (
                    <Space size={4}>
                      <Typography.Text style={{ fontFamily: "monospace" }}>
                        {invite.code}
                      </Typography.Text>
                      <Button
                        size="small"
                        type="text"
                        icon={<CopyOutlined />}
                        aria-label="复制邀请码"
                        onClick={() => void copyCode(invite.code)}
                      />
                    </Space>
                  ) : (
                    <Typography.Text type="secondary">-</Typography.Text>
                  ),
              },
              { title: "使用", width: 80, render: (_, invite) => `${invite.uses} / ${invite.maxUses}` },
              {
                title: "到期时间",
                render: (_, invite) =>
                  invite.expiresAt ? new Date(invite.expiresAt).toLocaleString() : "长期",
              },
              {
                title: "状态",
                width: 72,
                render: (_, invite) => (
                  <Tag color={invite.status === "active" ? "green" : undefined}>
                    {INVITE_STATUS[invite.status]}
                  </Tag>
                ),
              },
              {
                title: "操作",
                width: 56,
                align: "center",
                render: (_, invite) => (
                  <Popconfirm
                    title={`删除 #${invite.id}？`}
                    okText="删除"
                    cancelText="取消"
                    okButtonProps={{ danger: true }}
                    onConfirm={() => void removeInvite(invite.id)}
                  >
                    <Button
                      size="small"
                      type="text"
                      danger
                      icon={<DeleteOutlined />}
                      loading={deletingId === invite.id}
                      aria-label="删除"
                    />
                  </Popconfirm>
                ),
              },
            ]}
          />
        )}
      </Flex>
    </Drawer>
  );
}
