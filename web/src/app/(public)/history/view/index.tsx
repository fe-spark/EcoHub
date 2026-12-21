"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Alert, Button, Popconfirm, Spin } from "antd";
import {
  DeleteOutlined,
  DesktopOutlined,
  HistoryOutlined,
  MobileOutlined,
  SearchOutlined,
} from "@ant-design/icons";
import { useAppMessage } from "@/lib/useAppMessage";
import {
  clearHistoryMap,
  readHistoryMap,
  writeHistoryMap,
  type HistoryRecord,
} from "@/lib/historyStorage";
import { LibraryEmpty, LibraryHeader, LibraryTimeline } from "./LibraryTimeline";
import { ViewerLibrary } from "@/components/public/ViewerLibrary";
import { useViewerAccount } from "@/lib/viewer-account";
import styles from "./index.module.less";

type DeviceFilter = "all" | "desktop" | "mobile";

function readHistoryList(): HistoryRecord[] {
  const historyMap = readHistoryMap();
  return Object.values(historyMap).sort((a, b) => (b.timeStamp || 0) - (a.timeStamp || 0));
}

export default function HistoryPageView() {
  const account = useViewerAccount();
  return account ? <ViewerLibrary history /> : <LocalHistory />;
}

function LocalHistory() {
  const { message } = useAppMessage();
  const [historyList, setHistoryList] = useState<HistoryRecord[]>([]);
  const [hydrated, setHydrated] = useState(false);
  const [loadFailed, setLoadFailed] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [keyword, setKeyword] = useState("");
  const [deviceFilter, setDeviceFilter] = useState<DeviceFilter>("all");

  const loadHistory = useCallback(async () => {
    setHydrated(false);
    setLoadFailed(false);
    try {
      setHistoryList(readHistoryList());
    } catch {
      setLoadFailed(true);
    } finally {
      setHydrated(true);
    }
  }, []);

  useEffect(() => {
    void loadHistory();
  }, [loadHistory]);

  const handleDelete = async (id: string | number) => {
    const historyMap = readHistoryMap();
    delete historyMap[String(id)];
    writeHistoryMap(historyMap);
    loadHistory();
    message.success("已删除");
  };

  const handleClearAll = async () => {
    setClearing(true);
    try {
      clearHistoryMap();
    } catch {
      message.error("清空失败，请重试");
      return;
    } finally {
      setClearing(false);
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

  return (
    <div className={styles.container}>
      <LibraryHeader title="观看历史" icon={<HistoryOutlined />}>
        {hydrated && !loadFailed && historyList.length > 0 && (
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

            {<div className={styles.deviceSwitch} role="group" aria-label="设备筛选">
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
            </div>}

            <Popconfirm
              title="清空全部观看记录？"

              onConfirm={handleClearAll}
              okText="清空"
              cancelText="取消"
            >
              <button type="button" className={styles.clearAllBtn} title="清空全部" disabled={clearing}>
                <DeleteOutlined />
                <span className={styles.clearText}>清空</span>
              </button>
            </Popconfirm>
          </div>
        )}
      </LibraryHeader>

      {!hydrated ? <Spin description="正在读取观看历史…" /> : loadFailed ? (
        <Alert type="error" title="无法读取观看历史" action={<Button onClick={() => void loadHistory()}>重试</Button>} />
      ) : filteredList.length > 0 ? (
        <LibraryTimeline items={filteredList} showDevice onDelete={handleDelete} />
      ) : (
        <LibraryEmpty title={historyList.length > 0 ? "无匹配记录" : "暂无观看记录"} icon={<HistoryOutlined />} />
      )}
    </div>
  );
}
