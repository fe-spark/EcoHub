"use client";

import React, { forwardRef, useCallback, useEffect, useImperativeHandle, useState } from "react";
import {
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
  ReloadOutlined,
  SafetyCertificateOutlined,
} from "@ant-design/icons";
import { ApiGet, ApiPut } from "@/lib/client-api";
import type { ConfigCardHandle } from "./types";
import { useManagePermission } from "@/lib/manage-permission";
import { ConfigLoadErrorAlert, useSiteConfigCard } from "./use-config-card";
import styles from "./access-config-card.module.less";

type RegistrationMode = "closed" | "invite" | "public";
const REGISTRATION_MODE_OPTIONS: { value: RegistrationMode; label: string }[] = [
  { value: "closed", label: "关闭" },
  { value: "invite", label: "邀请码" },
  { value: "public", label: "公开" },
];

function generateRandomKey(length: number = 16): string {
  const chars = "abcdefghijklmnopqrstuvwxyz0123456789";
  let res = "";
  if (typeof crypto !== "undefined" && crypto.getRandomValues) {
    const bytes = new Uint8Array(length);
    crypto.getRandomValues(bytes);
    for (let i = 0; i < length; i++) {
      res += chars[bytes[i] % chars.length];
    }
  } else {
    for (let i = 0; i < length; i++) {
      res += chars[Math.floor(Math.random() * chars.length)];
    }
  }
  return res;
}

export interface AccessConfigPayload {
  state: boolean;
  hint: string;
  privateAccess: boolean;
  subscriptionsDisabled: boolean;
  provideKey: string;
}

const DEFAULT_ACCESS_CONFIG: AccessConfigPayload = {
  state: true,
  hint: "网站升级中, 暂时无法访问 !!!",
  privateAccess: false,
  subscriptionsDisabled: false,
  provideKey: "",
};

const MAX_HINT_LEN = 256;
const MIN_PROVIDE_KEY_LEN = 8;
const MAX_PROVIDE_KEY_LEN = 64;

function normalizeAccessConfig(
  raw?: Partial<AccessConfigPayload> | null,
): AccessConfigPayload {
  return {
    state: raw?.state === undefined ? true : Boolean(raw.state),
    hint: String(raw?.hint ?? "").trim() || DEFAULT_ACCESS_CONFIG.hint,
    privateAccess: Boolean(raw?.privateAccess),
    subscriptionsDisabled: Boolean(raw?.subscriptionsDisabled),
    provideKey: String(raw?.provideKey ?? "").trim(),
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

    const loadRegMode = useCallback(async () => {
      if (!isAdmin) return;
      setRegFetching(true);
      setRegLoadError(false);
      try {
        const resp = await ApiGet<{ registrationMode: RegistrationMode }>("/manage/viewer/settings");
        if (resp.code === 0 && resp.data?.registrationMode) {
          setInitialRegMode(resp.data.registrationMode);
          setRegMode(resp.data.registrationMode);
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
        validate: () => {
          if (!hasDirty) return true;
          const trimmedKey = draft.provideKey.trim();
          if (draft.privateAccess && !draft.subscriptionsDisabled && !trimmedKey) {
            message.error("开启私有化访问时，订阅密钥不能为空");
            return false;
          }
          if (draft.privateAccess && !draft.subscriptionsDisabled && trimmedKey.length < MIN_PROVIDE_KEY_LEN) {
            message.error(`开启私有化访问时，订阅密钥长度不能少于 ${MIN_PROVIDE_KEY_LEN} 位`);
            return false;
          }
          if (trimmedKey.startsWith("s_")) {
            message.error("订阅密钥不能以 s_ 开头");
            return false;
          }
          return true;
        },
        save: handleSave,
        discard: handleDiscard,
      }),
      [combinedDirty, hasDirty, draft.privateAccess, draft.subscriptionsDisabled, draft.provideKey, handleSave, handleDiscard, message],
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

            {/* 私有化访问控制 */}
            <Flex align="center" justify="space-between">
              <Flex vertical gap={4}>
                <Typography.Text strong>前台需登录访问</Typography.Text>
                <Typography.Text type="secondary">
                  开启后，未登录访客访问前台页面将跳转至登录页
                </Typography.Text>
              </Flex>
              <Switch
                disabled={!editable}
                checked={currentValues.privateAccess}
                checkedChildren="开启"
                unCheckedChildren="关闭"
                onChange={(privateAccess) => {
                  setIsTouched(true);
                  setDraft((prev) => {
                    let provideKey = prev.provideKey;
                    if (privateAccess && !prev.subscriptionsDisabled && !provideKey.trim()) {
                      provideKey = generateRandomKey(16);
                    }
                    return { ...prev, privateAccess, provideKey };
                  });
                }}
              />
            </Flex>

            <Flex align="center" justify="space-between">
              <Flex vertical gap={4}>
                <Typography.Text strong>第三方订阅</Typography.Text>
                <Typography.Text type="secondary">
                  {currentValues.subscriptionsDisabled
                    ? "已关闭 TVBox、MacCMS、直播与客户端订阅接口"
                    : currentValues.privateAccess
                      ? "同时支持站点共享密钥与账号专属链接"
                      : "公开免密钥订阅"}
                </Typography.Text>
              </Flex>
              <Switch
                disabled={!editable}
                checked={!currentValues.subscriptionsDisabled}
                checkedChildren="开启"
                unCheckedChildren="关闭"
                onChange={(enabled) => {
                  setIsTouched(true);
                  setDraft((prev) => ({
                    ...prev,
                    subscriptionsDisabled: !enabled,
                    provideKey: enabled && prev.privateAccess && !prev.provideKey.trim()
                      ? generateRandomKey(16) : prev.provideKey,
                  }));
                }}
              />
            </Flex>

            {isAdmin && (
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
            )}

            {currentValues.privateAccess && !currentValues.subscriptionsDisabled && (
              <div className={styles.field}>
                <Flex justify="space-between" align="baseline">
                  <Typography.Text strong>
                    订阅密钥{" "}
                    <span style={{ color: "var(--ant-color-error)" }}>*</span>
                  </Typography.Text>
                  <Typography.Text type="secondary">
                    {currentValues.provideKey.length}/{MAX_PROVIDE_KEY_LEN}
                  </Typography.Text>
                </Flex>
                <Space.Compact style={{ width: "100%" }}>
                  <Input
                    disabled={!editable}
                    maxLength={MAX_PROVIDE_KEY_LEN}
                    placeholder="必填，至少 8 位，例如 mysecret888"
                    status={
                      !currentValues.provideKey.trim() ||
                      currentValues.provideKey.trim().length < MIN_PROVIDE_KEY_LEN
                        ? "error"
                        : undefined
                    }
                    value={currentValues.provideKey}
                    onChange={(e) => {
                      setIsTouched(true);
                      setDraft((prev) => ({
                        ...prev,
                        provideKey: e.target.value,
                      }));
                    }}
                  />
                  <Button
                    icon={<ReloadOutlined />}
                    disabled={!editable}
                    onClick={() => {
                      setIsTouched(true);
                      setDraft((prev) => ({
                        ...prev,
                        provideKey: generateRandomKey(16),
                      }));
                    }}
                  >
                    随机生成
                  </Button>
                </Space.Compact>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  开启私有化后必填，至少 8 位。客户端及 TVBox 订阅地址需在末尾追加 ?key=您的密钥。
                </Typography.Text>
              </div>
            )}
          </Flex>
        </Spin>
      </Card>
    );
  },
);

export default AccessConfigCard;
