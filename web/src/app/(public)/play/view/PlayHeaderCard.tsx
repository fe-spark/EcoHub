"use client";

import React, { useEffect, useRef, useState } from "react";
import { Tooltip } from "antd";
import {
  CalendarOutlined,
  ClockCircleOutlined,
  DownOutlined,
  EnvironmentOutlined,
  InfoCircleOutlined,
  StarFilled,
  TagOutlined,
  UpOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import { stripHtmlText } from "@/lib/html-text";
import styles from "./PlayHeaderCard.module.less";

interface PlayHeaderCardProps {
  name: string;
  picture?: string;
  remarks?: string;
  filmScore: string;
  localUpdateTime?: string;
  updateReason?: string;
  cName?: string;
  year?: string | number;
  area?: string;
  directorText?: string;
  actorText: string;
  content?: string;
}

export default function PlayHeaderCard({
  name,
  picture,
  remarks,
  filmScore,
  localUpdateTime,
  updateReason,
  cName,
  year,
  area,
  directorText,
  actorText,
  content,
}: PlayHeaderCardProps) {
  const [imgError, setImgError] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [isClamped, setIsClamped] = useState(false);
  const synopsisRef = useRef<HTMLParagraphElement | null>(null);

  const cleanContent = stripHtmlText(content);

  useEffect(() => {
    const el = synopsisRef.current;
    if (!el || expanded || !cleanContent) {
      return;
    }

    const measureClamp = () => {
      // 仅当浏览器实际发生多行截断时展示“展开”，避免宽屏未截断也出现无效按钮
      setIsClamped(el.scrollHeight > el.clientHeight + 2);
    };

    measureClamp();

    if (typeof ResizeObserver === "undefined") {
      window.addEventListener("resize", measureClamp);
      return () => window.removeEventListener("resize", measureClamp);
    }

    const observer = new ResizeObserver(measureClamp);
    observer.observe(el);
    return () => observer.disconnect();
  }, [cleanContent, expanded]);

  const showToggle = Boolean(cleanContent) && (isClamped || expanded);

  return (
    <section className={styles.detailCard} aria-label="影片详情档案">
      <div className={styles.posterBox}>
        {!imgError && picture ? (
          /* 动态影视封面地址 */
          /* eslint-disable-next-line @next/next/no-img-element */
          <img
            src={picture}
            alt={name}
            className={styles.posterImg}
            referrerPolicy="no-referrer"
            onError={() => setImgError(true)}
          />
        ) : (
          <div className={styles.posterFallback}>
            <VideoCameraOutlined />
          </div>
        )}
      </div>

      <div className={styles.detailBody}>
        <div className={styles.titleRow}>
          <div className={styles.titleMain}>
            <h1 className={styles.filmTitle}>{name}</h1>
            {remarks ? <span className={styles.statusTag}>{remarks}</span> : null}
          </div>
          <div className={styles.scoreBadge} aria-label={`评分 ${filmScore}`}>
            <StarFilled className={styles.scoreStar} />
            <span className={styles.scoreNum}>{filmScore}</span>
          </div>
        </div>

        <div className={styles.metaChips}>
          {year ? (
            <span className={styles.metaChip}>
              <CalendarOutlined />
              <span>{year}</span>
            </span>
          ) : null}
          {area ? (
            <span className={styles.metaChip}>
              <EnvironmentOutlined />
              <span>{area}</span>
            </span>
          ) : null}
          {cName ? (
            <span className={styles.metaChip}>
              <TagOutlined />
              <span>{cName}</span>
            </span>
          ) : null}
          {localUpdateTime ? (
            <span className={styles.metaChip}>
              <ClockCircleOutlined />
              <span>{localUpdateTime}</span>
              {updateReason ? (
                <Tooltip title={updateReason} placement="top">
                  <InfoCircleOutlined className={styles.infoIcon} />
                </Tooltip>
              ) : null}
            </span>
          ) : null}
        </div>

        <div className={styles.creditList}>
          {directorText ? (
            <div className={styles.creditRow}>
              <span className={styles.creditLabel}>导演</span>
              <span className={styles.creditValue}>{directorText}</span>
            </div>
          ) : null}
          <div className={styles.creditRow}>
            <span className={styles.creditLabel}>主演</span>
            <span className={styles.creditValue}>{actorText}</span>
          </div>
        </div>

        {cleanContent ? (
          <div className={styles.synopsisBox}>
            <p
              ref={synopsisRef}
              className={`${styles.synopsis} ${expanded ? styles.synopsisExpanded : ""}`}
            >
              {cleanContent}
            </p>
            {showToggle ? (
              <button
                type="button"
                className={styles.expandToggle}
                onClick={() => setExpanded((prev) => !prev)}
              >
                {expanded ? <UpOutlined /> : <DownOutlined />}
                <span>{expanded ? "收起" : "展开"}</span>
              </button>
            ) : null}
          </div>
        ) : null}
      </div>
    </section>
  );
}
