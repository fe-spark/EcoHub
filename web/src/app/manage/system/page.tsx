import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { isServerUnavailableError, serverGet } from "@/lib/server-api";

interface SystemRedirectPageProps {
  searchParams?: Promise<{ tab?: string }>;
}

export default async function SystemRedirectPage({ searchParams }: SystemRedirectPageProps) {
  const params = await searchParams;
  const tab = params?.tab;
  const cookieStore = await cookies();
  let isAdmin = false;
  try {
    const response = await serverGet<{ isAdmin?: boolean }>("/manage/user/info", undefined, {
      Cookie: cookieStore.toString(),
    });
    isAdmin = response.code === 0 && Boolean(response.data?.isAdmin);
  } catch (error) {
    if (isServerUnavailableError(error)) {
      return null;
    }
    isAdmin = false;
  }

  if (!isAdmin) {
    redirect("/manage");
  }
  if (tab === "website") {
    redirect("/manage/system/website");
  }
  if (tab === "notify" || tab === "tmdb" || tab === "proxy" || tab === "security" || tab === "logs" || tab === "users") {
    redirect(`/manage/system/${tab}`);
  }
  redirect("/manage/system/proxy");
}
