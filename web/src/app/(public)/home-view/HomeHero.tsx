"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Button } from "antd";
import { PlayCircleFilled } from "@ant-design/icons";
import { Autoplay, EffectCards } from "swiper/modules";
import { Swiper, SwiperSlide } from "swiper/react";
import type { Swiper as SwiperType } from "swiper";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import { resolvePlayEntryPath } from "@/lib/playNavigation";
import "swiper/css";
import "swiper/css/effect-cards";
import styles from "./HomeHero.module.less";
import deckStyles from "./HomeHeroDeck.module.less";

const AUTOPLAY_DELAY = 4800;
const SLIDE_SPEED = 500;

export interface HeroBannerItem {
  id: string;
  mid: string;
  name: string;
  poster?: string;
  picture: string;
  pictureSlide?: string;
  year?: string | number;
  cName?: string;
  area?: string;
  classTag?: string;
  actor?: string;
  director?: string;
  remark?: string;
  remarks?: string;
  blurb?: string;
  score?: string | number;
  hits?: number;
}

function parseClassTags(classTag?: string, limit = 2): string[] {
  return String(classTag || "")
    .split(/[,/，\s]+/)
    .filter(Boolean)
    .slice(0, limit);
}

function resolveHeroSummary(item: HeroBannerItem): string {
  if (item.blurb) return String(item.blurb).trim();
  if (item.director || item.actor) {
    return [
      item.director && `导演：${item.director}`,
      item.actor && `主演：${item.actor}`,
    ]
      .filter(Boolean)
      .join(" · ");
  }
  return `热播精选《${item.name || "影视"}》，点击立即进入高清播放。`;
}

function getBackdrop(item: HeroBannerItem) {
  return item.pictureSlide || item.picture || item.poster || "";
}

function getPoster(item: HeroBannerItem) {
  return item.poster || item.picture || item.pictureSlide || "";
}

