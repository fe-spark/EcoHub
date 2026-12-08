import type { Metadata, Viewport } from "next";
import { cookies, headers } from "next/headers";
import { AntdRegistry } from "@ant-design/nextjs-registry";
import GlobalThemeProvider from "@/components/theme/GlobalThemeProvider";
import SiteGuard, { SiteConfig } from "@/components/common/SiteGuard";
import { THEME_INIT_SCRIPT, THEME_COOKIE_KEY, isThemeMode } from "@/lib/theme";
import { isServerUnavailableError, serverGet } from "@/lib/server-api";
import "./globals.css";

const APP_FONT_FAMILY = [
  "Inter",
  "-apple-system",
  "BlinkMacSystemFont",
  '"Segoe UI"',
  "Roboto",
  '"Helvetica Neue"',
  "Arial",
  "sans-serif",
].join(", ");

async function getSiteConfig(): Promise<{ siteConfig: SiteConfig | null; backendDown: boolean }> {
  try {
    const response = await serverGet<SiteConfig>("/config/basic");
    if (response.code === 0 && response.data) {
      return { siteConfig: response.data, backendDown: false };
    }
  } catch (error) {
    if (isServerUnavailableError(error)) {
      return { siteConfig: null, backendDown: true };
    }
    // 其他可恢复异常降级为空配置，不把错误打到 Console overlay
  }

  return { siteConfig: null, backendDown: false };
}

export async function generateMetadata(): Promise<Metadata> {
  const { siteConfig } = await getSiteConfig();

  const generated: Metadata = {
    referrer: "no-referrer",
  };
  if (siteConfig?.siteName) generated.title = siteConfig.siteName;
  if (siteConfig?.describe) generated.description = siteConfig.describe;
  if (siteConfig?.keyword) generated.keywords = siteConfig.keyword;
  // favicon 与 SiteLogo 一致：未配置用本地默认；已配置原样使用（含相对路径 / 外链）
  // 不放 app/favicon.ico：文件约定会再注入 /favicon.ico，浏览器会盖掉这里的动态 logo
  const iconUrl = siteConfig?.logo?.trim() || "/logo.png";
  generated.icons = {
    icon: iconUrl,
    shortcut: iconUrl,
    apple: iconUrl,
  };

  return generated;
}

export const viewport: Viewport = {
  width: "device-width",
  initialScale: 1,
  viewportFit: "cover",
};

export default async function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  const { siteConfig, backendDown } = await getSiteConfig();

  const cookieStore = await cookies();
  const savedMode = cookieStore.get(THEME_COOKIE_KEY)?.value;
  const initialHasAuth = Boolean(cookieStore.get("ecohub_auth_token")?.value?.trim());
  const initialMode = isThemeMode(savedMode) ? savedMode : "dark";
  let initialEffective: "dark" | "light";
  if (initialMode !== "system") {
    initialEffective = initialMode;
  } else {
    const clientHint = (await headers()).get("sec-ch-prefers-color-scheme");
    initialEffective = clientHint === "light" || clientHint === "dark" ? clientHint : "dark";
  }

  return (
    <html lang="zh-CN" suppressHydrationWarning data-theme={initialEffective} style={{ colorScheme: initialEffective }}>
      <body>
        <script dangerouslySetInnerHTML={{ __html: THEME_INIT_SCRIPT }} />
        <AntdRegistry>
          <GlobalThemeProvider fontFamily={APP_FONT_FAMILY} initialMode={initialMode} initialEffective={initialEffective}>
            <SiteGuard initialConfig={siteConfig} initialHasAuth={initialHasAuth} initialBackendDown={backendDown}>
              {children}
            </SiteGuard>
          </GlobalThemeProvider>
        </AntdRegistry>
      </body>
    </html>
  );
}
