"use client";

import { useEffect, useRef } from "react";
import { usePathname, useSearchParams } from "next/navigation";
import { onAnalyticsReady } from "@/lib/telemetry";
import { sanitizeTrackingUrl, trackPageView } from "@/lib/track-page-view";

export default function RouteTracker() {
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const lastUrlRef = useRef("");

  useEffect(() => {
    if (
      !pathname ||
      pathname.startsWith("/manage") ||
      pathname.startsWith("/api") ||
      pathname === "/login" ||
      pathname === "/register"
    ) {
      return;
    }

    const queryStr = searchParams?.toString();
    const currentUrl = sanitizeTrackingUrl(queryStr ? `${pathname}?${queryStr}` : pathname);

    const report = () => {
      if (currentUrl === lastUrlRef.current) {
        return;
      }
      lastUrlRef.current = currentUrl;
      trackPageView({
        action: "browse",
        source: "web",
        page: currentUrl,
        path: currentUrl,
      });
    };

    return onAnalyticsReady(report);
  }, [pathname, searchParams]);

  return null;
}
