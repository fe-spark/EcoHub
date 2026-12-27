"use client";

import React, { createContext, useContext, useEffect, useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { Modal, Result, Spin } from "antd";
import { ApiGet, SITE_MAINTENANCE_EVENT } from "@/lib/client-api";
import AppLoading from "@/components/public/Loading";
import { syncTelemetryConfig, type TelemetryPublicConfig } from "@/lib/telemetry";
import type { TipConfig } from "@/lib/tip";
import type { NoticeConfig } from "@/lib/notice";
import type { SubscriptionModeConfig } from "@/lib/subscription-mode";
import { ACCOUNT_RECOVERY_EVENT, type AccountRecovery } from "@/lib/viewer-account";

export interface SiteConfig extends SubscriptionModeConfig {
  siteName: string;
  /** 网站访问地址（公网根），Logo 跳转与站外链接复用 */
  siteUrl?: string;
  logo: string;
  keyword: string;
  describe: string;
  state: boolean;
  hint: string;
  privateAccess?: boolean;
  liveEnabled?: boolean;
  danmaku?: {
    enabled: boolean;
    autoSniff: boolean;
    apiUrl: string;
  };
  tip?: TipConfig;
  notice?: NoticeConfig;
  telemetry?: TelemetryPublicConfig;
}

interface SiteConfigContextType {
  config: SiteConfig | null;
  loading: boolean;
  refresh: () => Promise<void>;
}

const SiteConfigContext = createContext<SiteConfigContextType>({
  config: null,
  loading: true,
  refresh: async () => { },
});

export const useSiteConfig = () => useContext(SiteConfigContext);

export default function SiteGuard({
  children,
  initialConfig,
  initialHasAuth = false,
  initialBackendDown = false,
}: {
  children: React.ReactNode;
  initialConfig: SiteConfig | null;
  initialHasAuth?: boolean;
  initialBackendDown?: boolean;
}) {
  const pathname = usePathname();
  const router = useRouter();
  const [config, setConfig] = useState<SiteConfig | null>(initialConfig);
  const [loading, setLoading] = useState(!initialConfig && !initialBackendDown);
  const [hasAuth, setHasAuth] = useState(initialHasAuth);
  const [backendDown, setBackendDown] = useState(initialBackendDown);
  const [recovery, setRecovery] = useState<AccountRecovery | null>(null);

  useEffect(() => {
    const onRecovery = (event: Event) => setRecovery((event as CustomEvent<AccountRecovery>).detail);
    window.addEventListener(ACCOUNT_RECOVERY_EVENT, onRecovery);
    return () => window.removeEventListener(ACCOUNT_RECOVERY_EVENT, onRecovery);
  }, []);

  useEffect(() => {
    setHasAuth(initialHasAuth);
  }, [initialHasAuth]);

  useEffect(() => {
    if (initialBackendDown) {
      setBackendDown(true);
      setLoading(false);
    }
  }, [initialBackendDown]);

  useEffect(() => {
    if (typeof window === "undefined") return;
    const handleMaintenance = () => {
      setBackendDown(true);
      setLoading(false);
    };
    window.addEventListener(SITE_MAINTENANCE_EVENT, handleMaintenance);
    return () => {
      window.removeEventListener(SITE_MAINTENANCE_EVENT, handleMaintenance);
    };
  }, []);

  useEffect(() => {
    if (!backendDown || typeof window === "undefined") return;
    let cancelled = false;
    const probe = async () => {
      try {
        const resp = await fetch("/api/health", { cache: "no-store" });
        if (!cancelled && resp.ok) {
          window.location.reload();
        }
      } catch {
        // 服务恢复中
      }
    };
    const timer = window.setInterval(() => {
      void probe();
    }, 2500);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [backendDown]);

  const fetchConfig = async () => {
    try {
      const resp = await ApiGet("/config/basic");
      if (resp.code === 0) {
        setConfig(resp.data);
        setBackendDown(false);
      }
    } catch {
      setBackendDown(true);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    syncTelemetryConfig(config?.telemetry);
  }, [config?.telemetry]);

  useEffect(() => {
    if (!initialConfig && !initialBackendDown) {
      void fetchConfig();
    }
  }, [initialConfig, initialBackendDown]);

  // 页面类型判断
  const isManagePage = pathname.startsWith("/manage");
  const isLoginPage = pathname === "/login";

  // 私有化模式拦截检测
  const requiresLogin = Boolean(config?.privateAccess) && !hasAuth && !isManagePage && !isLoginPage && pathname !== "/register";

  useEffect(() => {
    if (!loading && !backendDown && requiresLogin) {
      const query = typeof window !== "undefined" ? window.location.search : "";
      const target = encodeURIComponent(pathname + query);
      router.replace(`/login?redirect=${target}`);
    }
  }, [loading, backendDown, requiresLogin, pathname, router]);

  if (backendDown) {
    return (
      <div style={{ height: "100vh", display: "flex", alignItems: "center", justifyContent: "center", padding: 20 }}>
        <Result
          status="warning"
          title="系统维护中"
          extra={<Spin />}
        />
      </div>
    );
  }

  if (loading || requiresLogin) {
    return (
      <div
        style={{
          minHeight: "100vh",
          position: "relative",
        }}
      >
        <AppLoading text={loading ? "正在加载站点配置..." : "正在验证身份..."} />
      </div>
    );
  }

  // 维护模式拦截 (非管理后台页面)
  if (config && !config.state && !isManagePage && !isLoginPage) {
    return (
      <div style={{ height: "100vh", display: "flex", alignItems: "center", justifyContent: "center", padding: 20 }}>
        <Result
          status="warning"
          title="网站维护中"
          subTitle={config.hint || undefined}
        />
      </div>
    );
  }

  return (
    <SiteConfigContext.Provider value={{ config, loading, refresh: fetchConfig }}>
      {children}
      <Modal open={recovery !== null} title={recovery === "refresh" ? "账号已切换" : "登录状态已失效"}
        zIndex={1350} okText={recovery === "refresh" ? "刷新页面" : "重新登录"} cancelText="稍后"
        onCancel={() => setRecovery(null)} onOk={() => {
          if (recovery === "refresh") {
            window.location.reload();
          } else {
            const { pathname, search, hash } = window.location;
            window.location.assign(`/login?redirect=${encodeURIComponent(pathname + search + hash)}`);
          }
        }}>
        {recovery === "refresh" ? "此浏览器已切换到其他账号，刷新后即可继续。" : "重新登录后将返回当前页面。"}
      </Modal>
    </SiteConfigContext.Provider>
  );
}
