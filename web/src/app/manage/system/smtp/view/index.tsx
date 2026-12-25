"use client";

import React, { useCallback, useState } from "react";
import { MailOutlined } from "@ant-design/icons";
import { Col, Form, Input, InputNumber, Row, Segmented } from "antd";
import IntegrationConfigCard from "@/app/manage/components/integration-config-card";
import { useAppMessage } from "@/lib/useAppMessage";

type Security = "tls" | "starttls" | "none";

interface SMTPFormValues {
  enabled: boolean;
  host: string;
  port: number;
  security: Security;
  username: string;
  password: string;
  fromEmail: string;
  fromName: string;
}

const DEFAULT_VALUES: SMTPFormValues = {
  enabled: false,
  host: "",
  port: 465,
  security: "tls",
  username: "",
  password: "",
  fromEmail: "",
  fromName: "",
};

const DEFAULT_PORT: Record<Security, number> = {
  tls: 465,
  starttls: 587,
  none: 25,
};

function normalizeSMTPForm(raw?: Partial<SMTPFormValues> | null): SMTPFormValues {
  const security: Security =
    raw?.security === "starttls" || raw?.security === "none" ? raw.security : "tls";
  return {
    enabled: Boolean(raw?.enabled),
    host: String(raw?.host ?? "").trim(),
    port: Number(raw?.port) || DEFAULT_PORT[security],
    security,
    username: String(raw?.username ?? "").trim(),
    // 保存/读取均不回显密码，输入留空时后端保留原密码。
    password: String(raw?.password ?? ""),
    fromEmail: String(raw?.fromEmail ?? "").trim(),
    fromName: String(raw?.fromName ?? "").trim(),
  };
}

export default function SMTPConfigPageView({ embedded = false }: { embedded?: boolean }) {
  const { message } = useAppMessage();
  const [hasPassword, setHasPassword] = useState(false);
  const [testTo, setTestTo] = useState("");

  const handleData = useCallback((raw?: (Partial<SMTPFormValues> & Record<string, unknown>) | null) => {
    if (raw && typeof raw.hasPassword === "boolean") {
      setHasPassword(raw.hasPassword);
    }
  }, []);

  return (
    <IntegrationConfigCard<SMTPFormValues>
      embedded={embedded}
      pageTitle="邮件服务"
      pageDescription="配置 SMTP 发信服务器，用于公开注册与邀请码注册的邮箱验证码验证。"
      cardTitle="SMTP 邮件发信配置"
      switchTitle="启用邮件服务（用于注册邮箱验证码）"
      sectionTitle="连接凭证与发件人信息"
      icon={<MailOutlined style={{ color: "var(--ant-color-primary)" }} />}
      activeTagColor="processing"
      endpoint="/manage/config/smtp"
      testEndpoint="/manage/config/smtp/test"
      testDescription="支持使用上方当前表单内容发送测试邮件（密码留空时使用已保存密码）。"
      testButtonLabel="发送测试邮件"
      defaultValues={DEFAULT_VALUES}
      refreshSiteConfig={false}
      normalize={normalizeSMTPForm}
      onData={handleData}
      buildTestPayload={(values) => {
        const to = testTo.trim();
        if (!to) {
          message.warning("请先填写测试收件邮箱");
          return null;
        }
        return { ...values, to };
      }}
      renderTestAddon={(canOperate) => (
        <Input
          value={testTo}
          onChange={(e) => setTestTo(e.target.value)}
          placeholder="输入测试收件邮箱"
          disabled={!canOperate}
          style={{ width: 240 }}
        />
      )}
      renderFields={(form, { syncDirty }) => (
        <Row gutter={[24, 16]}>
          <Col xs={24}>
            <Form.Item label="加密方式" name="security">
              <Segmented<Security>
                options={[
                  { value: "tls", label: "SSL/TLS (465)" },
                  { value: "starttls", label: "STARTTLS (587)" },
                  { value: "none", label: "无加密 (25)" },
                ]}
                onChange={(sec) => {
                  form.setFieldValue("port", DEFAULT_PORT[sec]);
                  syncDirty();
                }}
              />
            </Form.Item>
          </Col>
          <Col xs={24} md={16}>
            <Form.Item label="SMTP 服务器" name="host">
              <Input placeholder="例如 smtp.qq.com 或 smtp.gmail.com" allowClear />
            </Form.Item>
          </Col>
          <Col xs={24} md={8}>
            <Form.Item label="端口" name="port">
              <InputNumber min={1} max={65535} style={{ width: "100%" }} />
            </Form.Item>
          </Col>
          <Col xs={24} md={12}>
            <Form.Item label="SMTP 账号" name="username">
              <Input autoComplete="off" placeholder="留空表示无需认证" allowClear />
            </Form.Item>
          </Col>
          <Col xs={24} md={12}>
            <Form.Item
              label="SMTP 密码 / 授权码"
              name="password"
              extra={hasPassword ? "已保存密码，留空保持不变" : undefined}
            >
              <Input.Password
                autoComplete="new-password"
                placeholder={hasPassword ? "留空保持原密码" : "请输入密码或授权码"}
              />
            </Form.Item>
          </Col>
          <Col xs={24} md={12}>
            <Form.Item label="发件人邮箱" name="fromEmail">
              <Input placeholder="例如 noreply@example.com" allowClear />
            </Form.Item>
          </Col>
          <Col xs={24} md={12}>
            <Form.Item label="发件人名称" name="fromName">
              <Input placeholder="留空默认使用邮箱地址" allowClear />
            </Form.Item>
          </Col>
        </Row>
      )}
    />
  );
}
