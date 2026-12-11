import axios, { AxiosInstance } from "axios";
import { message } from "@/lib/app-message";
import { captureWebError } from "@/lib/telemetry";

export interface ApiResponse<T = any> {
  code: number;
  msg: string;
  data: T;
}

export function redirectToClientLogin() {
  if (typeof window !== "undefined" && window.location.pathname !== "/login") {
    const current = `${window.location.pathname}${window.location.search}`;
    window.location.href = `/login?redirect=${encodeURIComponent(current)}`;
  }
}

export const SITE_MAINTENANCE_EVENT = "ecohub:site-maintenance";

let pendingHealthProbe: Promise<boolean> | null = null;

export function notifySiteMaintenance(): void {
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(SITE_MAINTENANCE_EVENT));
  }
}

export async function checkBackendMaintenance(): Promise<boolean> {
  if (typeof window === "undefined") {
    return false;
  }
  if (pendingHealthProbe) {
    return pendingHealthProbe;
  }
  pendingHealthProbe = (async () => {
    try {
      const resp = await fetch("/api/health", { cache: "no-store" });
      if (resp.status === 503 || resp.status === 502 || resp.status === 504) {
        notifySiteMaintenance();
        return true;
      }
      return false;
    } catch {
      notifySiteMaintenance();
      return true;
    } finally {
      pendingHealthProbe = null;
    }
  })();
  return pendingHealthProbe;
}

const instance: AxiosInstance = axios.create({
  baseURL: "/api",
  timeout: 80000,
  withCredentials: true,
});

instance.interceptors.response.use(
  (response) => {
    return response.data;
  },
  async (error) => {
    // 主动取消的请求不提示。
    if (axios.isCancel(error)) {
      return Promise.reject(error);
    }
    // 版本号冲突交给调用方处理，按普通响应返回（code 为 409）。
    if (error.response?.status === 409 && error.response.data) {
      return error.response.data;
    }
    if (error.response?.status === 401) {
      message.error(error.response.data?.msg || "请先登录");
      redirectToClientLogin();
    } else if (error.response?.status === 403) {
      if (error.response.data?.data?.private_access) {
        message.error(error.response.data?.msg || "私有化访问验证失败");
        redirectToClientLogin();
      } else {
        message.error(error.response.data?.msg || "无访问权限");
      }
    } else if (error.response?.status === 503) {
      notifySiteMaintenance();
    } else if (
      !error.response ||
      error.response.status === 502 ||
      error.response.status === 504
    ) {
      captureWebError(error.message || "API Gateway/Network error", {
        category: "web.api",
        status: error.response?.status,
        url: error.config?.url,
      });
      const inMaintenance = await checkBackendMaintenance();
      if (!inMaintenance) {
        message.error("服务器繁忙，请稍后再试");
      }
    } else {
      if (error.response?.status >= 500) {
        captureWebError(error.response?.data?.msg || error.message || "API Server error", {
          category: "web.api",
          status: error.response.status,
          url: error.config?.url,
        });
      }
      message.error("服务器繁忙，请稍后再试");
    }

    return Promise.reject(error);
  },
);

export interface ApiRequestOptions {
  signal?: AbortSignal;
}

export const ApiGet = <T = any>(
  url: string,
  params?: Record<string, any>,
  timeout?: number,
  options?: ApiRequestOptions,
): Promise<ApiResponse<T>> => {
  return instance.get(url, {
    params,
    ...(timeout ? { timeout } : {}),
    ...(options?.signal ? { signal: options.signal } : {}),
  }) as any;
};

export const ApiPost = <T = any>(
  url: string,
  data?: any,
  options?: ApiRequestOptions,
): Promise<ApiResponse<T>> => {
  return instance.post(url, data, options) as any;
};

export const ApiPut = <T = any>(
  url: string,
  data?: any,
  options?: ApiRequestOptions,
): Promise<ApiResponse<T>> => {
  return instance.put(url, data, options) as any;
};

export const ApiPatch = <T = any>(
  url: string,
  data?: any,
  options?: ApiRequestOptions,
): Promise<ApiResponse<T>> => {
  return instance.patch(url, data, options) as any;
};

export const ApiDelete = <T = any>(
  url: string,
  options?: ApiRequestOptions,
): Promise<ApiResponse<T>> => {
  return instance.delete(url, options) as any;
};

/** 版本号冲突时服务端返回的 code。 */
export const API_CONFLICT = 409;

/** 写请求的主站上下文已过期。 */
export const API_PRIMARY_MISMATCH = 40901;

/** 长耗时请求（如批量站点连通性检测），可单独指定超时时间（ms）。 */
export const ApiPostLong = <T = any>(
  url: string,
  data?: any,
  timeout = 300000,
): Promise<ApiResponse<T>> => {
  return instance.post(url, data, { timeout }) as any;
};

export default instance;
