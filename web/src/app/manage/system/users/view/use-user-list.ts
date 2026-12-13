import type { AccountRow } from "./account-types";
import { useState, useEffect, useRef, useCallback, type ChangeEvent } from "react";
import { ApiGet } from "@/lib/client-api";
export function useUserList() {
  const [data, setData] = useState<AccountRow[]>([]);
  const [total, setTotal] = useState(0);
  const [current, setCurrent] = useState(1);
  const [pageSize, setPageSize] = useState(10);
  const [inputValue, setInputValue] = useState("");
  const [searchKeyword, setSearchKeyword] = useState("");
  const [roleFilter, setRoleFilter] = useState(-1);
  const [statusFilter, setStatusFilter] = useState(-1);
  const [pendingCount, setPendingCount] = useState<number | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const listRequest = useRef<AbortController | null>(null);
  const [loading, setLoading] = useState(false);
  const fetchData = useCallback(
    async (page = current, size = pageSize, name = searchKeyword, role = roleFilter, status = statusFilter) => {
      listRequest.current?.abort();
      const controller = new AbortController();
      listRequest.current = controller;
      setLoading(true);
      setLoadFailed(false);
      try {
        const resp = await ApiGet(
          "/manage/user/list",
          {
            current: page,
            pageSize: size,
            userName: name,
            role,
            status,
          },
          undefined,
          { signal: controller.signal },
        );
        if (controller.signal.aborted) return;
        if (resp.code === 0) {
          setPendingCount(resp.data.pendingCount);
          const last = Math.max(1, Math.ceil(resp.data.total / size));
          if (page > last) {
            setCurrent(last);
            return;
          }
          setData(resp.data.list || []);
          setTotal(resp.data.total || 0);
        } else setLoadFailed(true);
      } catch {
        if (!controller.signal.aborted) setLoadFailed(true);
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    },
    [current, pageSize, searchKeyword, roleFilter, statusFilter],
  );

  useEffect(() => {
    void fetchData();
    return () => listRequest.current?.abort();
  }, [fetchData]);

  const handleSearch = (value: string) => {
    const trimmed = value.trim();
    setInputValue(trimmed);
    setSearchKeyword(trimmed);
    setCurrent(1);
    if (trimmed === searchKeyword && current === 1) void fetchData();
  };

  const handleReset = () => {
    setInputValue("");
    setSearchKeyword("");
    setRoleFilter(-1);
    setStatusFilter(-1);
    setCurrent(1);
    if (!searchKeyword && roleFilter === -1 && statusFilter === -1 && current === 1) void fetchData();
  };

  const handleInputChange = (e: ChangeEvent<HTMLInputElement>) => {
    const val = e.target.value;
    setInputValue(val);
    if (val === "" && searchKeyword !== "") {
      setSearchKeyword("");
      setCurrent(1);
    }
  };

  return {
    data,
    total,
    current,
    pageSize,
    inputValue,
    searchKeyword,
    roleFilter,
    statusFilter,
    setRoleFilter,
    setStatusFilter,
    setInputValue,
    setSearchKeyword,
    setCurrent,
    setPageSize,
    handleSearch,
    handleReset,
    handleInputChange,
    fetchData,
    pendingCount,
    loadFailed,
    loading,
  };
}
