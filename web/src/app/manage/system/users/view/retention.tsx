import { useState } from "react";
import { Alert, Button, Col, Form, InputNumber, Modal, Row, Switch, Typography } from "antd";
import { ApiGet, ApiPut, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";

const fields = {
  historyLimit: "每人历史上限（部）",
  favoriteLimit: "每人收藏上限（部）",
  accountLimit: "站点账号上限（人）",
  historyDays: "观看历史（天）",
  pendingDays: "待审核申请（天）",
  rejectedDays: "未通过申请（天）",
  inviteDays: "失效邀请码（天）",
  subscriptionDays: "过期个人订阅（天）",
};
const maximum = (key: keyof typeof fields) => (key.endsWith("Days") ? 36500 : 1000000);
type Policy = Record<keyof typeof fields, number> & { automatic: boolean };
type Summary = { history: number; invites: number; pending: number; rejected: number; subscriptions: number };
export function Retention({ refresh }: { refresh: () => void }) {
  const { message } = useAppMessage();
  const [form] = Form.useForm<Policy>();
  const [modal, holder] = Modal.useModal();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [configured, setConfigured] = useState(false);
  const [dirty, setDirty] = useState(false);
  async function show() {
    setBusy(true);
    try {
      const res = await ApiGet<{ policy: Policy; configured: boolean }>("/manage/viewer/retention");
      if (res.code) throw Error(res.msg);
      form.setFieldsValue(res.data.policy);
      setConfigured(res.data.configured);
      setDirty(false);
      setOpen(true);
    } catch {
      message.error("无法读取数据设置");
    } finally {
      setBusy(false);
    }
  }
  async function apply(policy: Policy, clean: boolean) {
    const warning = [
      policy.historyLimit && "每人仅保留最近 " + policy.historyLimit + " 部历史",
      ...(["historyDays", "pendingDays", "rejectedDays", "inviteDays", "subscriptionDays"] as const).map(
        (k) => policy[k] && fields[k].replace("（天）", "") + "超过 " + policy[k] + " 天将删除",
      ),
    ]
      .filter(Boolean)
      .join("，");
    if (
      !(await modal.confirm({
        title: clean ? "按已保存的策略立即清理？" : "保存数据设置？",
        content: (
          <>
            {!clean && (
              <p>新增记录立即受限。{policy.automatic ? "启动服务时及以后每 24 小时清理。" : "定时清理已关闭。"}</p>
            )}
            {warning && <p>{warning}。删除后无法恢复。</p>}收藏和已通过审核的账号不会被自动删除。
          </>
        ),
        okText: clean ? "确认清理" : "确认保存",
        okButtonProps: { danger: clean },
        cancelText: "取消",
      }))
    )
      return;
    setBusy(true);
    try {
      if (clean) {
        const res = await ApiPost<Summary>("/manage/viewer/retention/cleanup", policy);
        if (res.code) throw Error(res.msg);
        const r = res.data;
        modal.success({
          title: "清理完成",
          content: `已删除历史 ${r.history} 条、待审核申请 ${r.pending} 条、未通过申请 ${r.rejected} 条、邀请码 ${r.invites} 个、个人订阅 ${r.subscriptions} 条。`,
        });
        refresh();
      } else {
        const res = await ApiPut("/manage/viewer/retention", policy);
        if (res.code) throw Error(res.msg);
        setDirty(false);
        setConfigured(true);
        message.success("数据设置已保存");
      }
    } catch (err) {
      message.error(err instanceof Error ? err.message : "操作失败，请重试");
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      {holder}
      <Button loading={busy && !open} onClick={show}>
        数据管理
      </Button>
      <Modal
        title="用户数据管理"
        width={600}
        forceRender
        open={open}
        closable={!busy}
        maskClosable={false}
        onCancel={() => {
          if (!busy) setOpen(false);
        }}
        footer={
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <Button
              danger
              disabled={!configured || dirty || busy}
              onClick={() => apply(form.getFieldsValue(), true)}
            >
              立即清理
            </Button>
            <Button style={{ marginInlineStart: "auto" }} disabled={busy} onClick={() => setOpen(false)}>
              关闭
            </Button>
            <Button type="primary" loading={busy} disabled={configured && !dirty} onClick={() => form.submit()}>
              保存设置
            </Button>
          </div>
        }
      >
        <Form
          form={form}
          layout="vertical"
          disabled={busy}
          onValuesChange={() => setDirty(true)}
          onFinish={(p) => apply(p, false)}
        >
          {!configured && (
            <Alert
              type="info"
              showIcon
              message="首次保存前不清理历史、待审核申请和过期订阅。默认账号和收藏上限已生效。"
            />
          )}
          <Typography.Paragraph style={{ marginTop: 12 }}>
            填 0 表示不限数量或不按天清理。收藏满后暂停新增。账号数包含禁用账号，不含内置管理员和注册申请。待审核申请单独限制为 500 条，通过时占用账号名额。
          </Typography.Paragraph>
          <Row gutter={16}>
            {(Object.keys(fields) as (keyof typeof fields)[]).map((k) => (
              <Col xs={12} sm={8} key={k}>
                <Form.Item
                  label={fields[k]}
                  name={k}
                  rules={[
                    {
                      required: true,
                      type: "integer",
                      min: 0,
                      max: maximum(k),
                      message: `填 0 至 ${maximum(k)} 的整数`,
                    },
                  ]}
                >
                  <InputNumber min={0} max={maximum(k)} precision={0} style={{ width: "100%" }} />
                </Form.Item>
              </Col>
            ))}
          </Row>
          <Form.Item name="automatic" valuePropName="checked" label="启动时及每 24 小时自动清理">
            <Switch />
          </Form.Item>
          <Typography.Text type="secondary">
            历史按最后观看时间保留，新增影片时也会淘汰超出上限的旧记录。立即清理仅使用已保存的设置。
          </Typography.Text>
        </Form>
      </Modal>
    </>
  );
}
