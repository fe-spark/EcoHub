"use client";

import React, { forwardRef, useCallback, useEffect, useImperativeHandle, useState } from "react";
import {
  Alert,
  Button,
  Card,
  Flex,
  Input,
  Segmented,
  Space,
  Spin,
  Switch,
  Typography,
} from "antd";
import {
  SafetyCertificateOutlined,
} from "@ant-design/icons";
import { ApiGet, ApiPut } from "@/lib/client-api";
import type { ConfigCardHandle } from "./types";
import { useManagePermission } from "@/lib/manage-permission";
import { resolveSubscriptionMode, type SubscriptionMode } from "@/lib/subscription-mode";
import { ConfigLoadErrorAlert, useSiteConfigCard } from "./use-config-card";
import styles from "./access-config-card.module.less";

type RegistrationMode = "closed" | "invite" | "public";
const REGISTRATION_MODE_OPTIONS: { value: RegistrationMode; label: string }[] = [
  { value: "closed", label: "关闭" },
  { value: "invite", label: "邀请码" },
  { value: "public", label: "公开" },
];

const SUBSCRIPTION_MODE_OPTIONS: { value: SubscriptionMode; label: string }[] = [
  { value: "legacy", label: "站点共享" },
  { value: "account", label: "仅账号专属" },
  { value: "disabled", label: "关闭" },
];

const SUBSCRIPTION_MODE_DESC: Record<SubscriptionMode, string> = {
  legacy: "免密钥访问，任何人均可获取并使用 TVBox、MacCMS、直播与客户端订阅地址",
  account: "仅允许在用户管理中生成的账号专属链接访问（TVBox、MacCMS、直播），停用 App 源",
  disabled: "拒绝所有 TVBox、MacCMS、直播与客户端订阅接口",
};

export interface AccessConfigPayload {
  state: boolean;
  hint: string;
  privateAccess: boolean;
  subscriptionsDisabled: boolean;
  subscriptionsRequireAccount: boolean;
  subscriptionMode: SubscriptionMode;
}

const DEFAULT_ACCESS_CONFIG: AccessConfigPayload = {
  state: true,
  hint: "网站升级中, 暂时无法访问 !!!",
  privateAccess: false,
  subscriptionsDisabled: false,
  subscriptionsRequireAccount: false,
  subscriptionMode: "legacy",
};

const MAX_HINT_LEN = 256;

function normalizeAccessConfig(
  raw?: Partial<AccessConfigPayload> | null,
): AccessConfigPayload {
  const subscriptionMode = resolveSubscriptionMode(raw);
  return {
    state: raw?.state === undefined ? true : Boolean(raw.state),
    hint: String(raw?.hint ?? "").trim() || DEFAULT_ACCESS_CONFIG.hint,
    privateAccess: Boolean(raw?.privateAccess),
    subscriptionsDisabled: subscriptionMode === "disabled",
    subscriptionsRequireAccount: subscriptionMode === "account",
    subscriptionMode,
  };
}

interface AccessConfigCardProps {
  canWrite: boolean;
  onDirtyChange?: (dirty: boolean) => void;
}