export default function HomeHero({ banners }: { banners: HeroBannerItem[] }) {
  const { navigate } = useContentNavigate();
  const swiperRef = useRef<SwiperType | null>(null);
  const thumbsRef = useRef<HTMLDivElement | null>(null);
  const resumeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [activeIndex, setActiveIndex] = useState(0);
  const [swiperReady, setSwiperReady] = useState(false);

  const covers = useMemo(() => banners.filter(Boolean), [banners]);
  const multi = covers.length > 1;
  const safeIndex = covers.length
    ? Math.min(Math.max(activeIndex, 0), covers.length - 1)
    : 0;
  const active = covers[safeIndex];

  const autoplayConfig = useMemo(
    () =>
      multi
        ? {
            delay: AUTOPLAY_DELAY,
            disableOnInteraction: false,
            pauseOnMouseEnter: true,
            waitForTransition: false,
          }
        : false,
    [multi],
  );

  const clearResumeTimer = useCallback(() => {
    if (resumeTimerRef.current != null) {
      clearTimeout(resumeTimerRef.current);
      resumeTimerRef.current = null;
    }
  }, []);

  /** 中断自动轮播定时器（手动切换 / 拖拽时调用） */
  const stopAutoplay = useCallback(() => {
    clearResumeTimer();
    const swiper = swiperRef.current;
    if (swiper?.autoplay?.running) {
      swiper.autoplay.stop();
    }
  }, [clearResumeTimer]);

  /** 切换动画结束后重新计时启动自动轮播 */
  const scheduleAutoplayRestart = useCallback(() => {
    clearResumeTimer();
    if (!multi) {
      return;
    }
    const swiper = swiperRef.current;
    const delay =
      typeof swiper?.params?.speed === "number" ? swiper.params.speed : SLIDE_SPEED;
    resumeTimerRef.current = setTimeout(() => {
      resumeTimerRef.current = null;
      const s = swiperRef.current;
      if (!s || s.destroyed || !multi) {
        return;
      }
      if (!s.autoplay.running) {
        s.autoplay.start();
      }
    }, delay);
  }, [clearResumeTimer, multi]);

  /** 手动切到指定页 */
  const slideToManual = useCallback(
    (index: number) => {
      const swiper = swiperRef.current;
      if (!swiper || swiper.destroyed || swiper.activeIndex === index) {
        return;
      }
      stopAutoplay();
      swiper.slideTo(index);
      scheduleAutoplayRestart();
    },
    [scheduleAutoplayRestart, stopAutoplay],
  );

  useEffect(() => () => clearResumeTimer(), [clearResumeTimer]);

  useEffect(() => {
    const root = thumbsRef.current;
    const thumb = root?.children[safeIndex] as HTMLElement | undefined;
    if (!root || !thumb) {
      return;
    }
    const left = thumb.offsetLeft - (root.clientWidth - thumb.offsetWidth) / 2;
    root.scrollTo({ left: Math.max(0, left), behavior: "smooth" });
  }, [safeIndex]);

  if (!covers.length || !active) {
    return null;
  }

  const goPlay = (mid: string) => {
    navigate(
      resolvePlayEntryPath(mid, {
        sourceId: "0",
        episodeIndex: 0,
      }),
      "进入播放页...",
    );
  };

  const onCardClick = (index: number, mid: string) => {
    const swiper = swiperRef.current;
    if (!swiper || swiper.activeIndex === index) {
      goPlay(mid);
      return;
    }
    slideToManual(index);
  };

  const remarkText = String(active.remarks || active.remark || "").trim();
  const scoreNum = Number(active.score);
  const metaTags = Array.from(
    new Set(
      [
        active.year && String(active.year) !== "0" ? String(active.year).trim() : "",
        active.area ? String(active.area).split(/[,，/]/)[0].trim() : "",
        ...parseClassTags(active.classTag, 2),
      ].filter((tag) => Boolean(tag) && tag !== remarkText && tag !== active.cName),
    ),
  );

  return (
    <section className={styles.hero} aria-label="首页推荐">
      <div className={styles.backdrop} aria-hidden>
        <div
          key={active.id}
          className={styles.backdropImage}
          style={{ backgroundImage: `url(${getBackdrop(active)})` }}
        />
        <div className={styles.backdropShade} />
      </div>

      <div className={styles.shell}>
        <div className={styles.layout}>
          <div className={styles.copy}>
            <div className={styles.copyHead}>
              <span className={styles.badgeFeatured}>本周精选</span>
              {active.cName ? (
                <span className={styles.chip}>{active.cName}</span>
              ) : null}
              {scoreNum > 0 ? (
                <span className={styles.badgeRating}>★ {scoreNum.toFixed(1)}</span>
              ) : null}
              {multi ? (
                <span className={styles.counter}>
                  {String(safeIndex + 1).padStart(2, "0")}
                  <i>/</i>
                  {String(covers.length).padStart(2, "0")}
                </span>
              ) : null}
            </div>

            <h2 className={styles.title}>{active.name}</h2>

            {(metaTags.length > 0 || remarkText) ? (
              <div className={styles.tags} key={`${active.id}-tags-${safeIndex}`}>
                {metaTags.map((tag, idx) => (
                  <span key={`${active.id}-${idx}-${tag}`} className={styles.tag}>
                    {tag}
                  </span>
                ))}
                {remarkText ? (
                  <span className={styles.tagHighlight}>{remarkText}</span>
                ) : null}
              </div>
            ) : null}

            <p className={styles.blurb}>{resolveHeroSummary(active)}</p>

            <div className={styles.actionRow}>
              <Button
                type="primary"
                size="large"
                icon={<PlayCircleFilled />}
                className={styles.playBtn}
                onClick={() => goPlay(active.mid)}
              >
                立即播放
              </Button>
            </div>

            {multi ? (
              <div ref={thumbsRef} className={styles.thumbs} aria-label="推荐列表">
                {covers.map((item, index) => (
                  <button
                    key={`${item.id}-thumb-${index}`}
                    type="button"
                    className={`${styles.thumb} ${index === safeIndex ? styles.thumbActive : ""}`}
                    style={{ backgroundImage: `url(${getPoster(item)})` }}
                    onClick={() => slideToManual(index)}
                    aria-label={`切换到 ${item.name}`}
                    aria-current={index === safeIndex}
                  />
                ))}
              </div>
            ) : null}
          </div>

          <div className={deckStyles.deck}>
            <Swiper
              modules={[Autoplay, EffectCards]}
              className={`${deckStyles.deckSwiper} ${!swiperReady ? deckStyles.deckPending : ""}`}
              effect="cards"
              cardsEffect={{
                perSlideOffset: 15,
                perSlideRotate: 3,
                rotate: true,
                slideShadows: true,
              }}
              grabCursor={multi}
              allowTouchMove={multi}
              speed={SLIDE_SPEED}
              rewind={multi}
              autoplay={autoplayConfig}
              onSwiper={(swiper) => {
                swiperRef.current = swiper;
                setActiveIndex(swiper.activeIndex);
                setSwiperReady(true);
              }}
              onSlideChange={(swiper) => setActiveIndex(swiper.activeIndex)}
              onTouchStart={() => {
                if (multi) clearResumeTimer();
              }}
              onSliderFirstMove={() => {
                if (multi) stopAutoplay();
              }}
              onTouchMove={() => {
                if (!multi) return;
                clearResumeTimer();
                stopAutoplay();
              }}
              onTouchEnd={() => {
                if (multi) scheduleAutoplayRestart();
              }}
              onTransitionEnd={(swiper) => {
                if (multi && !swiper.destroyed && !swiper.autoplay?.running) {
                  scheduleAutoplayRestart();
                }
              }}
            >
              {covers.map((item, index) => (
                <SwiperSlide
                  key={`${item.id}-${index}`}
                  className={`${deckStyles.deckSlide} ${
                    !swiperReady && index !== safeIndex ? deckStyles.deckSlidePending : ""
                  }`}
                >
                  <button
                    type="button"
                    className={deckStyles.card}
                    onClick={() => onCardClick(index, item.mid)}
                    aria-label={
                      index === safeIndex ? `播放 ${item.name}` : `切换到 ${item.name}`
                    }
                  >
                    <span
                      className={deckStyles.cardImg}
                      style={{ backgroundImage: `url(${getPoster(item)})` }}
                    />
                    <span className={deckStyles.cardFeaturedBadge}>精选</span>
                  </button>
                  <span aria-hidden className={`swiper-slide-shadow ${deckStyles.deckShadow}`} />
                </SwiperSlide>
              ))}
            </Swiper>
          </div>
        </div>
      </div>

      {multi ? (
        <div className={deckStyles.bannerDots} role="tablist" aria-label="轮播进度">
          {covers.map((item, index) => (
            <button
              key={`${item.id}-dot-${index}`}
              type="button"
              role="tab"
              aria-selected={index === safeIndex}
              aria-label={`第 ${index + 1} 张`}
              className={`${deckStyles.bullet} ${index === safeIndex ? deckStyles.bulletActive : ""}`}
              onClick={() => slideToManual(index)}
            />
          ))}
        </div>
      ) : null}
    </section>
  );
}
