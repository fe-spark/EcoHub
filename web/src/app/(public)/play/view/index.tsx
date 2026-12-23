"use client";

import React, { useState, useEffect, useRef, useCallback } from "react";
import { Alert, Button } from "antd";
import { useRouter } from "next/navigation";
import { LoadingOutlined } from "@ant-design/icons";
import VideoPlayer from "@/components/public/VideoPlayer";
import { useAppMessage } from "@/lib/useAppMessage";
import { readHistoryMap, writeHistoryMap, type HistoryRecord } from "@/lib/historyStorage";
import { useViewerAccount } from "@/lib/viewer-account";
import { useCloudProgress } from "@/lib/use-cloud-progress";
import { FavoriteButton } from "@/components/public/FavoriteButton";
import { buildPlayPath } from "@/lib/playNavigation";
import { onAnalyticsReady } from "@/lib/telemetry";
import { trackPageView } from "@/lib/track-page-view";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import RelatedFilmsSection from "./RelatedFilmsSection";
import PlayHeaderCard from "./PlayHeaderCard";
import PlayActionBar from "./PlayActionBar";
import actionStyles from "./PlayActionBar.module.less";
import PlaySidebar from "./PlaySidebar";
import PlayTopStageBar from "./PlayTopStageBar";
import { useSourcePrefer } from "./useSourcePrefer";
import {
  formatLocalUpdateTime,
  formatActorNames,
  resolveFilmScore,
  makeEpisodeKey,
  buildPlayLink,
  buildInitialPlaybackState,
} from "./formatters";
import styles from "./index.module.less";

interface PlayPageViewProps {
  data: any;
  filmId: string;
  initialTime?: string;
  historyRevision?: string;
  resumeFromLatest?: boolean;
  emptyMessage?: string;
}

