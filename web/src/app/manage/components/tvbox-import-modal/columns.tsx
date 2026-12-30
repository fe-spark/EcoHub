import React from "react";
import { Button, Input, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { type ParsedTVBoxSite, utf8ByteLength } from "@/lib/tvbox-import";
import { type FailedTVBoxSite, MAX_NAME_BYTES } from "./probe";

interface BuildTVBoxColumnsParams {
  activeTab: "ok" | "fail";
  isCollectMode: boolean;
  disabled: boolean;
  canRetest: boolean;
  retestingIds: Set<string>;
  onNameChange: (id: string, nextName: string) => void;
  onRetest: (item: ParsedTVBoxSite) => void;
}

/** 生成 TVBox 导入预览表格列定义（可用/失败视图共用）。 */
export function buildTVBoxPreviewColumns({
  activeTab,
  isCollectMode,
  disabled,
  canRetest,
  retestingIds,
  onNameChange,
  onRetest,
}: BuildTVBoxColumnsParams): ColumnsType<ParsedTVBoxSite> {
  const columns: ColumnsType<ParsedTVBoxSite> = [
    {
      title: "站点名称",
      dataIndex: "name",
      width: 200,
      render: (value: string, record) => {
        const bytes = utf8ByteLength(value.trim());
        const isEmpty = bytes === 0;
        const isTooLong = bytes > MAX_NAME_BYTES;
        const isInvalid = activeTab === "ok" && isCollectMode && (isEmpty || isTooLong);
        return (
          <div>
            <Input
              size="small"
              value={value}
              status={isInvalid ? "error" : undefined}
              disabled={disabled || retestingIds.has(record.id)}
              onChange={(e) => onNameChange(record.id, e.target.value)}
            />
            {isInvalid ? (
              <Typography.Text type="danger" style={{ fontSize: 11 }}>
                {isEmpty ? "名称不能为空" : `不能超过 ${MAX_NAME_BYTES} 字节`}
              </Typography.Text>
            ) : null}
          </div>
        );
      },
    },
    {
      title: "格式",
      dataIndex: "format",
      width: 72,
      render: (format: "json" | "xml") => (
        <Tag color={format === "json" ? "blue" : "orange"}>{format.toUpperCase()}</Tag>
      ),
    },
    {
      title: "接口地址",
      dataIndex: "api",
      ellipsis: { showTitle: false },
      render: (api: string) => (
        <Tooltip title={api}>
          <Typography.Text style={{ fontSize: 12 }}>{api}</Typography.Text>
        </Tooltip>
      ),
    },
  ];

  if (activeTab === "fail") {
    columns.push({
      title: "失败原因",
      key: "reason",
      width: 170,
      ellipsis: { showTitle: false },
      render: (_, record) => {
        const reason = (record as FailedTVBoxSite).reason || "测速失败";
        return (
          <Tooltip title={reason}>
            <Typography.Text type="danger" style={{ fontSize: 12 }}>
              {reason}
            </Typography.Text>
          </Tooltip>
        );
      },
    });
  }

  columns.push({
    title: "操作",
    key: "action",
    width: 76,
    render: (_, record) => (
      <Button
        type="link"
        size="small"
        style={{ paddingInline: 0 }}
        loading={retestingIds.has(record.id)}
        disabled={!canRetest || disabled}
        onClick={() => onRetest(record)}
      >
        重测
      </Button>
    ),
  });

  return columns;
}
