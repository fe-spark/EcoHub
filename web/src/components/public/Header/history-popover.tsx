"use client";

import React from "react";
import { Button, Empty, Spin } from "antd";
import { HistoryOutlined } from "@ant-design/icons";
import styles from "./index.module.less";

export interface HistoryItem {
  id: string;
  name: string;
  episode: string;
  link: string;
  timeStamp: number;
}

interface HistoryPopoverProps {
  show: boolean;
  historyList: HistoryItem[];
  loading: boolean;
  failed: boolean;
  onRetry: () => void;
  onSelect: (link: string) => void;
}

export default function HistoryPopover({
  show,
  historyList,
  loading,
  failed,
  onRetry,
  onSelect,
}: HistoryPopoverProps) {
  return (
    <div id="header-history" className={`${styles.historyPanel} ${show ? styles.show : ""}`} inert={!show}>
      <div className={styles.historyHeader}>
        <HistoryOutlined className={styles.icon} />
        <span className={styles.title}>历史观看记录</span>
        <Button size="small" type="link" href="/history">全部记录</Button>
      </div>
      <div className={styles.historyList}>
        {loading ? <div style={{ padding: 20 }}><Spin description="读取观看历史…" /></div>
          : failed ? <div style={{ padding: 20 }}>无法读取记录 <Button onClick={onRetry}>重试</Button></div>
          : historyList.length > 0 ? (
          historyList.map((item) => (
            <a
              key={item.id}
              className={styles.historyItem}
              href={item.link}
              onClick={(event) => {
                if (!event.ctrlKey && !event.metaKey && !event.shiftKey && !event.altKey) {
                  event.preventDefault();
                  onSelect(item.link);
                }
              }}
            >
              <span className={styles.filmTitle}>{item.name}</span>
              <span className={styles.episode}>{item.episode}</span>
            </a>
          ))
        ) : (
          <div style={{ padding: "20px 0" }}>
            <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无观看记录" />
          </div>
        )}
      </div>
    </div>
  );
}
