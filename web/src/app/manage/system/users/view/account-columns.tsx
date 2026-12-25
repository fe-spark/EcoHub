import React from "react";
import { Avatar, Tag, Typography } from "antd";
import { CheckCircleOutlined, CrownOutlined, StopOutlined, UserOutlined } from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import dayjs from "dayjs";
import { AccountActions } from "./account-actions";
import { Role, Status, type AccountRow } from "./account-types";
import styles from "./index.module.less";

const { Text } = Typography;

const registrationSourceLabels: Record<string, string> = {
  admin: "后台创建",
  public: "公开注册",
  invite: "邀请码注册",
};

interface BuildAccountColumnsOptions {
  currentUser: AccountRow | null;
  isAccountMode: boolean;
  onEdit: (record: AccountRow) => void;
  onSubscription: (record: AccountRow) => void;
  onRenew: (record: AccountRow) => void;
  onDevices: (record: AccountRow) => void;
  onDisable: (record: AccountRow) => void;
  onRemove: (record: AccountRow) => void;
}

export function buildAccountColumns({
  currentUser,
  isAccountMode,
  onEdit,
  onSubscription,
  onRenew,
  onDevices,
  onDisable,
  onRemove,
}: BuildAccountColumnsOptions): ColumnsType<AccountRow> {
  return [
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
      title: "用户账号",
      dataIndex: "userName",
      key: "userName",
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
      title: "角色",
      dataIndex: "roleName",
      key: "roleName",
      align: "center",
      width: 118,
      render: (_: string, record: AccountRow) => {
        if (record.isAdmin) {
          return (
            <Tag color="gold" icon={<CrownOutlined />} style={{ margin: 0 }}>
              {record.builtin ? "超级管理员" : "管理员"}
            </Tag>
          );
        }
        if (record.isVisitor || record.role === Role.Visitor) {
          return <Tag color="blue" style={{ margin: 0 }}>访客</Tag>;
        }
        return <Tag color="green" style={{ margin: 0 }}>普通用户</Tag>;
      },
    },
    {
      title: "邮箱",
      dataIndex: "email",
      key: "email",
      render: (text: string) => text || <Text type="secondary">-</Text>,
    },
    {
      title: "注册时间",
      dataIndex: "createdAt",
      width: 152,
      render: (value?: string) => (value ? dayjs(value).format("YYYY-MM-DD HH:mm") : "—"),
    },
    {
      title: "来源",
      dataIndex: "registrationSource",
      width: 108,
      render: (value: string) => registrationSourceLabels[value] ?? "旧记录",
    },
    {
      title: "最近登录",
      dataIndex: "lastLoginAt",
      width: 152,
      render: (value?: string) => (value ? dayjs(value).format("YYYY-MM-DD HH:mm") : "—"),
    },
    {
      title: "状态",
      dataIndex: "status",
      key: "status",
      align: "center",
      width: 96,
      render: (status: number) => (
        <Tag
          color={status === Status.Active ? "success" : "error"}
          icon={status === Status.Active ? <CheckCircleOutlined /> : <StopOutlined />}
          style={{ margin: 0 }}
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
          edit={() => onEdit(record)}
          subscription={() => onSubscription(record)}
          renew={record.subscriptionExpiresAt ? () => onRenew(record) : undefined}
          devices={() => onDevices(record)}
          disable={() => onDisable(record)}
          remove={() => onRemove(record)}
        />
      ),
    },
  ];
}
