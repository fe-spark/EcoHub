"use client";

import { useCallback, useEffect, useState } from "react";
import { Button, Card, Form, Input, InputNumber, Pagination, Popconfirm, Select, Space, Table } from "antd";
import { ApiDelete, ApiGet, ApiPost, ApiPut } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";

type Mode = "closed" | "public" | "invite";
type Invite = { id: number; maxUses: number; uses: number; revoked: boolean; expiresAt: string | null };
const PAGE_SIZE = 20;

export function ViewerRegistration() {
  const { message } = useAppMessage();
  const [mode, setMode] = useState<Mode>("closed");
  const [ready, setReady] = useState(false);
  const [busy, setBusy] = useState(false);
  const [codes, setCodes] = useState<string[]>([]);
  const [page, setPage] = useState(1);
  const [invites, setInvites] = useState<{ list: Invite[]; total: number }>({ list: [], total: 0 });

  const loadInvites = useCallback(async (current: number) => {
    const response = await ApiGet<{ list: Invite[]; total: number }>("/manage/viewer/invites", { current, pageSize: PAGE_SIZE });
    if (response.code === 0) setInvites(response.data);
    else message.error(response.msg);
  }, [message]);

  useEffect(() => {
    ApiGet<{ registrationMode: Mode }>("/manage/viewer/settings").then((response) => {
      if (response.code === 0) {
        setMode(response.data.registrationMode);
        setReady(true);
      } else message.error(response.msg);
    }).catch(() => {});
  }, [message]);

  useEffect(() => { void loadInvites(page).catch(() => {}); }, [page, loadInvites]);

  async function saveMode() {
    setBusy(true);
    try {
      const result = await ApiPut("/manage/viewer/settings", { registrationMode: mode });
      if (result.code !== 0) message.error(result.msg);
      else message.success("注册设置已保存");
    } catch {
      message.error("保存注册设置失败");
    } finally {
      setBusy(false);
    }
  }

  async function generate(values: { count: number; maxUses: number; expiresAt?: string }) {
    setBusy(true);
    try {
      const expiresAt = values.expiresAt ? new Date(values.expiresAt).toISOString() : null;
      const result = await ApiPost<(Invite & { code: string })[]>("/manage/viewer/invites", { ...values, expiresAt });
      if (result.code !== 0) {
        message.error(result.msg);
        return;
      }
      setCodes(result.data.map((invite) => invite.code));
      if (page === 1) await loadInvites(1);
      else setPage(1);
    } catch {
      message.error("生成邀请码失败");
    } finally {
      setBusy(false);
    }
  }

  async function revoke(id: number) {
    try {
      const response = await ApiDelete(`/manage/viewer/invites/${id}`);
      if (response.code === 0) await loadInvites(page);
      else message.error(response.msg);
    } catch {
      message.error("撤销邀请码失败");
    }
  }

  return (
    <Card title="观影注册与邀请码">
      <Space orientation="vertical" style={{ display: "flex" }}>
        <Space wrap>
          <Select aria-label="注册方式" value={mode} onChange={setMode} disabled={!ready || busy} options={[
            { value: "closed", label: "关闭注册" },
            { value: "public", label: "公开注册" },
            { value: "invite", label: "邀请码注册" },
          ]} />
          <Button type="primary" onClick={saveMode} loading={busy} disabled={!ready}>保存注册方式</Button>
        </Space>
        <Form layout="inline" onFinish={generate} initialValues={{ count: 1, maxUses: 1 }}>
          <Form.Item name="count" label="生成数量" rules={[{ required: true }]}><InputNumber min={1} max={50} precision={0} /></Form.Item>
          <Form.Item name="maxUses" label="每码使用次数" rules={[{ required: true }]}><InputNumber min={1} max={1000} precision={0} /></Form.Item>
          <Form.Item name="expiresAt" label="到期时间（可选）"><Input type="datetime-local" /></Form.Item>
          <Button htmlType="submit" loading={busy}>生成邀请码</Button>
        </Form>
        {codes.length > 0 && <Input.TextArea aria-label="本次生成的邀请码，仅显示一次" value={codes.join("\n")} readOnly autoSize={{ minRows: 2, maxRows: 8 }} />}
        <Table rowKey="id" dataSource={invites.list} pagination={false} size="small" columns={[
          { title: "编号", dataIndex: "id" },
          { title: "已使用", render: (_, invite) => `${invite.uses} / ${invite.maxUses}` },
          { title: "到期时间", render: (_, invite) => invite.expiresAt ? new Date(invite.expiresAt).toLocaleString() : "长期有效" },
          { title: "状态", render: (_, invite) => invite.revoked ? "已撤销" : invite.uses >= invite.maxUses ? "已用完" : invite.expiresAt && Date.parse(invite.expiresAt) <= Date.now() ? "已过期" : "可用" },
          { title: "操作", render: (_, invite) => (
            <Popconfirm title="撤销该邀请码？" onConfirm={() => revoke(invite.id)} disabled={invite.revoked || invite.uses >= invite.maxUses}>
              <Button disabled={invite.revoked || invite.uses >= invite.maxUses}>撤销</Button>
            </Popconfirm>
          ) },
        ]} />
        <Pagination current={page} pageSize={PAGE_SIZE} total={invites.total} onChange={setPage} showSizeChanger={false} hideOnSinglePage />
      </Space>
    </Card>
  );
}
