"use client";

import { useEffect, useState } from "react";
import { Alert, Button, Pagination, Popconfirm, Space, Spin } from "antd";
import { DeleteOutlined, HistoryOutlined, SearchOutlined, StarOutlined } from "@ant-design/icons";
import { useAppMessage } from "@/lib/useAppMessage";
import {
  accountRequest,
  needsRecovery,
  useViewerAccount,
  type Favorite,
  type CloudHistoryItem,
} from "@/lib/viewer-account";
import { buildPlayPath } from "@/lib/playNavigation";
import { LibraryEmpty, LibraryHeader, LibraryTimeline } from "@/app/(public)/history/view/LibraryTimeline";
import styles from "@/app/(public)/history/view/index.module.less";

const pageSize = 24;
type Page = { list: (CloudHistoryItem | (Favorite & { unavailable?: boolean }))[]; total: number };

export function ViewerLibrary({ history = false }: { history?: boolean }) {
  const account = useViewerAccount();
  if (!account)
    return (
      <div className={styles.container}>
        <LibraryEmpty title="登录后查看收藏" icon={<StarOutlined />}>
          <Button type="primary" href="/login?redirect=%2Ffavorites">
            登录
          </Button>
        </LibraryEmpty>
      </div>
    );
  return <Library key={account.id} id={account.id} history={history} />;
}

function Library({ id, history }: { id: number; history: boolean }) {
  const { message } = useAppMessage();
  const [page, setPage] = useState(1);
  const [keyword, setKeyword] = useState("");
  const [searchText, setSearchText] = useState("");
  const [revision, refresh] = useState(0);
  const [result, setResult] = useState<{ query: string; data?: Page; failed?: boolean }>();
  const [busy, setBusy] = useState(false);
  const [selection, select] = useState<string[] | null>(null);
  const title = history ? "观看历史" : "我的收藏";
  const icon = history ? <HistoryOutlined /> : <StarOutlined />;
  const path = history ? "/history" : "/favorites";
  const query = path + "?" + new URLSearchParams({ current: String(page), pageSize: String(pageSize), keyword });
  const current = result?.query === query ? result : undefined;
  const data = current?.data;

  useEffect(() => {
    const controller = new AbortController();
    accountRequest<Page>({ id }, query, { signal: controller.signal })
      .then((response) => {
        if (controller.signal.aborted) return;
        const last = Math.max(1, Math.ceil(response.total / pageSize));
        if (page > last) setPage(last);
        else setResult({ query, data: response });
      })
      .catch((error) => {
        if (!controller.signal.aborted) setResult({ query, failed: !needsRecovery(error) });
      });
    return () => controller.abort();
  }, [id, query, page, revision]);

  async function remove(ids: string[], all = false) {
    if (busy) return;
    setBusy(true);
    try {
      await accountRequest({ id }, path + "/remove", { method: "POST", body: JSON.stringify({ ids, all }) });
      select(null);
      setResult(undefined);
      refresh((value) => value + 1);
      message.success(history ? "已删除观看记录" : "已取消收藏");
    } catch (error) {
      if (!needsRecovery(error)) message.error("移除失败，请重试");
    } finally {
      setBusy(false);
    }
  }
  const list = data?.list ?? [];
  const hasControls = Boolean(keyword || (data && data.total > 0));
  const toggle = (mid: string) =>
    select((ids) => (ids?.includes(mid) ? ids.filter((id) => id !== mid) : [...(ids ?? []), mid]));
  const applySearch = (raw: string) => {
    setKeyword(raw.trim());
    setPage(1);
    select(null);
  };
  return (
    <div className={styles.container}>
      <LibraryHeader title={title} icon={icon}>
        {hasControls && (
          <div className={styles.controls}>
            <form
              className={styles.filterBox}
              onSubmit={(event) => {
                event.preventDefault();
                applySearch(searchText);
              }}
            >
              <SearchOutlined className={styles.filterIcon} />
              <input
                type="search"
                value={searchText}
                placeholder="搜索片名"
                aria-label={`搜索${title}`}
                disabled={busy}
                onChange={(event) => {
                  const next = event.target.value;
                  setSearchText(next);
                  if (!next.trim() && keyword) applySearch("");
                }}
              />
            </form>
            {selection ? (
              <>
                <Button
                  disabled={busy}
                  onClick={() => select(selection.length === list.length ? [] : list.map((item) => item.id))}
                >
                  {selection.length === list.length ? "取消全选" : "全选本页"}
                </Button>
                <Popconfirm title={`移除选中的 ${selection.length} 条记录？`} onConfirm={() => remove(selection)}>
                  <Button danger disabled={!selection.length || busy}>
                    移除所选
                  </Button>
                </Popconfirm>
                <Button disabled={busy} onClick={() => select(null)}>
                  完成
                </Button>
              </>
            ) : (
              data &&
              data.total > 0 && (
                <>
                  <Button disabled={busy} onClick={() => select([])}>
                    批量管理
                  </Button>
                  {!keyword && (
                    <Popconfirm
                      title={`清空全部${title}？`}
                      description="所有设备上的记录都会移除，无法恢复。"
                      okText="清空"
                      cancelText="取消"
                      onConfirm={() => remove([], true)}
                    >
                      <button type="button" className={styles.clearAllBtn} disabled={busy}>
                        <DeleteOutlined />
                        <span className={styles.clearText}>清空</span>
                      </button>
                    </Popconfirm>
                  )}
                </>
              )
            )}
          </div>
        )}
      </LibraryHeader>
      {!current ? (
        <Space role="status">
          <Spin size="small" />
          {history ? "正在读取观看历史…" : "正在读取收藏…"}
        </Space>
      ) : !data ? (
        <Alert
          type="warning"
          title={current.failed ? "加载失败" : "账号状态已变化"}
          action={<Button onClick={() => refresh((n) => n + 1)}>重试</Button>}
        />
      ) : !list.length ? (
        <LibraryEmpty icon={icon} title={keyword ? "无匹配记录" : history ? "暂无观看记录" : "暂无收藏"} />
      ) : (
        <LibraryTimeline
          favorite={!history}
          showDevice={false}
          selection={selection ? { ids: selection, toggle } : undefined}
          items={list.map((item) => ({
            ...item,
            link: buildPlayPath(item.id),
            timeStamp: Date.parse("updatedAt" in item ? item.updatedAt : item.createdAt),
          }))}
          onDelete={(mid) => remove([String(mid)])}
        />
      )}
      <Pagination
        align="center"
        current={page}
        pageSize={pageSize}
        total={result?.data?.total ?? 0}
        disabled={busy || selection !== null}
        onChange={setPage}
        showSizeChanger={false}
        hideOnSinglePage
      />
    </div>
  );
}
