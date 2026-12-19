export const Status = { Active: 0, Disabled: 1 } as const;
export const Role = { Admin: 1, Visitor: 2, Viewer: 3 } as const;
export type AccountRow = {
  id: number;
  userName: string;
  nickName: string;
  email: string;
  avatar: string;
  role: number;
  status: number;
  canWrite: boolean;
  isAdmin: boolean;
  isVisitor?: boolean;
  builtin: boolean;
  registrationSource: string;
  createdAt: string;
  lastLoginAt?: string;
  hasSubscription?: boolean;
  subscriptionExpiresAt?: string;
};
export type AccountForm = Pick<
  AccountRow,
  "userName" | "nickName" | "email" | "role" | "status"
> & { password?: string; oldPassword?: string; confirmPassword?: string };
