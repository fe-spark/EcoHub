"use client";

import { useEffect, useRef, useState } from "react";
import { VideoCameraOutlined } from "@ant-design/icons";
import { DailyFilm, filmTags, filmTitle } from "./dailyTypes";
import styles from "./DailyUpdatesCards.module.less";

export function DailyPoster({
  src,
  alt,
  className,
}: {
  src?: string;
  alt: string;
  className?: string;
}) {
  const [loaded, setLoaded] = useState(false);
  const [failed, setFailed] = useState(false);
  const imgRef = useRef<HTMLImageElement | null>(null);

  useEffect(() => {
    const current = imgRef.current;
    if (current && current.getAttribute("src") === (src || "") && current.complete) {
      setLoaded(current.naturalWidth > 0);
      setFailed(current.naturalWidth === 0);
      return;
    }
    setLoaded(false);
    setFailed(false);
    const frame = window.requestAnimationFrame(() => {
      const img = imgRef.current;
      if (!img || img.getAttribute("src") !== (src || "")) {
        return;
      }
      if (img.complete && img.naturalWidth > 0) {
        setLoaded(true);
      }
      if (img.complete && img.naturalWidth === 0) {
        setFailed(true);
      }
    });
    return () => window.cancelAnimationFrame(frame);
  }, [src]);

  return (
    <span className={`${styles.posterSlot} ${!loaded && !failed ? styles.loadingBg : ""}`}>
      {!failed && src ? (
        /* 封面来自采集源动态地址，保持原生 img */
        /* eslint-disable-next-line @next/next/no-img-element */
        <img
          ref={imgRef}
          src={src}
          alt={alt}
          className={`${styles.posterImg} ${className || ""} ${loaded ? styles.posterLoaded : ""}`}
          onLoad={() => setLoaded(true)}
          onError={() => {
            setFailed(true);
            setLoaded(false);
          }}
        />
      ) : null}
      {(failed || !src) && (
        <span className={styles.posterFallback} aria-hidden>
          <VideoCameraOutlined />
          <span>{alt || "暂无封面"}</span>
        </span>
      )}
    </span>
  );
}

export function DailyUpdateRail({
  rail,
  onPlay,
}: {
  rail: DailyFilm[];
  onPlay: (item: DailyFilm) => void;
}) {
  if (rail.length === 0) {
    return null;
  }

  return (
    <div className={styles.rail} aria-label="本批其他更新">
      {rail.map((item, index) => {
        const name = filmTitle(item.name);
        const itemTags = filmTags(item);
        return (
          <button
            key={index}
            type="button"
            className={styles.card}
            data-ion-slot
            data-pixel-hover
            onClick={() => onPlay(item)}
            aria-label={`播放 ${name}`}
          >
            <span className={styles.thumbBox}>
              <DailyPoster src={item.picture} alt={name} />
            </span>
            <span className={styles.cardShade} />
            {item.remarks ? <span className={styles.cardTip}>{item.remarks}</span> : null}
            {itemTags[0] ? <span className={styles.cardTagBadge}>{itemTags[0]}</span> : null}
            <span className={styles.cardMeta}>
              <span className={styles.cardName}>{name}</span>
              {itemTags.length > 0 ? (
                <span className={styles.cardTags}>{itemTags.slice(0, 2).join(" · ")}</span>
              ) : null}
            </span>
            <span className={styles.mobileBrief}>
              <span className={styles.mobileName}>{name}</span>
              {item.remarks ? <span className={styles.mobileRemark}>{item.remarks}</span> : null}
              {itemTags.length > 0 ? (
                <span className={styles.mobileTags}>{itemTags.slice(0, 2).join(" · ")}</span>
              ) : null}
            </span>
          </button>
        );
      })}
    </div>
  );
}
