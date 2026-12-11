"use client";

import React, { useEffect, useState } from "react";
import { Button, Input } from "antd";
import {
  UserOutlined,
  LockOutlined,
  EyeOutlined,
  EyeInvisibleOutlined,
  GithubOutlined,
} from "@ant-design/icons";
import { PROJECT_GITHUB_URL, DEFAULT_SITE_NAME } from "@/lib/project";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { isSafeInternalRedirect } from "@/lib/server-api-error";
import { useAppMessage } from "@/lib/useAppMessage";
import { useSiteConfig } from "@/components/common/SiteGuard";
import styles from "./index.module.less";

const fieldClassNames = { affixWrapper: styles.field };

export default function LoginPageView({ registration = false }: { registration?: boolean }) {
  const [userName, setUserName] = useState("");
  const [password, setPassword] = useState("");
  const [loading, setLoading] = useState(false);
  const [mode, setMode] = useState<string | null>(null);
  const [confirmPassword, setConfirmPassword] = useState("");
  const [inviteCode, setInviteCode] = useState("");

  useEffect(() => {
    ApiGet<{ registrationMode: string }>("/register/config")
      .then((response) => setMode(response.code === 0 ? response.data.registrationMode : "closed"))
      .catch(() => setMode("closed"));
  }, []);
  const registering = registration && mode !== null && mode !== "closed";
  const { message } = useAppMessage();
  const { config: siteInfo } = useSiteConfig();

  const handleLogin = async () => {
    if (!userName || !password) {
      message.warning("请输入用户名和密码");
      return;
    }

    if (registering && password !== confirmPassword) {
      message.warning("两次输入的密码不一致");
      return;
    }
    if (registering && mode === "invite" && !inviteCode.trim()) {
      message.warning("请输入邀请码");
      return;
    }
    setLoading(true);
    try {
      const resp = await ApiPost<{ isViewer?: boolean; signedIn?: boolean }>(registering ? "/register" : "/login", { userName, password, ...(registering ? { inviteCode } : {}) });
      if (resp.code === 0) {
        if (registering && !resp.data?.signedIn) {
          message.success("注册成功，请登录");
          window.location.assign("/login");
          return;
        }
        message.success(registering ? "注册成功" : "登录成功");
        const searchParams = typeof window !== "undefined" ? new URLSearchParams(window.location.search) : null;
        const redirect = searchParams?.get("redirect");
        const viewer = registering || resp.data?.isViewer;
        const safeRedirect = isSafeInternalRedirect(redirect) && (!viewer || !redirect.startsWith("/manage"));
        const targetUrl = safeRedirect ? redirect : (viewer ? "/" : "/manage");
        window.location.href = targetUrl;
      } else {
        message.error(resp.msg || "登录失败");
      }
    } catch {
      // The shared API client displays the request error.
    } finally {
      setLoading(false);
    }
  };

  const displaySiteName = siteInfo?.siteName || DEFAULT_SITE_NAME;

  return (
    <div className={styles.container}>
      <div className={styles.card}>
        <div className={styles.brand}>
          <div className={styles.siteName}>{displaySiteName}</div>
          <div className={styles.subTitle}>{registering ? "注册观影账号" : "登录"}</div>
        </div>

        {registration && mode === "closed" ? (
          <div className={styles.form}>站点暂未开放注册。<a href="/login">返回登录</a></div>
        ) : registration && mode === null ? (
          <div className={styles.form} role="status">正在加载注册设置…</div>
        ) : <div className={styles.form}>
          <Input
            size="large"
            placeholder="用户名 / 邮箱"
            prefix={<UserOutlined className={styles.fieldIcon} />}
            classNames={fieldClassNames}
            value={userName}
            onChange={(e) => setUserName(e.target.value)}
            onPressEnter={handleLogin}
          />
          <Input.Password
            size="large"
            placeholder="密码"
            prefix={<LockOutlined className={styles.fieldIcon} />}
            classNames={fieldClassNames}
            iconRender={(visible) => (visible ? <EyeOutlined /> : <EyeInvisibleOutlined />)}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            onPressEnter={handleLogin}
          />
          {registering && (
            <Input.Password size="large" placeholder="确认密码" value={confirmPassword}
              onChange={(e) => setConfirmPassword(e.target.value)} autoComplete="new-password" onPressEnter={handleLogin} />
          )}
          {registering && mode === "invite" && (
            <Input size="large" placeholder="邀请码" value={inviteCode}
              onChange={(e) => setInviteCode(e.target.value)} onPressEnter={handleLogin} />
          )}
          <Button
            type="primary"
            size="large"
            loading={loading}
            onClick={handleLogin}
            className={styles.btn}
            block
          >
            {registering ? "注册并登录" : "登录"}
          </Button>
          {mode !== null && mode !== "closed" && (
            <Button type="link" href={registering ? "/login" : "/register"}>
              {registering ? "已有账号，返回登录" : "注册观影账号"}
            </Button>
          )}
        </div>}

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
    </div>
  );
}
