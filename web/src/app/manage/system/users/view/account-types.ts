export const Status = { Active: 0, Disabled: 1, Pending: 2, Rejected: 3 } as const;
export const Role = { Admin: 1, Viewer: 3 } as const;
export type AccountRow = {
  id: number;
  userName: string;
  nickName: string;
  email: string;
  avatar: string;
  role: number;
  status: number;
  deviceLimit: number;
  canWrite: boolean;
  isAdmin: boolean;
  builtin: boolean;
  registrationSource: string;
  createdAt: string;
  lastLoginAt?: string;
};
export type AccountForm = Pick<
  AccountRow,
  "userName" | "nickName" | "email" | "role" | "status" | "deviceLimit"
> & { password?: string; oldPassword?: string; confirmPassword?: string };
