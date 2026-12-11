"use client";

import { useEffect, useState } from "react";
import { Button, Card, Form, Input, List, Pagination, Space } from "antd";
import { ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { accountRequest, useViewerAccount, type Favorite } from "@/lib/viewer-account";
import { buildPlayPath } from "@/lib/playNavigation";

const FAVORITES_PAGE_SIZE = 24;

export function FavoriteButton({ mid }: { mid: string }) {
  const account = useViewerAccount();
  const [saved, setSaved] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);
  const { message } = useAppMessage();

  useEffect(() => {
    if (!account) return;
    const controller = new AbortController();
    accountRequest<{ total: number }>(account, `/favorites?mid=${encodeURIComponent(mid)}`, { signal: controller.signal })
      .then((result) => setSaved(result.total > 0))
      .catch(() => {
        if (!controller.signal.aborted) message.error("无法查询收藏状态");
      });
    return () => controller.abort();
  }, [account, mid, message]);

  if (!account) return null;
  async function toggle() {
    if (!account || saved === null || busy) return;
    setBusy(true);
    try {
      await accountRequest(account, `/favorites/${encodeURIComponent(mid)}`, { method: saved ? "DELETE" : "PUT" });
      setSaved(!saved);
      message.success(saved ? "已取消收藏" : "已收藏");
    } catch {
      message.error("收藏更新失败，请重试");
    } finally {
      setBusy(false);
    }
  }
  return <Button loading={busy} disabled={saved === null} onClick={toggle}>{saved ? "取消收藏" : "收藏影片"}</Button>;
}

export function ViewerLibrary() {
  const account = useViewerAccount();
  const { message } = useAppMessage();
  const [page, setPage] = useState(1);
  const [data, setData] = useState<{ list: Favorite[]; total: number } | null>(null);
  const [reload, setReload] = useState(0);
  const [saving, setSaving] = useState(false);
  const [form] = Form.useForm();

  useEffect(() => {
    if (!account) return;
    const controller = new AbortController();
    accountRequest<{ list: Favorite[]; total: number }>(
      account, `/favorites?current=${page}&pageSize=${FAVORITES_PAGE_SIZE}`, { signal: controller.signal },
    ).then((result) => {
      if (!result.list.length && page > 1) setPage(page - 1);
      else setData(result);
    }).catch(() => {
      if (!controller.signal.aborted) message.error("无法读取收藏，请刷新重试");
    });
    return () => controller.abort();
  }, [account, message, page, reload]);

  if (!account) {
    return <Card title="我的账号"><a href="/login?redirect=%2Faccount">登录后查看个人收藏和资料</a></Card>;
  }

  async function saveProfile(values: { nickName: string; avatar: string; oldPassword?: string; password?: string }) {
    if (!account) return;
    setSaving(true);
    try {
      await accountRequest(account, "/profile", { method: "POST", body: JSON.stringify(values) });
      if (values.password) {
        window.location.assign("/login?redirect=%2Faccount");
        return;
      }
      message.success("个人资料已保存");
    } catch (err) {
      message.error(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  }

  async function logout() {
    try {
      const response = await ApiPost("/logout");
      if (response.code === 0) window.location.assign("/");
      else message.error(response.msg);
    } catch {
      message.error("退出失败，请重试");
    }
  }

  async function remove(mid: string) {
    if (!account) return;
    try {
      await accountRequest(account, `/favorites/${encodeURIComponent(mid)}`, { method: "DELETE" });
      setReload((value) => value + 1);
    } catch {
      message.error("取消收藏失败，请重试");
    }
  }

  return (
    <Space orientation="vertical" size="large" style={{ display: "flex" }}>
      <Card title="我的账号" extra={<Button onClick={logout}>退出登录</Button>}>
        <Form
          form={form}
          layout="vertical"
          initialValues={{ nickName: account.nickName, avatar: account.avatar }}
          onFinish={saveProfile}
        >
          <p>{account.userName} · <a href="/history">观看历史</a></p>
          <Form.Item label="昵称" name="nickName"><Input maxLength={64} /></Form.Item>
          <Form.Item label="头像地址" name="avatar"><Input maxLength={512} /></Form.Item>
          <Form.Item label="原密码" name="oldPassword"><Input.Password autoComplete="current-password" /></Form.Item>
          <Form.Item label="新密码（可选）" name="password" rules={[{ min: 8, message: "至少 8 个字符" }]}>
            <Input.Password autoComplete="new-password" maxLength={128} />
          </Form.Item>
          <Button type="primary" htmlType="submit" loading={saving}>保存资料</Button>
        </Form>
      </Card>
      <Card title="我的收藏">
        <List
          loading={data === null}
          dataSource={data?.list ?? []}
          rowKey="id"
          renderItem={(item) => (
            <List.Item actions={[<Button key="remove" onClick={() => remove(item.id)}>取消收藏</Button>]}>
              <List.Item.Meta
                avatar={item.picture ? <img src={item.picture} width={48} height={66} alt="" loading="lazy" /> : null}
                title={<a href={buildPlayPath(item.id)}>{item.name}</a>}
              />
            </List.Item>
          )}
        />
        <Pagination current={page} pageSize={FAVORITES_PAGE_SIZE} total={data?.total ?? 0} onChange={setPage} showSizeChanger={false} hideOnSinglePage />
      </Card>
    </Space>
  );
}
