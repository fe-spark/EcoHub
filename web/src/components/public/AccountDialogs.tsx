"use client";

import { cleanMailbox } from "@/lib/mailbox";

import { useRef, useState } from "react";
import { Alert, Form, Input, Modal } from "antd";
import { useRouter } from "next/navigation";
import { useAppMessage } from "@/lib/useAppMessage";
import { accountRequest, needsRecovery, type ViewerAccount } from "@/lib/viewer-account";
import { AvatarEditor, type AvatarEditorHandle } from "./AvatarEditor";
import profileStyles from "./ViewerProfile.module.less";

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
        window.location.assign("/login?redirect=" + encodeURIComponent(location.pathname + location.search));
        return;
      }
      onClose();
      router.refresh();
      message.success("个人资料已保存");
    } catch (err) {
      if (!needsRecovery(err)) setFailure(err instanceof Error ? err.message : "保存失败，请重试");
    } finally {
      setSaving(false);
    }
  }

  return (
    <>
      <Modal
        open
        title="编辑资料"
        width={460}
        zIndex={1250}
        okText="保存资料"
        cancelText="取消"
        destroyOnHidden
        confirmLoading={saving}
        okButtonProps={{ disabled: avatarProcessing }}
        cancelButtonProps={{ disabled: saving }}
        onOk={() => profileForm.submit()}
        onCancel={() => {
          if (saving) return;
          if (avatar.current?.changed() || profileForm.isFieldsTouched()) setDiscard(true);
          else onClose();
        }}
      >
        <Form
          className={profileStyles.form}
          form={profileForm}
          layout="vertical"
          clearOnDestroy
          initialValues={{ nickName: account.nickName, email: account.email || "" }}
          onFinish={saveProfile}
        >
          {failure && <Alert type="error" title={failure} />}
          <AvatarEditor
            ref={avatar}
            initialAvatar={account.avatar === "empty" ? "" : account.avatar}
            disabled={saving}
            onProcessingChange={setAvatarProcessing}
          />
          <Form.Item className={profileStyles.nickname} label="昵称" name="nickName">
            <Input size="large" showCount maxLength={64} autoComplete="nickname" disabled={saving} />
          </Form.Item>
          <Form.Item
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
              disabled={saving}
              placeholder="请输入邮箱地址"
            />
          </Form.Item>
          {needsPassword && (
            <Form.Item
              name="oldPassword"
              label="当前密码"
              preserve={false}
              extra="修改超级管理员邮箱后需重新登录。"
              rules={[{ required: true, message: "请输入当前密码" }]}
            >
              <Input.Password autoComplete="current-password" size="large" disabled={saving} />
            </Form.Item>
          )}
        </Form>
      </Modal>
      <Modal
        title="放弃未保存的修改？"
        open={discard}
        zIndex={1270}
        okText="放弃修改"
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
      title="修改密码"
      zIndex={1250}
      okText="修改并重新登录"
      cancelText="取消"
      destroyOnHidden
      confirmLoading={saving}
      onOk={() => passwordForm.submit()}
      onCancel={() => !saving && onClose()}
    >
      <Alert
        type={failure ? "error" : "info"}
        title={failure ? failure : "修改后，此账号在所有设备上都需要重新登录。"}
        style={{ marginBottom: 16 }}
      />
      <Form
        form={passwordForm}
        layout="vertical"
        clearOnDestroy
        onFinish={({ oldPassword, password }) => changePassword({ oldPassword, password })}
      >
        <Form.Item label="当前密码" name="oldPassword" rules={[{ required: true, message: "请输入当前密码" }]}>
          <Input.Password autoComplete="current-password" />
        </Form.Item>
        <Form.Item
          label="新密码"
          name="password"
          rules={[{ required: true, min: 8, message: "请输入至少 8 个字符的新密码" }]}
        >
          <Input.Password autoComplete="new-password" maxLength={128} />
        </Form.Item>
        <Form.Item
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
          <Input.Password autoComplete="new-password" maxLength={128} />
        </Form.Item>
      </Form>
    </Modal>
  );
}
