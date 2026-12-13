"use client";

import { useCallback, useEffect, useState } from "react";
import {
  Alert,
  Button,
  DatePicker,
  Drawer,
  Form,
  Input,
  InputNumber,
  Modal,
  Radio,
  Select,
  Space,
  Table,
  Tag,
} from "antd";
import dayjs, { type Dayjs } from "dayjs";
import { ApiDelete, ApiGet, ApiPost, ApiPut } from "@/lib/client-api";
import { copyTextToClipboard } from "@/lib/provide-url";
import { useAppMessage } from "@/lib/useAppMessage";

type Mode = "closed" | "public" | "invite" | "approval";
type Invite = {
  masked?: string;
  id: number;
  maxUses: number;
  uses: number;
  status: keyof typeof INVITE_STATUS;
  expiresAt: string | null;
  canCopy: boolean;
};
type InviteFields = { maxUses: number; expiry: "day" | "week" | "month" | "never" | "custom"; expiresAt?: Dayjs };

const PAGE_SIZE = 10;
const MODES: Record<Mode, string> = {
  closed: "关闭注册",
  invite: "邀请码注册",
  public: "公开注册",
  approval: "审核注册",
};

const INVITE_STATUS = {
  active: "可用",
  used: "已用完",
  expired: "已过期",
  revoked: "已失效",
  unavailable: "需要重新生成",
};

