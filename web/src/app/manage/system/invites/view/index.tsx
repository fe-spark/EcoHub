"use client";

import React, { useCallback, useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import {
  Alert,
  Button,
  Form,
  InputNumber,
  Modal,
  Pagination,
  Popconfirm,
  Select,
  Space,
  Table,
  Tag,
  Typography,
} from "antd";
import type { ColumnsType } from "antd/es/table";
import {
  CopyOutlined,
  DeleteOutlined,
  PlusOutlined,
  ReloadOutlined,
  UserAddOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { ContentPageShell, ContentSectionCard } from "@/app/manage/components/content-shell";
import { ApiDelete, ApiGet, ApiPost } from "@/lib/client-api";
import { useManagePermission } from "@/lib/manage-permission";
import { copyTextToClipboard } from "@/lib/provide-url";
import { useAppMessage } from "@/lib/useAppMessage";
import styles from "./index.module.less";

type RegistrationMode = "closed" | "public" | "invite";
type Expiry = "day" | "week" | "month" | "never";
type InviteStatus = "active" | "used" | "expired" | "revoked";

interface Invite {
  id: number;
  code: string;
  maxUses: number;
  uses: number;
  status: InviteStatus;
  expiresAt: string | null;
}

interface GenerateFormValues {
  expiry: Expiry;
  maxUses: number;
}

const PAGE_SIZE = 10;

const EXPIRY_OPTIONS: { value: Expiry; label: string }[] = [
  { value: "day", label: "1 天" },
  { value: "week", label: "7 天" },
  { value: "month", label: "30 天" },
  { value: "never", label: "长期" },
];

const INVITE_STATUS_META: Record<InviteStatus, { label: string; color: string }> = {
  active: { label: "可用", color: "success" },
  used: { label: "已用完", color: "default" },
  expired: { label: "已过期", color: "warning" },
  revoked: { label: "已失效", color: "error" },
};

export default function InvitesPageView() {
  const router = useRouter();
  const { message } = useAppMessage();
  const { canWrite } = useManagePermission();

  const [mode, setMode] = useState<RegistrationMode | null>(null);
  const [modalOpen, setModalOpen] = useState(false);
  const [generating, setGenerating] = useState(false);
  const [form] = Form.useForm<GenerateFormValues>();

  const [page, setPage] = useState(1);
  const [invites, setInvites] = useState<{ list: Invite[]; total: number }>({ list: [], total: 0 });
  const [loadingList, setLoadingList] = useState(false);
  const [listError, setListError] = useState(false);
  const [deletingId, setDeletingId] = useState<number | null>(null);

  const loadMode = useCallback(async () => {
    try {
      const response = await ApiGet<{ registrationMode: RegistrationMode }>("/manage/viewer/settings");
      if (response.code === 0) setMode(response.data.registrationMode);
    } catch {
      // 忽略状态读取异常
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
    void loadMode();
  }, [loadMode]);

  useEffect(() => {
    void loadInvites(page);
  }, [page, loadInvites]);

  const copyCode = async (code: string) => {
    if (await copyTextToClipboard(code)) {
      message.success("已复制");
    } else {
      message.warning("复制失败");
    }
  };

  const openGenerateModal = () => {
    form.setFieldsValue({ expiry: "week", maxUses: 1 });
    setModalOpen(true);
  };

  const handleGenerate = async () => {
    if (generating) return;
    try {
      const values = await form.validateFields();
      setGenerating(true);
      const days: Record<Exclude<Expiry, "never">, number> = { day: 1, week: 7, month: 30 };
      const expiresAt =
        values.expiry === "never"
          ? null
          : dayjs().add(days[values.expiry] + 1, "day").startOf("day").toISOString();
      const result = await ApiPost<Invite>("/manage/viewer/invites", {
        maxUses: values.maxUses || 1,
        expiresAt,
      });
      if (result.code !== 0) throw new Error(result.msg);
      setModalOpen(false);
      if (page === 1) {
        void loadInvites(1);
      } else {
        setPage(1);
      }
      message.success("已生成");
    } catch (error) {
      if (error && typeof error === "object" && "errorFields" in error) return;
      message.error(error instanceof Error ? error.message : "生成失败");
    } finally {
      setGenerating(false);
    }
  };

  const removeInvite = async (id: number) => {
    setDeletingId(id);
    try {
      const response = await ApiDelete(`/manage/viewer/invites/${id}`);
      if (response.code !== 0) throw new Error(response.msg);
      if (invites.list.length === 1 && page > 1) {
        setPage(page - 1);
      } else {
        void loadInvites(page);
      }
      message.success("已删除");
    } catch (error) {
      message.error(error instanceof Error ? error.message : "删除失败");
    } finally {
      setDeletingId(null);
    }
  };

  const columns: ColumnsType<Invite> = [
    {
      title: "邀请码",
      dataIndex: "code",
      width: 180,
      render: (code: string) =>
        code ? (
          <Typography.Text className={styles.codeText}>{code}</Typography.Text>
        ) : (
          <Typography.Text type="secondary">-</Typography.Text>
        ),
    },
    {
      title: "使用次数",
      width: 120,
      render: (_, invite) => `${invite.uses} / ${invite.maxUses}`,
    },
    {
      title: "到期时间",
      dataIndex: "expiresAt",
      width: 180,
      render: (val: string | null) => (val ? dayjs(val).format("YYYY-MM-DD HH:mm") : "长期"),
    },
    {
      title: "状态",
      dataIndex: "status",
      width: 100,
      render: (status: InviteStatus) => {
        const meta = INVITE_STATUS_META[status] ?? { label: status, color: "default" };
        return (
          <Tag color={meta.color} style={{ margin: 0 }}>
            {meta.label}
          </Tag>
        );
      },
    },
    {
      title: "操作",
      key: "action",
      width: 160,
      fixed: "right",
      align: "center",
      render: (_, invite) => (
        <Space size={4} wrap={false}>
          <Button
            type="link"
            size="small"
            icon={<CopyOutlined />}
            disabled={!invite.code}
            onClick={() => void copyCode(invite.code)}
          >
            复制
          </Button>
          <Popconfirm
            title="确认删除该邀请码？"
            okText="删除"
            cancelText="取消"
            okButtonProps={{ danger: true }}
            disabled={!canWrite}
            onConfirm={() => void removeInvite(invite.id)}
          >
            <Button
              type="link"
              size="small"
              danger
              icon={<DeleteOutlined />}
              loading={deletingId === invite.id}
              disabled={!canWrite}
            >
              删除
            </Button>
          </Popconfirm>
        </Space>
      ),
    },
  ];

  return (
    <ContentPageShell
      title="我的邀请"
      headerActions={
        <Space wrap>
          <Button
            icon={<ReloadOutlined />}
            loading={loadingList}
            onClick={() => {
              void loadMode();
              void loadInvites(page);
            }}
          >
            刷新
          </Button>
          <Button
            type="primary"
            icon={<PlusOutlined />}
            disabled={!canWrite}
            onClick={openGenerateModal}
          >
            生成邀请码
          </Button>
        </Space>
      }
    >
      {mode && mode !== "invite" && (
        <Alert
          type="warning"
          showIcon
          title="未开启邀请码注册"
          action={
            <Button
              type="link"
              size="small"
              onClick={() => router.push("/manage/system/website?tab=access")}
            >
              前往访问控制
            </Button>
          }
        />
      )}

      <ContentSectionCard
        icon={<UserAddOutlined />}
        title="邀请码列表"
        count={invites.total}
        footer={
          invites.total > 0 ? (
            <Pagination
              size="small"
              current={page}
              pageSize={PAGE_SIZE}
              total={invites.total}
              showSizeChanger={false}
              showTotal={(total) => `共 ${total} 条`}
              onChange={setPage}
            />
          ) : null
        }
      >
        {listError ? (
          <div className={styles.errorBlock}>
            <Alert
              type="error"
              showIcon
              title="加载失败"
              action={
                <Button size="small" onClick={() => void loadInvites(page)}>
                  重试
                </Button>
              }
            />
          </div>
        ) : (
          <Table<Invite>
            rowKey="id"
            size="middle"
            dataSource={invites.list}
            loading={loadingList}
            columns={columns}
            pagination={false}
            locale={{ emptyText: "暂无邀请码" }}
            scroll={{ x: "max-content" }}
          />
        )}
      </ContentSectionCard>

      <Modal
        open={modalOpen}
        title="生成邀请码"
        okText="生成"
        cancelText="取消"
        confirmLoading={generating}
        destroyOnHidden
        width={420}
        onCancel={() => setModalOpen(false)}
        onOk={() => void handleGenerate()}
      >
        <Form<GenerateFormValues>
          form={form}
          layout="vertical"
          className={styles.modalForm}
          initialValues={{ expiry: "week", maxUses: 1 }}
        >
          <Form.Item name="expiry" label="有效期" rules={[{ required: true, message: "请选择有效期" }]}>
            <Select<Expiry> options={EXPIRY_OPTIONS} />
          </Form.Item>
          <Form.Item
            name="maxUses"
            label="可用次数"
            rules={[{ required: true, message: "请输入可用次数" }]}
          >
            <InputNumber min={1} max={1000} precision={0} suffix="次" style={{ width: "100%" }} />
          </Form.Item>
        </Form>
      </Modal>
    </ContentPageShell>
  );
}
