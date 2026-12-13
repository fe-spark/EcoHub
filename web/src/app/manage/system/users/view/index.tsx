"use client";

import React, { useState, useEffect, useCallback } from "react";
import {
  Table,
  Button,
  Space,
  Modal,
  Dropdown,
  Pagination,
  Input,
  Select,
  Tag,
  Popconfirm,
  Avatar,
  Alert,
  Typography,
} from "antd";
import {
  UserOutlined,
  PlusOutlined,
  EditOutlined,
  CrownOutlined,
  CheckCircleOutlined,
  StopOutlined,
  SearchOutlined,
  ReloadOutlined,
} from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import ManagePageHeader from "@/app/manage/components/page-header";
import { useUserList } from "./use-user-list";
import { SubscriptionPolicy } from "./subscription-policy";
import { Retention } from "./retention";
import { Status, type AccountRow, type AccountForm } from "./account-types";
import { ViewerDevices } from "@/components/common/ViewerDevices";
import { ViewerRegistration } from "./viewer-registration";
import { ViewerSubscription } from "./viewer-subscription";
import { UserDrawer } from "./user-drawer";
import styles from "./index.module.less";

const { Text } = Typography;
const registrationSourceLabels: Record<string, string> = {
  admin: "后台创建",
  public: "公开注册",
  invite: "邀请码注册",
  approval: "审核注册",
};

interface UsersPageViewProps {
  /** 嵌入系统设置 Tabs 时隐藏独立页头 */
  embedded?: boolean;
}

