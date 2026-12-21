"use client";

import { cleanMailbox } from "@/lib/mailbox";

import { useRef, useState } from "react";
import { Alert, Button, Form, Input, Modal } from "antd";
import { CloseOutlined, EditOutlined, LockOutlined, MailOutlined, UserOutlined } from "@ant-design/icons";
import { useRouter } from "next/navigation";
import { useAppMessage } from "@/lib/useAppMessage";
import { accountRequest, needsRecovery, type ViewerAccount } from "@/lib/viewer-account";
import { AvatarEditor, type AvatarEditorHandle } from "./AvatarEditor";
import styles from "./ViewerProfile.module.less";

const modalClassNames = {
  mask: styles.modalMask,
  wrapper: styles.modalWrapper,
  container: styles.modalContainer,
  body: styles.modalBody,
};

export function AccountDialogs({
  account,
  panel,
  onClose,
}: {
  account: ViewerAccount;
  panel: "profile" | "password";
  onClose: () => void;
}) {
  return panel === "profile" ? (
    <ProfileDialog account={account} onClose={onClose} />
  ) : (
    <PasswordDialog account={account} onClose={onClose} />
  );
}

type Props = { account: ViewerAccount; onClose: () => void };

type ProfileFields = { nickName: string; email?: string; oldPassword?: string };
function ProfileDialog({ account, onClose }: Props) {
  const [discard, setDiscard] = useState(false);
  const { message } = useAppMessage();
  const router = useRouter();
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState("");
  const [profileForm] = Form.useForm<ProfileFields>();
  const emailValue = Form.useWatch("email", profileForm);
  const needsPassword =
    !!account.builtin &&
    emailValue !== undefined &&
    emailValue.trim().toLowerCase() !== (account.email || "").toLowerCase();
  const avatar = useRef<AvatarEditorHandle>(null);
  const [avatarProcessing, setAvatarProcessing] = useState(false);

  async function saveProfile(values: ProfileFields) {
    const email = values.email?.trim().toLowerCase();
    const changes =
      email !== account.email?.toLowerCase() && email
        ? { email, oldPassword: needsPassword ? values.oldPassword : undefined }
        : undefined;
    if (saving || avatarProcessing) return;
    setFailure("");
    setSaving(true);
    try {
      const image = await avatar.current?.encode();
      if (image) {
        const data = new FormData();
        data.set("nickName", values.nickName ?? "");
        data.set("avatar", image, "avatar.jpg");
        if (changes) {
          data.set("email", changes.email);
          if (changes.oldPassword) data.set("oldPassword", changes.oldPassword);
        }
        await accountRequest(account, "/avatar", { method: "POST", body: data });
      } else {
        await accountRequest(account, "/profile", {
          method: "POST",
          body: JSON.stringify({
            nickName: values.nickName,
            ...changes,
            avatar: avatar.current?.removed() ? "" : undefined,
          }),
        });
      }
      if (needsPassword && changes) {
        window.location.assign("/login?redirect=" + encodeURIComponent(location.pathname + location.search + location.hash));
        return;
      }
      onClose();
      router.refresh();
      message.success("已保存");
    } catch (err) {
      if (!needsRecovery(err)) setFailure(err instanceof Error ? err.message : "保存失败，请重试");
    } finally {
      setSaving(false);
    }
  }

  const requestClose = () => {
    if (saving) return;
    if (avatar.current?.changed() || profileForm.isFieldsTouched()) setDiscard(true);
    else onClose();
  };

  return (
    <>
      <Modal
        open
        centered
        closable={false}
        footer={null}
        width="min(420px, calc(100vw - 32px))"
        zIndex={1250}
        destroyOnHidden
        className={styles.modal}
        classNames={modalClassNames}
        onCancel={requestClose}
      >
        <div className={styles.shell}>
          <div className={styles.head}>
            <div className={styles.headLeft}>
              <div className={styles.iconBadge}>
                <EditOutlined />
              </div>
              <h3 className={styles.title}>编辑资料</h3>
            </div>
            <Button
              type="text"
              size="small"
              icon={<CloseOutlined />}
              className={styles.closeBtn}
              aria-label="关闭"
              disabled={saving}
              onClick={requestClose}
            />
          </div>
          <Form
            className={styles.form}
            form={profileForm}
            layout="vertical"
            requiredMark={false}
            initialValues={{ nickName: account.nickName, email: account.email || "" }}
            onFinish={saveProfile}
          >
            {failure && <Alert type="error" title={failure} showIcon style={{ marginBottom: 14 }} />}
            <AvatarEditor
              ref={avatar}
              initialAvatar={account.avatar === "empty" ? "" : account.avatar}
              disabled={saving}
              onProcessingChange={setAvatarProcessing}
            />
            <Form.Item className={styles.fieldItem} label="昵称" name="nickName">
              <Input
                size="large"
                showCount
                maxLength={64}
                autoComplete="nickname"
                placeholder="输入昵称"
                prefix={<UserOutlined className={styles.fieldIcon} />}
                disabled={saving}
              />
            </Form.Item>
            <Form.Item
              className={styles.fieldItem}
              label="邮箱"
              name="email"
              normalize={cleanMailbox}
              rules={[
                { required: !!account.email, message: "请输入邮箱" },
                { type: "email", message: "请输入有效的邮箱地址" },
              ]}
            >
              <Input
                size="large"
                inputMode="email"
                autoComplete="email"
                maxLength={254}
                placeholder="输入邮箱地址"
                prefix={<MailOutlined className={styles.fieldIcon} />}
                disabled={saving}
              />
            </Form.Item>
            {needsPassword && (
              <Form.Item
                className={styles.fieldItem}
                name="oldPassword"
                label="当前密码"
                preserve={false}
                rules={[{ required: true, message: "请输入当前密码" }]}
              >
                <Input.Password
                  autoComplete="current-password"
                  size="large"
                  placeholder="输入当前密码"
                  prefix={<LockOutlined className={styles.fieldIcon} />}
                  disabled={saving}
                />
              </Form.Item>
            )}
            <div className={styles.footer}>
              <Button disabled={saving} onClick={requestClose}>
                取消
              </Button>
              <Button type="primary" htmlType="submit" loading={saving} disabled={avatarProcessing}>
                保存
              </Button>
            </div>
          </Form>
        </div>
      </Modal>
      <Modal
        title="放弃未保存的修改？"
        centered
        open={discard}
        zIndex={1270}
        okText="放弃"
        cancelText="继续编辑"
        onOk={onClose}
        onCancel={() => setDiscard(false)}
      />
    </>
  );
}

