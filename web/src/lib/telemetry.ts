export interface SentryPublicConfig {
  enabled: boolean;
  dsn: string;
  environment?: string;
  tracesSampleRate?: number;
}

export interface TelemetryPublicConfig {
  analyticsEnabled: boolean;
  sentry: SentryPublicConfig;
}

interface ParsedSentryDsn {
  storeUrl: string;
  publicKey: string;
  host: string;
}

const SENTRY_CLIENT = "ecohub.web/1.0.0";
const MAX_EVENTS_PER_SESSION = 20;
const DEDUP_WINDOW_MS = 3000;

let analyticsEnabledState: boolean | null = null;
const analyticsReadyListeners = new Set<() => void>();
let sentryRuntime: {
  enabled: boolean;
  dsn: ParsedSentryDsn | null;
  environment: string;
  tracesSampleRate: number;
} = {
  enabled: false,
  dsn: null,
  environment: "production",
  tracesSampleRate: 0.1,
};

let listenersInstalled = false;
let sentCount = 0;
const recentFingerprints = new Map<string, number>();

export function parseSentryDsn(raw: string): ParsedSentryDsn | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  try {
    const url = new URL(trimmed);
    const key = url.username.trim();
    const parts = url.pathname.split("/").filter(Boolean);
    const projectId = parts[parts.length - 1] || "";
    if ((url.protocol !== "http:" && url.protocol !== "https:") || !url.host || !key || !projectId) {
      return null;
    }
    const prefix = parts.length > 1 ? `/${parts.slice(0, -1).join("/")}` : "";
    return {
      storeUrl: `${url.protocol}//${url.host}${prefix}/api/${projectId}/store/`,
      publicKey: key,
      host: url.host,
    };
  } catch {
    return null;
  }
}

export function isAnalyticsEnabled(): boolean {
  return analyticsEnabledState === true;
}

export function onAnalyticsReady(listener: () => void): () => void {
  if (analyticsEnabledState === true) {
    listener();
    return () => {};
  }
  if (analyticsEnabledState === false) {
    return () => {};
  }
  analyticsReadyListeners.add(listener);
  return () => {
    analyticsReadyListeners.delete(listener);
  };
}

export function syncTelemetryConfig(cfg?: TelemetryPublicConfig | null): void {
  if (!cfg) return;
  const wasEnabled = analyticsEnabledState === true;
  if (typeof cfg.analyticsEnabled === "boolean") {
    analyticsEnabledState = cfg.analyticsEnabled;
  }
  if (analyticsEnabledState === false) {
    analyticsReadyListeners.clear();
  } else if (!wasEnabled && analyticsEnabledState === true && analyticsReadyListeners.size > 0) {
    const callbacks = Array.from(analyticsReadyListeners);
    analyticsReadyListeners.clear();
    callbacks.forEach((cb) => cb());
  }
  const sentryCfg = cfg.sentry;
  const parsed = sentryCfg?.enabled && sentryCfg?.dsn ? parseSentryDsn(sentryCfg.dsn) : null;
  sentryRuntime = {
    enabled: Boolean(sentryCfg?.enabled && parsed),
    dsn: parsed,
    environment: sentryCfg?.environment?.trim() || "production",
    tracesSampleRate:
      typeof sentryCfg?.tracesSampleRate === "number" ? sentryCfg.tracesSampleRate : 0.1,
  };
  if (sentryRuntime.enabled) {
    installGlobalWebListeners();
  }
}

function installGlobalWebListeners(): void {
  if (listenersInstalled || typeof window === "undefined") return;
  listenersInstalled = true;

  window.addEventListener("error", (event) => {
    const msg = event.message || (event.error instanceof Error ? event.error.message : "Unhandled error");
    const stack = event.error instanceof Error ? event.error.stack || "" : "";
    captureWebError(msg, {
      category: "window.error",
      url: event.filename || window.location.pathname,
      stack,
    });
  });

  window.addEventListener("unhandledrejection", (event) => {
    const reason = event.reason;
    const msg =
      reason instanceof Error
        ? reason.message
        : typeof reason === "string"
          ? reason
          : "Unhandled promise rejection";
    const stack = reason instanceof Error ? reason.stack || "" : "";
    captureWebError(msg, {
      category: "unhandledrejection",
      url: window.location.pathname,
      stack,
    });
  });
}

function makeHexEventId(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID().replace(/-/g, "");
  }
  return Array.from({ length: 32 }, () => Math.floor(Math.random() * 16).toString(16)).join("");
}

export function captureWebError(
  err: unknown,
  meta?: { category?: string; status?: number; url?: string; stack?: string },
): void {
  if (typeof window === "undefined") return;
  if (!sentryRuntime.enabled || !sentryRuntime.dsn) return;
  if (sentCount >= MAX_EVENTS_PER_SESSION) return;

  const message =
    err instanceof Error
      ? err.message
      : typeof err === "string"
        ? err
        : String(err || "Unknown error");
  if (!message) return;

  // 防止上报请求本身失败形成递归环路
  if (meta?.url && meta.url.includes(sentryRuntime.dsn.host)) return;

  const category = meta?.category || "web.error";
  const fp = `${category}:${message}:${meta?.status ?? ""}`;
  const now = Date.now();
  const prev = recentFingerprints.get(fp);
  if (prev && now - prev < DEDUP_WINDOW_MS) return;
  recentFingerprints.set(fp, now);
  if (recentFingerprints.size > 64) {
    recentFingerprints.clear();
  }

  sentCount++;
  const stack =
    meta?.stack || (err instanceof Error && err.stack ? err.stack : "");

  const payload = {
    event_id: makeHexEventId(),
    timestamp: new Date().toISOString(),
    platform: "javascript",
    level: "error",
    environment: sentryRuntime.environment,
    message,
    tags: {
      platform: "web",
      category,
      ...(typeof meta?.status === "number" ? { "http.status": String(meta.status) } : {}),
    },
    extra: {
      page: window.location.pathname + window.location.search,
      ...(meta?.url ? { url: meta.url } : {}),
      ...(stack ? { stack } : {}),
    },
    sdk: {
      name: "ecohub.web.telemetry",
      version: "1.0.0",
    },
  };

  void fetch(sentryRuntime.dsn.storeUrl, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-Sentry-Auth": `Sentry sentry_version=7, sentry_client=${SENTRY_CLIENT}, sentry_key=${sentryRuntime.dsn.publicKey}`,
    },
    body: JSON.stringify(payload),
    keepalive: true,
  }).catch(() => {});
}
