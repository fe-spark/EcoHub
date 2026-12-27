"use client";

import { AUTH_CHANGE_KEY, notifyAuthChange } from "@/lib/auth-change";
import React, { useState, useEffect, useCallback, useMemo } from "react";
import { useRouter, usePathname } from "next/navigation";
import Link from "next/link";
import {
  Layout,
  Menu,
  Avatar,
  Button,
  Space,
  Dropdown,
  Drawer,
  Grid,
  Alert,
  ConfigProvider,
} from "antd";
import {
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  LogoutOutlined,
  HomeOutlined,
  BgColorsOutlined,
  SunOutlined,
  MoonOutlined,
  DesktopOutlined,
  GithubOutlined,
  QuestionCircleOutlined,
} from "@ant-design/icons";
import { PROJECT_GITHUB_URL, DEFAULT_SITE_NAME } from "@/lib/project";

import type { MenuProps } from "antd";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { useThemeMode } from "@/components/theme/GlobalThemeProvider";
import type { ThemeMode } from "@/components/theme/ThemeDock";
import { resolveSiteLogoSrc } from "@/components/public/SiteLogo";
import { ManagePermissionProvider, type ManageCurrentUser } from "@/lib/manage-permission";
import { ManagePrimaryProvider } from "@/lib/manage-primary";
import PrimarySelector from "./primary-selector";
import ManageTour, { replayManageTour } from "@/app/manage/components/manage-tour";
import SiderVersion from "@/app/manage/components/sider-version";
import { HeaderAccountDropdown } from "@/components/common/HeaderAccountDropdown";
import { ViewerDevices } from "@/components/common/ViewerDevices";
import {
  menuItems,
  resolveMenuKey,
  resolveParentMenuKeys,
  themeModeLabels,
} from "./menu-config";
import styles from "./index.module.less";

type AdminNotice = {
  level?: string;
  code?: string;
  message: string;
  actionPath?: string;
  actionText?: string;
};

const { Sider, Header, Content } = Layout;
const { useBreakpoint } = Grid;