const AccessConfigCard = forwardRef<ConfigCardHandle, AccessConfigCardProps>(
  function AccessConfigCard({ canWrite, onDirtyChange }, ref) {
    const {
      draft,
      setDraft,
      setIsTouched,
      fetching,
      loadError,
      reload,
      hasDirty,
      save,
      discard,
      editable,
      message,
    } = useSiteConfigCard<AccessConfigPayload>({
      loadUrl: "/manage/config/access",
      saveUrl: "/manage/config/access",
      defaultValue: DEFAULT_ACCESS_CONFIG,
      normalize: normalizeAccessConfig,
      loadErrorText: "加载访问控制配置失败",
      saveErrorText: "保存访问控制配置失败",
      canWrite,
    });

    const { isAdmin } = useManagePermission();
    const [initialRegMode, setInitialRegMode] = useState<RegistrationMode | null>(null);
    const [regMode, setRegMode] = useState<RegistrationMode | null>(null);
    const [regFetching, setRegFetching] = useState(false);
    const [regLoadError, setRegLoadError] = useState(false);
    const [emailReady, setEmailReady] = useState<boolean | null>(null);

    const loadRegMode = useCallback(async () => {
      if (!isAdmin) return;
      setRegFetching(true);
      setRegLoadError(false);
      try {
        const resp = await ApiGet<{ registrationMode: RegistrationMode; emailReady?: boolean }>("/manage/viewer/settings");
        if (resp.code === 0 && resp.data?.registrationMode) {
          setInitialRegMode(resp.data.registrationMode);
          setRegMode(resp.data.registrationMode);
          setEmailReady(Boolean(resp.data.emailReady));
          return;
        }
        setRegLoadError(true);
      } catch {
        setRegLoadError(true);
      } finally {
        setRegFetching(false);
      }
    }, [isAdmin]);

    useEffect(() => {
      if (isAdmin) void loadRegMode();
    }, [isAdmin, loadRegMode]);

    const regDirty = isAdmin && !regLoadError && initialRegMode !== null && regMode !== null && regMode !== initialRegMode;
    const combinedDirty = hasDirty || regDirty;

    useEffect(() => {
      onDirtyChange?.(combinedDirty);
    }, [combinedDirty, onDirtyChange]);

    const regEditable = canWrite && !regFetching && !regLoadError && regMode !== null;

    const handleSave = useCallback(async () => {
      if (hasDirty) {
        const ok = await save();
        if (!ok) return false;
      }
      if (regDirty && regMode !== null) {
        try {
          const resp = await ApiPut("/manage/viewer/settings", { registrationMode: regMode });
          if (resp.code !== 0) {
            message.error(resp.msg || "保存注册方式失败");
            return false;
          }
          setInitialRegMode(regMode);
          window.dispatchEvent(new CustomEvent("ecohub:registration-mode-change", { detail: regMode }));
        } catch {
          message.error("保存注册方式失败");
          return false;
        }
      }
      return true;
    }, [hasDirty, regDirty, regMode, save, message]);

    const handleDiscard = useCallback(() => {
      discard();
      setRegMode(initialRegMode);
    }, [discard, initialRegMode]);

    useImperativeHandle(
      ref,
      () => ({
        isDirty: () => combinedDirty,
        validate: () => true,
        save: handleSave,
        discard: handleDiscard,
      }),
      [combinedDirty, handleSave, handleDiscard],
    );

    const currentValues = draft;

    return (
      <Card
        className={styles.card}
        title={
          <Space size={8} align="center">
            <SafetyCertificateOutlined style={{ color: "var(--ant-color-primary)" }} />
            <span>运行与访问控制</span>
          </Space>
        }
      >
        <Spin spinning={fetching} description="正在加载访问控制配置...">
          <ConfigLoadErrorAlert
            visible={loadError}
            text="加载访问控制配置失败"
            loading={fetching}
            onRetry={() => void reload()}
          />
          <Flex vertical gap={16}>
            {/* 网站运行状态 */}
            <Flex align="center" justify="space-between">
              <Flex vertical gap={4}>
                <Typography.Text strong>网站运行状态</Typography.Text>
                <Typography.Text type="secondary">
                  开启后网站正常对外开放；关闭后前台将显示维护提示页面
                </Typography.Text>
              </Flex>
              <Switch
                disabled={!editable}
                checked={currentValues.state}
                checkedChildren="开启"
                unCheckedChildren="关闭"
                onChange={(state) => {
                  setIsTouched(true);
                  setDraft((prev) => ({ ...prev, state }));
                }}
              />
            </Flex>

            {/* 系统维护提示 */}
            <div className={styles.field}>
              <Flex justify="space-between" align="baseline">
                <Typography.Text strong>系统维护提示</Typography.Text>
                <Typography.Text type="secondary">
                  {currentValues.hint.length}/{MAX_HINT_LEN}
                </Typography.Text>
              </Flex>
              <Input.TextArea
                disabled={!editable}
                maxLength={MAX_HINT_LEN}
                rows={2}
                placeholder="网站维护中，请稍后再试..."
                value={currentValues.hint}
                onChange={(e) => {
                  setIsTouched(true);
                  setDraft((prev) => ({ ...prev, hint: e.target.value }));
                }}
              />
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                网站处于关闭维护状态时，向前台访问用户呈现的友好提示语
              </Typography.Text>
            </div>

            {/* 前台登录访问控制 */}
            <Flex align="center" justify="space-between">
              <Flex vertical gap={4}>
                <Typography.Text strong>前台需登录访问</Typography.Text>
                <Typography.Text type="secondary">
                  开启后，未登录访客访问前台页面与业务接口需先登录账号
                </Typography.Text>
              </Flex>
              <Switch
                disabled={!editable}
                checked={currentValues.privateAccess}
                checkedChildren="开启"
                unCheckedChildren="关闭"
                onChange={(privateAccess) => {
                  setIsTouched(true);
                  setDraft((prev) => ({ ...prev, privateAccess }));
                }}
              />
            </Flex>

            <Flex align="center" justify="space-between" gap={12} wrap>
              <Flex vertical gap={4}>
                <Typography.Text id="subscription-mode-label" strong>第三方订阅</Typography.Text>
                <Typography.Text type="secondary">
                  {SUBSCRIPTION_MODE_DESC[currentValues.subscriptionMode]}
                </Typography.Text>
              </Flex>
              <Segmented<SubscriptionMode>
                aria-labelledby="subscription-mode-label"
                disabled={!editable}
                value={currentValues.subscriptionMode}
                options={SUBSCRIPTION_MODE_OPTIONS}
                onChange={(subscriptionMode) => {
                  setIsTouched(true);
                  setDraft((prev) => ({
                    ...prev,
                    subscriptionMode,
                    subscriptionsDisabled: subscriptionMode === "disabled",
                    subscriptionsRequireAccount: subscriptionMode === "account",
                  }));
                }}
              />
            </Flex>

            {isAdmin && (
              <Flex vertical gap={8}>
                <Flex align="center" justify="space-between" gap={12} wrap>
                  <Typography.Text id="registration-mode-label" strong>注册方式</Typography.Text>
                  {regLoadError ? (
                    <Space size={8}>
                      <Typography.Text type="danger">加载失败</Typography.Text>
                      <Button size="small" loading={regFetching} onClick={() => void loadRegMode()}>
                        重试
                      </Button>
                    </Space>
                  ) : (
                    <Segmented<RegistrationMode>
                      aria-labelledby="registration-mode-label"
                      value={regMode ?? "closed"}
                      options={REGISTRATION_MODE_OPTIONS}
                      disabled={!regEditable}
                      onChange={setRegMode}
                    />
                  )}
                </Flex>
                {emailReady === false && (regMode === "invite" || regMode === "public") && (
                  <Alert
                    type="warning"
                    showIcon
                    title="尚未配置邮件服务，用户无法完成邮箱验证注册"
                    action={
                      <Button size="small" type="link" href="/manage/system/smtp">
                        去配置
                      </Button>
                    }
                  />
                )}
              </Flex>
            )}
          </Flex>
        </Spin>
      </Card>
    );
  },
);

export default AccessConfigCard;
