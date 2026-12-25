"use client";

import React, { Suspense, useCallback, useEffect } from "react";

import {
  SafetyCertificateOutlined,
  FileTextOutlined,
  CompassOutlined,
  ApiOutlined,
  BellOutlined,
  BugOutlined,
  CommentOutlined,
  DesktopOutlined,
  LineChartOutlined,
} from "@ant-design/icons";
import { useRouter, useSearchParams } from "next/navigation";
import ManagePageHeader from "@/app/manage/components/page-header";
import ProxyConfigPageView from "@/app/manage/system/proxy/view";
import DataSecurityPageView from "@/app/manage/system/security/view";
import SystemLogsPageView from "@/app/manage/system/logs/view";
import TMDBConfigPageView from "@/app/manage/system/tmdb/view";
import DanmakuConfigPageView from "@/app/manage/system/danmaku/view";
import IPTVApiConfigPageView from "@/app/manage/system/iptv-api/view";
import NotifyConfigPageView from "@/app/manage/system/notify/view";
import SentryConfigPageView from "@/app/manage/system/sentry/view";
import UmamiConfigPageView from "@/app/manage/system/umami/view";
import styles from "./index.module.less";

type MainTab = "proxy" | "tmdb" | "danmaku" | "iptv-api" | "notify" | "sentry" | "umami" | "security" | "logs";

interface TabGroup {
  name: string;
  tabs: { key: MainTab; label: string; icon: React.ReactNode }[];
}

const TAB_GROUPS: TabGroup[] = [
  {
    name: "服务集成",
    tabs: [
      { key: "tmdb", label: "刮削配置", icon: <CompassOutlined /> },
      { key: "danmaku", label: "弹幕服务", icon: <CommentOutlined /> },
      { key: "iptv-api", label: "IPTV-API", icon: <DesktopOutlined /> },
      { key: "notify", label: "通知推送", icon: <BellOutlined /> },
      { key: "sentry", label: "Sentry 监控", icon: <BugOutlined /> },
      { key: "umami", label: "Umami 统计", icon: <LineChartOutlined /> },
    ],
  },
  {
    name: "基础底座",
    tabs: [
      { key: "proxy", label: "网络代理", icon: <ApiOutlined /> },
      { key: "security", label: "数据安全", icon: <SafetyCertificateOutlined /> },
      { key: "logs", label: "运行日志", icon: <FileTextOutlined /> },
    ],
  },
];

function normalizeMainTab(raw: string | null): MainTab {
  if (raw === "tmdb") return "tmdb";
  if (raw === "danmaku") return "danmaku";
  if (raw === "iptv-api") return "iptv-api";
  if (raw === "notify") return "notify";
  if (raw === "sentry") return "sentry";
  if (raw === "umami") return "umami";
  if (raw === "security") return "security";
  if (raw === "logs") return "logs";
  return "proxy";
}

function SystemSettingsBody() {
  const router = useRouter();
  const searchParams = useSearchParams();

  useEffect(() => {
    if (searchParams.get("tab") === "website") {
      router.replace("/manage/system/website");
    }
  }, [router, searchParams]);

  const mainTab = normalizeMainTab(searchParams.get("tab"));

  const replaceQuery = useCallback(
    (tab: MainTab) => {
      const params = new URLSearchParams(searchParams.toString());
      params.set("tab", tab);
      params.delete("sub");
      const qs = params.toString();
      router.replace(qs ? `/manage/system?${qs}` : "/manage/system");
    },
    [router, searchParams],
  );

  const renderPane = () => {
    switch (mainTab) {
      case "proxy":
        return (
          <div className={styles.tabPaneScrollable}>
            <ProxyConfigPageView embedded />
          </div>
        );
      case "tmdb":
        return (
          <div className={styles.tabPaneScrollable}>
            <TMDBConfigPageView embedded />
          </div>
        );
      case "danmaku":
        return (
          <div className={styles.tabPaneScrollable}>
            <DanmakuConfigPageView embedded />
          </div>
        );
      case "iptv-api":
        return (
          <div className={styles.tabPaneScrollable}>
            <IPTVApiConfigPageView embedded />
          </div>
        );
      case "notify":
        return (
          <div className={styles.tabPaneScrollable}>
            <NotifyConfigPageView embedded />
          </div>
        );
      case "sentry":
        return (
          <div className={styles.tabPaneScrollable}>
            <SentryConfigPageView embedded />
          </div>
        );
      case "umami":
        return (
          <div className={styles.tabPaneScrollable}>
            <UmamiConfigPageView embedded />
          </div>
        );
      case "security":
        return (
          <div className={styles.tabPaneScrollable}>
            <DataSecurityPageView embedded />
          </div>
        );
      case "logs":
        return (
          <div className={styles.tabPaneEmbedded}>
            <SystemLogsPageView embedded />
          </div>
        );
      default:
        return (
          <div className={styles.tabPaneScrollable}>
            <ProxyConfigPageView embedded />
          </div>
        );
    }
  };

  return (
    <div className={styles.page}>
      <ManagePageHeader
        className={styles.pageHeader}
        title="系统设置"
        description="配置刮削、通知、代理、数据安全和运行日志。"
      />
      <div className={styles.tabBar} role="tablist" aria-label="系统设置分类">
        {TAB_GROUPS.map((group, groupIdx) => (
          <React.Fragment key={group.name}>
            {groupIdx > 0 && <div className={styles.groupDivider} />}
            <div className={styles.tabGroupWrapper}>
              <span className={styles.groupBadge}>{group.name}</span>
              <div className={styles.groupTabs}>
                {group.tabs.map((tab) => {
                  const active = mainTab === tab.key;
                  return (
                    <button
                      key={tab.key}
                      type="button"
                      role="tab"
                      aria-selected={active}
                      className={`${styles.tabItem} ${active ? styles.tabItemActive : ""}`}
                      onClick={() => replaceQuery(tab.key)}
                    >
                      <span className={styles.tabIcon}>{tab.icon}</span>
                      <span>{tab.label}</span>
                    </button>
                  );
                })}
              </div>
            </div>
          </React.Fragment>
        ))}
      </div>
      <div className={styles.tabContent} role="tabpanel">
        {renderPane()}
      </div>
    </div>
  );
}

/** 系统设置：一级菜单入口，自绘 Tab 承载通知、数据安全与系统日志（不依赖 antd Tabs 内部结构，高度约束自控） */

export default function SystemSettingsPageView() {
  return (
    <Suspense fallback={null}>
      <SystemSettingsBody />
    </Suspense>
  );
}
