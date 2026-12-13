import PlayPageView from "./view";
import { cookies } from "next/headers";
import type { CloudHistoryItem } from "@/lib/viewer-account";
import TrackPageView from "@/components/public/TrackPageView";
import {
  isServerUnauthorizedError,
  redirectToLogin,
  serverGet,
} from "@/lib/server-api";

function firstParam(value: string | string[] | undefined) {
  return Array.isArray(value) ? value[0] : value;
}

async function getPlayData(filmId: string, sourceId?: string, episodeIdx?: string) {
  const playPageResponse = await serverGet<any>("/films/play-info", {
    id: filmId,
    source: sourceId,
    playFrom: sourceId,
    preferredSource: sourceId,
    episode: episodeIdx || 0,
  });

  if (playPageResponse.code !== 0 || !playPageResponse.data?.detail) {
    return null;
  }

  return playPageResponse.data;
}

export default async function PlayPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const resolved = await searchParams;
  const filmId = String(firstParam(resolved.id) || "").trim();
  let sourceId = firstParam(resolved.source);
  let episodeIdx = firstParam(resolved.episode);
  let initialTime = firstParam(resolved.currentTime);
  const resumeFromLatest = sourceId === undefined && episodeIdx === undefined && initialTime === undefined;
  const numericId = Number(filmId);

  if (!(Number.isFinite(numericId) && numericId > 0)) {
    return <PlayPageView data={null} filmId="" emptyMessage="未找到影片参数，请返回列表重新进入播放页。" />;
  }

  let historyRevision: string | undefined;
  if ((await cookies()).has("ecohub_auth_token")) {
    try {
      const response = await serverGet<CloudHistoryItem[]>("/account/history", { mid: filmId });
      if (response.code === 0) {
        const saved = response.data[0];
        historyRevision = saved?.revision ?? "";
        const sameSource = !sourceId || sourceId === "0" || sourceId === saved?.sourceId;
        const sameEpisode = episodeIdx === undefined || Number(episodeIdx) === saved?.episodeIndex;
        if (saved && initialTime === undefined && sameSource && sameEpisode) {
          sourceId = saved.sourceId || sourceId;
          episodeIdx = String(saved.episodeIndex);
          initialTime = String(saved.currentTime);
        }
      }
    } catch {
      // Playback is still available when personal history cannot be read.
    }
  }

  let playPageData: any = null;
  let loadErrorMessage = "";
  try {
    playPageData = await getPlayData(filmId, sourceId, episodeIdx);
  } catch (error) {
    if (isServerUnauthorizedError(error)) {
      await redirectToLogin();
    }
    loadErrorMessage = "服务连接异常，请稍后刷新重试。";
  }

  if (!playPageData) {
    return (
      <PlayPageView
        data={null}
        filmId={filmId}
        emptyMessage={
          loadErrorMessage ||
          "当前影片播放数据不存在或已失效，请切换片源或返回详情页重试。"
        }
      />
    );
  }

  const filmDetail = playPageData?.detail;
  const filmPoster =
    filmDetail?.isCustomPicture && filmDetail?.customPicture
      ? filmDetail.customPicture
      : filmDetail?.picture || "";

  return (
    <>
      <TrackPageView
        action="browse"
        resource={filmId}
        resourceTitle={filmDetail?.name || ""}
        resourcePoster={filmPoster}
        resourceCat={filmDetail?.descriptor?.cName || ""}
      />
      <PlayPageView key={filmId} data={playPageData} filmId={filmId} initialTime={initialTime} historyRevision={historyRevision}
        resumeFromLatest={resumeFromLatest} />
    </>
  );
}
