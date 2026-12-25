"use client";

import { createContext, useContext } from "react";

export interface ManageCurrentUser {
  id: number;
  userName?: string;
  nickName?: string;
  avatar?: string;
  email?: string;
  isAdmin?: boolean;
  isVisitor?: boolean;
  builtin?: boolean;
  canWrite?: boolean;
  role?: number;
  roleName?: string;
}

interface ManagePermissionValue {
  canWrite: boolean;
  isAdmin: boolean;
  currentUser: ManageCurrentUser | null;
}

const ManagePermissionContext = createContext<ManagePermissionValue>({
  canWrite: false,
  isAdmin: false,
  currentUser: null,
});

export function ManagePermissionProvider({
  canWrite,
  isAdmin = false,
  currentUser = null,
  children,
}: {
  canWrite: boolean;
  isAdmin?: boolean;
  currentUser?: ManageCurrentUser | null;
  children: React.ReactNode;
}) {
  return (
    <ManagePermissionContext.Provider value={{ canWrite, isAdmin, currentUser }}>
      {children}
    </ManagePermissionContext.Provider>
  );
}

export function useManagePermission() {
  return useContext(ManagePermissionContext);
}
