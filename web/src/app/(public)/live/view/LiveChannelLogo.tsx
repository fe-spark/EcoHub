"use client";

import React, { useState } from "react";
import { PlayCircleFilled, VideoCameraOutlined } from "@ant-design/icons";
import styles from "./LiveChannelLogo.module.less";

interface LiveChannelLogoProps {
  src?: string;
  alt: string;
  size?: "sm" | "md";
  lazy?: boolean;
}

/**
 * 直播频道台标：始终保留固定尺寸占位框，图片缺失或加载失败时原位展示回退图标，避免布局跳变。
 */
export default function LiveChannelLogo({
  src,
  alt,
  size = "sm",
  lazy = false,
}: LiveChannelLogoProps) {
  const [failedSrc, setFailedSrc] = useState("");
  const showImage = Boolean(src) && failedSrc !== src;

  return (
    <span className={`${styles.logoBox} ${size === "md" ? styles.sizeMd : styles.sizeSm}`}>
      {showImage ? (
        <img
          src={src}
          alt={alt}
          loading={lazy ? "lazy" : undefined}
          decoding="async"
          className={styles.logoImg}
          onError={() => setFailedSrc(src || "")}
        />
      ) : size === "md" ? (
        <VideoCameraOutlined className={styles.fallbackIconMd} />
      ) : (
        <PlayCircleFilled className={styles.fallbackIconSm} />
      )}
    </span>
  );
}
