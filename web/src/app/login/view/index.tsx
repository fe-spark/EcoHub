"use client";

import { notifyAuthChange } from "@/lib/auth-change";
import { cleanMailbox } from "@/lib/mailbox";

import { useEffect, useState } from "react";
import { Alert, Button, Form, Input, Modal, Radio, Space, Spin, Tooltip } from "antd";
import {
  GithubOutlined,
  MailOutlined,
  QuestionCircleOutlined,
  LockOutlined,
  UserOutlined,
} from "@ant-design/icons";
import { useSearchParams } from "next/navigation";
import { PROJECT_GITHUB_URL, DEFAULT_SITE_NAME } from "@/lib/project";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { isSafeInternalRedirect } from "@/lib/server-api-error";
import { useAppMessage } from "@/lib/useAppMessage";
import { useSiteConfig } from "@/components/common/SiteGuard";
import styles from "./index.module.less";

type RegistrationMode = "closed" | "public" | "invite" | "approval";
type AuthFields = {
  email?: string;
  userName: string;
  password: string;
  confirmPassword?: string;
  inviteCode?: string;
};
const fieldClassNames = { affixWrapper: styles.field };

export default function LoginPageView({ registration = false }: { registration?: boolean }) {
  const [form] = Form.useForm<AuthFields>();
  const [devices, setDevices] = useState<{ id: string; label: string; signedInAt: string }[]>([]);
  const [selected, setSelected] = useState("");
  const [deviceLimitReached, setDeviceLimitReached] = useState(false);
  const [confirmReplacement, setConfirmReplacement] = useState(false);
  const [interactive, setInteractive] = useState(false);
  const [loading, setLoading] = useState(false);
  const [reviewReason, setReviewReason] = useState<string | null>(null);
  const [failure, setFailure] = useState("");
  const [awaitingApproval, setAwaitingApproval] = useState(false);
  const [mode, setMode] = useState<RegistrationMode | null>(null);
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
    ApiGet<{ registrationMode: RegistrationMode }>("/register/config", undefined, 10000, {
      signal: controller.signal,
    })
      .then((response) => {
        if (response.code === 0) setMode(response.data.registrationMode);
        else setModeFailed(true);
      })
      .catch(() => {
        if (!controller.signal.aborted) setModeFailed(true);
      });
    return () => controller.abort();
  }, [retry]);

  async function submit({ userName, password, inviteCode, email }: AuthFields, replaceOldest = false) {
    if (loading) return;
    setReviewReason(null);
    setFailure("");
    setLoading(true);
    try {
      const response = await ApiPost<{
        registrationRejected?: boolean;
        reviewReason?: string;
        isViewer?: boolean;
        signedIn?: boolean;
        pendingApproval?: boolean;
        deviceLimitReached?: boolean;
        devices?: typeof devices;
      }>(registration ? "/register" : "/login", {
        userName: !registration && /[@＠]/.test(userName) ? cleanMailbox(userName) : userName.trim(),
        password,
        ...(registration ? { email: email?.trim() } : {}),
        ...(registration && mode === "invite" ? { inviteCode: inviteCode?.trim() } : {}),
        ...(!registration && replaceOldest
          ? selected
            ? { replaceDevice: selected }
            : { replaceOldest: true }
          : {}),
      });
      if (response.code !== 0) {
        setConfirmReplacement(false);
        const full = !registration && Boolean(response.data?.deviceLimitReached);
        setDeviceLimitReached(full);
        setDevices(response.data?.devices ?? []);
        setSelected("");
        if (response.data?.registrationRejected)
          setReviewReason(response.data.reviewReason?.trim() || null);
        if (!full) setFailure(response.msg || (registration ? "注册失败，请重试" : "登录失败，请重试"));
        return;
      }
      if (registration && response.data?.pendingApproval) {
        setAwaitingApproval(true);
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
      setConfirmReplacement(false);
      setFailure(registration ? "暂时无法注册，请重试" : "暂时无法登录，请重试");
    } finally {
      setLoading(false);
    }
  }

  const displaySiteName = siteInfo?.siteName || DEFAULT_SITE_NAME;
  const canRegister = mode === "public" || mode === "invite" || mode === "approval";

  return (
    <main className={styles.container}>
      <div className={styles.card}>
        <div className={styles.brand}>
          <div className={styles.siteName}>{displaySiteName}</div>
          <h1 className={styles.subTitle}>{registration ? "注册观影账号" : "登录"}</h1>
        </div>

        {awaitingApproval ? (
          <Space orientation="vertical" style={{ width: "100%" }}>
            <Alert
              type="success"
              title="申请已提交"
              description="稍后可用刚才设置的用户名和密码登录，查看审核结果。审核通过后即可开始观影。"
              showIcon
            />
            <Button href={"/login" + redirectQuery}>返回登录</Button>
          </Space>
        ) : registration && !canRegister ? (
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
            <Button type="link" href={"/login" + redirectQuery}>
              返回登录
            </Button>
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
              setDeviceLimitReached(false);
              setFailure("");
              setReviewReason(null);
            }}
            className={styles.form}
          >
            {failure && (
              <Alert
                type="error"
                title={
                  <Space size={6}>
                    <span>{failure}</span>
                    {reviewReason !== null && (
                      <Tooltip title={reviewReason} trigger={["hover", "focus", "click"]}>
                        <button type="button" aria-label="查看未通过原因" className={styles.reasonButton}>
                          <QuestionCircleOutlined />
                        </button>
                      </Tooltip>
                    )}
                  </Space>
                }
                showIcon
              />
            )}
            {deviceLimitReached && (
              <Alert
                type="warning"
                showIcon
                title="登录设备已满"
                description={
                  <Button size="small" onClick={() => setConfirmReplacement(true)}>
                    选择退出设备
                  </Button>
                }
              />
            )}
            {registration && mode === "approval" && <Alert type="info" title="账号经管理员审核后才能登录。" />}
            <Form.Item
              label={registration ? "用户名" : "用户名 / 邮箱"}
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
                autoComplete="username"
                maxLength={registration ? 32 : undefined}
                prefix={<UserOutlined className={styles.fieldIcon} />}
                classNames={fieldClassNames}
              />
            </Form.Item>
            {registration && (
              <Form.Item
                label="邮箱"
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
                  autoComplete="email"
                  inputMode="email"
                  maxLength={254}
                  prefix={<MailOutlined className={styles.fieldIcon} />}
                  classNames={fieldClassNames}
                />
              </Form.Item>
            )}
            <Form.Item
              label="密码"
              name="password"
              className={styles.fieldRow}
              rules={[
                { required: true, message: "请输入密码" },
                ...(registration ? [{ min: 8, message: "请输入至少 8 个字符的密码" }] : []),
              ]}
            >
              <Input.Password
                size="large"
                autoComplete={registration ? "new-password" : "current-password"}
                prefix={<LockOutlined className={styles.fieldIcon} />}
                classNames={fieldClassNames}
              />
            </Form.Item>
            {registration && (
              <Form.Item
                name="confirmPassword"
                label="确认密码"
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
                  autoComplete="new-password"
                  prefix={<LockOutlined className={styles.fieldIcon} />}
                  classNames={fieldClassNames}
                />
              </Form.Item>
            )}
            {registration && mode === "invite" && (
              <Form.Item
                name="inviteCode"
                label="邀请码"
                className={styles.fieldRow}
                rules={[{ required: true, whitespace: true, message: "请输入管理员发给你的邀请码" }]}
              >
                <Input
                  size="large"
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  placeholder="由站点管理员提供"
                  classNames={fieldClassNames}
                />
              </Form.Item>
            )}
            <Button type="primary" htmlType="submit" size="large" loading={loading} className={styles.btn} block>
              {registration ? (mode === "approval" ? "提交申请" : "注册并登录") : "登录"}
            </Button>
            {canRegister && (
              <Button type="link" href={(registration ? "/login" : "/register") + redirectQuery}>
                {registration ? "已有账号，返回登录" : "注册观影账号"}
              </Button>
            )}
          </Form>
        )}
        <Modal
          title="选择要退出的设备"
          open={confirmReplacement}
          okText="退出旧设备并登录"
          cancelText="取消"
          confirmLoading={loading}
          onCancel={() => !loading && setConfirmReplacement(false)}
          onOk={() =>
            void form
              .validateFields()
              .then((values) => submit(values, true))
              .catch(() => setConfirmReplacement(false))
          }
        >
          <Radio.Group value={selected} onChange={(event) => setSelected(event.target.value)}>
            <Space orientation="vertical" style={{ maxHeight: "50vh", overflow: "auto" }}>
              <Radio value="">最早登录的设备</Radio>
              {devices.map((device) => (
                <Radio value={device.id} key={device.id}>
                  {device.label} · {device.id.slice(-4)}
                  <br />
                  {new Date(device.signedInAt).toLocaleString()}
                </Radio>
              ))}
            </Space>
          </Radio.Group>
        </Modal>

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