function PasswordDialog({ account, onClose }: Props) {
  const [passwordForm] = Form.useForm();
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState("");
  async function changePassword(values: { oldPassword: string; password: string }) {
    setFailure("");
    setSaving(true);
    try {
      await accountRequest(account, "/profile", { method: "POST", body: JSON.stringify(values) });
      window.location.assign(
        "/login?redirect=" + encodeURIComponent(location.pathname + location.search + location.hash),
      );
    } catch (err) {
      if (!needsRecovery(err)) setFailure(err instanceof Error ? err.message : "修改失败");
    } finally {
      setSaving(false);
    }
  }
  return (
    <Modal
      open
      centered
      closable={false}
      footer={null}
      width="min(400px, calc(100vw - 32px))"
      zIndex={1250}
      destroyOnHidden
      className={styles.modal}
      classNames={modalClassNames}
      onCancel={() => !saving && onClose()}
    >
      <div className={styles.shell}>
        <div className={styles.head}>
          <div className={styles.headLeft}>
            <div className={styles.iconBadge}>
              <LockOutlined />
            </div>
            <h3 className={styles.title}>修改密码</h3>
          </div>
          <Button
            type="text"
            size="small"
            icon={<CloseOutlined />}
            className={styles.closeBtn}
            aria-label="关闭"
            disabled={saving}
            onClick={() => !saving && onClose()}
          />
        </div>
        <Form
          className={styles.form}
          form={passwordForm}
          layout="vertical"
          requiredMark={false}
          onFinish={({ oldPassword, password }) => changePassword({ oldPassword, password })}
        >
          {failure && <Alert type="error" title={failure} showIcon style={{ marginBottom: 14 }} />}
          <Form.Item
            className={styles.fieldItem}
            label="当前密码"
            name="oldPassword"
            rules={[{ required: true, message: "请输入当前密码" }]}
          >
            <Input.Password
              size="large"
              autoComplete="current-password"
              placeholder="输入当前密码"
              prefix={<LockOutlined className={styles.fieldIcon} />}
              disabled={saving}
            />
          </Form.Item>
          <Form.Item
            className={styles.fieldItem}
            label="新密码"
            name="password"
            rules={[{ required: true, min: 8, message: "请输入至少 8 个字符的新密码" }]}
          >
            <Input.Password
              size="large"
              autoComplete="new-password"
              maxLength={128}
              placeholder="至少 8 位"
              prefix={<LockOutlined className={styles.fieldIcon} />}
              disabled={saving}
            />
          </Form.Item>
          <Form.Item
            className={styles.fieldItem}
            label="确认新密码"
            name="confirmPassword"
            dependencies={["password"]}
            rules={[
              { required: true, message: "请再次输入新密码" },
              ({ getFieldValue }) => ({
                validator: (_, value) =>
                  !value || value === getFieldValue("password")
                    ? Promise.resolve()
                    : Promise.reject(new Error("两次输入的新密码不一致")),
              }),
            ]}
          >
            <Input.Password
              size="large"
              autoComplete="new-password"
              placeholder="再次输入新密码"
              prefix={<LockOutlined className={styles.fieldIcon} />}
              disabled={saving}
            />
          </Form.Item>
          <div className={styles.footer}>
            <Button disabled={saving} onClick={onClose}>
              取消
            </Button>
            <Button type="primary" htmlType="submit" loading={saving}>
              修改并重新登录
            </Button>
          </div>
        </Form>
      </div>
    </Modal>
  );
}