export default function UsersPageView({ embedded = false }: UsersPageViewProps) {
  const {
    data,
    total,
    current,
    pageSize,
    inputValue,
    searchKeyword,
    roleFilter,
    statusFilter,
    setRoleFilter,
    setStatusFilter,
    setInputValue,
    setSearchKeyword,
    setCurrent,
    setPageSize,
    handleSearch,
    handleReset,
    handleInputChange,
    fetchData,
    pendingCount,
    loadFailed,
    loading,
  } = useUserList();
  const [saving, setSaving] = useState(false);
  const [currentUser, setCurrentUser] = useState<AccountRow | null>(null);
  const [registrationOpen, setRegistrationOpen] = useState(false);
  const [deviceUser, setDeviceUser] = useState<{ id: number; deviceLimit: number }>();
  const [rejectId, setRejectId] = useState<number>();
  const [reason, setReason] = useState("");
  const [modal, contextHolder] = Modal.useModal();
  const [subscriptionUser, setSubscriptionUser] = useState<{
    id: number;
    userName: string;
    status: number;
  } | null>(null);

  const [isModalOpen, setIsModalOpen] = useState(false);
  const [editingUser, setEditingUser] = useState<AccountRow | null>(null);
  const { message } = useAppMessage();

  const fetchCurrentUser = useCallback(async () => {
    try {
      const resp = await ApiGet("/manage/user/info");
      if (resp.code === 0) {
        setCurrentUser(resp.data);
      }
    } catch (error) {
      console.error("Fetch current user info error:", error);
    }
  }, []);

  useEffect(() => {
    void fetchCurrentUser();
  }, [fetchCurrentUser]);

  const isAdmin = Boolean(currentUser?.isAdmin);
  const handleAdd = () => {
    setEditingUser(null);
    setIsModalOpen(true);
  };

  const handleEdit = (record: AccountRow) => {
    setEditingUser(record);
    setIsModalOpen(true);
  };

  const handleDelete = async (id: number) => {
    try {
      const resp = await ApiPost("/manage/user/delete", { ids: [id] });
      if (resp.code === 0) {
        message.success("账号删除成功");
        fetchData();
      } else {
        message.error(resp.msg || "删除失败");
      }
    } catch (error) {
      message.error("账号删除失败，请重试");
    }
  };

  const handleReview = async (id: number, approve: boolean) => {
    try {
      const response = await ApiPost(`/manage/viewer/registrations/${id}/review`, {
        approve,
        reason: approve ? "" : reason,
      });
      if (response.code !== 0) {
        message.error(response.msg);
        return;
      }
      setRejectId(undefined);
      setReason("");
      message.success(approve ? "已通过注册申请" : "已拒绝注册申请");

      void fetchData();
    } catch {
      message.error("处理申请失败，请重试");
    }
  };

  const handleSaveUser = async (values: AccountForm) => {
    const warnings: string[] = [];
    if (editingUser?.status === Status.Active && values.status === Status.Disabled)
      warnings.push("禁用会退出全部设备，并永久撤销该账号的订阅链接。");
    if (editingUser && values.deviceLimit < editingUser.deviceLimit)
      warnings.push("超过新上限的设备将按登录时间从早到晚退出。");
    const relogin =
      editingUser?.id === currentUser?.id &&
      (values.password || (editingUser?.builtin && (values.email ?? "") !== (editingUser.email ?? "")));
    if (relogin) warnings.push("保存后所有设备都需要重新登录。");
    if (
      warnings.length &&
      !(await modal.confirm({
        title: "确认修改账号？",
        content: warnings.join(" "),
        okText: "确认保存",
        cancelText: "取消",
      }))
    )
      return;
    setSaving(true);
    try {
      const payload = editingUser ? { ...values, id: editingUser.id } : values;
      const resp = await ApiPost("/manage/user/save", payload);
      if (resp.code === 0) {
        if (relogin) {
          window.location.assign("/login?redirect=" + encodeURIComponent(location.pathname + location.search));
          return;
        }
        message.success(editingUser ? "账号信息更新成功" : "新增账号成功");
        setIsModalOpen(false);
        fetchData();
      } else {
        message.error(resp.msg || "操作失败");
      }
    } catch (error) {
      message.error("账号保存失败，请重试");
    } finally {
      setSaving(false);
    }
  };

  const columns: ColumnsType<AccountRow> = [
    {
      title: "ID",
      dataIndex: "id",
      key: "id",
      width: 80,
      fixed: "left",
      align: "center",
      render: (value: number) => <Tag color="purple">{value}</Tag>,
    },
    {
      title: "用户账户",
      dataIndex: "userName",
      key: "userName",
      align: "left",
      render: (text: string, record: AccountRow) => (
        <div className={styles.userCell}>
          <Avatar
            src={record.avatar?.trim() && record.avatar !== "empty" ? record.avatar.trim() : null}
            icon={<UserOutlined />}
            style={{ backgroundColor: record.isAdmin ? "#f5222d" : "#1677ff" }}
          />
          <div className={styles.userInfo}>
            <span className={styles.userName}>{text}</span>
            {record.nickName ? <span className={styles.userMeta}>{record.nickName}</span> : null}
          </div>
        </div>
      ),
    },
    {
      title: "身份角色",
      dataIndex: "roleName",
      key: "roleName",
      align: "center",
      render: (_: string, record: AccountRow) => {
        if (record.isAdmin) {
          return (
            <Tag color="gold" icon={<CrownOutlined />}>
              {record.builtin ? "超级管理员" : "管理员"}
            </Tag>
          );
        }
        return <Tag color="green">普通用户</Tag>;
      },
    },
    {
      title: "邮箱地址",
      dataIndex: "email",
      key: "email",
      align: "left",
      render: (text: string) => text || <Text type="secondary">-</Text>,
    },
    {
      title: "注册时间",
      dataIndex: "createdAt",
      render: (value?: string) => (value ? new Date(value).toLocaleString() : "—"),
    },
    {
      title: "账号来源",
      dataIndex: "registrationSource",
      render: (value: string) => registrationSourceLabels[value] ?? "旧记录",
    },
    {
      title: "最近登录",
      dataIndex: "lastLoginAt",
      render: (value?: string) => (value ? new Date(value).toLocaleString() : "—"),
    },
    {
      title: "账号状态",
      dataIndex: "status",
      key: "status",
      align: "center",
      render: (status: number) =>
        status === Status.Pending ? (
          <Tag color="gold">待审核</Tag>
        ) : status === Status.Rejected ? (
          <Tag color="error">申请未通过</Tag>
        ) : (
          <Tag
            color={status === Status.Active ? "success" : "error"}
            icon={status === Status.Active ? <CheckCircleOutlined /> : <StopOutlined />}
          >
            {status === Status.Active ? "启用" : "禁用"}
          </Tag>
        ),
    },
    {
      title: "操作",
      key: "action",
      fixed: "right",
      align: "center",
      render: (_, record) => (
        <AccountActions
          record={record}
          current={currentUser}
          edit={() => handleEdit(record)}
          review={(approve) => (approve ? handleReview(record.id, true) : setRejectId(record.id))}
          subscription={() => setSubscriptionUser(record)}
          devices={() => setDeviceUser(record)}
          disable={() =>
            modal.confirm({
              title: "禁用该账号？",
              content: "会退出全部设备，并永久撤销此账号的订阅链接。",
              okText: "禁用",
              cancelText: "取消",
              onOk: async () => {
                const response = await ApiPost("/manage/user/save", { id: record.id, status: 1 });
                if (response.code) {
                  message.error(response.msg);
                  return;
                }
                void fetchData();
              },
            })
          }
          remove={() =>
            modal.confirm({
              title: "删除该账号？",
              content: "观看历史、收藏和订阅链接将被删除，无法恢复。",
              okText: "删除",
              cancelText: "取消",
              onOk: () => handleDelete(record.id),
            })
          }
        />
      ),
    },
  ];

  return (
    <div className={styles.pageStack}>
      {contextHolder}
      {deviceUser && <ViewerDevices managed account={deviceUser} onClose={() => setDeviceUser(undefined)} />}
      <Modal
        open={rejectId !== undefined}
        title="拒绝这个注册申请？"
        okText="拒绝"
        cancelText="取消"
        okButtonProps={{ danger: true }}
        onCancel={() => {
          setRejectId(undefined);
          setReason("");
        }}
        onOk={() => rejectId && handleReview(rejectId, false)}
      >
        <p>申请人登录时可查看原因，未通过的申请按数据管理设置保留。</p>
        <Input.TextArea
          placeholder="拒绝原因（选填）"
          maxLength={200}
          showCount
          value={reason}
          onChange={(event) => setReason(event.target.value)}
        />
      </Modal>
      {embedded ? null : <ManagePageHeader title="用户账号" description="管理账号、注册方式和权限。" />}

      <div className={styles.filterBar}>
        <div className={styles.filterLeft}>
          <Space size={8} wrap>
            <Select
              placeholder="全部角色"
              aria-label="按角色筛选"
              value={roleFilter}
              onChange={(value) => {
                setRoleFilter(value);
                setCurrent(1);
              }}
              options={[
                { value: -1, label: "全部角色" },
                { value: 1, label: "管理员" },
                { value: 3, label: "普通用户" },
              ]}
              style={{ width: 130 }}
            />
            <Select
              placeholder="全部状态"
              aria-label="按状态筛选"
              value={statusFilter}
              onChange={(value) => {
                setStatusFilter(value);
                setCurrent(1);
              }}
              options={[
                { value: -1, label: "全部状态" },
                { value: 0, label: "启用" },
                { value: 1, label: "禁用" },
                { value: 2, label: "待审核" },
                { value: 3, label: "申请未通过" },
              ]}
              style={{ width: 120 }}
            />
            <Input
              placeholder="搜索用户名"
              value={inputValue}
              onChange={handleInputChange}
              onPressEnter={() => handleSearch(inputValue)}
              className={styles.searchInput}
              allowClear
            />
            <Button type="primary" icon={<SearchOutlined />} onClick={() => handleSearch(inputValue)}>
              搜索
            </Button>
            <Button icon={<ReloadOutlined />} onClick={handleReset}>
              重置
            </Button>
            {isAdmin && (
              <Button
                type={statusFilter === Status.Pending ? "primary" : "default"}
                onClick={() => {
                  setInputValue("");
                  setSearchKeyword("");
                  setRoleFilter(-1);
                  setStatusFilter(2);
                  setCurrent(1);

                  if (statusFilter === Status.Pending && !searchKeyword && roleFilter === -1 && current === 1)
                    void fetchData();
                }}
              >
                {pendingCount === null ? "待审核" : `待审核（${pendingCount}）`}
              </Button>
            )}
          </Space>
        </div>
      </div>

      {loadFailed && (
        <Alert
          type="error"
          title="无法读取账号列表"
          action={<Button onClick={() => void fetchData()}>重试</Button>}
        />
      )}
      <Table
        columns={columns}
        dataSource={data}
        rowKey="id"
        loading={loading}
        size="middle"
        pagination={false}
        scroll={{ x: "max-content" }}
        title={() => (
          <div className={styles.tableHeader}>
            <div className={styles.tableTitle}>账号列表</div>
            <div className={styles.tableActions}>
              {isAdmin && (
                <>
                  <SubscriptionPolicy />
                  <Retention refresh={() => void fetchData()} />
                </>
              )}
              {currentUser?.isAdmin && <Button onClick={() => setRegistrationOpen(true)}>注册与邀请码</Button>}
              <Button type="primary" icon={<PlusOutlined />} onClick={handleAdd} disabled={!currentUser?.canWrite}>
                新增账号
              </Button>
            </div>
          </div>
        )}
        footer={() => (
          <div className={styles.pagination}>
            <Pagination
              current={current}
              pageSize={pageSize}
              total={total}
              showSizeChanger
              pageSizeOptions={[10, 20, 50, 100]}
              showTotal={(total) => `共 ${total} 条`}
              onChange={(page, size) => {
                setCurrent(page);
                setPageSize(size);
              }}
            />
          </div>
        )}
      />

      {currentUser?.isAdmin && (
        <ViewerRegistration open={registrationOpen} onClose={() => setRegistrationOpen(false)} />
      )}
      {subscriptionUser && (
        <ViewerSubscription user={subscriptionUser} onClose={() => setSubscriptionUser(null)} />
      )}
      <UserDrawer
        open={isModalOpen}
        editingUser={editingUser}
        currentUser={currentUser}
        loading={saving}
        onOk={handleSaveUser}
        onCancel={() => setIsModalOpen(false)}
      />
    </div>
  );
}