function ManageLayoutInner({
  children,
  initialUser,
}: {
  children: React.ReactNode;
  initialUser?: ManageCurrentUser;
}) {
  const [collapsed, setCollapsed] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const { config: siteInfo } = useSiteConfig();
  const { mode, setMode } = useThemeMode();
  const [userInfo, setUserInfo] = useState<ManageCurrentUser | null>(initialUser ?? null);
  const [registrationMode, setRegistrationMode] = useState<string | null>(null);
  const [showDevices, setShowDevices] = useState(false);
  const [notices, setNotices] = useState<AdminNotice[]>([]);
  const screens = useBreakpoint();
  const [mounted, setMounted] = useState(false);

  useEffect(() => {
    setMounted(true);
  }, []);

  const isMobile = mounted && screens.lg === false;

  const router = useRouter();
  const pathname = usePathname();
  const isFixedTabbedPage =
    pathname.startsWith("/manage/system/website") ||
    pathname.startsWith("/manage/banners") ||
    pathname === "/manage/system" ||
    pathname.startsWith("/manage/system/logs");
  const selectedKey = resolveMenuKey(pathname);
  const [openKeys, setOpenKeys] = useState<string[]>(() => resolveParentMenuKeys(menuItems, resolveMenuKey(pathname)));

  useEffect(() => {
    const parentKeys = resolveParentMenuKeys(menuItems, selectedKey);
    if (parentKeys.length > 0) {
      setOpenKeys((prev) => Array.from(new Set([...prev, ...parentKeys])));
    }
  }, [selectedKey]);

  useEffect(() => {
    if (initialUser) return;
    ApiGet("/manage/user/info").then((resp) => {
      if (resp.code === 0) {
        setUserInfo(resp.data);
      }
    });
  }, [initialUser]);

  useEffect(() => {
    if (!userInfo?.isAdmin) {
      setRegistrationMode(null);
      return;
    }
    let active = true;
    const loadMode = () => {
      ApiGet<{ registrationMode?: string }>("/manage/viewer/settings")
        .then((resp) => {
          if (active && resp.code === 0) {
            setRegistrationMode(resp.data?.registrationMode ?? null);
          }
        })
        .catch(() => {
          if (active) setRegistrationMode(null);
        });
    };
    loadMode();
    const handleModeChange = (event: Event) => {
      const next = (event as CustomEvent<string>).detail;
      if (next) setRegistrationMode(next);
      else loadMode();
    };
    window.addEventListener("ecohub:registration-mode-change", handleModeChange);
    return () => {
      active = false;
      window.removeEventListener("ecohub:registration-mode-change", handleModeChange);
    };
  }, [userInfo?.isAdmin]);

  useEffect(() => {
    if (pathname.startsWith("/manage/system") || pathname.startsWith("/manage/live")) {
      if (userInfo && !userInfo.isAdmin) {
        router.replace("/manage");
      }
    }
  }, [userInfo, pathname, router]);
  // 进入后台及路由切换时刷新公告（数据重置后应消失）
  useEffect(() => {
    ApiGet("/manage/index").then((resp) => {
      if (resp.code === 0 && Array.isArray(resp.data?.notices)) {
        setNotices(resp.data.notices as AdminNotice[]);
      }
    });
  }, [pathname]);

  const onMenuClick: MenuProps["onClick"] = ({ key }) => {
    if (isMobile) {
      setDrawerOpen(false);
    }
    router.push(key);
  };

  const handleLogout = async () => {
    try {
      await ApiPost("/logout");
      notifyAuthChange();
    } catch {
    } finally {
      router.replace("/login");
    }
  };

  const onNeedMenu = useCallback((need: boolean) => {
    if (isMobile) {
      setDrawerOpen(need);
      return;
    }
    if (need) {
      setCollapsed(false);
    }
  }, [isMobile]);

  const visibleMenuItems = useMemo(() => {
    const isAdmin = Boolean(userInfo?.isAdmin);
    return menuItems
      .filter((item) => {
        if (
          item?.key === "/manage/system/website" ||
          item?.key === "sub-integrations" ||
          item?.key === "sub-system"
        ) return isAdmin;
        return true;
      })
      .map((item) => {
        if (item && item.key === "sub-film" && "children" in item && Array.isArray(item.children)) {
          return {
            ...item,
            children: item.children.filter(
              (child) => child?.key !== "/manage/live" || isAdmin,
            ),
          };
        }
        if (item && item.key === "sub-system" && "children" in item && Array.isArray(item.children)) {
          return {
            ...item,
            children: item.children.filter(
              (child) => child?.key !== "/manage/system/invites" || registrationMode === "invite",
            ),
          };
        }
        return item;
      });
  }, [userInfo?.isAdmin, registrationMode]);
  // 选中项加粗：给当前选中的菜单项挂本地类
  const menuItemsWithSelected = useMemo(() => {
    const mark = (items: typeof visibleMenuItems): typeof visibleMenuItems =>
      items.map((item) => {
        if (!item) return item;
        if ("children" in item && item.children) {
          return { ...item, children: mark(item.children as typeof visibleMenuItems) };
        }
        return "key" in item && item.key === selectedKey
          ? { ...item, className: styles.menuItemSelected }
          : item;
      }) as typeof visibleMenuItems;
    return mark(visibleMenuItems);
  }, [visibleMenuItems, selectedKey]);
  const themeMenuItems: MenuProps["items"] = [
    {
      key: "light",
      icon: <SunOutlined />,
      label: themeModeLabels.light,
    },
    {
      key: "dark",
      icon: <MoonOutlined />,
      label: themeModeLabels.dark,
    },
    {
      key: "system",
      icon: <DesktopOutlined />,
      label: themeModeLabels.system,
    },
  ];

  const menuNode = (
    <>
      <div
        className={styles.logoWrap}
        onClick={() => {
          const url = String(siteInfo?.siteUrl || "").trim() || "/";
          window.open(url, "_blank", "noopener,noreferrer");
        }}
        title={siteInfo?.siteUrl ? `打开 ${siteInfo.siteUrl}` : "打开前台首页"}
      >
        <Avatar
          src={resolveSiteLogoSrc(siteInfo?.logo)}
          size={34}
          shape="square"
          className={styles.logoIcon}
        />
        {(!collapsed || isMobile) && (
          <span className={styles.siteName}>{siteInfo?.siteName || DEFAULT_SITE_NAME}</span>
        )}
      </div>
      <div className={styles.menuTourTarget}>
        <Menu
          mode="inline"
          className={styles.menu}
          style={{ borderInlineEnd: 0 }}
          selectedKeys={[selectedKey]}
          openKeys={collapsed ? [] : openKeys}
          onOpenChange={(keys) => {
            if (!collapsed) {
              setOpenKeys(keys);
            }
          }}
          items={menuItemsWithSelected}
          onClick={onMenuClick}
        />
      </div>
      <SiderVersion
        collapsed={collapsed && !isMobile}
        isAdmin={Boolean(userInfo?.isAdmin)}
      />
    </>
  );

  return (
    <Layout className={styles.layout} hasSider={!isMobile}>
      {!isMobile ? (
        <Sider
          trigger={null}
          collapsible
          collapsed={collapsed}
          className={styles.sider}
          theme="light"
          width={240}
          collapsedWidth={80}
        >
          <div className={styles.siderInner}>{menuNode}</div>
        </Sider>
      ) : null}
      <Layout className={styles.mainLayout}>
        <Header className={styles.header}>
          <Space size="small" separator={<span className={styles.headerDivider} />}>
            <Button
              type="text"
              icon={
                isMobile ? (
                  <MenuUnfoldOutlined />
                ) : collapsed ? (
                  <MenuUnfoldOutlined />
                ) : (
                  <MenuFoldOutlined />
                )
              }
              onClick={() => {
                if (isMobile) {
                  setDrawerOpen(true);
                  return;
                }
                setCollapsed(!collapsed);
              }}
              className={styles.headerIconBtn}
             />
             <PrimarySelector isAdmin={userInfo ? Boolean(userInfo.isAdmin) : undefined} />
           </Space>

          <Space size="small" className={styles.userArea}>
            <Button
              type="text"
              icon={<GithubOutlined />}
              className={styles.headerIconBtn}
              href={PROJECT_GITHUB_URL}
              target="_blank"
              rel="noopener noreferrer"
              title="打开 GitHub 项目地址"
              aria-label="打开 GitHub 项目地址"
            />
            <Dropdown
              menu={{
                selectedKeys: [mode],
                items: themeMenuItems,
                onClick: ({ key }) => setMode(key as ThemeMode),
              }}
              placement="bottomRight"
              arrow
            >
              <Button
                type="text"
                icon={<BgColorsOutlined />}
                className={`${styles.headerIconBtn} ${styles.themeButton}`}
              >
                {!isMobile ? themeModeLabels[mode] : null}
              </Button>
            </Dropdown>
            {userInfo && (
              <HeaderAccountDropdown name={userInfo.nickName || userInfo.userName} avatar={userInfo.avatar}
                menu={{
                  items: [
                    { key: "home", icon: <HomeOutlined />, label: "回到前台" },
                    { key: "devices", icon: <DesktopOutlined aria-hidden />, label: "登录设备" },
                    { key: "tour", icon: <QuestionCircleOutlined />, label: "新手引导" },
                    { key: "logout", icon: <LogoutOutlined />, label: "退出登录" },
                  ],
                  onClick: ({ key }) => {
                    if (key === "home") router.push("/");
                    else if (key === "devices") setShowDevices(true);
                    else if (key === "tour") replayManageTour();
                    else if (key === "logout") void handleLogout();
                  },
                }}
              />
            )}
            {showDevices && userInfo && <ViewerDevices account={userInfo} onClose={() => setShowDevices(false)} />}
          </Space>
        </Header>
        <Content
          className={`${styles.content} ${isFixedTabbedPage ? styles.contentFixed : ""}`}
          style={{ flex: 1, overflow: isFixedTabbedPage ? "hidden" : "auto" }}
        >
          {notices.length > 0 && (
            <div className={styles.noticeStack}>
              {notices.map((n) => (
                <Alert
                  key={n.code || n.message}
                  type={
                    n.level === "warning"
                      ? "warning"
                      : n.level === "info"
                        ? "info"
                        : "error"
                  }
                  showIcon
                  title={n.message}
                  action={
                    n.actionPath ? (
                      <Link href={n.actionPath}>
                        <Button size="small" type="primary" danger={n.level !== "info" && n.level !== "warning"}>
                          {n.actionText || "查看"}
                        </Button>
                      </Link>
                    ) : undefined
                  }
                  className={styles.noticeAlert}
                />
              ))}
            </div>
          )}
          {/* 内容区的卡片统一圆角和边框：通过 ConfigProvider 给 Card 挂本地类 */}
          <ConfigProvider card={{ className: styles.contentCard }}>
            <ManagePermissionProvider
              canWrite={Boolean(userInfo?.canWrite)}
              isAdmin={Boolean(userInfo?.isAdmin)}
              currentUser={userInfo}
            >
              {(pathname.startsWith("/manage/system") || pathname.startsWith("/manage/live")) && !userInfo?.isAdmin ? null : children}
            </ManagePermissionProvider>
          </ConfigProvider>
        </Content>
      </Layout>
      <ManageTour
        isMobile={isMobile}
        canWrite={Boolean(userInfo?.canWrite)}
        permissionReady={userInfo != null}
        onNeedMenu={onNeedMenu}
      />
      <Drawer
        title="后台菜单"
        placement="left"
        size={280}
        open={isMobile && drawerOpen}
        onClose={() => setDrawerOpen(false)}
        className={styles.menuDrawer}
        styles={{ body: { padding: 0 } }}
      >
        <div className={styles.drawerInner}>{menuNode}</div>
      </Drawer>
    </Layout>
  );
}

