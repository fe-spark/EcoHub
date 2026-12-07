"use client";

import React from "react";
import { Button, Image as AntImage, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { FALLBACK_IMG } from "@/lib/fallbackImg";
import type { FilmOption } from "@/app/manage/banners/view/types";
import styles from "./index.module.less";

const { Text } = Typography;

interface BuildColumnsParams {
  activeId?: number;
  activeSourceId: string;
  onChoose: (film: FilmOption) => void;
}

export function buildFilmPickerColumns({
  activeId,
  activeSourceId,
  onChoose,
}: BuildColumnsParams): ColumnsType<FilmOption> {
  return [
    {
      title: "影片",
      key: "film",
      width: 240,
      render: (_val, record) => {
        const subMeta = [record.cName, record.year, record.area].filter(Boolean).join(" · ");
        return (
          <div className={styles.filmCell}>
            <div className={styles.posterBox}>
              <AntImage
                src={record.picture || FALLBACK_IMG}
                fallback={FALLBACK_IMG}
                alt={record.name || "海报"}
                preview={false}
                width={40}
                height={56}
                style={{ objectFit: "cover", width: "100%", height: "100%", display: "block" }}
              />
            </div>
            <div className={styles.filmInfo}>
              <Text strong ellipsis={{ tooltip: record.name }} className={styles.filmName}>
                {record.name}
              </Text>
              {subMeta ? (
                <Text type="secondary" ellipsis={{ tooltip: subMeta }} className={styles.filmSub}>
                  {subMeta}
                </Text>
              ) : null}
            </div>
          </div>
        );
      },
    },
    {
      title: "状态 / 线路",
      key: "status",
      width: 148,
      render: (_val, record) => {
        const lineText =
          record.lineCount && record.lineCount > 0
            ? `${record.lineCount} 线${record.episodeSummary ? ` · ${record.episodeSummary}` : ""}`
            : "";
        return (
          <div className={styles.statusCell}>
            {record.remarks ? (
              <Text ellipsis={{ tooltip: record.remarks }} className={styles.remarksText}>
                {record.remarks}
              </Text>
            ) : (
              <Text type="secondary">-</Text>
            )}
            {lineText ? (
              <Tooltip title={lineText}>
                <Tag color="cyan" className={styles.lineTag}>
                  {lineText}
                </Tag>
              </Tooltip>
            ) : null}
          </div>
        );
      },
    },
    {
      title: "演职员",
      key: "crew",
      ellipsis: true,
      render: (_val, record) => {
        const crew = [
          record.director ? `导: ${record.director}` : "",
          record.actor ? `演: ${record.actor}` : "",
        ]
          .filter(Boolean)
          .join(" | ");
        return (
          <Text type="secondary" ellipsis={{ tooltip: crew || undefined }} className={styles.crewText}>
            {crew || "-"}
          </Text>
        );
      },
    },
    {
      title: "评分",
      dataIndex: "score",
      key: "score",
      width: 60,
      align: "center",
      render: (score: number) =>
        score > 0 ? (
          <Text className={styles.scoreText}>{Number(score).toFixed(1)}</Text>
        ) : (
          <Text type="secondary">-</Text>
        ),
    },
    {
      title: "操作",
      key: "action",
      width: 76,
      align: "center",
      render: (_val, record) => {
        const isSelected = Number(activeId) === Number(record.id);
        const chosen: FilmOption = {
          ...record,
          sourceId: record.sourceId || activeSourceId,
        };
        return (
          <Button
            type={isSelected ? "primary" : "default"}
            size="small"
            onClick={(e) => {
              e.stopPropagation();
              onChoose(chosen);
            }}
          >
            {isSelected ? "已选" : "选择"}
          </Button>
        );
      },
    },
  ];
}
