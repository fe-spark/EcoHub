"use client";

import { createContext, useContext, useLayoutEffect, type ReactNode } from "react";
import { setPersonalHistoryActive } from "@/lib/historyStorage";

export type ViewerAccount = {
  id: number;
  userName: string;
  nickName: string;
  email?: string;
  builtin?: boolean;
  avatar: string;
  role: number;
  isAdmin: boolean;
  deviceLimit?: number;
};

export * from "./account-api";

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
