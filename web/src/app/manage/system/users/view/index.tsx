"use client";

import React, { useState, useEffect } from "react";
import { Modal, Table, Button, Space, Pagination, Input, Select, Alert, Badge } from "antd";
import {
  AuditOutlined,
  PlusOutlined,
  ReloadOutlined,
  SearchOutlined,
  TeamOutlined,
} from "@ant-design/icons";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { useManagePermission } from "@/lib/manage-permission";
import ManagePageHeader from "@/app/manage/components/page-header";
import { ContentFilterBar, ContentSectionCard } from "@/app/manage/components/content-shell";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { resolveSubscriptionMode } from "@/lib/subscription-mode";
import { useUserList } from "./use-user-list";
import { SubscriptionRequestsTab } from "./subscription-requests-tab";
import { RenewSubscriptionModal } from "./account-actions";
import { buildAccountColumns } from "./account-columns";
import { Status, Role, type AccountRow, type AccountForm } from "./account-types";
import { ViewerDevices } from "@/components/common/ViewerDevices";
import { ViewerSubscription } from "./viewer-subscription";
import { UserDrawer } from "./user-drawer";
import styles from "./index.module.less";

interface UsersPageViewProps {
  /** 嵌入系统设置 Tabs 时隐藏独立页头 */
  embedded?: boolean;
  /** 默认激活的标签页 */
  initialTab?: "accounts" | "requests";
}

