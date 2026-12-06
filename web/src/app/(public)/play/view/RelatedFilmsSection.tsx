import React, { useEffect, useState } from "react";
import { AppstoreOutlined, LoadingOutlined } from "@ant-design/icons";
import FilmList from "@/components/public/FilmList";
import { ApiGet } from "@/lib/client-api";
import styles from "./RelatedFilmsSection.module.less";

interface RelatedFilmsSectionProps {
  filmId: string;
  initialList?: any[];
  onOpenPlayPage: (id: string, href: string) => void;
}

export default function RelatedFilmsSection({
  filmId,
  initialList,
  onOpenPlayPage,
}: RelatedFilmsSectionProps) {
  const [relatedFilms, setRelatedFilms] = useState<any[] | null>(
    initialList?.length ? initialList : null,
  );

  useEffect(() => {
    let cancelled = false;

    if (!filmId) return undefined;

    ApiGet<any[]>("/films/related", { id: filmId })
      .then((res) => {
        if (!cancelled) {
          setRelatedFilms(Array.isArray(res.data) ? res.data : []);
        }
      })
      .catch(() => {
        if (!cancelled) {
          setRelatedFilms([]);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [filmId]);

  return (
    <section className={styles.recommendation} aria-label="相关推荐">
      <div className={styles.sectionHeader}>
        <AppstoreOutlined className={styles.sectionIcon} />
        <h2 className={styles.sectionTitle}>相关推荐</h2>
      </div>
      {relatedFilms === null ? (
        <div className={styles.recommendationLoading}>
          <LoadingOutlined />
          <span>加载中</span>
        </div>
      ) : (
        <FilmList
          list={relatedFilms.slice(0, 12)}
          col={6}
          mobileScroll
          onOpenPlayPage={onOpenPlayPage}
        />
      )}
    </section>
  );
}
