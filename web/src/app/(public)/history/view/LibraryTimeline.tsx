"use client";

import type { ReactNode } from "react";
import { CompassOutlined } from "@ant-design/icons";
import dayjs from "dayjs";
import type { HistoryRecord } from "@/lib/historyStorage";
import { useContentNavigate } from "@/components/public/PublicContentLoading";
import HistoryCard from "./HistoryCard";
import styles from "./index.module.less";

const GROUPS = ["今天", "昨天", "过去 7 天", "更早"] as const;
type Group = (typeof GROUPS)[number];

function getGroup(timeStamp: number, now: dayjs.Dayjs): Group {
  if (!Number.isFinite(timeStamp) || timeStamp <= 0) return "更早";
  const time = dayjs(timeStamp);
  if (time.isSame(now, "day")) return "今天";
  if (time.isSame(now.subtract(1, "day"), "day")) return "昨天";
  return time.isAfter(now.subtract(7, "day"), "day") ? "过去 7 天" : "更早";
}

export function LibraryHeader({ title, icon, children }: { title: string; icon: ReactNode; children?: ReactNode }) {
  return (
    <header className={styles.toolbarHeader}>
      <div className={styles.titleGroup}>
        <span className={styles.titleIcon} aria-hidden>{icon}</span>
        <h1 className={styles.title}>{title}</h1>
      </div>
      {children}
    </header>
  );
}

export function LibraryEmpty({ title, icon, children }: { title: string; icon: ReactNode; children?: ReactNode }) {
  const { navigate } = useContentNavigate();
  return (
    <div className={styles.emptyBox}>
      <div className={styles.emptyIcon} aria-hidden>{icon}</div>
      <p className={styles.emptyTitle}>{title}</p>
      {children ?? (
        <button type="button" className={styles.emptyActionBtn} onClick={() => navigate("/", "首页加载中…")}>
          <CompassOutlined aria-hidden /><span>去发现影视</span>
        </button>
      )}
    </div>
  );
}

export function LibraryTimeline({ items, favorite, showDevice, selection, onDelete }: {
  items: HistoryRecord[];
  favorite?: boolean;
  showDevice?: boolean;
  selection?: { ids: string[]; toggle: (id: string) => void };
  onDelete: (id: string | number) => void | Promise<void>;
}) {
  const { navigate } = useContentNavigate();
  const now = dayjs();
  const byDay: Record<Group, HistoryRecord[]> = { 今天: [], 昨天: [], "过去 7 天": [], 更早: [] };
  for (const item of items) byDay[getGroup(item.timeStamp, now)].push(item);
  return (
    <div className={styles.timeline}>
      {GROUPS.map((group) => byDay[group].length > 0 && (
        <section key={group} className={styles.groupSection} aria-label={group}>
          <div className={styles.groupHeader}>
            <span className={styles.groupDot} aria-hidden />
            <h2 className={styles.groupTitle}>{group}</h2>
            {showDevice && <span className={styles.groupCount}>{byDay[group].length}</span>}
          </div>
          <div className={styles.cardGrid}>
            {byDay[group].map((item) => <HistoryCard selection={selection} key={item.id} item={item} favorite={favorite} showDevice={showDevice}
              onOpen={(link) => navigate(link, "进入播放页…")} onDelete={onDelete} />)}
          </div>
        </section>
      ))}
    </div>
  );
}
