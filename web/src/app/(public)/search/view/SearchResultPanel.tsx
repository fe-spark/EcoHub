"use client";

import { Button, Pagination } from "antd";
import { CaretRightOutlined, StarFilled, VideoCameraOutlined } from "@ant-design/icons";
import { FALLBACK_IMG } from "@/lib/fallbackImg";
import { stripHtmlText } from "@/lib/html-text";
import FilmList, { FilmListSkeleton } from "@/components/public/FilmList";
import HighlightMatchedText from "@/components/public/HighlightMatchedText";
import styles from "./SearchResultPanel.module.less";

function normalizeMetaValue(value?: string | number | null) {
  const text = String(value ?? "").trim();
  if (!text || text === "0") {
    return "";
  }
  return text;
}

function getPrimaryPlotTag(classTag?: string) {
  return (
    normalizeMetaValue(classTag)
      .split(/[,，/|、\s]+/)
      .map((tag) => tag.trim())
      .find(Boolean) || ""
  );
}

export default function SearchResultPanel({
  keyword,
  list,
  page,
  totalCount,
  listLoading,
  hasResults,
  sourceError,
  viewMode,
  onPlay,
  onPageChange,
}: {
  keyword: string;
  list: any[];
  page: any;
  totalCount: number;
  listLoading: boolean;
  hasResults: boolean;
  sourceError?: string;
  viewMode: "grid" | "detail";
  onPlay: (movie: { id?: string | number; sourceId?: string; sourceMid?: string | number }) => void;
  onPageChange: (page: number) => void;
}) {
  if (listLoading) {
    return <FilmListSkeleton count={12} col={6} />;
  }

  if (!hasResults) {
    return (
      <section className={styles.emptyContainer}>
        <div className={styles.emptyIconCircle}>
          <VideoCameraOutlined />
        </div>
        <h2 className={styles.emptyTitle}>
          {sourceError ? (
            sourceError
          ) : (
            <>
              未找到 &ldquo;<span className={styles.keywordHighlight}>{keyword}</span>&rdquo;
            </>
          )}
        </h2>
        <p className={styles.emptyDesc}>
          {sourceError ? "请稍后重试" : "尝试缩短或更换关键词"}
        </p>
      </section>
    );
  }

  return (
    <section className={styles.searchRes} aria-label="搜索结果">
      {viewMode === "grid" ? (
        <FilmList list={list} col={6} highlightQuery={keyword} />
      ) : (
        <div className={styles.resultList}>
          {list.map((movie: any) => {
            const displayName = stripHtmlText(movie.name) || String(movie.name || "");
            const cleanBlurb = stripHtmlText(movie.blurb);
            const scoreNum = Number(movie.score);
            const scoreStr = scoreNum > 0 ? scoreNum.toFixed(1) : "";
            const metaParts = [
              normalizeMetaValue(movie.year),
              normalizeMetaValue(movie.area),
              getPrimaryPlotTag(movie.classTag),
            ].filter(Boolean);

            return (
              <article
                key={`${movie.sourceId || ""}:${movie.id || 0}:${movie.sourceMid || 0}`}
                className={styles.searchItem}
                onClick={() => onPlay(movie)}
              >
                <div className={styles.posterWrapper}>
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img
                    src={movie.picture || FALLBACK_IMG}
                    className={styles.poster}
                    alt={displayName}
                    referrerPolicy="no-referrer"
                    loading="lazy"
                    onError={(e) => {
                      if (e.currentTarget.dataset.fallbackApplied) return;
                      e.currentTarget.dataset.fallbackApplied = "1";
                      e.currentTarget.src = FALLBACK_IMG;
                    }}
                  />
                  {scoreStr ? (
                    <span className={styles.posterScore}>
                      <StarFilled />
                      <span>{scoreStr}</span>
                    </span>
                  ) : null}
                  {movie.remarks && (
                    <span className={styles.posterRemark}>{movie.remarks}</span>
                  )}
                </div>

                <div className={styles.intro}>
                  <div className={styles.introTop}>
                    <h3 className={styles.filmName}>
                      <HighlightMatchedText
                        text={displayName}
                        query={keyword}
                        className={styles.highlightMatched}
                      />
                    </h3>
                    {movie.cName && (
                      <span className={styles.categoryTag}>{movie.cName}</span>
                    )}
                  </div>

                  {metaParts.length > 0 && (
                    <div className={styles.metaLine}>{metaParts.join(" · ")}</div>
                  )}

                  {movie.actor && (
                    <div className={styles.actorLine}>
                      <HighlightMatchedText
                        text={movie.actor}
                        query={keyword}
                        className={styles.highlightMatched}
                      />
                    </div>
                  )}

                  {cleanBlurb && <p className={styles.blurb}>{cleanBlurb}</p>}

                  <div className={styles.actionRow}>
                    <Button
                      type="primary"
                      icon={<CaretRightOutlined />}
                      className={styles.playBtn}
                      onClick={(e) => {
                        e.stopPropagation();
                        onPlay(movie);
                      }}
                    >
                      播放
                    </Button>
                  </div>
                </div>
              </article>
            );
          })}
        </div>
      )}

      {totalCount > (page?.pageSize || 12) && (
        <div className={styles.pagination}>
          <Pagination
            current={Number(page?.current) || 1}
            total={totalCount}
            pageSize={Number(page?.pageSize) || 12}
            onChange={onPageChange}
            showSizeChanger={false}
            hideOnSinglePage
          />
        </div>
      )}
    </section>
  );
}
