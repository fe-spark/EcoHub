"use client";

import { Button } from "antd";
import { VideoCameraOutlined } from "@ant-design/icons";
import { useViewerAccount } from "@/lib/viewer-account";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import styles from "./index.module.less";

export default function EmptyCollectGuide({ categoryName }: { categoryName?: string }) {
  const account = useViewerAccount();
  const { navigate } = useContentNavigate();
  const canCollect = account?.isAdmin === true;
  const title = categoryName ? `「${categoryName}」暂无影片` : "片库暂无影片";
  const description = canCollect ? "通过采集中心检查片源并同步影片。"
    : categoryName ? "你可以返回首页查看其他内容。" : "片库更新后，这里会显示可观看的内容。";

  return (
    <section className={`${styles.container} ${categoryName ? styles.compact : ""}`} aria-label={title}>
      <span className={styles.iconRing} aria-hidden="true"><VideoCameraOutlined /></span>
      <h2 className={styles.title}>{title}</h2>
      <p className={styles.description}>{description}</p>
      {canCollect ? (
        <Button type="primary" onClick={() => navigate("/manage/collect", "正在前往采集中心…")}>前往采集中心</Button>
      ) : categoryName ? (
        <Button onClick={() => navigate("/", "首页加载中…")}>返回首页</Button>
      ) : null}
    </section>
  );
}
