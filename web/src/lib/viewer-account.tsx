"use client";

import { createContext, useContext, useLayoutEffect, type ReactNode } from "react";
import { buildPlayPath } from "@/lib/playNavigation";
import { setPersonalHistoryActive, type HistoryRecord } from "@/lib/historyStorage";

export type ViewerAccount = {
  id: number;
  userName: string;
  nickName: string;
  avatar: string;
  role: number;
};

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

export type Favorite = { id: string; name: string; picture: string };

const AccountContext = createContext<ViewerAccount | null>(null);

export function ViewerAccountProvider({ account, children }: {
  account: ViewerAccount | null;
  children: ReactNode;
}) {
  useLayoutEffect(() => {
    setPersonalHistoryActive(Boolean(account));
    return () => setPersonalHistoryActive(false);
  }, [account]);
  return <AccountContext.Provider value={account}>{children}</AccountContext.Provider>;
}

export function useViewerAccount() {
  return useContext(AccountContext);
}

export class AccountRequestError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

export async function accountRequest<T>(account: ViewerAccount, path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  headers.set("X-EcoHub-Account", String(account.id));
  if (init?.body) headers.set("Content-Type", "application/json");
  const response = await fetch(`/api/account${path}`, { ...init, headers, cache: "no-store" });
  const result = await response.json();
  if (!response.ok || result.code !== 0) {
    throw new AccountRequestError(result.msg || "账号请求失败", response.status);
  }
  return result.data;
}

export async function readCloudHistory(account: ViewerAccount): Promise<HistoryRecord[]> {
  const rows = await accountRequest<CloudHistoryItem[]>(account, "/history");
  return rows.map((item) => ({
    ...item,
    timeStamp: Date.parse(item.updatedAt),
    link: buildPlayPath(item.id, item.sourceId, item.episodeIndex, item.currentTime),
  }));
}