export default function UsersPageView({ embedded = false, initialTab = "accounts" }: UsersPageViewProps) {
  const {
    data,
    total,
    current,
    pageSize,
    inputValue,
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

  const { isAdmin, canWrite, currentUser: layoutUser } = useManagePermission();
  const { config: siteConfig } = useSiteConfig();
  const { message } = useAppMessage();
  const [modal, contextHolder] = Modal.useModal();

  const currentUser = (layoutUser as AccountRow | null) ?? null;
  const [saving, setSaving] = useState(false);
  const [deviceUser, setDeviceUser] = useState<{ id: number }>();
  const [subscriptionUser, setSubscriptionUser] = useState<{
    id: number;
    userName: string;
    status: number;
    isAdmin?: boolean;
  } | null>(null);
  const [renewUser, setRenewUser] = useState<{ id: number; userName: string; expiresAt: string } | null>(null);
  const [renewDays, setRenewDays] = useState<7 | 30 | 90 | 0>(30);
  const [renewing, setRenewing] = useState(false);
  const [activeTab, setActiveTab] = useState<"accounts" | "requests">(initialTab);
  const [pendingRequestCount, setPendingRequestCount] = useState(0);
  const [isModalOpen, setIsModalOpen] = useState(false);
  const [editingUser, setEditingUser] = useState<AccountRow | null>(null);

  useEffect(() => {
    setActiveTab(initialTab);
  }, [initialTab]);

  const isAccountMode = resolveSubscriptionMode(siteConfig) === "account";
  const showRequestsTab = isAdmin && isAccountMode;

  useEffect(() => {
    if (!showRequestsTab) {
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
        // 忽略角标读取异常
      });
  }, [showRequestsTab]);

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
        message.success("已删除");
        void fetchData();
      } else {
        message.error(resp.msg || "删除失败");
      }
    } catch {
      message.error("删除失败");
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
      message.error("续期失败");
    } finally {
      setRenewing(false);
    }
  };

  const handleSaveUser = async (values: AccountForm) => {
    const warnings: string[] = [];
    if (editingUser?.status === Status.Active && values.status === Status.Disabled) {
      warnings.push("确认禁用该账号？");
    }
    const relogin =
      editingUser?.id === currentUser?.id &&
      (values.password ||
        (editingUser?.builtin &&
          (values.email ?? "").trim().toLowerCase() !== (editingUser.email ?? "").trim().toLowerCase()));
    if (relogin) {
      warnings.push("保存后需重新登录。");
    }
    if (
      warnings.length &&
      !(await modal.confirm({
        title: "确认保存？",
        content: warnings.join(" "),
        okText: "确认",
        cancelText: "取消",
      }))
    ) {
      return;
    }
    setSaving(true);
    try {
      const payload = editingUser ? { ...values, id: editingUser.id } : values;
      const resp = await ApiPost("/manage/user/save", payload);
      if (resp.code === 0) {
        if (relogin) {
          window.location.assign("/login?redirect=" + encodeURIComponent(location.pathname + location.search));
          return;
        }
        message.success(editingUser ? "已更新" : "已新增");
        setIsModalOpen(false);
        void fetchData();
      } else {
        message.error(resp.msg || "操作失败");
      }
    } catch {
      message.error("保存失败");
    } finally {
      setSaving(false);
    }
  };

  const columns = buildAccountColumns({
    currentUser,
    isAccountMode,
    onEdit: handleEdit,
    onSubscription: setSubscriptionUser,
    onRenew: (record) => {
      setRenewDays(30);
      setRenewUser({
        id: record.id,
        userName: record.userName,
        expiresAt: record.subscriptionExpiresAt!,
      });
    },
    onDevices: setDeviceUser,
    onDisable: (record) =>
      modal.confirm({
        title: "确认禁用该账号？",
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
            message.error("禁用失败");
          }
        },
      }),
    onRemove: (record) =>
      modal.confirm({
        title: "确认删除该账号？",
        okText: "删除",
        cancelText: "取消",
        okButtonProps: { danger: true },
        onOk: () => handleDelete(record.id),
      }),
  });

  const showingRequests = showRequestsTab && activeTab === "requests";

  return (
    <div className={styles.pageStack}>
      {contextHolder}
      {deviceUser && <ViewerDevices managed account={deviceUser} onClose={() => setDeviceUser(undefined)} />}

      {!embedded && (
        <ManagePageHeader
          title="用户账号"
          actions={
            !showingRequests ? (
              <Space wrap>
                <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void fetchData()}>
                  刷新
                </Button>
                <Button type="primary" icon={<PlusOutlined />} onClick={handleAdd} disabled={!canWrite}>
                  新增账号
                </Button>
              </Space>
            ) : undefined
          }
        />
      )}

      {showRequestsTab && (
        <div className={styles.tabBar} role="tablist" aria-label="用户账号分类">
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "accounts"}
            className={`${styles.tabItem} ${activeTab === "accounts" ? styles.tabItemActive : ""}`}
            onClick={() => setActiveTab("accounts")}
          >
            <span className={styles.tabIcon}>
              <TeamOutlined />
            </span>
            <span>账号列表</span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "requests"}
            className={`${styles.tabItem} ${activeTab === "requests" ? styles.tabItemActive : ""}`}
            onClick={() => setActiveTab("requests")}
          >
            <span className={styles.tabIcon}>
              <AuditOutlined />
            </span>
            <span>订阅申请</span>
            {pendingRequestCount > 0 && <Badge count={pendingRequestCount} size="small" />}
          </button>
        </div>
      )}

      {showingRequests ? (
        <SubscriptionRequestsTab
          onPendingChange={setPendingRequestCount}
          onReviewed={() => void fetchData()}
        />
      ) : (
        <>
          <ContentFilterBar
            lead={
              <>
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
                  style={{ width: 120 }}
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
                  style={{ width: 112 }}
                />
                <Input
                  placeholder="搜索用户名"
                  value={inputValue}
                  onChange={handleInputChange}
                  onPressEnter={() => handleSearch(inputValue)}
                  style={{ width: 240 }}
                  allowClear
                />
                <Button type="primary" icon={<SearchOutlined />} onClick={() => handleSearch(inputValue)}>
                  搜索
                </Button>
                <Button icon={<ReloadOutlined />} onClick={handleReset}>
                  重置
                </Button>
              </>
            }
          />

          <ContentSectionCard
            icon={<TeamOutlined />}
            title="账号列表"
            count={total}
            actions={
              embedded ? (
                <Button type="primary" size="small" icon={<PlusOutlined />} onClick={handleAdd} disabled={!canWrite}>
                  新增账号
                </Button>
              ) : undefined
            }
            footer={
              total > 0 ? (
                <Pagination
                  size="small"
                  current={current}
                  pageSize={pageSize}
                  total={total}
                  showSizeChanger
                  pageSizeOptions={[10, 20, 50, 100]}
                  showTotal={(count) => `共 ${count} 条`}
                  onChange={(page, size) => {
                    setCurrent(page);
                    setPageSize(size);
                  }}
                />
              ) : null
            }
          >
            {loadFailed ? (
              <div className={styles.errorBlock}>
                <Alert
                  type="error"
                  showIcon
                  title="加载失败"
                  action={
                    <Button size="small" onClick={() => void fetchData()}>
                      重试
                    </Button>
                  }
                />
              </div>
            ) : (
              <Table
                columns={columns}
                dataSource={data}
                rowKey="id"
                loading={loading}
                size="middle"
                pagination={false}
                scroll={{ x: "max-content" }}
              />
            )}
          </ContentSectionCard>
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
      <RenewSubscriptionModal
        renewUser={renewUser}
        renewDays={renewDays}
        renewing={renewing}
        onChangeDays={setRenewDays}
        onOk={() => void handleRenew()}
        onCancel={() => setRenewUser(null)}
      />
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
