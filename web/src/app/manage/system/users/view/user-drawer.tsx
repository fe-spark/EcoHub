"use client";

import React, { useEffect } from "react";
import { Drawer, Form, Input, InputNumber, Select, Space, Button, Tag } from "antd";
import { UserOutlined, LockOutlined, MailOutlined, UserAddOutlined } from "@ant-design/icons";

import { Role, type AccountRow, type AccountForm } from "./account-types";
const { Option } = Select;

interface UserDrawerProps {
  open: boolean;
  editingUser: AccountRow | null;
  currentUser: AccountRow | null;
  loading: boolean;
  onOk: (values: AccountForm) => Promise<void>;
  onCancel: () => void;
}

export function UserDrawer({ open, editingUser, currentUser, loading, onOk, onCancel }: UserDrawerProps) {
  const [form] = Form.useForm<AccountForm>();
  const password = Form.useWatch("password", form);
  const role = Form.useWatch("role", form);
  const email = Form.useWatch("email", form);
  const canChangePassword = !editingUser?.builtin || editingUser.id === currentUser?.id;
  const needsOldPassword = Boolean(editingUser && (editingUser.isAdmin || role === Role.Admin));
  const updatingBuiltinEmail = Boolean(
    editingUser?.builtin && email !== undefined && email.trim().toLowerCase() !== (editingUser.email || "").trim().toLowerCase(),
  );

  useEffect(() => {
    if (open) {
      form.resetFields();
      if (editingUser) {
        form.setFieldsValue({
          userName: editingUser.userName,
          nickName: editingUser.nickName ?? "",
          email: editingUser.email || "",
          role: editingUser.role ?? (editingUser.isAdmin ? Role.Admin : Role.Viewer),
          status: editingUser.status ?? 0,
          deviceLimit: editingUser.deviceLimit ?? 4,
          password: "",
        });
      } else {
        form.setFieldsValue({
          userName: "",
          password: "",
          nickName: "",
          email: "",
          role: Role.Viewer,
          status: 0,
          deviceLimit: 4,
        });
      }
    }
  }, [open, editingUser, form]);

  const handleOk = async () => {
    try {
      const { confirmPassword: _confirmation, ...values } = await form.validateFields();
      await onOk({ ...values, email: values.email?.trim() });
    } catch {
      // 验证未通过
    }
  };

  return (
    <Drawer
      title={
        <Space>
          <UserAddOutlined style={{ color: "#1677ff" }} />
          <span>{editingUser ? "编辑账号" : "新增账号"}</span>
        </Space>
      }
      open={open}
      onClose={onCancel}
      size={520}
      destroyOnClose
      extra={
        <Space>
          <Button onClick={onCancel} disabled={loading}>
            取消
          </Button>
          <Button type="primary" onClick={handleOk} loading={loading}>
            保存
          </Button>
        </Space>
      }
    >
      <Form form={form} layout="vertical">
        <Form.Item name="userName" label="用户名" rules={[{ required: !editingUser, message: "请输入用户名" }]}>
          <Input prefix={<UserOutlined />} placeholder="登录账号" disabled={!!editingUser} />
        </Form.Item>

        {canChangePassword && (
          <Form.Item
            name="password"
            label={editingUser ? "新密码（留空维持原密码）" : "登录密码"}
            rules={[
              { required: !editingUser, message: "请输入登录密码" },
              { min: 8, message: "请输入至少 8 个字符的密码" },
            ]}
          >
            <Input.Password prefix={<LockOutlined />} autoComplete="new-password" placeholder="请输入密码" />
          </Form.Item>
        )}

        {canChangePassword && password && (
          <>
            <Form.Item
              name="confirmPassword"
              label="确认新密码"
              dependencies={["password"]}
              preserve={false}
              rules={[
                { required: true, message: "请再次输入新密码" },
                ({ getFieldValue }) => ({
                  validator: (_, value) =>
                    !value || value === getFieldValue("password")
                      ? Promise.resolve()
                      : Promise.reject(new Error("两次输入的新密码不一致")),
                }),
              ]}
            >
              <Input.Password prefix={<LockOutlined />} autoComplete="new-password" />
            </Form.Item>
          </>
        )}

        <Form.Item name="nickName" label="显示昵称">
          <Input placeholder="用户昵称" />
        </Form.Item>

        {((needsOldPassword && password) || updatingBuiltinEmail) && (
          <Form.Item
            name="oldPassword"
            label="你的当前密码"
            preserve={false}
            rules={[{ required: true, message: "请输入你本人当前使用的密码" }]}
          >
            <Input.Password prefix={<LockOutlined />} autoComplete="current-password" />
          </Form.Item>
        )}

        <Form.Item
          name="email"
          label="电子邮箱"
          initialValue=""
          rules={[
            {
              validator: (_, value) => {
                const text = String(value ?? "").trim();
                if (!text || /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(text)) {
                  return Promise.resolve();
                }
                return Promise.reject(new Error("请输入有效的电子邮箱地址"));
              },
            },
          ]}
        >
          <Input prefix={<MailOutlined />} placeholder="选填" />
        </Form.Item>

        <Form.Item name="role" label="身份角色" initialValue={3}>
          <Select disabled={Boolean(editingUser?.builtin) || !currentUser?.builtin}>
            {(currentUser?.builtin || editingUser?.isAdmin) && <Option value={Role.Admin}>管理员</Option>}
            <Option value={Role.Viewer}>普通用户</Option>
          </Select>
        </Form.Item>

        <Form.Item
          name="deviceLimit"
          label="同时登录设备数"
          rules={[{ required: true, type: "number", min: 1, max: 32, message: "请输入 1 至 32 的整数" }]}
        >
          <InputNumber min={1} max={32} precision={0} style={{ width: "100%" }} />
        </Form.Item>

        {editingUser?.builtin ? (
          <Form.Item label="账号状态">
            <Tag color="success">启用</Tag>
          </Form.Item>
        ) : (
          <Form.Item name="status" label="账号状态" initialValue={0}>
            <Select disabled={!currentUser?.isAdmin}>
              <Option value={0}>启用</Option>
              <Option value={1} disabled={editingUser?.id === currentUser?.id}>
                禁用
              </Option>
            </Select>
          </Form.Item>
        )}
      </Form>
    </Drawer>
  );
}
