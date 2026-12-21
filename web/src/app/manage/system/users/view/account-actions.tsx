"use client";

import { Button, Dropdown, Modal, Segmented, Space, Typography } from "antd";
import {
  EditOutlined,
  FieldTimeOutlined,
  LinkOutlined,
  MoreOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { Status, type AccountRow } from "./account-types";

export function AccountActions({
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

export function RenewSubscriptionModal({
  renewUser,
  renewDays,
  renewing,
  onChangeDays,
  onOk,
  onCancel,
}: {
  renewUser: { id: number; userName: string; expiresAt: string } | null;
  renewDays: 7 | 30 | 90 | 0;
  renewing: boolean;
  onChangeDays: (days: 7 | 30 | 90 | 0) => void;
  onOk: () => void;
  onCancel: () => void;
}) {
  return (
    <Modal
      open={renewUser !== null}
      centered
      title={renewUser ? `${renewUser.userName} 订阅续期` : "订阅续期"}
      width={400}
      okText="确认续期"
      cancelText="取消"
      confirmLoading={renewing}
      onOk={onOk}
      onCancel={() => !renewing && onCancel()}
    >
      <Space orientation="vertical" size={12} style={{ display: "flex", paddingTop: 6 }}>
        {renewUser && (
          <Typography.Text type="secondary" style={{ fontSize: 13 }}>
            当前到期：{dayjs(renewUser.expiresAt).format("YYYY-MM-DD HH:mm")}
          </Typography.Text>
        )}
        <Segmented<7 | 30 | 90 | 0>
          block
          value={renewDays}
          disabled={renewing}
          onChange={onChangeDays}
          options={[
            { value: 7, label: "7 天" },
            { value: 30, label: "30 天" },
            { value: 90, label: "90 天" },
            { value: 0, label: "长期" },
          ]}
        />
      </Space>
    </Modal>
  );
}