export function ViewerRegistration({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { message } = useAppMessage();
  const [mode, setMode] = useState<Mode | null>(null);
  const [modeDraft, setModeDraft] = useState<Mode | null>(null);
  const [inviteOpen, setInviteOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [copying, setCopying] = useState<number | null>(null);
  const [clipboardFallback, setClipboardFallback] = useState("");
  const [page, setPage] = useState(1);
  const [invites, setInvites] = useState<{ list: Invite[]; total: number }>({ list: [], total: 0 });
  const [loadingList, setLoadingList] = useState(false);
  const [modeError, setModeError] = useState(false);
  const [listError, setListError] = useState(false);
  const [formError, setFormError] = useState("");
  const [deleting, setDeleting] = useState<Invite | null>(null);

  const loadMode = useCallback(async () => {
    setModeError(false);
    try {
      const response = await ApiGet<{ registrationMode: Mode }>("/manage/viewer/settings");
      if (response.code !== 0) throw new Error(response.msg);
      setMode(response.data.registrationMode);
    } catch {
      setModeError(true);
    }
  }, []);

  const loadInvites = useCallback(async (current: number) => {
    setLoadingList(true);
    setListError(false);
    try {
      const response = await ApiGet<{ list: Invite[]; total: number }>("/manage/viewer/invites", {
        current,
        pageSize: PAGE_SIZE,
      });
      if (response.code !== 0) throw new Error(response.msg);
      setInvites(response.data);
    } catch {
      setListError(true);
    } finally {
      setLoadingList(false);
    }
  }, []);

  useEffect(() => {
    if (open) void loadMode();
  }, [open, loadMode]);
  useEffect(() => {
    if (open) void loadInvites(page);
  }, [open, page, loadInvites]);

  async function removeInvite() {
    if (!deleting) return;
    setBusy(true);
    setFormError("");
    try {
      const response = await ApiDelete(`/manage/viewer/invites/${deleting.id}`);
      if (response.code !== 0) throw new Error(response.msg);
      setDeleting(null);
      if (invites.list.length === 1 && page > 1) setPage(page - 1);
      else void loadInvites(page);
      message.success("邀请码已删除");
    } catch (error) {
      setFormError(error instanceof Error ? error.message : "删除邀请码失败");
    } finally {
      setBusy(false);
    }
  }

  async function copyInvite(invite: Invite) {
    setCopying(invite.id);
    try {
      const result = await ApiGet<{ code: string }>(`/manage/viewer/invites/${invite.id}/code`);
      if (result.code !== 0) throw new Error(result.msg);
      if (await copyTextToClipboard(result.data.code)) message.success("邀请码已复制");
      else setClipboardFallback(result.data.code);
    } catch (error) {
      message.error(error instanceof Error ? error.message : "复制失败，请重试");
    } finally {
      setCopying(null);
    }
  }

  return (
    <Drawer title="注册与邀请码" open={open} onClose={onClose} size={640}>
      <Space orientation="vertical" size="large" style={{ display: "flex" }}>
        <Space wrap>
          <span>当前注册方式</span>
          <Tag color={mode === "invite" ? "blue" : mode === "public" ? "green" : "default"}>
            {mode ? MODES[mode] : modeError ? "读取失败" : "读取中"}
          </Tag>
          {modeError ? (
            <Button onClick={() => void loadMode()}>重试</Button>
          ) : (
            <Button
              disabled={!mode}
              onClick={() => {
                setFormError("");
                setModeDraft(mode);
              }}
            >
              更改注册方式
            </Button>
          )}
        </Space>
        <Space wrap>
          <Button
            type="primary"
            disabled={!mode}
            onClick={() => {
              setFormError("");
              setInviteOpen(true);
            }}
          >
            生成邀请码
          </Button>
          {mode && mode !== "closed" && (
            <Button href="/register" target="_blank" rel="noopener noreferrer">
              打开注册页
            </Button>
          )}
        </Space>
        {listError ? (
          <Alert
            type="error"
            title="无法读取邀请码"
            action={<Button onClick={() => void loadInvites(page)}>重试</Button>}
          />
        ) : (
          <InviteTable
            invites={invites}
            page={page}
            setPage={setPage}
            loadingList={loadingList}
            copying={copying}
            copyInvite={copyInvite}
            setDeleting={(invite) => {
              setFormError("");
              setDeleting(invite);
            }}
          />
        )}
      </Space>
      {modeDraft && <RegistrationMode initial={modeDraft} close={() => setModeDraft(null)} setMode={setMode} />}
      {inviteOpen && (
        <GenerateInvite
          mode={mode}
          close={() => setInviteOpen(false)}
          refresh={() => {
            if (page === 1) void loadInvites(1);
            else setPage(1);
          }}
        />
      )}
      <Modal
        title="删除邀请码"
        open={deleting !== null}
        okText="删除"
        cancelText="取消"
        okButtonProps={{ danger: true }}
        confirmLoading={busy}
        onOk={removeInvite}
        onCancel={() => !busy && setDeleting(null)}
      >
        <p>删除后，邀请码 #{deleting?.id} 将立即失效。已经注册的账号可以继续使用。</p>
        {formError && deleting && <Alert type="error" title={formError} />}
      </Modal>
      <Modal
        title="复制邀请码"
        open={Boolean(clipboardFallback)}
        width={360}
        onCancel={() => setClipboardFallback("")}
        footer={<Button onClick={() => setClipboardFallback("")}>关闭</Button>}
      >
        <Input aria-label="邀请码" value={clipboardFallback} readOnly onFocus={(event) => event.target.select()} />
      </Modal>
    </Drawer>
  );
}

function GenerateInvite({ mode, close, refresh }: { mode: Mode | null; close: () => void; refresh: () => void }) {
  const { message } = useAppMessage();
  const [busy, setBusy] = useState(false);
  const [code, setCode] = useState("");
  const [formError, setFormError] = useState("");
  const closeInvite = () => {
    if (!busy) close();
  };
  const [form] = Form.useForm<InviteFields>();
  const expiry = Form.useWatch("expiry", form);

  async function generate(values: InviteFields) {
    setBusy(true);
    setFormError("");
    try {
      const days = { day: 1, week: 7, month: 30 };
      const expiresAt =
        values.expiry === "never"
          ? null
          : values.expiry === "custom"
            ? values.expiresAt?.toISOString()
            : dayjs().add(days[values.expiry], "day").toISOString();
      const result = await ApiPost<Invite & { code: string }>("/manage/viewer/invites", {
        maxUses: values.maxUses,
        expiresAt,
      });
      if (result.code !== 0) throw new Error(result.msg);
      setCode(result.data.code);
      refresh();
    } catch (error) {
      setFormError(error instanceof Error ? error.message : "生成邀请码失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal
      title={code ? "邀请码已生成" : "生成邀请码"}
      open
      destroyOnHidden
      width={420}
      confirmLoading={busy}
      okText="生成邀请码"
      cancelText="取消"
      onOk={() => form.submit()}
      onCancel={closeInvite}
      footer={
        code
          ? [
              <Button key="close" onClick={closeInvite}>
                完成
              </Button>,
              <Button
                key="copy"
                type="primary"
                onClick={async () => {
                  if (await copyTextToClipboard(code)) message.success("邀请码已复制");
                  else message.info("请选中邀请码后手动复制");
                }}
              >
                复制邀请码
              </Button>,
            ]
          : undefined
      }
    >
      {code ? (
        <Space orientation="vertical" style={{ display: "flex" }}>
          {mode !== "invite" && <Alert type="info" title="切换到邀请码注册后，用户才能使用。" />}
          <Input aria-label="本次生成的邀请码" value={code} readOnly onFocus={(event) => event.target.select()} />
        </Space>
      ) : (
        <Form
          form={form}
          layout="vertical"
          requiredMark={false}
          clearOnDestroy
          initialValues={{ maxUses: 1, expiry: "week" }}
          onFinish={generate}
        >
          {mode !== "invite" && (
            <Alert type="info" title="当前未开启邀请码注册，可以预先生成，有效期从生成时开始计算。" />
          )}
          {formError && <Alert type="error" title={formError} style={{ marginBottom: 16 }} />}
          <Form.Item name="expiry" label="有效期">
            <Select
              size="large"
              options={[
                { value: "day", label: "24 小时" },
                { value: "week", label: "7 天" },
                { value: "month", label: "30 天" },
                { value: "never", label: "长期有效" },
                { value: "custom", label: "指定到期时间" },
              ]}
            />
          </Form.Item>
          {expiry === "custom" && (
            <Form.Item
              name="expiresAt"
              label="到期时间"
              preserve={false}
              rules={[
                {
                  validator: (_, value: Dayjs | undefined) =>
                    value?.isAfter(dayjs())
                      ? Promise.resolve()
                      : Promise.reject(new Error("请选择晚于当前时间的日期")),
                },
              ]}
            >
              <DatePicker showTime size="large" style={{ width: "100%" }} />
            </Form.Item>
          )}
          <Form.Item
            name="maxUses"
            label="可用次数"
            rules={[{ required: true, type: "number", min: 1, max: 1000, message: "请输入 1 至 1000 的整数" }]}
          >
            <InputNumber min={1} max={1000} precision={0} size="large" style={{ width: "100%" }} />
          </Form.Item>
        </Form>
      )}
    </Modal>
  );
}

function RegistrationMode({
  initial,
  close,
  setMode,
}: {
  initial: Mode;
  close: () => void;
  setMode: (mode: Mode) => void;
}) {
  const { message } = useAppMessage();
  const [modeDraft, setModeDraft] = useState<Mode>(initial);
  const [busy, setBusy] = useState(false);
  const [formError, setFormError] = useState("");
  async function saveMode() {
    if (!modeDraft) return;
    setBusy(true);
    setFormError("");
    try {
      const result = await ApiPut("/manage/viewer/settings", { registrationMode: modeDraft });
      if (result.code !== 0) throw new Error(result.msg);
      setMode(modeDraft);
      close();
      message.success("注册方式已更新");
    } catch (error) {
      setFormError(error instanceof Error ? error.message : "保存注册方式失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal
      title="更改注册方式"
      open
      okText="保存"
      cancelText="取消"
      confirmLoading={busy}
      okButtonProps={{ disabled: modeDraft === initial }}
      onOk={saveMode}
      onCancel={() => !busy && close()}
    >
      {formError && <Alert type="error" title={formError} style={{ marginBottom: 16 }} />}
      <Radio.Group value={modeDraft} onChange={(event) => setModeDraft(event.target.value)}>
        <Space orientation="vertical">
          <Radio value="closed">关闭注册 · 仅管理员添加账号</Radio>
          <Radio value="invite">邀请码注册 · 受邀用户可以自行注册</Radio>
          <Radio value="approval">审核注册 · 管理员通过申请后才能登录</Radio>
          <Radio value="public">公开注册 · 任何访问者都能注册</Radio>
        </Space>
      </Radio.Group>
    </Modal>
  );
}

function InviteTable({
  invites,
  page,
  setPage,
  loadingList,
  copying,
  copyInvite,
  setDeleting,
}: {
  invites: { list: Invite[]; total: number };
  page: number;
  setPage: (page: number) => void;
  loadingList: boolean;
  copying: number | null;
  copyInvite: (invite: Invite) => void;
  setDeleting: (invite: Invite) => void;
}) {
  return (
    <Table<Invite>
      rowKey="id"
      dataSource={invites.list}
      loading={loadingList}
      locale={{ emptyText: "还没有邀请码" }}
      pagination={{
        current: page,
        pageSize: PAGE_SIZE,
        total: invites.total,
        onChange: setPage,
        showSizeChanger: false,
        hideOnSinglePage: true,
      }}
      size="small"
      scroll={{ x: "max-content" }}
      columns={[
        { title: "邀请码", render: (_, invite) => invite.masked || "#" + invite.id },
        { title: "已使用", render: (_, invite) => `${invite.uses} / ${invite.maxUses}` },
        {
          title: "到期时间",
          render: (_, invite) => (invite.expiresAt ? new Date(invite.expiresAt).toLocaleString() : "长期有效"),
        },
        {
          title: "状态",
          render: (_, invite) => (
            <Tag color={invite.status === "active" ? "green" : undefined}>{INVITE_STATUS[invite.status]}</Tag>
          ),
        },
        {
          title: "操作",
          render: (_, invite) => (
            <Space size={4}>
              {invite.canCopy ? (
                <Button
                  size="small"
                  type="link"
                  loading={copying === invite.id}
                  disabled={copying !== null}
                  onClick={() => void copyInvite(invite)}
                >
                  复制
                </Button>
              ) : (
                invite.status === "active" && <span>旧码</span>
              )}
              <Button
                size="small"
                type="link"
                danger
                onClick={() => {
                  setDeleting(invite);
                }}
              >
                删除
              </Button>
            </Space>
          ),
        },
      ]}
    />
  );
}
