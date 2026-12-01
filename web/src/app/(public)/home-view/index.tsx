"use client";

import {
  VideoCameraOutlined,
  PlaySquareOutlined,
  SmileOutlined,
  RocketOutlined,
  FireOutlined,
} from "@ant-design/icons";
import FilmList from "@/components/public/FilmList";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import { resolvePlayEntryPath } from "@/lib/playNavigation";
import HomeHero, { type HeroBannerItem } from "./HomeHero";
import { RecommendSectionRow, type RecommendSection } from "./HomeRecommends";
import DailyUpdates from "./DailyUpdates";
import EmptyCollectGuide from "@/components/public/EmptyCollectGuide";
import styles from "./index.module.less";

function asHeroBanner(item: HeroBannerItem & { remark?: string }): HeroBannerItem {
  const id = String(item.mid || item.id || "").trim();
  return {
    ...item,
    id: item.id || id,
    mid: item.mid || id,
    remarks: item.remarks || item.remark || "",
  };
}

export default function HomePageView({
  data,
}: {
  data: {
    banners: HeroBannerItem[];
    recommends?: RecommendSection[];
  };
}) {
  const { navigate } = useContentNavigate();
  const heroDeck = (data.banners || []).map(asHeroBanner);
  const sections = Array.isArray(data.recommends) ? data.recommends : [];

  const goPlay = (id: string) => {
    navigate(resolvePlayEntryPath(id), "进入播放页...");
  };

  const getSectionIcon = (name: string) => {
    if (name.includes("电影")) {
      return <VideoCameraOutlined className={styles.icon} />;
    }
    if (name.includes("剧")) {
      return <PlaySquareOutlined className={styles.icon} />;
    }
    if (name.includes("动漫")) {
      return <SmileOutlined className={styles.icon} />;
    }
    return <RocketOutlined className={styles.icon} />;
  };

  const hasSections = sections.some(
    (sec) =>
      (Array.isArray(sec.items) && sec.items.length > 0) ||
      (Array.isArray(sec.hot) && sec.hot.length > 0),
  );
  const isEmpty = heroDeck.length === 0 && !hasSections;

  if (isEmpty) {
    return <EmptyCollectGuide />;
  }

  return (
    <div className={styles.container}>
      <HomeHero banners={heroDeck} />

      <DailyUpdates />

      {sections.map((section) => {
        if (section.kind !== "category") {
          return <RecommendSectionRow key={section.id} section={section} />;
        }
        const nav = section.nav;
        if (!nav || !nav.show) {
          return null;
        }
        const movies = section.items || [];
        const hot = section.hot || [];
        const displayTitle = section.title || nav.name;
        const subNavs = nav.children ?? [];

        return (
          <section key={section.id} className={styles.section}>
            <div className={styles.sectionHeader}>
              <div className={styles.headerTop}>
                <div className={styles.left}>
                  {getSectionIcon(nav.name || displayTitle)}
                  <button
                    type="button"
                    className={styles.titleBtn}
                    onClick={() => navigate(`/category?pid=${nav.id}`, "分类加载中")}
                  >
                    {displayTitle}
                  </button>
                </div>

                <div className={styles.headerRight}>
                  {subNavs.length > 0 ? (
                    <div className={styles.subNavDesktop}>
                      {subNavs.slice(0, 6).map((child) => (
                        <button
                          key={child.id}
                          type="button"
                          className={styles.subNavLink}
                          onClick={() =>
                            navigate(
                              `/category/filter?pid=${child.pid}&category=${child.id}`,
                              "分类加载中",
                            )
                          }
                        >
                          {child.name}
                        </button>
                      ))}
                    </div>
                  ) : null}
                  <button
                    type="button"
                    className={styles.more}
                    onClick={() => navigate(`/category?pid=${nav.id}`, "分类加载中")}
                  >
                    更多 &gt;
                  </button>
                </div>
              </div>
            </div>

            <div className={styles.sectionBody}>
              <div className={styles.filmGrid}>
                <FilmList
                  list={movies.slice(0, 12) as any}
                  col={6}
                  withAside
                  mobileScroll
                />
              </div>

              <aside className={styles.sideList} aria-label={`热播${nav.name || displayTitle}`}>
                <div className={styles.sideTitle}>
                  <FireOutlined className={styles.sideFireIcon} />
                  <span>热播{nav.name || displayTitle}</span>
                </div>
                {hot.length > 0 ? (
                  <div className={styles.hotGrid}>
                    {hot.slice(0, 12).map((movie, movieIndex) => (
                      <button
                        key={`${section.id}-hot-${movie.id}-${movieIndex}`}
                        type="button"
                        className={styles.hotItem}
                        onClick={() => goPlay(String(movie.id))}
                      >
                        <span className={styles.rank}>{movieIndex + 1}</span>
                        <span className={styles.name}>{movie.name}</span>
                      </button>
                    ))}
                  </div>
                ) : (
                  <div className={styles.hotEmpty}>暂无热播影片</div>
                )}
              </aside>
            </div>
          </section>
        );
      })}
    </div>
  );
}
