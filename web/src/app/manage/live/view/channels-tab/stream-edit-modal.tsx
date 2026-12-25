"use client";

import React, { useEffect, useState } from "react";
import { Form, Input, InputNumber, Modal, Switch } from "antd";
import { ApiPut } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import type { LiveStreamItem } from "./stream-sub-table";

interface EditFormValues {
  name: string;
  groupName: string;
  logo: string;
  sort: number;
  enabled: boolean;
}

interface StreamEditModalProps {
  stream: LiveStreamItem | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

export default function StreamEditModal({
  stream,
  onClose,
  onSaved,
}: StreamEditModalProps) {
  const { message } = useAppMessage();
  const [form] = Form.useForm<EditFormValues>();
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!stream) return;
    form.setFieldsValue({
      name: stream.name,
      groupName: stream.groupName,
      logo: stream.logo,
      sort: stream.sort,
      enabled: stream.enabled,
    });
  }, [form, stream]);

  const handleOk = async () => {
    if (!stream) return;
    try {
      const values = await form.validateFields();
      setSaving(true);
      const resp = await ApiPut<LiveStreamItem>(`/manage/live/channels/${stream.id}`, values);
      if (resp.code === 0 && resp.data) {
        message.success("已保存");
        onClose();
        await onSaved();
      } else {
        message.error(resp.msg || "保存失败");
      }
    } catch (err: unknown) {
      if (err && typeof err === "object" && "errorFields" in err) return;
      message.error("保存失败");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title="编辑线路"
      open={Boolean(stream)}
      confirmLoading={saving}
      onCancel={onClose}
      onOk={() => void handleOk()}
      destroyOnHidden
    >
      <Form form={form} layout="vertical">
        <Form.Item
          label="频道名称"
          name="name"
          rules={[{ required: true, message: "请输入频道名称" }]}
        >
          <Input maxLength={128} />
        </Form.Item>
        <Form.Item label="分组" name="groupName">
          <Input maxLength={64} placeholder="留空归入其他" />
        </Form.Item>
        <Form.Item label="台标地址" name="logo">
          <Input maxLength={512} allowClear />
        </Form.Item>
        <Form.Item
          label="排序"
          name="sort"
          rules={[{ required: true, message: "请输入排序" }]}
        >
          <InputNumber min={0} max={999999} precision={0} style={{ width: "100%" }} />
        </Form.Item>
        <Form.Item label="启用" name="enabled" valuePropName="checked">
          <Switch />
        </Form.Item>
      </Form>
    </Modal>
  );
}
