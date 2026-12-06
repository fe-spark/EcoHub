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
  isSourceMenuOpen: boolean;
  visibleActiveEpisodeKey: string;
  currentEpisodeKey: string;
  theaterMode?: boolean;
  preferEnabled: boolean;
  isProbing: boolean;
  probingSourceIds: string[];
  preferredSourceId?: string;
  probeBySourceId: Record<string, SourceProbeResult>;
  sourceMenuRef: React.RefObject<HTMLDivElement | null>;
  sourceTabsRef: React.RefObject<HTMLDivElement | null>;
  activeTabRef: React.RefObject<HTMLDivElement | null>;
  episodeListRef: React.RefObject<HTMLDivElement | null>;
  activeEpRef: React.RefObject<HTMLDivElement | null>;
  onToggleSourceMenu: () => void;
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
  isSourceMenuOpen,
  visibleActiveEpisodeKey,
  currentEpisodeKey,
  theaterMode = false,
  preferEnabled,
  isProbing,
  probingSourceIds,
  preferredSourceId,
  probeBySourceId,
  sourceMenuRef,
  sourceTabsRef,
  activeTabRef,
  episodeListRef,
  activeEpRef,
  onToggleSourceMenu,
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
          viewingSource={viewingSource}
          isSourceMenuOpen={isSourceMenuOpen}
          preferEnabled={preferEnabled}
          isProbing={isProbing}
          probingSourceIds={probingSourceIds}
          preferredSourceId={preferredSourceId}
          probeBySourceId={probeBySourceId}
          sourceMenuRef={sourceMenuRef}
          sourceTabsRef={sourceTabsRef}
          activeTabRef={activeTabRef}
          onToggleSourceMenu={onToggleSourceMenu}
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
