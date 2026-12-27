import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { isServerUnavailableError, redirectToLogin, serverGet } from "@/lib/server-api";
import type { ManageCurrentUser } from "@/lib/manage-permission";
import ManageLayoutView from "./layout-view";

async function verifyManageUser(): Promise<ManageCurrentUser | undefined> {
  const cookieStore = await cookies();
  const authCookie = cookieStore.get("ecohub_auth_token");
  if (!authCookie?.value) {
    await redirectToLogin();
  }

  try {
    const response = await serverGet<ManageCurrentUser>("/manage/user/info", undefined, {
      Cookie: cookieStore.toString(),
    });
    if (response.code !== 0) {
      await redirectToLogin();
    }
    return response.data;
  } catch (error) {
    // 后端启动/升级/维护（503 或端口未就绪）时不误踢回登录页，交由 RootLayout 的 SiteGuard 渲染维护状态并在恢复后自动刷新重验
    if (isServerUnavailableError(error)) {
      return;
    }
    if (error && typeof error === "object" && "status" in error && error.status === 403) {
      redirect("/");
    }
    await redirectToLogin();
  }
}

export default async function ManageLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  const initialUser = await verifyManageUser();

  return (
    <ManageLayoutView initialUser={initialUser}>
      {children}
    </ManageLayoutView>
  );
}
