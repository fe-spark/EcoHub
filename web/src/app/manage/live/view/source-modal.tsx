"use client";

import React, { useEffect } from "react";
import { Form, Input, InputNumber, Modal, Select, Space, Switch, Typography } from "antd";

export type LiveSourceKind = "m3u" | "txt" | "manual";

export interface LiveSourceRecord {
  id: number;
  name: string;
  kind: LiveSourceKind;
  uri: string;
  content?: string;
  useProxy: boolean;
  enabled: boolean;
  sort: number;
  channelCount: number;
  lastSyncAt: number;
  lastError: string;
}

export interface LiveSourceFormValues {
  id?: number;
  name: string;
  kind: LiveSourceKind;
  uri?: string;
  content?: string;
  useProxy: boolean;
  enabled: boolean;
  sort: number;
}

interface SourceModalProps {
  open: boolean;
  saving: boolean;
  globalProxyReady: boolean;
  editing: LiveSourceRecord | null;
  onCancel: () => void;
  onSubmit: (values: LiveSourceFormValues) => Promise<void>;
}

interface SourceModalFormProps {
  open: boolean;
  form: ReturnType<typeof Form.useForm<LiveSourceFormValues>>[0];
  globalProxyReady: boolean;
  editing: LiveSourceRecord | null;
}

function SourceModalForm({ open, form, globalProxyReady, editing }: SourceModalFormProps) {
  const kind = Form.useWatch("kind", form) ?? editing?.kind ?? "m3u";

  useEffect(() => {
    if (!open) return;
    if (editing) {
      form.setFieldsValue({
        id: editing.id,
        name: editing.name,
        kind: editing.kind,
        uri: editing.uri,
        content: editing.content || "",
        useProxy: editing.useProxy,
        enabled: editing.enabled,
        sort: editing.sort,
      });
    } else {
      form.setFieldsValue({
        id: undefined,
        name: "",
        kind: "m3u",
        uri: "",
        content: "",
        useProxy: false,
        enabled: true,
        sort: 0,
      });
    }
  }, [editing, form, open]);

  return (
    <Form form={form} layout="vertical" clearOnDestroy>
      <Form.Item
        name="name"
        label="名称"
        rules={[{ required: true, message: "请输入名称" }]}
      >
        <Input maxLength={64} placeholder="卫视频道源" />
      </Form.Item>

      <Form.Item
        name="kind"
        label="类型"
        rules={[{ required: true, message: "请选择类型" }]}
      >
        <Select
          options={[
            { label: "M3U 订阅", value: "m3u" },
            { label: "TXT 订阅", value: "txt" },
            { label: "手动输入", value: "manual" },
          ]}
        />
      </Form.Item>

      {kind === "manual" ? (
        <Form.Item
          name="content"
          label="频道内容"
          rules={[{ required: true, message: "请输入频道内容" }]}
        >
          <Input.TextArea
            rows={8}
            placeholder={"卫视频道,#genre#\n湖南卫视,https://example.com/hn.m3u8"}
          />
        </Form.Item>
      ) : (
        <>
          <Form.Item
            name="uri"
            label="订阅地址"
            rules={[{ required: true, message: "请输入订阅地址" }]}
          >
            <Input maxLength={512} placeholder="https://example.com/live.m3u" />
          </Form.Item>
          <Form.Item
            name="useProxy"
            label={
              <Space size={6}>
                <span>出站代理</span>
                {!globalProxyReady && (
                  <Typography.Text type="secondary">（全局代理未开启）</Typography.Text>
                )}
              </Space>
            }
            valuePropName="checked"
          >
            <Switch
              checkedChildren="开启"
              unCheckedChildren="直连"
              disabled={!globalProxyReady}
            />
          </Form.Item>
        </>
      )}

      <Form.Item name="sort" label="排序">
        <InputNumber min={0} max={9999} style={{ width: "100%" }} />
      </Form.Item>

      <Form.Item name="enabled" label="启用" valuePropName="checked">
        <Switch />
      </Form.Item>
    </Form>
  );
}

export default function SourceModal({
  open,
  saving,
  globalProxyReady,
  editing,
  onCancel,
  onSubmit,
}: SourceModalProps) {
  const [form] = Form.useForm<LiveSourceFormValues>();

  const handleOk = async () => {
    const values = await form.validateFields();
    await onSubmit({
      ...values,
      id: editing?.id,
    });
  };

  return (
    <Modal
      open={open}
      title={editing ? "编辑直播源" : "新增直播源"}
      confirmLoading={saving}
      onCancel={onCancel}
      onOk={() => void handleOk()}
      okText="保存"
      cancelText="取消"
      destroyOnHidden
      width={600}
    >
      <SourceModalForm
        open={open}
        form={form}
        globalProxyReady={globalProxyReady}
        editing={editing}
      />
    </Modal>
  );
}
