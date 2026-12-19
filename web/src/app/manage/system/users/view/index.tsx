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
  Avatar,
  Alert,
  Typography,
  Segmented,
  Tabs,
  Badge,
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
  LinkOutlined,
  MoreOutlined,
  FieldTimeOutlined,
} from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import ManagePageHeader from "@/app/manage/components/page-header";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { resolveSubscriptionMode } from "@/lib/subscription-mode";
import { useUserList } from "./use-user-list";
import { SubscriptionRequestsTab } from "./subscription-requests-tab";
import { Status, Role, type AccountRow, type AccountForm } from "./account-types";
import { ViewerDevices } from "@/components/common/ViewerDevices";
import { ViewerSubscription } from "./viewer-subscription";
import { UserDrawer } from "./user-drawer";
import styles from "./index.module.less";

const { Text } = Typography;
const registrationSourceLabels: Record<string, string> = {
  admin: "后台创建",
  public: "公开注册",
  invite: "邀请码注册",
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
    setCurrent,
    setPageSize,
    handleSearch,
    handleReset,
    handleInputChange,
    fetchData,
    loadFailed,
    loading,
  } = useUserList();
  const [saving, setSaving] = useState(false);
  const [currentUser, setCurrentUser] = useState<AccountRow | null>(null);
  const [deviceUser, setDeviceUser] = useState<{ id: number }>();
  const [modal, contextHolder] = Modal.useModal();
  const [subscriptionUser, setSubscriptionUser] = useState<{
    id: number;
    userName: string;
    status: number;
  } | null>(null);
  const [renewUser, setRenewUser] = useState<{
    id: number;
    userName: string;
    expiresAt: string;
  } | null>(null);
  const [renewDays, setRenewDays] = useState<7 | 30 | 90 | 0>(30);
  const [renewing, setRenewing] = useState(false);
  const [activeTab, setActiveTab] = useState<"accounts" | "requests">("accounts");
  const [pendingRequestCount, setPendingRequestCount] = useState(0);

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
  const { config: siteConfig } = useSiteConfig();
  const isAccountMode = resolveSubscriptionMode(siteConfig) === "account";

  useEffect(() => {
    if (!isAdmin || !isAccountMode) {
      setPendingRequestCount(0);
      return;
    }
    ApiGet<{ pendingCount?: number }>("/manage/viewer/subscription-requests", {
      status: "pending",
      current: 1,
      pageSize: 1,
    })
      .then((resp) => {
        if (resp.code === 0) setPendingRequestCount(resp.data?.pendingCount ?? 0);
      })
      .catch(() => {
        // 仅用于角标提示
      });
  }, [isAdmin, isAccountMode]);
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

  const handleRenew = async () => {
    if (!renewUser) return;
    setRenewing(true);
    try {
      const response = await ApiPost(`/manage/viewer/subscriptions/${renewUser.id}/renew`, {
        previousExpiry: renewUser.expiresAt,
        permanent: renewDays === 0,
        days: renewDays,
      });
      if (response.code !== 0) {
        message.error(response.msg || "续期失败");
        return;
      }
      setRenewUser(null);
      message.success("已续期");
      void fetchData();
    } catch {
      message.error("续期失败，请重试");
    } finally {
      setRenewing(false);
    }
  };

  const handleSaveUser = async (values: AccountForm) => {
    const warnings: string[] = [];
    if (editingUser?.status === Status.Active && values.status === Status.Disabled)
      warnings.push("禁用会退出全部设备，并永久撤销该账号的订阅链接。");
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
      render: (value: number) => (
        <Text type="secondary" style={{ fontVariantNumeric: "tabular-nums" }}>
          {value}
        </Text>
      ),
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
            style={
              record.isAdmin
                ? { backgroundColor: "rgba(250, 140, 22, 0.16)", color: "#fa8c16" }
                : { backgroundColor: "var(--ant-color-fill-tertiary)", color: "var(--ant-color-text-secondary)" }
            }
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
        if (record.isVisitor || record.role === Role.Visitor) {
          return <Tag color="blue">访客</Tag>;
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
      render: (status: number) => (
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
          showSubscription={isAccountMode}
          edit={() => handleEdit(record)}
          subscription={() => setSubscriptionUser(record)}
          renew={
            record.subscriptionExpiresAt
              ? () => {
                  setRenewDays(30);
                  setRenewUser({
                    id: record.id,
                    userName: record.userName,
                    expiresAt: record.subscriptionExpiresAt!,
                  });
                }
              : undefined
          }
          devices={() => setDeviceUser(record)}
          disable={() =>
            modal.confirm({
              title: "禁用该账号？",
              content: "会退出全部设备，并永久撤销此账号的订阅链接。",
              okText: "禁用",
              cancelText: "取消",
              onOk: async () => {
                try {
                  const response = await ApiPost("/manage/user/save", { id: record.id, status: 1 });
                  if (response.code) {
                    message.error(response.msg);
                    return;
                  }
                  void fetchData();
                } catch {
                  message.error("账号禁用失败，请重试");
                }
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
      {embedded ? null : <ManagePageHeader title="用户账号" description="管理账号和权限。" />}

      {isAdmin && isAccountMode && (
        <Tabs
          activeKey={activeTab}
          onChange={(key) => setActiveTab(key as "accounts" | "requests")}
          items={[
            { key: "accounts", label: "账号列表" },
            {
              key: "requests",
              label: (
                <Space size={6}>
                  <span>订阅申请</span>
                  {pendingRequestCount > 0 && <Badge count={pendingRequestCount} size="small" />}
                </Space>
              ),
            },
          ]}
        />
      )}

      {isAdmin && isAccountMode && activeTab === "requests" ? (
        <SubscriptionRequestsTab
          onPendingChange={setPendingRequestCount}
          onReviewed={() => void fetchData()}
        />
      ) : (
        <>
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
                { value: Role.Admin, label: "管理员" },
                { value: Role.Visitor, label: "访客" },
                { value: Role.Viewer, label: "普通用户" },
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
        </>
      )}

      {subscriptionUser && (
        <ViewerSubscription
          user={subscriptionUser}
          onClose={() => {
            setSubscriptionUser(null);
            void fetchData();
          }}
        />
      )}
      <Modal
        open={renewUser !== null}
        title={renewUser ? `${renewUser.userName} 订阅续期` : "订阅续期"}
        width={400}
        okText="确认续期"
        cancelText="取消"
        confirmLoading={renewing}
        onOk={() => void handleRenew()}
        onCancel={() => !renewing && setRenewUser(null)}
      >
        <Space orientation="vertical" size={12} style={{ display: "flex", paddingTop: 6 }}>
          {renewUser && (
            <Text type="secondary" style={{ fontSize: 13 }}>
              当前到期：{new Date(renewUser.expiresAt).toLocaleString()}
            </Text>
          )}
          <Segmented<7 | 30 | 90 | 0>
            block
            value={renewDays}
            disabled={renewing}
            onChange={setRenewDays}
            options={[
              { value: 7, label: "7 天" },
              { value: 30, label: "30 天" },
              { value: 90, label: "90 天" },
              { value: 0, label: "长期" },
            ]}
          />
        </Space>
      </Modal>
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
  showSubscription,
  edit,
  devices,
  disable,
  remove,
  subscription,
  renew,
}: {
  record: AccountRow;
  current: AccountRow | null;
  showSubscription: boolean;
  edit: () => void;
  devices: () => void;
  disable: () => void;
  remove: () => void;
  subscription: () => void;
  renew?: () => void;
}) {
  if (!current?.isAdmin || (record.isAdmin && !current.builtin && current.id !== record.id)) return null;
  const other = !record.builtin && current.id !== record.id;
  return (
    <Space size={2}>
      <Button type="text" size="small" icon={<EditOutlined />} onClick={edit}>
        编辑
      </Button>
      {showSubscription && record.status === Status.Active && (
        <Button type="text" size="small" icon={<LinkOutlined />} onClick={subscription}>
          {record.hasSubscription ? "订阅链接" : "生成订阅"}
        </Button>
      )}
      {showSubscription && record.status === Status.Active && record.hasSubscription && renew && (
        <Button type="text" size="small" icon={<FieldTimeOutlined />} onClick={renew}>
          续期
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
        <Button type="text" size="small" icon={<MoreOutlined />} aria-label="更多操作" />
      </Dropdown>
    </Space>
  );
}
