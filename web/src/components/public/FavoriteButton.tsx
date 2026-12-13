"use client";

import { useEffect, useState } from "react";
import { StarFilled, StarOutlined, LoadingOutlined, ReloadOutlined } from "@ant-design/icons";
import { useAppMessage } from "@/lib/useAppMessage";
import { accountRequest, AccountRequestError, useViewerAccount } from "@/lib/viewer-account";

export function FavoriteButton({ mid, className }: { mid: string; className?: string }) {
  const account = useViewerAccount();
  if (!account) return null;
  return <FilmFavorite key={`${account.id}:${mid}`} accountID={account.id} mid={mid} className={className} />;
}

function FilmFavorite({ accountID, mid, className }: { accountID: number; mid: string; className?: string }) {
  const [saved, setSaved] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const [retry, setRetry] = useState(0);
  const { message } = useAppMessage();

  useEffect(() => {
    const controller = new AbortController();
    accountRequest<{ saved: boolean }>(
      { id: accountID },
      `/favorites?statusOnly=1&mid=${encodeURIComponent(mid)}`,
      { signal: controller.signal },
    )
      .then((result) => setSaved(result.saved))
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true);
      });
    return () => controller.abort();
  }, [accountID, mid, retry]);

  const label = failed ? "重试收藏状态" : saved === null ? "读取收藏…" : saved ? "已收藏" : "收藏影片";
  async function toggle() {
    if (saved === null || busy) return;
    setBusy(true);
    try {
      await accountRequest({ id: accountID }, `/favorites/${encodeURIComponent(mid)}`, {
        method: saved ? "DELETE" : "PUT",
      });
      setSaved(!saved);
      message.success(saved ? "已取消收藏" : "已收藏");
    } catch (error) {
      if (!(error instanceof AccountRequestError && error.recovery))
        message.error(error instanceof AccountRequestError ? error.message : "收藏更新失败，请重试");
    } finally {
      setBusy(false);
    }
  }
  return (
    <button
      type="button"
      className={className}
      disabled={busy || (saved === null && !failed)}
      title={label}
      aria-label={label}
      aria-pressed={saved ?? false}
      onClick={
        failed
          ? () => {
              setFailed(false);
              setRetry((value) => value + 1);
            }
          : toggle
      }
    >
      {failed ? (
        <ReloadOutlined />
      ) : saved === null || busy ? (
        <LoadingOutlined />
      ) : saved ? (
        <StarFilled aria-hidden />
      ) : (
        <StarOutlined aria-hidden />
      )}
      <span style={{ minWidth: "4em" }}>{failed ? "重试" : saved ? "已收藏" : "收藏影片"}</span>
    </button>
  );
}
