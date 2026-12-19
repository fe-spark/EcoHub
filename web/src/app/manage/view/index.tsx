"use client";

import React, { useEffect, useState } from "react";
import { Badge, Button, Card, Space } from "antd";
import Link from "next/link";
import {
  AppstoreOutlined,
  AuditOutlined,
  DatabaseOutlined,
  LinkOutlined,
  PictureOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import ManagePageHeader from "@/app/manage/components/page-header";
import CollectOverview from "@/app/manage/collect/view/collect-overview";
import SubscribeModal from "@/app/manage/components/subscribe-modal";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { ApiGet } from "@/lib/client-api";
import { useManagePermission } from "@/lib/manage-permission";
import { resolveSubscriptionMode } from "@/lib/subscription-mode";
import InventoryStats from "./inventory-stats";
import styles from "./index.module.less";

interface QuickEntryItem {
  key: string;
  icon: React.ComponentType;
  title: string;
  description: string;
  href?: string;
  isAction?: boolean;
  badgeCount?: number;
}

const baseQuickEntries: QuickEntryItem[] = [
  {
    key: "film",
    icon: VideoCameraOutlined,
    title: "影片列表",
    description: "查找、更新和编辑主站影片。",
    href: "/manage/film",
  },
  {
    key: "collect",
    icon: DatabaseOutlined,
    title: "采集站点",
    description: "管理采集站，开始或停止采集。",
    href: "/manage/collect",
  },
  {
    key: "category",
    icon: AppstoreOutlined,
    title: "分类规则",
    description: "调整分类排序，以及是否在前台显示。",
    href: "/manage/collect/category",
  },
  {
    key: "category-rules",
    icon: DatabaseOutlined,
    title: "分类映射",
    description: "把采集站的分类对应到前台显示的名称。",
    href: "/manage/collect/category/rules",
  },
  {
    key: "assets",
    icon: PictureOutlined,
    title: "图库素材",
    description: "管理上传的海报和封面。",
    href: "/manage/file",
  },
  {
    key: "subscribe",
    icon: LinkOutlined,
    title: "订阅地址",
    description: "复制 TVBox、MacCMS 和客户端订阅地址。",
    isAction: true,
  },
];

export default function ManagePageView() {
  const [subscribeModalOpen, setSubscribeModalOpen] = useState(false);
  const [pendingRequestCount, setPendingRequestCount] = useState(0);
  const { isAdmin } = useManagePermission();
  const { config: siteConfig } = useSiteConfig();
  const isAccountMode = resolveSubscriptionMode(siteConfig) === "account";
  const showSubscriptionRequests = isAdmin && isAccountMode;

  useEffect(() => {
    if (!showSubscriptionRequests) {
      setPendingRequestCount(0);
      return;
    }
    let cancelled = false;
    ApiGet<{ pendingCount?: number }>("/manage/viewer/subscription-requests", {
      status: "pending",
      current: 1,
      pageSize: 1,
    })
      .then((resp) => {
        if (!cancelled && resp.code === 0) {
          setPendingRequestCount(resp.data?.pendingCount ?? 0);
        }
      })
      .catch(() => {
        // 仅用于工作台待审核角标展示
      });
    return () => {
      cancelled = true;
    };
  }, [showSubscriptionRequests]);

  const quickEntries: QuickEntryItem[] = showSubscriptionRequests
    ? [
        ...baseQuickEntries,
        {
          key: "subscription-requests",
          icon: AuditOutlined,
          title: "订阅申请",
          description:
            pendingRequestCount > 0
              ? `当前有 ${pendingRequestCount} 条待审核申请，点击前往处理。`
              : "暂无待审核申请，点击查看申请记录。",
          href: "/manage/system/users?tab=requests",
          badgeCount: pendingRequestCount,
        },
      ]
    : baseQuickEntries;

  return (
    <div className={styles.dashboard}>
      <ManagePageHeader
        title="工作台"
        description="查看采集进度、片库规模和常用入口。"
        actions={
          <Space size={8}>
            {showSubscriptionRequests && (
              <Link href="/manage/system/users?tab=requests">
                <Badge count={pendingRequestCount} size="small">
                  <Button icon={<AuditOutlined />}>订阅申请</Button>
                </Badge>
              </Link>
            )}
            <Button
              icon={<LinkOutlined />}
              onClick={() => setSubscribeModalOpen(true)}
            >
              订阅地址
            </Button>
          </Space>
        }
      />

      <CollectOverview />

      <InventoryStats />

      <Card
        className={styles.panelCard}
        classNames={{ header: styles.panelCardHead, title: styles.panelCardTitle, body: styles.panelCardBody }}
        title="快捷入口"
      >
        <div className={styles.entryGrid}>
          {quickEntries.map((entry) => {
            const Icon = entry.icon;
            if (entry.isAction) {
              return (
                <div
                  key={entry.key}
                  className={styles.entryCard}
                  role="button"
                  tabIndex={0}
                  onClick={() => setSubscribeModalOpen(true)}
                  style={{ cursor: "pointer" }}
                >
                  <div className={styles.entryCardHead}>
                    <div className={styles.entryIconWrap}>
                      <Icon />
                    </div>
                    <div className={styles.entryTitle}>{entry.title}</div>
                  </div>
                  <div className={styles.stepDesc}>{entry.description}</div>
                </div>
              );
            }
            return (
              <Link
                key={entry.key}
                href={entry.href || "#"}
                className={styles.entryCard}
              >
                <div className={styles.entryCardHead}>
                  <div className={styles.entryIconWrap}>
                    <Icon />
                  </div>
                  <Space size={8} align="center">
                    <div className={styles.entryTitle}>{entry.title}</div>
                    {typeof entry.badgeCount === "number" && entry.badgeCount > 0 && (
                      <Badge count={entry.badgeCount} size="small" />
                    )}
                  </Space>
                </div>
                <div className={styles.stepDesc}>{entry.description}</div>
              </Link>
            );
          })}
        </div>
      </Card>

      <SubscribeModal
        open={subscribeModalOpen}
        onClose={() => setSubscribeModalOpen(false)}
      />
    </div>
  );
}
