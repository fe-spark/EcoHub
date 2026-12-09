export interface ProvideUrlOptions {
  siteUrl?: string;
  fallbackOrigin?: string;
  privateAccess?: boolean;
  provideKey?: string;
  withKey?: boolean;
}

export function resolveProvideOrigin(siteUrl?: string, fallbackOrigin?: string): string {
  const configured = String(siteUrl || "").trim().replace(/\/+$/, "");
  if (configured) {
    return configured;
  }
  if (fallbackOrigin) {
    return fallbackOrigin.trim().replace(/\/+$/, "");
  }
  if (typeof window !== "undefined") {
    return window.location.origin;
  }
  return "";
}

export function buildProvideSubscribeUrl(path: string, options: ProvideUrlOptions = {}): string {
  const origin = resolveProvideOrigin(options.siteUrl, options.fallbackOrigin);
  if (!origin) return path;

  const cleanKey = String(options.provideKey || "").trim();
  if (options.withKey && options.privateAccess && cleanKey) {
    const delimiter = path.includes("?") ? "&" : "?";
    return `${origin}${path}${delimiter}key=${encodeURIComponent(cleanKey)}`;
  }
  return `${origin}${path}`;
}

export async function copyTextToClipboard(
  text: string,
  inputEl?: HTMLInputElement | null,
): Promise<boolean> {
  if (!text) return false;
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 非 HTTPS 内网环境或权限受限时回退 execCommand
    }
  }
  if (inputEl) {
    try {
      inputEl.focus();
      inputEl.select();
      inputEl.setSelectionRange(0, text.length);
      if (document.execCommand("copy")) {
        return true;
      }
    } catch {
      // 继续尝试临时 textarea 兜底
    }
  }
  if (typeof document === "undefined") return false;
  const textarea = document.createElement("textarea");
  try {
    textarea.value = text;
    textarea.setAttribute("readonly", "");
    textarea.style.position = "fixed";
    textarea.style.left = "-9999px";
    textarea.style.top = "-9999px";
    textarea.style.opacity = "0";
    document.body.appendChild(textarea);
    textarea.focus();
    textarea.select();
    textarea.setSelectionRange(0, text.length);
    return document.execCommand("copy");
  } catch {
    return false;
  } finally {
    if (textarea.parentNode) {
      textarea.parentNode.removeChild(textarea);
    }
  }
}
