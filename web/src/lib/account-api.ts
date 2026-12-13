import type { ViewerAccount } from "./viewer-account";
import { buildPlayPath } from "./playNavigation";
import type { HistoryRecord } from "./historyStorage";

export type CloudHistoryItem = {
  id: string;
  name: string;
  picture: string;
  sourceId: string;
  episodeIndex: number;
  episode: string;
  currentTime: number;
  duration: number;
  updatedAt: string;
  revision: string;
};

export type Favorite = { id: string; name: string; picture: string; createdAt: string };

export class AccountRequestError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly recovery?: AccountRecovery,
  ) {
    super(message);
  }
}

export type AccountRecovery = "login" | "refresh";
export const ACCOUNT_RECOVERY_EVENT = "ecohub:account-recovery";

export async function accountRequest<T>(
  account: Pick<ViewerAccount, "id">,
  path: string,
  init?: RequestInit,
): Promise<T> {
  const headers = new Headers(init?.headers);
  headers.set("X-EcoHub-Account", String(account.id));
  if (typeof init?.body === "string") headers.set("Content-Type", "application/json");
  const response = await fetch(`/api/account${path}`, { ...init, headers, cache: "no-store" });
  const result = await response.json().catch(() => null);
  if (!response.ok || result?.code !== 0) {
    const recovery =
      response.status === 401
        ? "login"
        : response.status === 409 && result?.data?.reason === "account_changed"
          ? "refresh"
          : undefined;
    if (recovery && typeof window !== "undefined" && !init?.signal?.aborted) {
      window.dispatchEvent(new CustomEvent<AccountRecovery>(ACCOUNT_RECOVERY_EVENT, { detail: recovery }));
    }
    throw new AccountRequestError(result?.msg || "账号请求失败", response.status, recovery);
  }
  return result.data;
}

export async function readCloudHistory(account: ViewerAccount): Promise<HistoryRecord[]> {
  const { list: rows } = await accountRequest<{ list: CloudHistoryItem[] }>(
    account,
    "/history?current=1&pageSize=20",
  );
  return rows.map((item) => ({
    ...item,
    timeStamp: Date.parse(item.updatedAt),
    link: buildPlayPath(item.id),
  }));
}

export function needsRecovery(error: unknown) {
  return error instanceof AccountRequestError && Boolean(error.recovery);
}
