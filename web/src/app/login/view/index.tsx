"use client";

import { notifyAuthChange } from "@/lib/auth-change";
import { cleanMailbox } from "@/lib/mailbox";

import { useEffect, useState } from "react";
import { Alert, Button, Flex, Form, Input, Space, Spin } from "antd";
import {
  GithubOutlined,
  KeyOutlined,
  MailOutlined,
  LockOutlined,
  SafetyOutlined,
  UserOutlined,
} from "@ant-design/icons";
import { useSearchParams } from "next/navigation";
import { PROJECT_GITHUB_URL, DEFAULT_SITE_NAME } from "@/lib/project";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { isSafeInternalRedirect } from "@/lib/server-api-error";
import { useAppMessage } from "@/lib/useAppMessage";
import { useSiteConfig } from "@/components/common/SiteGuard";
import styles from "./index.module.less";

type RegistrationMode = "closed" | "public" | "invite";
type AuthFields = {
  email?: string;
  emailCode?: string;
  userName: string;
  password: string;
  confirmPassword?: string;
  inviteCode?: string;
};
const fieldClassNames = { root: styles.field };

export default function LoginPageView({ registration = false }: { registration?: boolean }) {
  const [form] = Form.useForm<AuthFields>();
  const [interactive, setInteractive] = useState(false);
  const [loading, setLoading] = useState(false);
  const [failure, setFailure] = useState("");
  const [mode, setMode] = useState<RegistrationMode | null>(null);
  const [emailReady, setEmailReady] = useState<boolean | null>(null);
  const [sendingCode, setSendingCode] = useState(false);
  const [countdown, setCountdown] = useState(0);
  const [modeFailed, setModeFailed] = useState(false);
  const [retry, setRetry] = useState(0);
  const { message } = useAppMessage();
  const { config: siteInfo } = useSiteConfig();
  const searchParams = useSearchParams();
  const requestedRedirect = searchParams.get("redirect");
  const redirect = isSafeInternalRedirect(requestedRedirect) ? requestedRedirect : null;
  const redirectQuery = redirect ? `?redirect=${encodeURIComponent(redirect)}` : "";

  useEffect(() => setInteractive(true), []);

  useEffect(() => {
    const controller = new AbortController();
    ApiGet<{ registrationMode: RegistrationMode; emailReady?: boolean }>("/register/config", undefined, 10000, {
      signal: controller.signal,
    })
      .then((response) => {
        if (response.code === 0) {
          setMode(response.data.registrationMode);
          setEmailReady(response.data.emailReady ?? false);
        } else setModeFailed(true);
      })
      .catch(() => {
        if (!controller.signal.aborted) setModeFailed(true);
      });
    return () => controller.abort();
  }, [retry]);

  useEffect(() => {
    if (countdown <= 0) return;
    const timer = window.setTimeout(() => setCountdown((prev) => Math.max(0, prev - 1)), 1000);
    return () => window.clearTimeout(timer);
  }, [countdown]);

  async function sendEmailCode() {
    if (sendingCode || countdown > 0) return;
    setFailure("");
    try {
      const fieldsToValidate = mode === "invite" ? ["email", "inviteCode"] : ["email"];
      await form.validateFields(fieldsToValidate as (keyof AuthFields)[]);
    } catch {
      return;
    }
    const email = String(form.getFieldValue("email") ?? "").trim();
    const inviteCode = String(form.getFieldValue("inviteCode") ?? "").trim();
    setSendingCode(true);
    try {
      const resp = await ApiPost<{ cooldownSeconds?: number }>("/register/email-code", {
        email,
        ...(mode === "invite" ? { inviteCode } : {}),
      });
      if (resp.code !== 0) {
        setFailure(resp.msg || "验证码发送失败，请重试");
        return;
      }
      setCountdown(resp.data?.cooldownSeconds ?? 60);
      message.success("验证码已发送，请查收邮箱");
    } catch {
      setFailure("验证码发送失败，请重试");
    } finally {
      setSendingCode(false);
    }
  }

  async function submit({ userName, password, inviteCode, email, emailCode }: AuthFields) {
    if (loading) return;
    setFailure("");
    setLoading(true);
    try {
      const response = await ApiPost<{
        isViewer?: boolean;
        signedIn?: boolean;
      }>(registration ? "/register" : "/login", {
        userName: !registration && /[@＠]/.test(userName) ? cleanMailbox(userName) : userName.trim(),
        password,
        ...(registration ? { email: email?.trim(), emailCode: emailCode?.trim() } : {}),
        ...(registration && mode === "invite" ? { inviteCode: inviteCode?.trim() } : {}),
      });
      if (response.code !== 0) {
        setFailure(response.msg || (registration ? "注册失败，请重试" : "登录失败，请重试"));
        return;
      }
      if (registration && !response.data?.signedIn) {
        message.success("账号已创建，请登录");
        window.location.assign("/login" + redirectQuery);
        return;
      }
      notifyAuthChange();
      const viewer = registration || response.data?.isViewer;
      window.location.assign(
        redirect && (!viewer || !redirect.startsWith("/manage")) ? redirect : viewer ? "/" : "/manage",
      );
    } catch {
      setFailure(registration ? "暂时无法注册，请重试" : "暂时无法登录，请重试");
    } finally {
      setLoading(false);
    }
  }

  const displaySiteName = siteInfo?.siteName || DEFAULT_SITE_NAME;
  const canRegister = mode === "public" || mode === "invite";

  return (
    <main className={styles.container}>
      <div className={`${styles.card} ${registration ? styles.cardRegister : ""}`}>
        <div className={styles.brand}>
          <div className={styles.siteName}>{displaySiteName}</div>
          <h1 className={styles.subTitle}>{registration ? "注册观影账号" : "账号登录"}</h1>
        </div>

        {registration && !canRegister ? (
          <Space orientation="vertical" style={{ width: "100%" }}>
            {modeFailed ? (
              <Alert
                type="error"
                title="无法读取注册设置"
                action={
                  <Button
                    size="small"
                    onClick={() => {
                      setModeFailed(false);
                      setRetry((value) => value + 1);
                    }}
                  >
                    重试
                  </Button>
                }
              />
            ) : mode === "closed" ? (
              <Alert type="info" title="站点暂未开放注册" />
            ) : (
              <Spin description="正在读取注册设置…" />
            )}
            <div className={styles.switchRow}>
              <a href={"/login" + redirectQuery} className={styles.switchLink}>
                返回登录
              </a>
            </div>
          </Space>
        ) : (
          <Form<AuthFields>
            form={form}
            method="post"
            layout="vertical"
            requiredMark={false}
            disabled={!interactive || loading}
            onFinish={(values) => submit(values)}
            onValuesChange={() => {
              setFailure("");
            }}
            className={styles.form}
          >
            {registration && emailReady === false && (
              <Alert type="warning" title="站点邮件服务未配置，暂无法注册" showIcon className={styles.alert} />
            )}
            {failure && <Alert type="error" title={failure} showIcon className={styles.alert} />}
            <Form.Item
              name="userName"
              className={styles.fieldRow}
              rules={[
                { required: true, whitespace: true, message: "请输入用户名" },
                ...(registration
                  ? [
                      {
                        pattern: /^[\p{L}\p{N}_-]{3,32}$/u,
                        message: "请输入 3 至 32 个文字、数字、下划线或连字符",
                      },
                    ]
                  : []),
              ]}
            >
              <Input
                size="large"
                placeholder={registration ? "用户名" : "用户名 / 邮箱"}
                aria-label={registration ? "用户名" : "用户名 / 邮箱"}
                autoComplete="username"
                maxLength={registration ? 32 : undefined}
                prefix={<UserOutlined className={styles.fieldIcon} />}
                classNames={fieldClassNames}
              />
            </Form.Item>
            {registration && mode === "invite" && (
              <Form.Item
                name="inviteCode"
                className={styles.fieldRow}
                rules={[{ required: true, whitespace: true, message: "请输入邀请码" }]}
              >
                <Input
                  size="large"
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  placeholder="邀请码"
                  aria-label="邀请码"
                  prefix={<KeyOutlined className={styles.fieldIcon} />}
                  classNames={fieldClassNames}
                />
              </Form.Item>
            )}
            {registration && (
              <Form.Item
                name="email"
                className={styles.fieldRow}
                rules={[
                  { required: true, whitespace: true, message: "请输入邮箱" },
                  { type: "email", message: "请输入有效的邮箱地址" },
                ]}
                normalize={cleanMailbox}
              >
                <Input
                  size="large"
                  placeholder="邮箱地址"
                  aria-label="邮箱地址"
                  autoComplete="email"
                  inputMode="email"
                  maxLength={254}
                  prefix={<MailOutlined className={styles.fieldIcon} />}
                  classNames={fieldClassNames}
                />
              </Form.Item>
            )}
            {registration && (
              <Flex gap={8} align="flex-start" className={styles.fieldRow}>
                <Form.Item
                  name="emailCode"
                  style={{ flex: 1, marginBottom: 0 }}
                  rules={[
                    { required: true, whitespace: true, message: "请输入邮箱验证码" },
                    { pattern: /^\d{6}$/, message: "请输入 6 位数字验证码" },
                  ]}
                >
                  <Input
                    size="large"
                    placeholder="6 位邮箱验证码"
                    aria-label="邮箱验证码"
                    autoComplete="one-time-code"
                    inputMode="numeric"
                    maxLength={6}
                    prefix={<SafetyOutlined className={styles.fieldIcon} />}
                    classNames={fieldClassNames}
                  />
                </Form.Item>
                <Button
                  size="large"
                  loading={sendingCode}
                  disabled={!interactive || loading || emailReady === false || countdown > 0}
                  onClick={() => void sendEmailCode()}
                  style={{ flexShrink: 0, minWidth: 112 }}
                >
                  {countdown > 0 ? `${countdown}s 后重试` : "发送验证码"}
                </Button>
              </Flex>
            )}
            <Form.Item
              name="password"
              className={styles.fieldRow}
              rules={[
                { required: true, message: "请输入密码" },
                ...(registration ? [{ min: 8, message: "请输入至少 8 个字符的密码" }] : []),
              ]}
            >
              <Input.Password
                size="large"
                placeholder={registration ? "密码（至少 8 位）" : "密码"}
                aria-label="密码"
                autoComplete={registration ? "new-password" : "current-password"}
                prefix={<LockOutlined className={styles.fieldIcon} />}
                classNames={fieldClassNames}
              />
            </Form.Item>
            {registration && (
              <Form.Item
                name="confirmPassword"
                className={styles.fieldRow}
                dependencies={["password"]}
                rules={[
                  { required: true, message: "请再次输入密码" },
                  ({ getFieldValue }) => ({
                    validator: (_, value) =>
                      !value || value === getFieldValue("password")
                        ? Promise.resolve()
                        : Promise.reject(new Error("两次输入的密码不一致")),
                  }),
                ]}
              >
                <Input.Password
                  size="large"
                  placeholder="确认密码"
                  aria-label="确认密码"
                  autoComplete="new-password"
                  prefix={<LockOutlined className={styles.fieldIcon} />}
                  classNames={fieldClassNames}
                />
              </Form.Item>
            )}
            <Button
              type="primary"
              htmlType="submit"
              size="large"
              loading={loading}
              disabled={registration && emailReady === false}
              className={styles.btn}
              block
            >
              {registration ? "注册并登录" : "登录"}
            </Button>
            {canRegister && (
              <div className={styles.switchRow}>
                <span>{registration ? "已有账号？" : "没有账号？"}</span>
                <a href={(registration ? "/login" : "/register") + redirectQuery} className={styles.switchLink}>
                  {registration ? "返回登录" : "注册账号"}
                </a>
              </div>
            )}
          </Form>
        )}

        <div className={styles.footer}>
          <span>
            © {new Date().getFullYear()} {displaySiteName}
          </span>
          <a
            href={PROJECT_GITHUB_URL}
            target="_blank"
            rel="noopener noreferrer"
            className={styles.githubLink}
            title="打开 GitHub 项目地址"
          >
            <GithubOutlined />
            <span>GitHub 项目地址</span>
          </a>
        </div>
      </div>
    </main>
  );
}
