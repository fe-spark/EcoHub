"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Modal, Input, Select, Button, Tag, Typography, Flex, Space, Table } from "antd";
import { SearchOutlined, VideoCameraOutlined } from "@ant-design/icons";
import axios from "axios";
import { ApiGet } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { usePrimarySource } from "@/lib/manage-primary";
import { BannerSourceOption, FilmOption } from "@/app/manage/banners/view/types";
import type { CrossSourcePaging } from "@/app/manage/components/cross-import-modal/types";
import { buildFilmPickerColumns } from "./columns";
import { mapFilmOptions } from "./helpers";
import styles from "./index.module.less";

const { Text } = Typography;

interface FilmPickerProps {
  open: boolean;
  title?: string;
  selectedMid?: number;
  /** 默认选片采集站 ID。 */
  sourceId?: string;
  /** 目标站点 ID（跨站投放首页时区分“搜索站”与“目标站”）。 */
  targetSourceId?: string;
  /** 是否允许在弹窗内切换已启用采集站。 */
  allowSourceSwitch?: boolean;
  /** 可选由外层传入站点列表。 */
  sourceOptions?: BannerSourceOption[];
  /** 需要排除的站点 ID（如新建导入时默认排除当前主站）。 */
  excludeSourceId?: string;
  confirmText?: string;
  onCancel: () => void;
  onSelect: (film: FilmOption) => void;
}

