"use client";

import React, { useMemo } from "react";
import type { SourceProbeResult } from "@/lib/playSourceProbe";
import PlaySourcePicker from "./PlaySourcePicker";
import PlayEpisodeList from "./PlayEpisodeList";
import styles from "./PlaySidebar.module.less";

interface PlaySidebarProps {
  filmName: string;
  currentEpisodeName?: string;
  sources: any[];
  viewingSourceId: string;
  playingSourceId: string;
  viewingSource: any;
  visibleActiveEpisodeKey: string;
  currentEpisodeKey: string;
  theaterMode?: boolean;
  preferEnabled: boolean;
  isProbing: boolean;
  probingSourceIds: string[];
  preferredSourceId?: string;
  probeBySourceId: Record<string, SourceProbeResult>;
  episodeListRef: React.RefObject<HTMLDivElement | null>;
  activeEpRef: React.RefObject<HTMLDivElement | null>;
  onSelectViewingSource: (id: string) => void;
  onSelectEpisode: (sourceId: string, index: number, item: any) => void;
  onTogglePrefer: () => void;
  onRetestPrefer: () => void;
}

export default function PlaySidebar({
  filmName,
  currentEpisodeName,
  sources,
  viewingSourceId,
  playingSourceId,
  viewingSource,
  visibleActiveEpisodeKey,
  currentEpisodeKey,
  theaterMode = false,
  preferEnabled,
  isProbing,
  probingSourceIds,
  preferredSourceId,
  probeBySourceId,
  episodeListRef,
  activeEpRef,
  onSelectViewingSource,
  onSelectEpisode,
  onTogglePrefer,
  onRetestPrefer,
}: PlaySidebarProps) {
  const linkList: any[] = useMemo(() => {
    return Array.isArray(viewingSource?.linkList) ? viewingSource.linkList : [];
  }, [viewingSource]);

  return (
    <div className={`${styles.sidebarWrapper} ${theaterMode ? styles.theaterSidebar : ""}`}>
      <div className={styles.sidebar}>
        <div className={styles.sideHeader} title={currentEpisodeName ? `${filmName} - ${currentEpisodeName}` : filmName}>
          <div className={styles.title}>选集</div>
          {currentEpisodeName ? (
            <span className={styles.currentEpisodeBadge}>{currentEpisodeName}</span>
          ) : null}
        </div>

        <PlaySourcePicker
          sources={sources}
          viewingSourceId={viewingSourceId}
          playingSourceId={playingSourceId}
          preferEnabled={preferEnabled}
          isProbing={isProbing}
          probingSourceIds={probingSourceIds}
          preferredSourceId={preferredSourceId}
          probeBySourceId={probeBySourceId}
          onSelectViewingSource={onSelectViewingSource}
          onTogglePrefer={onTogglePrefer}
          onRetestPrefer={onRetestPrefer}
        />

        <PlayEpisodeList
          viewingSourceId={viewingSourceId}
          linkList={linkList}
          visibleActiveEpisodeKey={visibleActiveEpisodeKey}
          currentEpisodeKey={currentEpisodeKey}
          theaterMode={theaterMode}
          episodeListRef={episodeListRef}
          activeEpRef={activeEpRef}
          onSelectEpisode={onSelectEpisode}
        />
      </div>
    </div>
  );
}