export default function ManageLayoutView({
  children,
  initialUser,
}: {
  children: React.ReactNode;
  initialUser?: ManageCurrentUser;
}) {
  const initialUserId = initialUser?.id;
  const [leaving, setLeaving] = useState(false);
  useEffect(() => {
    let pending: AbortController | undefined;
    const verify = async () => {
      pending?.abort();
      const controller = new AbortController();
      pending = controller;
      try {
        const response = await fetch("/api/account/info", { cache: "no-store", signal: controller.signal });
        const account = response.ok ? (await response.json()).data : null;
        if (controller.signal.aborted) return;
        const target = response.status === 401 ? "/login"
          : response.status === 403 || (account && !account.isAdmin && !account.isVisitor) ? "/"
          : account && initialUserId && account.id !== initialUserId ? "/manage" : null;
        if (target) {
          setLeaving(true);
          window.location.replace(target);
        }
      } catch {
        // Network interruptions do not imply logout.
      }
    };
    const onStorage = (event: StorageEvent) => {
      if (event.key === AUTH_CHANGE_KEY) void verify();
    };
    window.addEventListener("storage", onStorage);
    window.addEventListener("focus", verify);
    window.addEventListener("pageshow", verify);
    return () => {
      pending?.abort();
      window.removeEventListener("storage", onStorage);
      window.removeEventListener("focus", verify);
      window.removeEventListener("pageshow", verify);
    };
  }, [initialUserId]);

  if (leaving) return null;
  return (
    <ManagePrimaryProvider>
      <ManageLayoutInner initialUser={initialUser}>{children}</ManageLayoutInner>
    </ManagePrimaryProvider>
  );
}