export default function FilmPicker({
  open,
  title = "选择影片",
  selectedMid,
  sourceId,
  targetSourceId,
  allowSourceSwitch = false,
  sourceOptions,
  excludeSourceId,
  confirmText = "确定选择",
  onCancel,
  onSelect,
}: FilmPickerProps) {
  const { message } = useAppMessage();
  const { primary } = usePrimarySource();
  const primaryId = primary?.id || "";

  const [fetchedSources, setFetchedSources] = useState<BannerSourceOption[]>([]);
  const [activeSourceId, setActiveSourceId] = useState<string>(sourceId || "");
  const [list, setList] = useState<FilmOption[]>([]);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [hasSearched, setHasSearched] = useState(false);
  const [searchError, setSearchError] = useState("");
  const [selectedFilm, setSelectedFilm] = useState<FilmOption | null>(null);
  const [keyword, setKeyword] = useState("");
  const [inputValue, setInputValue] = useState("");
  const [keywordHint, setKeywordHint] = useState("");
  const [currentPage, setCurrentPage] = useState(1);
  const [hasMore, setHasMore] = useState(false);
  const [nextCursor, setNextCursor] = useState(0);

  const abortRef = useRef<AbortController | null>(null);
  const reqSeqRef = useRef(0);
  const tableWrapRef = useRef<HTMLDivElement | null>(null);

  const availableSources = useMemo(() => {
    const raw = sourceOptions?.length ? sourceOptions : fetchedSources;
    return raw.filter(
      (s) => s.state !== false && (!excludeSourceId || s.id !== excludeSourceId),
    );
  }, [sourceOptions, fetchedSources, excludeSourceId]);

  const effectiveTargetId = targetSourceId || sourceId || "";
  const activeId = selectedFilm?.id ?? selectedMid;

  useEffect(() => {
    if (!open || !allowSourceSwitch || (sourceOptions && sourceOptions.length > 0)) {
      return;
    }
    const controller = new AbortController();
    ApiGet<Array<{ id: string; name: string }>>(
      "/manage/collect/options",
      undefined,
      undefined,
      { signal: controller.signal },
    )
      .then((resp) => {
        if (resp?.code === 0 && Array.isArray(resp.data)) {
          setFetchedSources(
            resp.data.map((item) => ({ id: item.id, name: item.name, state: true })),
          );
        }
      })
      .catch(() => {});
    return () => controller.abort();
  }, [open, allowSourceSwitch, sourceOptions]);

  const clearPendingRequests = useCallback(() => {
    abortRef.current?.abort();
    abortRef.current = null;
  }, []);

  const resetPaging = useCallback(() => {
    setCurrentPage(1);
    setHasMore(false);
    setNextCursor(0);
  }, []);

  const fetchList = useCallback(
    async (
      targetSrc: string,
      current = 1,
      query = "",
      cursor = 0,
      append = false,
    ) => {
      clearPendingRequests();
      const trimmed = query.trim();

      if (!trimmed || !targetSrc) {
        setList([]);
        setHasSearched(false);
        setSearchError("");
        resetPaging();
        setLoading(false);
        setLoadingMore(false);
        return;
      }
      setKeywordHint("");

      const seq = ++reqSeqRef.current;
      const controller = new AbortController();
      abortRef.current = controller;
      if (append) {
        setLoadingMore(true);
      } else {
        setLoading(true);
        setHasSearched(true);
        setSearchError("");
        const body = tableWrapRef.current?.querySelector<HTMLElement>(".ant-table-body");
        if (body) {
          body.scrollTop = 0;
        }
      }
      const pSize = 20;

      try {
        const resp = await ApiGet<{
          sourceId?: string;
          list?: any[];
          params?: { paging?: CrossSourcePaging };
        }>(
          "/manage/banners/films",
          {
            name: trimmed,
            sourceId: targetSrc,
            current,
            pageSize: pSize,
            cursor: cursor > 0 ? cursor : undefined,
          },
          undefined,
          { signal: controller.signal },
        );
        if (seq !== reqSeqRef.current) return;

        if (resp?.code === 0 && resp.data) {
          const mapped = mapFilmOptions(resp.data.list || [], targetSrc);
          const paging = resp.data.params?.paging;
          const curPage = paging?.current || current;

          if (append) {
            setList((prev) => {
              const seen = new Set(prev.map((item) => item.id));
              return [...prev, ...mapped.filter((item) => !seen.has(item.id))];
            });
          } else {
            setList(mapped);
          }
          setSearchError("");
          setCurrentPage(curPage);
          setHasMore(Boolean(paging?.hasMore));
          setNextCursor(Number(paging?.nextCursor) || 0);
        } else {
          const errMsg = resp?.msg || "获取影片失败";
          message.error(errMsg);
          if (!append) {
            setList([]);
            resetPaging();
            setSearchError(errMsg);
          }
        }
      } catch (err) {
        if (axios.isCancel(err) || controller.signal.aborted || seq !== reqSeqRef.current) {
          return;
        }
        if (!append) {
          setList([]);
          resetPaging();
          setSearchError("获取影片失败");
        }
      } finally {
        if (seq === reqSeqRef.current) {
          setLoading(false);
          setLoadingMore(false);
        }
      }
    },
    [clearPendingRequests, message, resetPaging],
  );

  useEffect(() => {
    if (!open) {
      clearPendingRequests();
      return;
    }
    const preferred =
      sourceId && (!excludeSourceId || sourceId !== excludeSourceId)
        ? sourceId
        : availableSources[0]?.id || "";
    setActiveSourceId(preferred);
    setSelectedFilm(null);
    setInputValue("");
    setKeyword("");
    setKeywordHint("");
    setList([]);
    setHasSearched(false);
    setSearchError("");
    resetPaging();
    setLoading(false);
    setLoadingMore(false);
    return () => {
      clearPendingRequests();
    };
  }, [open, sourceId, excludeSourceId]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!open || activeSourceId || availableSources.length === 0) return;
    setActiveSourceId(availableSources[0].id);
  }, [open, activeSourceId, availableSources]);

  useEffect(() => {
    if (selectedMid && list.length > 0 && !selectedFilm) {
      const match = list.find(
        (item) => Number(item.id) === Number(selectedMid) && (!item.sourceId || item.sourceId === activeSourceId),
      );
      if (match) {
        setSelectedFilm(match);
      }
    }
  }, [selectedMid, list, selectedFilm, activeSourceId]);

  const handleLoadMore = useCallback(() => {
    if (!hasMore || nextCursor <= 0 || loading || loadingMore) return;
    void fetchList(activeSourceId, currentPage + 1, keyword, nextCursor, true);
  }, [hasMore, nextCursor, loading, loadingMore, fetchList, activeSourceId, currentPage, keyword]);

  const handleSourceSwitch = (nextSrc: string) => {
    clearPendingRequests();
    reqSeqRef.current += 1;
    setActiveSourceId(nextSrc);
    setSelectedFilm(null);
    setList([]);
    setSearchError("");
    resetPaging();
    setLoading(false);
    setLoadingMore(false);

    const kw = inputValue.trim();
    if (!kw) {
      setKeyword("");
      setHasSearched(false);
      return;
    }
    setKeywordHint("");
    setKeyword(kw);
    void fetchList(nextSrc, 1, kw, 0, false);
  };

  const handleSearchSubmit = () => {
    const kw = inputValue.trim();
    if (!kw) {
      setKeywordHint("请输入片名");
      return;
    }
    setKeywordHint("");
    setKeyword(kw);
    setSelectedFilm(null);
    setList([]);
    setSearchError("");
    resetPaging();
    void fetchList(activeSourceId, 1, kw, 0, false);
  };

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    setInputValue(e.target.value);
    if (keywordHint) {
      setKeywordHint("");
    }
  };

  const handleConfirm = () => {
    if (selectedFilm) {
      onSelect({ ...selectedFilm, sourceId: selectedFilm.sourceId || activeSourceId });
    }
  };

  const targetSourceName = useMemo(() => {
    if (!effectiveTargetId) return "";
    const found = (sourceOptions || fetchedSources).find((s) => s.id === effectiveTargetId);
    return found?.name || (effectiveTargetId === primaryId ? primary?.name : "") || effectiveTargetId;
  }, [effectiveTargetId, sourceOptions, fetchedSources, primaryId, primary?.name]);

  const sourceSelectOptions = useMemo(
    () =>
      availableSources.map((s) => ({
        label: s.id === primaryId ? `${s.name}（主站）` : s.name,
        value: s.id,
      })),
    [availableSources, primaryId],
  );

  const columns = useMemo(
    () =>
      buildFilmPickerColumns({
        activeId,
        activeSourceId,
        onChoose: (chosen) => {
          setSelectedFilm(chosen);
          onSelect(chosen);
        },
      }),
    [activeId, activeSourceId, onSelect],
  );

  return (
    <Modal
      open={open}
      title={
        <Space size={8}>
          <VideoCameraOutlined style={{ color: "var(--ant-color-primary)" }} />
          <span>{title}</span>
          {allowSourceSwitch && targetSourceId && activeSourceId && targetSourceId !== activeSourceId ? (
            <Tag color="blue" style={{ margin: 0 }}>
              目标：{targetSourceName}
            </Tag>
          ) : null}
        </Space>
      }
      onCancel={onCancel}
      width={840}
      centered
      styles={{ body: { paddingTop: 10, paddingBottom: 10 } }}
      footer={
        <div className={styles.footerContainer}>
          <div style={{ minWidth: 0 }}>
            {selectedFilm ? (
              <Flex align="center" gap={6}>
                <Text type="secondary" style={{ fontSize: 13, flexShrink: 0 }}>已选：</Text>
                <Tag color="orange" style={{ margin: 0, fontSize: 12 }}>
                  {selectedFilm.name} ({[selectedFilm.cName, selectedFilm.year].filter(Boolean).join(" · ")})
                </Tag>
              </Flex>
            ) : keywordHint ? (
              <Text type="warning" style={{ fontSize: 12 }}>{keywordHint}</Text>
            ) : null}
          </div>
          <Space size={8}>
            <Button onClick={onCancel}>取消</Button>
            <Button type="primary" disabled={!selectedFilm} onClick={handleConfirm}>
              {confirmText}
            </Button>
          </Space>
        </div>
      }
      destroyOnHidden
    >
      <div className={styles.searchBar}>
        <Space.Compact style={{ width: "100%" }}>
          {allowSourceSwitch ? (
            <Select
              value={activeSourceId || undefined}
              onChange={handleSourceSwitch}
              placeholder="采集站"
              style={{ width: 164, flexShrink: 0 }}
              options={sourceSelectOptions}
            />
          ) : null}
          <Input
            placeholder="输入片名"
            allowClear
            value={inputValue}
            onChange={handleInputChange}
            onPressEnter={handleSearchSubmit}
            style={{ flex: 1 }}
          />
          <Button
            type="primary"
            icon={<SearchOutlined />}
            loading={loading}
            onClick={handleSearchSubmit}
          >
            搜索
          </Button>
        </Space.Compact>
      </div>

      <div ref={tableWrapRef}>
        <Table<FilmOption>
          rowKey="id"
          size="small"
          tableLayout="fixed"
          columns={columns}
          dataSource={list}
          loading={loading}
          scroll={{ y: 380 }}
          locale={{ emptyText: searchError || (hasSearched ? "未找到相关影片" : "输入片名点击搜索") }}
          rowSelection={{
            type: "radio",
            selectedRowKeys: activeId ? [activeId] : [],
            onChange: (_keys, rows) => {
              if (rows[0]) {
                setSelectedFilm({ ...rows[0], sourceId: rows[0].sourceId || activeSourceId });
              }
            },
          }}
          onRow={(record) => ({
            onClick: () => setSelectedFilm({ ...record, sourceId: record.sourceId || activeSourceId }),
            onDoubleClick: () => onSelect({ ...record, sourceId: record.sourceId || activeSourceId }),
            style: { cursor: "pointer" },
          })}
          summary={
            hasSearched && !loading && (list.length > 0 || (hasMore && nextCursor > 0) || loadingMore)
              ? () => (
                  <Table.Summary>
                    <Table.Summary.Row>
                      <Table.Summary.Cell index={0} colSpan={columns.length + 1} className={styles.summaryCell}>
                        <div className={styles.tableFooterMore}>
                          {(hasMore && nextCursor > 0) || loadingMore ? (
                            <Button size="small" loading={loadingMore} onClick={handleLoadMore}>
                              {loadingMore ? "加载中" : "加载更多"}
                            </Button>
                          ) : (
                            <Text type="secondary" className={styles.tableEndText}>已到底部</Text>
                          )}
                        </div>
                      </Table.Summary.Cell>
                    </Table.Summary.Row>
                  </Table.Summary>
                )
              : undefined
          }
          pagination={false}
        />
      </div>
    </Modal>
  );
}