export default function PlayPageView({
  data,
  filmId,
  initialTime,
  historyRevision,
  resumeFromLatest,
  emptyMessage,
}: PlayPageViewProps) {
  const router = useRouter();
  const { navigate } = useContentNavigate();
  const { message } = useAppMessage();
  const account = useViewerAccount();
  const { save: saveCloudProgress, retry: retryCloudProgress, issue: syncIssue, resumePosition, restoring } =
    useCloudProgress(filmId, historyRevision, resumeFromLatest);
  const initialPlaybackState = buildInitialPlaybackState(data, initialTime);

  const [playingSourceId, setPlayingSourceId] = useState(
    initialPlaybackState.playingSourceId,
  );
  const [viewingSourceId, setViewingSourceId] = useState(
    initialPlaybackState.viewingSourceId,
  );
  const [current, setCurrent] = useState<any>(initialPlaybackState.current);
  const [playInitialTime, setPlayInitialTime] = useState(
    initialPlaybackState.playInitialTime,
  );
  const progressUrlMarkRef = useRef<string | null>(null);
  const [autoplay, setAutoplay] = useState(true);
  const [theaterMode, setTheaterMode] = useState(false);
  const [playerError, setPlayerError] = useState(false);
  const [videoAspect, setVideoAspect] = useState<string | null>(null);
  const [openingRelatedId, setOpeningRelatedId] = useState("");

  const activeEpRef = useRef<HTMLDivElement>(null);
  const episodeListRef = useRef<HTMLDivElement>(null);
  const reportedPlaybackKeys = useRef<Set<string>>(new Set());

  const currentFilm = data?.detail;
  const viewingSource = currentFilm?.list?.find((item: any) => item.id === viewingSourceId);
  const playingSource = currentFilm?.list?.find((item: any) => item.id === playingSourceId);

  const handleVideoSize = useCallback((width: number, height: number) => {
    setVideoAspect(`${width} / ${height}`);
  }, []);

  const applyPlaybackSelection = useCallback(
    (nextSourceId: string, episodeIndex: number, currentPlay: any, nextInitialTime = 0) => {
      setCurrent(currentPlay ? { index: episodeIndex, ...currentPlay } : null);
      setPlayingSourceId(nextSourceId);
      setViewingSourceId(nextSourceId);
      setPlayInitialTime(nextInitialTime);
      setPlayerError(false);
    },
    [],
  );

  const [appliedDraft, setAppliedDraft] = useState<typeof resumePosition>(null);
  const applyingDraft = !!resumePosition && resumePosition !== appliedDraft;
  useEffect(() => {
    if (!applyingDraft || !resumePosition) return;
    setAppliedDraft(resumePosition);
    const index = resumePosition.episodeIndex ?? 0;
    const source = currentFilm?.list?.find((item: { id: string }) => item.id === resumePosition.sourceId);
    const episode = source?.linkList?.[index];
    if (episode) applyPlaybackSelection(source.id, index, episode, resumePosition.currentTime ?? 0);
  }, [applyingDraft, applyPlaybackSelection, currentFilm, resumePosition]);

  const {
    preferEnabled,
    preferBootstrapped,
    isProbing,
    probeBySourceId,
    probingSourceIds,
    preferredSourceId,
    holdPlayerForPrefer,
    togglePrefer,
    retestPrefer,
    skipPrefer,
    lockManualSource,
  } = useSourcePrefer({
    filmId,
    currentFilm,
    playingSourceId,
    currentEpisodeIndex: current?.index ?? 0,
    playInitialTime,
    onApplyPlayback: applyPlaybackSelection,
  });

  const handlePlayStart = useCallback(() => {
    setPlayerError(false);
    if (!currentFilm || !playingSourceId) return;
    const epIdx = current?.index ?? 0;
    const key = `${filmId}:${playingSourceId}:${epIdx}`;
    if (reportedPlaybackKeys.current.has(key)) {
      return;
    }
    reportedPlaybackKeys.current.add(key);
    const collectSource = String(playingSource?.sourceId || playingSourceId || "").trim();
    const resolvedCategory =
      data?.breadcrumb?.subName ||
      data?.breadcrumb?.rootName ||
      currentFilm.descriptor?.cName ||
      "";
    onAnalyticsReady(() => {
      trackPageView({
        action: "play",
        resource: String(filmId),
        collect_source: collectSource,
        resource_title: currentFilm.name || "",
        resource_poster: currentFilm.picture || "",
        resource_cat: resolvedCategory,
        resource_root_cat: data?.breadcrumb?.rootName || "",
        page_title: currentFilm.name || "",
        path: buildPlayPath(String(filmId), playingSourceId, epIdx),
      });
    });
  }, [currentFilm, data?.breadcrumb, playingSource?.sourceId, playingSourceId, filmId, current]);

  const handlePlayerError = useCallback(
    (err?: any) => {
      console.warn("Playback error encountered on source:", playingSourceId, err);
      setPlayerError(true);
      message.error("源加载失败，请切换线路重试");
    },
    [playingSourceId, message],
  );

  const currentEpisodeKey =
    current && playingSourceId ? makeEpisodeKey(playingSourceId, current.index) : "";
  const visibleActiveEpisodeKey =
    viewingSourceId === playingSourceId ? currentEpisodeKey : "";
  const hasNext =
    playingSource && current && current.index < (playingSource?.linkList?.length ?? 0) - 1;

  useEffect(() => {
    const epContainer = episodeListRef.current;
    if (!epContainer) return;
    if (visibleActiveEpisodeKey && activeEpRef.current) {
      const target = activeEpRef.current;
      epContainer.scrollTo({
        top: target.offsetTop - epContainer.offsetHeight / 2 + target.offsetHeight / 2,
        behavior: "smooth",
      });
    } else {
      epContainer.scrollTo({ top: 0, behavior: "smooth" });
    }
  }, [visibleActiveEpisodeKey, viewingSourceId]);

  const handlePlayNext = () => {
    if (!hasNext) {
      message.info("已是最后一集");
      return;
    }

    const nextEpisodeIndex = current.index + 1;
    const nextEpisode = playingSource?.linkList?.[nextEpisodeIndex];
    if (nextEpisode) {
      applyPlaybackSelection(playingSourceId, nextEpisodeIndex, nextEpisode);
    }

    router.replace(buildPlayPath(String(filmId), playingSourceId, nextEpisodeIndex), {
      scroll: false,
    });
  };

  const handleOpenRelatedFilm = useCallback(
    (id: string, href: string) => {
      if (!id || id === String(filmId)) {
        return;
      }
      setOpeningRelatedId(id);
      window.location.assign(href);
    },
    [filmId],
  );

  const persistHistory = useCallback(
    (currentTime?: number, duration?: number) => {
      if (!currentFilm || !current || !playingSourceId) return;

      if (account && (!Number.isFinite(currentTime) || (currentTime ?? 0) <= 0 || !Number.isFinite(duration) || (duration ?? 0) <= 0)) return;
      const historyMap = account ? {} : readHistoryMap();
      const historyKey = String(currentFilm.id);
      const previousRecord = historyMap[historyKey];
      const nextCurrentTime =
        typeof currentTime === "number" && Number.isFinite(currentTime)
          ? currentTime
          : previousRecord?.currentTime || 0;
      const nextDuration =
        typeof duration === "number" && Number.isFinite(duration)
          ? duration
          : previousRecord?.duration || 0;

      if (!account && typeof currentTime === "number" && Number.isFinite(currentTime) && typeof window !== "undefined") {
        const sec = Math.max(0, Math.floor(currentTime));
        // 起播瞬间的 0 不覆盖地址栏里的续播参数；拖到开头后的 0 要写进去
        if (!(sec === 0 && progressUrlMarkRef.current == null)) {
          const mark = `${current.index}:${sec}`;
          if (progressUrlMarkRef.current !== mark) {
            progressUrlMarkRef.current = mark;
            const path = buildPlayPath(String(filmId), playingSourceId, current.index, sec);
            const here = `${window.location.pathname}${window.location.search}`;
            if (here !== path) {
              window.history.replaceState(window.history.state, "", path);
            }
          }
        }
      }

      const record: HistoryRecord = {
        ...(previousRecord ?? {}),
        id: currentFilm.id,
        name: currentFilm.name,
        picture: currentFilm.picture,
        sourceId: playingSourceId,
        episodeIndex: current.index,
        sourceName: playingSource?.name || "默认源",
        episode: current.episode || "正在观看",
        timeStamp: Date.now(),
        link: buildPlayLink(currentFilm.id, playingSourceId, current.index, nextCurrentTime),
        currentTime: nextCurrentTime,
        duration: nextDuration,
        devices: window.innerWidth <= 768,
      };

      if (account) {
        saveCloudProgress(record);
      } else {
        historyMap[historyKey] = record;
        writeHistoryMap(historyMap);
      }
    },
    [account, filmId, currentFilm, current, playingSourceId, playingSource, saveCloudProgress],
  );

  useEffect(() => {
    progressUrlMarkRef.current = null;
  }, [playingSourceId, current?.index]);

  useEffect(() => {
    persistHistory();
  }, [persistHistory]);

  const handleTimeUpdate = useCallback(
    (currentTime: number, duration: number) => {
      persistHistory(currentTime, duration);
    },
    [persistHistory],
  );

  if (!data || !currentFilm) {
    return (
      <div className={styles.emptyPage}>
        <div className={styles.emptyCard}>
          <div className={styles.emptyEyebrow}>Play Unavailable</div>
          <h1 className={styles.emptyTitle}>当前内容无法播放</h1>
          <p className={styles.emptyDescription}>
            {emptyMessage || "未获取到影片播放数据，请返回重试。"}
          </p>
          <div className={styles.emptyActions}>
            <button
              type="button"
              className={styles.emptyPrimaryAction}
              onClick={() => router.back()}
            >
              返回
            </button>
            <button
              type="button"
              className={styles.emptySecondaryAction}
              onClick={() => router.push("/")}
            >
              首页
            </button>
          </div>
        </div>
      </div>
    );
  }

  const localUpdateTime = formatLocalUpdateTime(currentFilm.localUpdateTime);
  const descriptor = currentFilm.descriptor;
  const filmScore = resolveFilmScore(descriptor);
  const actorText = formatActorNames(descriptor?.actor);
  const directorText = descriptor?.director
    ? formatActorNames(descriptor.director)
    : "";
  const remarks = String(descriptor?.remarks || "").trim();
  const cName = String(descriptor?.cName || "").trim();
  const filmPid = Number(currentFilm.pid) || 0;
  const filmCid = Number(currentFilm.cid) || 0;
  const filmRawPid = Number(currentFilm.rawPid) || 0;
  const filmRawCid = Number(currentFilm.rawCid) || 0;

  return (
    <div className={styles.container}>
      {openingRelatedId && (
        <div className={styles.pageOpeningMask}>
          <LoadingOutlined />
          <span>加载中...</span>
        </div>
      )}
      <div className={styles.bgWrapper}>
        {currentFilm.picture ? (
          /* eslint-disable-next-line @next/next/no-img-element */
          <img src={currentFilm.picture} className={styles.bgPoster} alt="background" />
        ) : null}
        <div className={styles.mask} />
      </div>

      {/* 顶部舞台栏：首页 > 一级大类 > 二级分类 > 片名/集数 + 剧场宽屏开关 */}
      <PlayTopStageBar
        breadcrumb={data?.breadcrumb}
        filmPid={filmPid}
        filmCid={filmCid}
        filmRawPid={filmRawPid}
        filmRawCid={filmRawCid}
        cName={cName}
        filmName={currentFilm.name}
        episodeName={current?.episode}
        theaterMode={theaterMode}
        onToggleTheater={() => setTheaterMode((prev) => !prev)}
        onNavigate={navigate}
      />

      {/* 首屏核心剧场区：左播放器 + 右选集 */}
      <div className={`${styles.mainContent} ${theaterMode ? styles.theaterLayout : ""}`}>
        <div className={styles.leftColumn}>
          {syncIssue?.kind === "retrying" && (
            <Alert
              type="info"
              title="观看进度未同步"
              action={<Button size="small" onClick={retryCloudProgress}>重试</Button>}
            />
          )}
          {syncIssue?.kind === "session" && <Alert type="warning" title="登录状态已变化" />}
          {syncIssue?.kind === "forbidden" && <Alert type="warning" title="无法同步观看进度" />}
          <div
            className={`${styles.playerWrapper} ${playerError ? styles.isPlayerError : ""}`}
            style={videoAspect ? ({ "--video-aspect": videoAspect } as React.CSSProperties) : undefined}
          >
            {holdPlayerForPrefer ? (
              <div className={styles.preferOverlay}>
                <div className={styles.preferCard}>
                  <div className={styles.preferBars} aria-hidden="true">
                    <span />
                    <span />
                    <span />
                  </div>
                  <div className={styles.preferTitle}>线路测速中</div>
                  <div className={styles.preferHint}>自动选择最快线路</div>
                  {preferBootstrapped ? (
                    <button type="button" className={styles.preferSkip} onClick={skipPrefer}>
                      跳过
                    </button>
                  ) : null}
                </div>
              </div>
            ) : (
              !restoring && !applyingDraft && preferBootstrapped &&
              current?.link && (
                <VideoPlayer
                  key={`${playingSourceId}-${current.index}-${current.link}`}
                  src={current.link}
                  filmId={currentFilm?.id}
                  filmTitle={currentFilm?.name}
                  episode={typeof current.index === "number" ? current.index + 1 : 1}
                  totalEpisodes={playingSource?.linkList?.length || 0}
                  initialTime={playInitialTime}
                  autoplay={autoplay}
                  onEnded={() => autoplay && handlePlayNext()}
                  onTimeUpdate={handleTimeUpdate}
                  onPlayStart={handlePlayStart}
                  onError={handlePlayerError}
                  onVideoSize={handleVideoSize}
                />
              )
            )}
          </div>

          <PlayActionBar
            currentEpisodeName={current?.episode}
            playingSourceName={playingSource?.name}
            autoplay={autoplay}
            hasNext={Boolean(hasNext)}
            actions={account && <FavoriteButton mid={filmId} className={actionStyles.actionBtn} />}
            onToggleAutoplay={() => setAutoplay(!autoplay)}
            onPlayNext={handlePlayNext}
          />
        </div>

        <PlaySidebar
          filmName={currentFilm.name}
          currentEpisodeName={current?.episode}
          sources={currentFilm?.list}
          viewingSourceId={viewingSourceId}
          playingSourceId={playingSourceId}
          viewingSource={viewingSource}
          visibleActiveEpisodeKey={visibleActiveEpisodeKey}
          currentEpisodeKey={currentEpisodeKey}
          theaterMode={theaterMode}
          preferEnabled={preferEnabled}
          isProbing={isProbing}
          probingSourceIds={probingSourceIds}
          preferredSourceId={preferredSourceId}
          probeBySourceId={probeBySourceId}
          episodeListRef={episodeListRef}
          activeEpRef={activeEpRef}
          onSelectViewingSource={(id) => {
            if (viewingSourceId !== id) {
              setViewingSourceId(id);
            }
          }}
          onSelectEpisode={(sourceId, index, item) => {
            lockManualSource();
            applyPlaybackSelection(sourceId, index, item);
            router.replace(buildPlayPath(String(filmId), sourceId, index), {
              scroll: false,
            });
          }}
          onTogglePrefer={togglePrefer}
          onRetestPrefer={retestPrefer}
        />
      </div>

      {/* 播放器下方：杂志级影视档案卡（含竖版海报 + 元数据 + 简介） */}
      <PlayHeaderCard
        key={filmId}
        name={currentFilm.name}
        picture={currentFilm.picture}
        remarks={remarks}
        filmScore={filmScore}
        localUpdateTime={localUpdateTime}
        updateReason={currentFilm.updateReason}
        cName={data?.breadcrumb?.subName || data?.breadcrumb?.rootName || cName}
        year={descriptor?.year}
        area={descriptor?.area}
        directorText={directorText}
        actorText={actorText}
        content={descriptor?.content}
      />

      <RelatedFilmsSection
        filmId={filmId}
        initialList={data?.relate}
        onOpenPlayPage={handleOpenRelatedFilm}
      />
    </div>
  );
}
