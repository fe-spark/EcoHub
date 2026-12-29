import React from "react";
import { Input, Space, Tag, Tooltip, Typography } from "antd";
import type { ColumnsType } from "antd/es/table";
import { type ParsedTVBoxSite, utf8ByteLength } from "@/lib/tvbox-import";
import { MAX_NAME_BYTES, type ProbeState } from "./probe";

interface BuildTVBoxColumnsParams {
  isCollectMode: boolean;
  disabled: boolean;
  probeMap: Record<string, ProbeState>;
  onNameChange: (id: string, nextName: string) => void;
}

/** 生成 TVBox 导入预览表格列定义（名称字节校验、格式标签、接口地址与测活状态）。 */
export function buildTVBoxPreviewColumns({
  isCollectMode,
  disabled,
  probeMap,
  onNameChange,
}: BuildTVBoxColumnsParams): ColumnsType<ParsedTVBoxSite> {
  return [
    {
      title: "站点名称",
      dataIndex: "name",
      width: 210,
      render: (value: string, record) => {
        const bytes = utf8ByteLength(value.trim());
        const isInvalid = isCollectMode && (bytes === 0 || bytes > MAX_NAME_BYTES);
        return (
          <div>
            <Input
              size="small"
              value={value}
              status={isInvalid ? "error" : undefined}
              disabled={disabled}
              onChange={(e) => onNameChange(record.id, e.target.value)}
            />
            {isCollectMode ? (
              <Typography.Text
                type={isInvalid ? "danger" : "secondary"}
                style={{ fontSize: 11 }}
              >
                {bytes}/{MAX_NAME_BYTES} 字节
                {record.rawName !== value ? ` · 原名：${record.rawName}` : ""}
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
    {
      title: "状态",
      key: "status",
      width: 150,
      render: (_, record) => {
        const probe = probeMap[record.id];
        return (
          <Space size={4} wrap>
            {record.alreadyExists ? <Tag color="default">已存在</Tag> : null}
            {probe?.status === "testing" ? (
              <Tag color="processing">测活中</Tag>
            ) : probe?.status === "ok" ? (
              <Tag color="success">可用</Tag>
            ) : probe?.status === "fail" ? (
              <Tooltip title={probe.message}>
                <Tag color="error">失败</Tag>
              </Tooltip>
            ) : !record.alreadyExists ? (
              <Tag>待检测</Tag>
            ) : null}
          </Space>
        );
      },
    },
  ];
}
