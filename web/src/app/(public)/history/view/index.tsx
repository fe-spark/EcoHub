"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Popconfirm } from "antd";
import {
  CompassOutlined,
  DeleteOutlined,
  DesktopOutlined,
  HistoryOutlined,
  MobileOutlined,
  SearchOutlined,
} from "@ant-design/icons";
import dayjs from "dayjs";
import { useAppMessage } from "@/lib/useAppMessage";
import {
  clearHistoryMap,
  readHistoryMap,
  writeHistoryMap,
  type HistoryRecord,
} from "@/lib/historyStorage";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import HistoryCard from "./HistoryCard";
import { accountRequest, readCloudHistory, useViewerAccount } from "@/lib/viewer-account";
import styles from "./index.module.less";

type DeviceFilter = "all" | "desktop" | "mobile";
type TimelineGroup = "今天" | "昨天" | "本周" | "更早";

const TIMELINE_ORDER: TimelineGroup[] = ["今天", "昨天", "本周", "更早"];

function readHistoryList(): HistoryRecord[] {
  const historyMap = readHistoryMap();
  return Object.values(historyMap).sort((a, b) => (b.timeStamp || 0) - (a.timeStamp || 0));
}

function getTimelineGroup(timestamp?: number): TimelineGroup {
  if (!Number.isFinite(timestamp) || !timestamp || timestamp <= 0) {
    return "更早";
  }
  const target = dayjs(timestamp);
  const now = dayjs();
  if (target.isSame(now, "day")) return "今天";
  if (target.isSame(now.subtract(1, "day"), "day")) return "昨天";
  if (target.isAfter(now.subtract(7, "day"), "day")) return "本周";
  return "更早";
}

export default function HistoryPageView() {
  const { navigate } = useContentNavigate();
  const { message } = useAppMessage();
  const account = useViewerAccount();
  const [historyList, setHistoryList] = useState<HistoryRecord[]>([]);
  const [hydrated, setHydrated] = useState(false);
  const [keyword, setKeyword] = useState("");
  const [deviceFilter, setDeviceFilter] = useState<DeviceFilter>("all");

  const loadHistory = useCallback(async () => {
    try {
      setHistoryList(account ? await readCloudHistory(account) : readHistoryList());
    } catch {
      message.error("无法读取同步历史，请刷新重试");
    } finally {
      setHydrated(true);
    }
  }, [account, message]);

  useEffect(() => {
    void loadHistory();
  }, [loadHistory]);

  const handleDelete = async (id: string | number) => {
    if (account) {
      try {
        await accountRequest(account, "/history/" + encodeURIComponent(id), { method: "DELETE" });
        setHistoryList((rows) => rows.filter((item) => item.id !== id));
        message.success("已删除");
      } catch {
        message.error("删除失败，请重试");
      }
      return;
    }
    const historyMap = readHistoryMap();
    delete historyMap[String(id)];
    writeHistoryMap(historyMap);
    loadHistory();
    message.success("已删除");
  };

  const handleClearAll = async () => {
    try {
      if (account) await accountRequest(account, "/history", { method: "DELETE" });
      else clearHistoryMap();
    } catch {
      message.error("清空失败，请重试");
      return;
    }
    setHistoryList([]);
    message.success("已清空观看历史");
  };

  const filteredList = useMemo(() => {
    const trimmed = keyword.trim().toLowerCase();
    return historyList.filter((item) => {
      if (deviceFilter === "desktop" && item.devices) return false;
      if (deviceFilter === "mobile" && !item.devices) return false;
      if (trimmed && !String(item.name || "").toLowerCase().includes(trimmed)) return false;
      return true;
    });
  }, [historyList, keyword, deviceFilter]);

  const groupedList = useMemo(() => {
    const buckets: Record<TimelineGroup, HistoryRecord[]> = {
      今天: [],
      昨天: [],
      本周: [],
      更早: [],
    };
    for (const item of filteredList) {
      buckets[getTimelineGroup(item.timeStamp)].push(item);
    }
    return TIMELINE_ORDER.map((group) => ({ group, items: buckets[group] })).filter(
      (entry) => entry.items.length > 0,
    );
  }, [filteredList]);

  return (
    <div className={styles.container}>
      <header className={styles.toolbarHeader}>
        <div className={styles.titleGroup}>
          <span className={styles.titleIcon}>
            <HistoryOutlined />
          </span>
          <h1 className={styles.title}>观看历史</h1>
        </div>

        {historyList.length > 0 && (
          <div className={styles.controls}>
            <div className={styles.filterBox}>
              <SearchOutlined className={styles.filterIcon} />
              <input
                type="text"
                value={keyword}
                onChange={(e) => setKeyword(e.target.value)}
                placeholder="过滤片名"
                aria-label="过滤观看历史"
              />
            </div>

            <div className={styles.deviceSwitch} role="group" aria-label="设备筛选">
              <button
                type="button"
                className={`${styles.deviceBtn} ${deviceFilter === "all" ? styles.active : ""}`}
                onClick={() => setDeviceFilter("all")}
              >
                全部
              </button>
              <button
                type="button"
                className={`${styles.deviceBtn} ${deviceFilter === "desktop" ? styles.active : ""}`}
                onClick={() => setDeviceFilter("desktop")}
                title="桌面端"
                aria-label="仅桌面端"
              >
                <DesktopOutlined />
              </button>
              <button
                type="button"
                className={`${styles.deviceBtn} ${deviceFilter === "mobile" ? styles.active : ""}`}
                onClick={() => setDeviceFilter("mobile")}
                title="移动端"
                aria-label="仅移动端"
              >
                <MobileOutlined />
              </button>
            </div>

            <Popconfirm
              title="清空全部观看记录？"
              onConfirm={handleClearAll}
              okText="清空"
              cancelText="取消"
            >
              <button type="button" className={styles.clearAllBtn} title="清空全部">
                <DeleteOutlined />
                <span className={styles.clearText}>清空</span>
              </button>
            </Popconfirm>
          </div>
        )}
      </header>

      {!hydrated ? null : groupedList.length > 0 ? (
        <div className={styles.timeline}>
          {groupedList.map(({ group, items }) => (
            <section key={group} className={styles.groupSection} aria-label={group}>
              <div className={styles.groupHeader}>
                <span className={styles.groupDot} aria-hidden />
                <h2 className={styles.groupTitle}>{group}</h2>
                <span className={styles.groupCount}>{items.length}</span>
              </div>

              <div className={styles.cardGrid}>
                {items.map((item) => (
                  <HistoryCard
                    key={item.id}
                    item={item}
                    onOpen={(link) => navigate(link, "进入播放页...")}
                    onDelete={handleDelete}
                  />
                ))}
              </div>
            </section>
          ))}
        </div>
      ) : (
        <div className={styles.emptyBox}>
          <div className={styles.emptyIcon}>
            <HistoryOutlined />
          </div>
          <p className={styles.emptyTitle}>
            {historyList.length > 0 ? "无匹配记录" : "暂无观看记录"}
          </p>
          <button
            type="button"
            className={styles.emptyActionBtn}
            onClick={() => navigate("/", "首页加载中...")}
          >
            <CompassOutlined />
            <span>去发现影视</span>
          </button>
        </div>
      )}
    </div>
  );
}
