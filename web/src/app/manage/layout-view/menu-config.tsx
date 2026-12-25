import React from "react";
import type { MenuProps } from "antd";
import {
  HomeOutlined,
  ThunderboltOutlined,
  VideoCameraOutlined,
  ShareAltOutlined,
  SettingOutlined,
  GlobalOutlined,
  CloudServerOutlined,
} from "@ant-design/icons";
import type { ThemeMode } from "@/components/theme/ThemeDock";

export type MenuItem = Required<MenuProps>["items"][number];

export const themeModeLabels: Record<ThemeMode, string> = {
  light: "浅色",
  dark: "深色",
  system: "跟随系统",
};

export const menuItems: MenuItem[] = [
  { key: "/manage", icon: <HomeOutlined />, label: "工作台" },
  {
    key: "sub-collect",
    icon: <ThunderboltOutlined />,
    label: "数据采集",
    children: [
      { key: "/manage/collect", label: <span data-tour="menu-collect">采集站点</span> },
      { key: "/manage/collect/record", label: <span data-tour="menu-record">采集记录</span> },
      { key: "/manage/cron", label: <span data-tour="menu-cron">计划任务</span> },
    ],
  },
  {
    key: "sub-film",
    icon: <VideoCameraOutlined />,
    label: "影视内容",
    children: [
      { key: "/manage/film", label: <span data-tour="menu-film">影片列表</span> },
      { key: "/manage/collect/category", label: <span data-tour="menu-category">分类规则</span> },
      { key: "/manage/banners", label: "首页编排" },
      { key: "/manage/live", label: "电视直播" },
      { key: "/manage/file", label: "图库素材" },
    ],
  },
  { key: "/manage/subscribe", icon: <ShareAltOutlined />, label: "多端订阅" },
  { key: "/manage/system/website", icon: <GlobalOutlined />, label: "网站配置" },
  {
    key: "sub-integrations",
    icon: <CloudServerOutlined />,
    label: "服务集成",
    children: [
      { key: "/manage/system/notify", label: "通知推送" },
      { key: "/manage/system/smtp", label: "邮件服务" },
      { key: "/manage/system/tmdb", label: "TMDB 刮削" },
      { key: "/manage/system/danmaku", label: "弹幕服务" },
      { key: "/manage/system/iptv-api", label: "IPTV-API" },
      { key: "/manage/system/sentry", label: "Sentry 监控" },
      { key: "/manage/system/umami", label: "Umami 统计" },
    ],
  },
  {
    key: "sub-system",
    icon: <SettingOutlined />,
    label: "系统运维",
    children: [
      { key: "/manage/system/users", label: "用户账号" },
      { key: "/manage/system/invites", label: "我的邀请" },
      { key: "/manage/system/proxy", label: "网络代理" },
      { key: "/manage/system/security", label: "数据安全" },
      { key: "/manage/system/logs", label: "运行日志" },
    ],
  },
];

export function resolveMenuKey(pathname: string): string {
  if (pathname.startsWith("/manage/banners")) return "/manage/banners";
  if (pathname.startsWith("/manage/live")) return "/manage/live";
  if (pathname.startsWith("/manage/subscribe")) return "/manage/subscribe";
  if (pathname.startsWith("/manage/collect/category")) return "/manage/collect/category";
  if (pathname.startsWith("/manage/film")) return "/manage/film";
  if (pathname.startsWith("/manage/collect/record")) return "/manage/collect/record";
  if (pathname.startsWith("/manage/collect")) return "/manage/collect";
  if (pathname.startsWith("/manage/cron")) return "/manage/cron";
  if (pathname.startsWith("/manage/system/proxy")) return "/manage/system/proxy";
  if (pathname.startsWith("/manage/system/tmdb")) return "/manage/system/tmdb";
  if (pathname.startsWith("/manage/system/danmaku")) return "/manage/system/danmaku";
  if (pathname.startsWith("/manage/system/iptv-api")) return "/manage/system/iptv-api";
  if (pathname.startsWith("/manage/system/notify")) return "/manage/system/notify";
  if (pathname.startsWith("/manage/system/smtp")) return "/manage/system/smtp";
  if (pathname.startsWith("/manage/system/sentry")) return "/manage/system/sentry";
  if (pathname.startsWith("/manage/system/umami")) return "/manage/system/umami";
  if (pathname.startsWith("/manage/system/users")) return "/manage/system/users";
  if (pathname.startsWith("/manage/system/invites")) return "/manage/system/invites";
  if (pathname.startsWith("/manage/system/website")) return "/manage/system/website";
  if (pathname.startsWith("/manage/system/security")) return "/manage/system/security";
  if (pathname.startsWith("/manage/system/logs")) return "/manage/system/logs";
  if (pathname.startsWith("/manage/file")) return "/manage/file";
  return "/manage";
}

export function resolveParentMenuKeys(items: MenuItem[], targetKey: string): string[] {
  for (const item of items) {
    if (
      item &&
      typeof item === "object" &&
      "children" in item &&
      Array.isArray(item.children) &&
      "key" in item &&
      typeof item.key === "string"
    ) {
      if (item.children.some((child) => child && typeof child === "object" && "key" in child && child.key === targetKey)) {
        return [item.key];
      }
    }
  }
  return [];
}
