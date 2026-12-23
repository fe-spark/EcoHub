import { isAnalyticsEnabled } from "./telemetry";

const DEBOUNCE_MS = 2000;
const PLAY_DEBOUNCE_MS = 30000;
const DEVICE_ID_KEY = "eh_device_id";
const ALLOWED_QUERY_KEYS = new Set(["id", "source", "episode", "pid", "category", "sort", "wd", "tab"]);

/** 保留路径与稳定业务参数，剥离 currentTime / u / token / redirect 等动态或敏感参数 */
export function sanitizeTrackingUrl(rawUrl: string): string {
  const input = String(rawUrl || "").trim();
  if (!input) return "/";
  const hashIdx = input.indexOf("#");
  const clean = hashIdx >= 0 ? input.slice(0, hashIdx) : input;
  const qIdx = clean.indexOf("?");
  if (qIdx < 0) return clean || "/";
  const pathname = clean.slice(0, qIdx) || "/";
  const rawQuery = clean.slice(qIdx + 1);
  if (!rawQuery) return pathname;
  try {
    const src = new URLSearchParams(rawQuery);
    const kept = new URLSearchParams();
    src.forEach((value, key) => {
      if (ALLOWED_QUERY_KEYS.has(key) && value !== "") {
        kept.append(key, value);
      }
    });
    const encoded = kept.toString();
    return encoded ? `${pathname}?${encoded}` : pathname;
  } catch {
    return pathname;
  }
}

function currentScreen(): string {
  if (typeof window === "undefined" || !window.screen) {
    return "";
  }
  const w = Math.round(window.screen.width);
  const h = Math.round(window.screen.height);
  if (w <= 0 || h <= 0) {
    return "";
  }
  return `${w}x${h}`;
}

/** 获取或持久化生成客户端唯一设备 ID */
export function getOrCreateDeviceId(): string {
  if (typeof window === "undefined") {
    return "";
  }
  try {
    let did = localStorage.getItem(DEVICE_ID_KEY);
    if (!did) {
      if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
        did = `eh_did_${crypto.randomUUID().replace(/-/g, "").slice(0, 16)}`;
      } else {
        did = `eh_did_${Math.random().toString(36).slice(2, 10)}${Date.now().toString(36)}`;
      }
      localStorage.setItem(DEVICE_ID_KEY, did);
    }
    return did;
  } catch {
    return "";
  }
}

export interface TrackPageViewOptions {
  action?: "browse" | "search" | "play" | "live" | "classify" | string;
  resource?: string;
  resource_title?: string;
  resource_poster?: string;
  resource_cat?: string;
  resource_root_cat?: string;
  source?: "web" | "android" | "harmony" | "ios" | string;
  collect_source?: string;
  path?: string;
  page?: string;
  page_title?: string;
  app_version?: string;
  device_model?: string;
  device_id?: string;
}

export function trackPageView(
  actionOrOptions: string | TrackPageViewOptions,
  resource?: string,
  source: string = "web",
  path?: string,
  resourceTitle?: string,
  resourcePoster?: string,
  resourceCat?: string,
) {
  if (typeof window === "undefined" || !isAnalyticsEnabled()) {
    return;
  }

  let action = "browse";
  let finalResource = resource || "";
  let finalResourceTitle = resourceTitle || "";
  let finalResourcePoster = resourcePoster || "";
  let finalResourceCat = resourceCat || "";
  let finalResourceRootCat = "";
  let finalSource = source || "web";
  let collectSource = "";
  let finalPath = path || (window.location.pathname + window.location.search);
  let finalPage = finalPath;
  let pageTitle = typeof document !== "undefined" ? document.title : "";
  let deviceId = getOrCreateDeviceId();

  if (typeof actionOrOptions === "object" && actionOrOptions !== null) {
    action = actionOrOptions.action || "browse";
    finalResource = actionOrOptions.resource || "";
    finalResourceTitle = actionOrOptions.resource_title || finalResourceTitle;
    finalResourcePoster = actionOrOptions.resource_poster || finalResourcePoster;
    finalResourceCat = actionOrOptions.resource_cat || finalResourceCat;
    finalResourceRootCat = actionOrOptions.resource_root_cat || finalResourceRootCat;
    finalSource = actionOrOptions.source || "web";
    collectSource = actionOrOptions.collect_source || "";
    finalPath = actionOrOptions.path || (window.location.pathname + window.location.search);
    finalPage = actionOrOptions.page || finalPath;
    if (actionOrOptions.page_title) {
      pageTitle = actionOrOptions.page_title;
    }
    if (actionOrOptions.device_id) {
      deviceId = actionOrOptions.device_id;
    }
  } else if (typeof actionOrOptions === "string") {
    action = actionOrOptions;
  }

  finalPath = sanitizeTrackingUrl(finalPath);
  finalPage = sanitizeTrackingUrl(finalPage);

  const debounceWindow = action === "play" ? PLAY_DEBOUNCE_MS : DEBOUNCE_MS;
  const key = `eh-pv:${action}:${finalPath}:${finalResource}:${collectSource}`;
  const now = Date.now();
  try {
    const last = Number(sessionStorage.getItem(key) || 0);
    if (now - last < debounceWindow) {
      return;
    }
    sessionStorage.setItem(key, String(now));
  } catch {
    // ignore quota / private mode
  }

  const body = JSON.stringify({
    action,
    resource: finalResource,
    resource_title: finalResourceTitle,
    resource_poster: finalResourcePoster,
    resource_cat: finalResourceCat,
    ...(finalResourceRootCat ? { resource_root_cat: finalResourceRootCat } : {}),
    source: finalSource,
    ...(collectSource ? { collect_source: collectSource } : {}),
    path: finalPath,
    page: finalPage,
    page_title: pageTitle,
    device_id: deviceId,
    screen: currentScreen(),
  });

  const url = "/api/stats/view";
  try {
    if (typeof navigator.sendBeacon === "function") {
      if (navigator.sendBeacon(url, new Blob([body], { type: "application/json" }))) {
        return;
      }
    }
  } catch {
    // fall through
  }

  const headers: Record<string, string> = { "Content-Type": "application/json" };
  if (deviceId) {
    headers["X-Device-Id"] = deviceId;
    headers["Device-Id"] = deviceId;
  }
  void fetch(url, {
    method: "POST",
    body,
    headers,
    keepalive: true,
  }).catch(() => {});
}
