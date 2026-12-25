"use client";

import React, {
  Suspense,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { usePathname, useSearchParams } from "next/navigation";
import {
  SearchOutlined,
  HistoryOutlined,
  MenuOutlined,
  HomeOutlined,
  FireOutlined,
  DownOutlined,
  GithubOutlined,
  UserOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import styles from "./index.module.less";
import { useSiteConfig } from "@/components/common/SiteGuard";
import { readHistoryMap } from "@/lib/historyStorage";
import { usePublicContentLoading } from "@/components/public/PublicContentLoading";
import { usePublicCategories } from "@/components/public/PublicCategoryContext";
import SiteLogo from "@/components/public/SiteLogo";
import { PROJECT_GITHUB_URL, DEFAULT_SITE_NAME } from "@/lib/project";
import { useThemeMode } from "@/components/theme/GlobalThemeProvider";
import { useViewerAccount } from "@/lib/viewer-account";
import { AccountMenu } from "./account-menu";
import HistoryPopover, { type HistoryItem } from "./history-popover";
import MobileNavDrawer from "./mobile-nav-drawer";

interface NavItem {
  id: string | number;
  name: string;
}

const QUICK_NAV_LIMIT = 8;

/**
 * 仅这一层调用 useSearchParams，并放在内层 Suspense 里。
 * 避免整棵 Header（含 logo img）因 query 变化被卸载重挂载而重新拉图。
 */
function SearchParamsBridge({
  onChange,
}: {
  onChange: (next: { pid: string | null }) => void;
}) {
  const searchParams = useSearchParams();
  const pid = searchParams.get("pid");

  useEffect(() => {
    onChange({ pid });
  }, [pid, onChange]);

  return null;
}

export default function Header({ navList }: { navList: NavItem[] }) {
  const { mode, setMode, effective } = useThemeMode();
  const { config: siteInfo } = useSiteConfig();
  const account = useViewerAccount();
  const [historyList, setHistoryList] = useState<HistoryItem[]>([]);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyFailed, setHistoryFailed] = useState(false);
  const [scrolled, setScrolled] = useState(false);
  const [mobileMenuVisible, setMobileMenuVisible] = useState(false);
  const [desktopCatalogOpen, setDesktopCatalogOpen] = useState(false);
  const [activeCategoryId, setActiveCategoryId] = useState("");
  const [urlPid, setUrlPid] = useState<string | null>(null);

  const [isNavigating, setIsNavigating] = useState(false);
  const [pendingCategoryId, setPendingCategoryId] = useState<string | null>(null);

  const pathname = usePathname();
  const desktopCatalogRef = useRef<HTMLDivElement>(null);
  const navHomeRef = useRef<HTMLAnchorElement>(null);
  const navCatalogRef = useRef<HTMLButtonElement>(null);
  const navMeasureRef = useRef<HTMLDivElement>(null);
  const {
    navigate: layoutNavigate,
    active: contentLoadingActive,
  } = usePublicContentLoading();

  const onSearchParamsChange = useCallback(
    (next: { pid: string | null }) => {
      setUrlPid(next.pid);
    },
    [],
  );

  useEffect(() => {
    const handleScroll = () => {
      const scrollY = window.scrollY || document.documentElement.scrollTop;
      setScrolled(scrollY > 20);
    };
    window.addEventListener("scroll", handleScroll);
    return () => window.removeEventListener("scroll", handleScroll);
  }, []);

  // 布局 content loading 结束后，同步清掉 Header 导航中状态
  if (isNavigating && !contentLoadingActive) {
    setIsNavigating(false);
    setPendingCategoryId(null);
  }

  const loadHistory = useCallback(() => {
    setHistoryLoading(true);
    setHistoryFailed(false);
    try {
      const list = Object.values(readHistoryMap());
      setHistoryList(list
        .map((item) => ({ ...item, id: String(item.id), episode: item.episode ?? "" }))
        .sort((a, b) => b.timeStamp - a.timeStamp));
    } catch {
      setHistoryFailed(true);
    } finally {
      setHistoryLoading(false);
    }
  }, []);

  const [showHistory, setShowHistory] = useState(false);
  const historyRef = useRef<HTMLDivElement>(null);
  const { activeCategoryOverridePid } = usePublicCategories();
  const quickNavs = navList.slice(0, QUICK_NAV_LIMIT);
  const [visibleQuickCount, setVisibleQuickCount] = useState(quickNavs.length);
  const activePid = pathname.startsWith("/category")
    ? urlPid
    : pathname.startsWith("/play")
      ? activeCategoryOverridePid
      : null;
  const isHomeActive = pathname === "/";
  const isLiveEnabled = Boolean(siteInfo?.liveEnabled);
  const isLiveActive = pathname.startsWith("/live");
  const isSearchActive = pathname === "/search";
  const isCategoryActive = (id: string | number) => activeCategoryId === String(id);

  // 导航进行中保持乐观高亮，避免 URL 尚未更新时被 activePid 冲掉
  if (!isNavigating) {
    const nextActiveCategoryId = activePid ? String(activePid) : "";
    if (nextActiveCategoryId !== activeCategoryId) {
      setActiveCategoryId(nextActiveCategoryId);
    }
  }

  useEffect(() => {
    const handleClickOutside = (event: MouseEvent) => {
      if (historyRef.current && !historyRef.current.contains(event.target as Node)) {
        setShowHistory(false);
      }
      if (desktopCatalogRef.current && !desktopCatalogRef.current.contains(event.target as Node)) {
        setDesktopCatalogOpen(false);
      }
    };
    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, []);

  useEffect(() => {
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setDesktopCatalogOpen(false);
        setMobileMenuVisible(false);
        setShowHistory(false);
      }
    };

    document.addEventListener("keydown", handleEscape);
    return () => document.removeEventListener("keydown", handleEscape);
  }, []);

  const quickNavSignature = quickNavs.map((nav) => `${nav.id}:${nav.name}`).join("|");

  useLayoutEffect(() => {
    const area = desktopCatalogRef.current;
    const home = navHomeRef.current;
    const catalog = navCatalogRef.current;
    const measure = navMeasureRef.current;
    if (!area || !home || !catalog || !measure) {
      return;
    }

    let cancelled = false;
    const relayout = () => {
      if (cancelled) {
        return;
      }
      const items = Array.from(measure.children) as HTMLElement[];
      const scrollerGap = parseFloat(getComputedStyle(measure).gap) || 10;
      const links = home.parentElement;
      const linksGap = links ? parseFloat(getComputedStyle(links).gap) || 14 : 14;
      const available = Math.max(
        0,
        area.clientWidth - home.offsetWidth - catalog.offsetWidth - linksGap * 2,
      );

      let used = 0;
      let count = 0;
      for (const item of items) {
        const width = item.offsetWidth;
        if (width <= 0) {
          continue;
        }
        const next = count === 0 ? width : used + scrollerGap + width;
        if (next > available - 1) {
          break;
        }
        used = next;
        count += 1;
      }

      setVisibleQuickCount((prev) => (prev === count ? prev : count));
    };

    relayout();
    const observer = new ResizeObserver(relayout);
    observer.observe(area);
    observer.observe(measure);
    document.fonts?.ready?.then(relayout);
    return () => {
      cancelled = true;
      observer.disconnect();
    };
  }, [quickNavSignature]);

  const toggleHistory = () => {
    const nextShow = !showHistory;
    setShowHistory(nextShow);
    if (nextShow) {
      loadHistory();
    }
  };

  const beginHeaderNavigation = (pendingId: string, label: string, href: string) => {
    setPendingCategoryId(pendingId);
    setDesktopCatalogOpen(false);
    setMobileMenuVisible(false);
    setIsNavigating(true);
    // 走布局级 navigate：transition 不挂在会被卸载的页面组件上
    layoutNavigate(href, label);
  };

  const navigateToCategory = (id: string | number) => {
    const nextId = String(id);

    // 已在该分类页：不重复导航（避免整页内容 loading 卡死）
    if (
      pathname.startsWith("/category") &&
      activePid !== null &&
      String(activePid) === nextId
    ) {
      setDesktopCatalogOpen(false);
      setMobileMenuVisible(false);
      return;
    }

    if (isNavigating && pendingCategoryId === nextId) {
      return;
    }

    setActiveCategoryId(nextId);
    beginHeaderNavigation(
      nextId,
      "分类加载中...",
      `/category?pid=${encodeURIComponent(nextId)}`,
    );
  };

  const navigateToHome = () => {
    if (pathname === "/") {
      return;
    }
    if (isNavigating && pendingCategoryId === "home") {
      return;
    }
    setActiveCategoryId("");
    beginHeaderNavigation("home", "首页加载中...", "/");
  };

  const navigateToLive = () => {
    if (pathname === "/live") {
      return;
    }
    if (isNavigating && pendingCategoryId === "live") {
      return;
    }
    setActiveCategoryId("");
    beginHeaderNavigation("live", "直播加载中...", "/live");
  };

  const navigateToSearch = () => {
    if (pathname === "/search") {
      window.dispatchEvent(new Event("ecohub:focus-search"));
      return;
    }
    if (isNavigating && pendingCategoryId === "search") {
      return;
    }
    beginHeaderNavigation("search", "搜索加载中...", "/search");
  };

  /** Logo 点击：优先跳转网站配置的 siteUrl，否则回前台首页 */
  const navigateFromLogo = () => {
    const siteUrl = String(siteInfo?.siteUrl || "").trim();
    if (siteUrl) {
      try {
        const target = new URL(siteUrl, window.location.origin);
        if (target.origin === window.location.origin) {
          const path = `${target.pathname}${target.search}${target.hash}` || "/";
          if (path === "/" || path === pathname) {
            if (pathname === "/") return;
            setActiveCategoryId("");
            beginHeaderNavigation("home", "首页加载中...", "/");
            return;
          }
          window.location.assign(target.href);
          return;
        }
        window.open(target.href, "_blank", "noopener,noreferrer");
        return;
      } catch {
        window.open(siteUrl, "_blank", "noopener,noreferrer");
        return;
      }
    }
    navigateToHome();
  };

  return (
    <>
      {/* useSearchParams 仅挂在空桥接组件上，fallback 也为 null，不会拆掉 logo DOM */}
      <Suspense fallback={null}>
        <SearchParamsBridge onChange={onSearchParamsChange} />
      </Suspense>
      <header
        className={`${styles.headerWrap} ${scrolled ? styles.scrolled : ""}`}
        style={{
          position: "fixed",
          top: 0,
          left: 0,
          width: "100%",
          zIndex: 1200,
          background: scrolled
            ? (effective === "light" ? "rgba(244, 246, 252, 0.82)" : "rgba(10, 11, 16, 0.82)")
            : (effective === "light" ? "rgba(244, 246, 252, 0.65)" : "rgba(10, 11, 16, 0.62)"),
          backdropFilter: scrolled ? "blur(28px) saturate(180%)" : "blur(20px) saturate(180%)",
          WebkitBackdropFilter: scrolled ? "blur(28px) saturate(180%)" : "blur(20px) saturate(180%)",
          borderBottom: scrolled
            ? (effective === "light" ? "1px solid rgba(0, 0, 0, 0.08)" : "1px solid rgba(255, 255, 255, 0.12)")
            : (effective === "light" ? "1px solid rgba(0, 0, 0, 0.05)" : "1px solid rgba(255, 255, 255, 0.08)"),
          boxShadow: scrolled
            ? (effective === "light" ? "0 4px 20px rgba(0, 0, 0, 0.06)" : "0 4px 30px rgba(0, 0, 0, 0.28)")
            : "none",
          transition: "height 0.3s cubic-bezier(0.4, 0, 0.2, 1), background 0.3s ease, box-shadow 0.3s ease, border-color 0.3s ease",
        }}
      >
        <div className={styles.headerInner}>
          {/* LOGO Area：稳定挂载，导航时不 remount */}
          <div className={styles.logoArea}>
            <button
              type="button"
              className={styles.mobileMenuTrigger}
              onClick={() => setMobileMenuVisible(true)}
              aria-label="打开导航菜单"
            >
              <MenuOutlined />
            </button>
            
            <button
              type="button"
              className={styles.siteName}
              onClick={navigateFromLogo}
              title={siteInfo?.siteUrl ? `打开 ${siteInfo.siteUrl}` : "回首页"}
            >
              <SiteLogo
                src={siteInfo?.logo}
                className={styles.logoImg}
                fetchPriority="high"
              />
              <span className={styles.logoText}>{siteInfo?.siteName || DEFAULT_SITE_NAME}</span>
            </button>
          </div>

          {/* Navigation Area - Dynamic & Flexible */}
          <div className={styles.navArea} ref={desktopCatalogRef}>
            <div className={styles.navMeasure} ref={navMeasureRef} aria-hidden="true">
              {quickNavs.map((nav) => (
                <span key={nav.id} className={styles.navItem}>
                  {nav.name}
                </span>
              ))}
            </div>
            <nav className={styles.navLinks}>
              <a
                ref={navHomeRef}
                onClick={navigateToHome}
                className={`${styles.navHomeItem} ${isHomeActive ? styles.navHomeItemActive : ""}`}
              >
                首页
              </a>

              <div className={styles.navScroller}>
                {quickNavs.slice(0, visibleQuickCount).map((nav) => {
                  const isActive = isCategoryActive(nav.id);
                  return (
                    <a
                      key={nav.id}
                      onClick={() => navigateToCategory(nav.id)}
                      className={`${styles.navItem} ${isActive ? styles.navItemActive : ""}`}
                    >
                      {nav.name}
                    </a>
                  );
                })}
              </div>

              <button
                ref={navCatalogRef}
                type="button"
                className={`${styles.navCatalogBtn} ${desktopCatalogOpen ? styles.navCatalogBtnActive : ""}`}
                onClick={() => setDesktopCatalogOpen((open) => !open)}
              >
                分类全览 <DownOutlined className={styles.navCatalogIcon} />
              </button>
            </nav>

            <div className={`${styles.navCatalogPanel} ${desktopCatalogOpen ? styles.navCatalogPanelOpen : ""}`}>
              <div className={styles.navCatalogHeader}>
                <div>
                  <span className={styles.navCatalogEyebrow}>Category Atlas</span>
                  <strong className={styles.navCatalogTitle}>全部分类</strong>
                </div>
                <span className={styles.navCatalogCount}>{navList.length} 个分类</span>
              </div>
              <div className={styles.navCatalogGrid}>
                {navList.map((nav) => {
                  const isActive = isCategoryActive(nav.id);
                  return (
                    <button
                      key={nav.id}
                      type="button"
                      className={`${styles.navCatalogItem} ${isActive ? styles.navCatalogItemActive : ""}`}
                      onClick={() => navigateToCategory(nav.id)}
                      disabled={isNavigating}
                    >
                      <span className={styles.navCatalogName}>{nav.name}</span>
                    </button>
                  );
                })}
              </div>
            </div>
          </div>

          {/* Action Area - Search & Actions */}
          <div className={styles.actionArea}>
            <div className={styles.actions}>
              {isLiveEnabled && (
                <>
                  <button
                    type="button"
                    className={`${styles.liveBtn} ${isLiveActive ? styles.active : ""}`}
                    onClick={navigateToLive}
                    title="电视直播"
                    aria-label="打开电视直播"
                  >
                    <VideoCameraOutlined className={styles.liveIcon} />
                    <span className={styles.liveText}>直播</span>
                  </button>
                  <span className={styles.actionDivider} aria-hidden="true" />
                </>
              )}
              <a
                href={PROJECT_GITHUB_URL}
                target="_blank"
                rel="noopener noreferrer"
                className={styles.actionBtn}
                title="打开 GitHub 项目地址"
                aria-label="打开 GitHub 项目地址"
              >
                <GithubOutlined />
              </a>
              {!account && (
                <div className={styles.historyWrapper} ref={historyRef}>
                  <button
                    type="button"
                    className={`${styles.actionBtn} ${showHistory ? styles.active : ""}`}
                    onClick={toggleHistory}
                    title="历史记录"
                    aria-label="打开历史记录"
                    aria-expanded={showHistory}
                    aria-controls="header-history"
                    onKeyDown={(event) => { if (event.key === "Escape") setShowHistory(false); }}
                  >
                    <HistoryOutlined />
                  </button>
                  <HistoryPopover
                    show={showHistory}
                    historyList={historyList.slice(0, 8)}
                    loading={historyLoading}
                    failed={historyFailed}
                    onRetry={loadHistory}
                    onSelect={(link) => {
                      setShowHistory(false);
                      beginHeaderNavigation(`history:${link}`, "页面加载中...", link);
                    }}
                  />
                </div>
              )}
              <button
                type="button"
                className={`${styles.actionBtn} ${isSearchActive ? styles.active : ""}`}
                onClick={navigateToSearch}
                title="搜索"
                aria-label="打开搜索页"
              >
                <SearchOutlined />
              </button>
              {account ? (
                <AccountMenu key={account.id} account={account} />
              ) : (
                <a
                  className={`${styles.actionBtn} ${styles.loginBtn}`}
                  href="/login"
                  title="登录"
                  aria-label="登录"
                  onClick={(event) => {
                    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
                    event.preventDefault();
                    const target = window.location.pathname + window.location.search + window.location.hash;
                    window.location.assign(`/login?redirect=${encodeURIComponent(target)}`);
                  }}
                >
                  <UserOutlined className={styles.loginIcon} />
                  <span className={styles.loginText}>登录</span>
                </a>
              )}
            </div>
          </div>
        </div>

        <MobileNavDrawer
          open={mobileMenuVisible}
          siteName={siteInfo?.siteName}
          navList={navList}
          isHomeActive={isHomeActive}
          isLiveEnabled={isLiveEnabled}
          isLiveActive={isLiveActive}
          isCategoryActive={isCategoryActive}
          mode={mode}
          onClose={() => setMobileMenuVisible(false)}
          onNavigateHome={navigateToHome}
          onNavigateLive={navigateToLive}
          onNavigateCategory={navigateToCategory}
          onSetMode={setMode}
        />
      </header>
    </>
  );
}
