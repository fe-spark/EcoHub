import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { isServerUnavailableError, serverGet } from "@/lib/server-api";
import UsersPageView from "./view";

export default async function UsersPage({
  searchParams,
}: {
  searchParams: Promise<{ tab?: string }>;
}) {
  const { tab } = await searchParams;
  const initialTab = tab === "requests" ? "requests" : "accounts";
  const cookieStore = await cookies();
  let isAdmin = false;
  try {
    const response = await serverGet<{ isAdmin?: boolean }>("/manage/user/info", undefined, {
      Cookie: cookieStore.toString(),
    });
    isAdmin = response.code === 0 && Boolean(response.data?.isAdmin);
  } catch (error) {
    if (isServerUnavailableError(error)) {
      return <UsersPageView initialTab={initialTab} />;
    }
    isAdmin = false;
  }
  if (!isAdmin) {
    redirect("/manage");
  }
  return <UsersPageView initialTab={initialTab} />;
}


