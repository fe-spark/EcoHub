"use client";

import React, { useMemo } from "react";
import {
  Space,
  Tag,
  Button,
  Popconfirm,
  Tooltip,
  Typography,
} from "antd";
import {
  ReloadOutlined,
  EditOutlined,
  DeleteOutlined,
  FireOutlined,
  AimOutlined,
} from "@ant-design/icons";
import type { ColumnsType } from "antd/es/table";
import dayjs from "dayjs";
import { resolvePlayEntryPath } from "@/lib/playNavigation";

const { Text } = Typography;

export interface FilmItem {
  mid: number;
  sourceMid?: number;
  canRefresh?: boolean;
  ID: number;
  name: string;
  cName: string;
  year: string | number;
  score: string | number;
  hits: number;
  remarks: string;
  updateStamp: number;
}

interface UseFilmColumnsProps {
  syncingIds: number[];
  canWrite: boolean;
  styles: any;
  handleUpdateSingle: (mid: number) => void;
  handleDelFilm: (id: number) => void;
  handleEditFilm: (mid: number) => void;
  activeSourceId?: string;
}

export function useFilmColumns({
  syncingIds,
  canWrite,
  styles,
  handleUpdateSingle,
  handleDelFilm,
  handleEditFilm,
  activeSourceId,
}: UseFilmColumnsProps) {
  return useMemo<ColumnsType<FilmItem>>(
    () => [
      {
        title: "ID",
        dataIndex: "sourceMid",
        key: "sourceMid",
        width: 96,
        fixed: "left",
        align: "center",
        render: (_, record) => (
          <Tag color="#8b40ff" style={{ borderRadius: 4 }}>
            #{record.sourceMid && record.sourceMid > 0 ? record.sourceMid : record.mid}
          </Tag>
        ),
      },
      {
        title: "影片信息",
        key: "info",
        align: "left",
        render: (_, record) => (
          <Space size={6} wrap={false}>
            <Text
              className={styles.filmName}
              style={{ whiteSpace: "nowrap" }}
              onClick={() => handleEditFilm(record.mid)}
            >
              {record.name}
            </Text>
            <Tag color="orange" style={{ borderRadius: 4, flexShrink: 0 }}>
              {record.cName}
            </Tag>
          </Space>
        ),
      },
      {
        title: "评分",
        dataIndex: "score",
        key: "score",
        align: "center",
        render: (v) => (
          <Text strong style={{ color: "var(--ant-color-primary)" }}>
            {v}
          </Text>
        ),
      },
      {
        title: "年份",
        dataIndex: "year",
        key: "year",
        align: "center",
        render: (v) => <Text>{v}</Text>,
      },
      {
        title: "热度",
        dataIndex: "hits",
        key: "hits",
        align: "center",
        render: (v) => (
          <Text type="danger">
            <FireOutlined /> {v}
          </Text>
        ),
      },
      {
        title: "更新状态",
        key: "status",
        align: "center",
        render: (_, record) => (
          <Tag
            color={(record.remarks || "").includes("更新") ? "warning" : "success"}
            style={{ borderRadius: 6, padding: "2px 8px" }}
          >
            {record.remarks || "-"}
          </Tag>
        ),
      },
      {
        title: "更新时间",
        dataIndex: "updateStamp",
        align: "center",
        render: (v) => (
          <Text type="secondary" style={{ fontSize: 13 }}>
            {Number(v) > 0 ? dayjs(Number(v) * 1000).format("YYYY-MM-DD HH:mm:ss") : "-"}
          </Text>
        ),
      },
      {
        title: "操作",
        key: "action",
        align: "center",
        fixed: "right",
        width: 160,
        render: (_, record) => (
          <Space size={8}>
            <Tooltip title="定位">
              <Button
                shape="circle"
                size="small"
                icon={<AimOutlined />}
                onClick={() =>
                  window.open(
                    resolvePlayEntryPath(record.mid, { sourceId: activeSourceId }),
                    "_blank",
                  )
                }
              />
            </Tooltip>
            <Tooltip title={record.canRefresh === false ? "无可用来源" : "更新"}>
              <Button
                type="primary"
                shape="circle"
                size="small"
                style={
                  canWrite && record.canRefresh !== false
                    ? { background: "#52c41a", borderColor: "#52c41a" }
                    : undefined
                }
                icon={
                  <ReloadOutlined
                    className={`${styles.syncIcon} ${syncingIds.includes(record.mid) ? styles.syncing : ""}`}
                  />
                }
                disabled={!canWrite || record.canRefresh === false}
                onClick={() => handleUpdateSingle(record.mid)}
              />
            </Tooltip>
            <Tooltip title="编辑">
              <Button
                type="primary"
                shape="circle"
                size="small"
                style={{ background: "#1890ff", borderColor: "#1890ff" }}
                icon={<EditOutlined />}
                disabled={!canWrite}
                onClick={() => handleEditFilm(record.mid)}
              />
            </Tooltip>
            <Popconfirm
              title="确定删除？"
              okText="确定"
              cancelText="取消"
              onConfirm={() => handleDelFilm(record.mid || record.ID)}
            >
              <Tooltip title="删除">
                <Button
                  type="primary"
                  danger
                  shape="circle"
                  size="small"
                  icon={<DeleteOutlined />}
                  disabled={!canWrite}
                />
              </Tooltip>
            </Popconfirm>
          </Space>
        ),
      },
    ],
    [
      syncingIds,
      handleDelFilm,
      handleUpdateSingle,
      handleEditFilm,
      canWrite,
      styles,
      activeSourceId,
    ],
  );
}
