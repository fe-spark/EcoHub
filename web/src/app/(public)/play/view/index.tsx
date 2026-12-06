"use client";

import React, { useState, useEffect, useRef, useCallback } from "react";
import { useRouter } from "next/navigation";
import { LoadingOutlined } from "@ant-design/icons";
import VideoPlayer from "@/components/public/VideoPlayer";
import { useAppMessage } from "@/lib/useAppMessage";
import { readHistoryMap, writeHistoryMap } from "@/lib/historyStorage";
import { buildPlayPath } from "@/lib/playNavigation";
import { trackPageView } from "@/lib/track-page-view";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import RelatedFilmsSection from "./RelatedFilmsSection";
import PlayHeaderCard from "./PlayHeaderCard";
import PlayActionBar from "./PlayActionBar";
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
  emptyMessage?: string;
}

export default function PlayPageView({
  data,
  filmId,
  initialTime,
  emptyMessage,
}: PlayPageViewProps) {
  const router = useRouter();
  const { navigate } = useContentNavigate();
  const { message } = useAppMessage();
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
  const [autoplay, setAutoplay] = useState(true);
  const [theaterMode, setTheaterMode] = useState(false);
  const [playerError, setPlayerError] = useState(false);
  const [videoAspect, setVideoAspect] = useState<string | null>(null);
  const [isSourceMenuOpen, setIsSourceMenuOpen] = useState(false);
  const [openingRelatedId, setOpeningRelatedId] = useState("");

  const activeEpRef = useRef<HTMLDivElement>(null);
  const activeTabRef = useRef<HTMLDivElement>(null);
  const sourceTabsRef = useRef<HTMLDivElement>(null);
  const episodeListRef = useRef<HTMLDivElement>(null);
  const sourceMenuRef = useRef<HTMLDivElement>(null);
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
    trackPageView({
      action: "play",
      resource: String(filmId),
      collect_source: playingSourceId,
      resource_title: currentFilm.name || "",
      resource_poster: currentFilm.picture || "",
      resource_cat: currentFilm.descriptor?.cName || "",
      path: buildPlayPath(String(filmId), playingSourceId, epIdx),
    });
  }, [currentFilm, playingSourceId, filmId, current]);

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
    const handlePointerDown = (event: MouseEvent | TouchEvent) => {
      if (!sourceMenuRef.current?.contains(event.target as Node)) {
        setIsSourceMenuOpen(false);
      }
    };

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setIsSourceMenuOpen(false);
      }
    };

    document.addEventListener("mousedown", handlePointerDown);
    document.addEventListener("touchstart", handlePointerDown);
    document.addEventListener("keydown", handleKeyDown);

    return () => {
      document.removeEventListener("mousedown", handlePointerDown);
      document.removeEventListener("touchstart", handlePointerDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, []);

  useEffect(() => {
    const scrollToTarget = (
      container: HTMLElement | null,
      target: HTMLElement | null,
      isHorizontal = false,
    ) => {
      if (!container || !target) return;
      container.scrollTo({
        [isHorizontal ? "left" : "top"]: isHorizontal
          ? target.offsetLeft - container.offsetWidth / 2 + target.offsetWidth / 2
          : target.offsetTop - container.offsetHeight / 2 + target.offsetHeight / 2,
        behavior: "smooth",
      });
    };

    if (visibleActiveEpisodeKey) {
      scrollToTarget(episodeListRef.current, activeEpRef.current);
    } else if (episodeListRef.current) {
      episodeListRef.current.scrollTo({ top: 0, behavior: "smooth" });
    }

    if (viewingSourceId) {
      scrollToTarget(sourceTabsRef.current, activeTabRef.current, true);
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

      const historyMap = readHistoryMap();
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

      historyMap[historyKey] = {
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

      writeHistoryMap(historyMap);
    },
    [currentFilm, current, playingSourceId, playingSource],
  );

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
              preferBootstrapped &&
              current?.link && (
                <VideoPlayer
                  key={`${playingSourceId}-${current.index}-${current.link}`}
                  src={current.link}
                  filmId={currentFilm?.id}
                  filmTitle={currentFilm?.name}
                  episode={typeof current.index === "number" ? current.index + 1 : 1}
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
          isSourceMenuOpen={isSourceMenuOpen}
          visibleActiveEpisodeKey={visibleActiveEpisodeKey}
          currentEpisodeKey={currentEpisodeKey}
          theaterMode={theaterMode}
          preferEnabled={preferEnabled}
          isProbing={isProbing}
          probingSourceIds={probingSourceIds}
          preferredSourceId={preferredSourceId}
          probeBySourceId={probeBySourceId}
          sourceMenuRef={sourceMenuRef}
          sourceTabsRef={sourceTabsRef}
          activeTabRef={activeTabRef}
          episodeListRef={episodeListRef}
          activeEpRef={activeEpRef}
          onToggleSourceMenu={() => setIsSourceMenuOpen((prev) => !prev)}
          onSelectViewingSource={(id) => {
            if (viewingSourceId !== id) {
              setViewingSourceId(id);
            }
            setIsSourceMenuOpen(false);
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