function AccountActions({
  record,
  current,
  review,
  edit,
  devices,
  disable,
  remove,
  subscription,
}: {
  record: AccountRow;
  current: AccountRow | null;
  review: (approve: boolean) => void;
  edit: () => void;
  devices: () => void;
  disable: () => void;
  remove: () => void;
  subscription: () => void;
}) {
  if (!current?.isAdmin || (record.isAdmin && !current.builtin && current.id !== record.id)) return null;
  if (record.status === Status.Pending)
    return (
      <Space>
        <Popconfirm title="通过这个注册申请？" onConfirm={() => review(true)} okText="通过" cancelText="取消">
          <Button type="link" size="small">
            通过
          </Button>
        </Popconfirm>
        <Button type="link" size="small" danger onClick={() => review(false)}>
          拒绝
        </Button>
      </Space>
    );
  if (record.status === Status.Rejected)
    return (
      <Button type="link" danger onClick={remove}>
        删除
      </Button>
    );
  const other = !record.builtin && current.id !== record.id;
  return (
    <Space size={4}>
      <Button type="link" size="small" icon={<EditOutlined />} onClick={edit}>
        编辑
      </Button>
      {record.status === Status.Active && (
        <Button type="link" size="small" onClick={subscription}>
          订阅链接
        </Button>
      )}
      <Dropdown
        trigger={["click"]}
        menu={{
          items: [
            { key: "devices", label: "登录设备", onClick: devices },
            ...(other && record.status === Status.Active
              ? [{ key: "disable", label: "禁用", onClick: disable }]
              : []),
            ...(other ? [{ key: "delete", label: "删除", danger: true, onClick: remove }] : []),
          ],
        }}
      >
        <Button type="text" size="small">
          更多
        </Button>
      </Dropdown>
    </Space>
  );
}
