"use client";

import React, { useMemo, useState } from "react";
import {
  Alert,
  Button,
  Card,
  Checkbox,
  Flex,
  Input,
  Modal,
  Space,
  Tag,
  Typography,
  Upload,
} from "antd";
import {
  DownloadOutlined,
  UploadOutlined,
  CloudSyncOutlined,
} from "@ant-design/icons";
import type { UploadProps } from "antd";
import { ApiGet, ApiPost } from "@/lib/client-api";
import { useAppMessage } from "@/lib/useAppMessage";
import { useManagePermission } from "@/lib/manage-permission";
import ResetSiteDataCard from "@/app/manage/components/reset-site-data-card";
import ManagePageHeader from "@/app/manage/components/page-header";
import styles from "./index.module.less";

interface ConfigBackupModules {
  site: boolean;
  filmSources: boolean;
  banners: boolean;
  notify: boolean;
  mappingRules: boolean;
  proxy: boolean;
  tmdb: boolean;
  analytics: boolean;
  tvbox: boolean;
  live: boolean;
}

interface ConfigBackup {
  version: number;
  exportedAt?: string;
  appVersion?: string;
  site?: unknown;
  filmSources?: unknown[];
  bannerSlots?: unknown[];
  bannerQuickConfigs?: unknown[];
  /** 旧版备份的轮播，导入时按站点归属转换。 */
  banners?: unknown[];
  notify?: unknown;
  mappingRules?: unknown[];
  proxy?: unknown;
  analytics?: unknown;
  tmdb?: unknown;
  tvboxConfigs?: unknown[];
  iptvApi?: unknown;
}

const MODULE_OPTIONS: { key: keyof ConfigBackupModules; label: string }[] = [
  { key: "site", label: "网站配置" },
  { key: "filmSources", label: "采集站" },
  { key: "banners", label: "首页轮播" },
  { key: "notify", label: "通知配置" },
  { key: "mappingRules", label: "映射规则" },
  { key: "proxy", label: "网络代理" },
  { key: "tmdb", label: "TMDB刮削" },
  { key: "analytics", label: "监控统计" },
  { key: "tvbox", label: "TVBox配置" },
  { key: "live", label: "电视直播" },
];

const ALL_MODULES: ConfigBackupModules = {
  site: true,
  filmSources: true,
  banners: true,
  notify: true,
  mappingRules: true,
  proxy: true,
  tmdb: true,
  analytics: true,
  tvbox: true,
  live: true,
};

function availableModulesFromBackup(backup: ConfigBackup | null): ConfigBackupModules {
  if (!backup) {
    return { ...ALL_MODULES };
  }
  return {
    site: Boolean(backup.site),
    filmSources: Array.isArray(backup.filmSources),
    banners:
      Array.isArray(backup.bannerSlots) ||
      Array.isArray(backup.bannerQuickConfigs) ||
      Array.isArray(backup.banners),
    notify: Boolean(backup.notify),
    mappingRules: Array.isArray(backup.mappingRules),
    proxy: Boolean(backup.proxy),
    tmdb: Boolean(backup.tmdb),
    analytics: Boolean(backup.analytics),
    tvbox: Array.isArray(backup.tvboxConfigs),
    live: Boolean(backup.iptvApi),
  };
}

function downloadJson(filename: string, data: unknown) {
  const blob = new Blob([JSON.stringify(data, null, 2)], {
    type: "application/json;charset=utf-8",
  });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}

function summarizeBackup(backup: ConfigBackup | null): string {
  if (!backup) {
    return "";
  }
  const parts: string[] = [];
  if (backup.exportedAt) {
    parts.push(`导出时间 ${backup.exportedAt}`);
  }
  if (backup.appVersion) {
    parts.push(`版本 ${backup.appVersion}`);
  }
  parts.push(`格式 v${backup.version ?? "?"}`);
  if (backup.site) {
    parts.push("网站配置");
  }
  if (Array.isArray(backup.filmSources)) {
    parts.push(`采集站 ${backup.filmSources.length}`);
  }
  const bannerRows = Array.isArray(backup.bannerSlots) ? backup.bannerSlots : backup.banners;
  if (Array.isArray(bannerRows)) {
    parts.push(`轮播 ${bannerRows.length}`);
  }
  if (Array.isArray(backup.bannerQuickConfigs) && backup.bannerQuickConfigs.length > 0) {
    parts.push(`轮播排片规则 ${backup.bannerQuickConfigs.length}`);
  }
  if (Array.isArray(backup.mappingRules)) {
    parts.push(`映射规则 ${backup.mappingRules.length}`);
  }
  if (backup.proxy) {
    parts.push("网络代理");
  }
  if (backup.tmdb) {
    parts.push("TMDB刮削");
  }
  if (backup.notify) {
    parts.push("通知配置");
  }
  if (backup.analytics) {
    parts.push("监控统计");
  }
  if (Array.isArray(backup.tvboxConfigs) && backup.tvboxConfigs.length > 0) {
    parts.push(`TVBox配置 ${backup.tvboxConfigs.length}`);
  }
  if (backup.iptvApi) {
    parts.push("电视直播");
  }
  return parts.join(" · ");
}

interface DataSecurityPageViewProps {
  /** 嵌入系统设置 Tabs 时隐藏独立页头 */
  embedded?: boolean;
}

/** 数据安全：配置备份导入/导出 + 影视数据重置 */
export default function DataSecurityPageView({ embedded = false }: DataSecurityPageViewProps) {
  const { message } = useAppMessage();
  const { canWrite, isAdmin } = useManagePermission();
  const [exportOpen, setExportOpen] = useState(false);
  const [exporting, setExporting] = useState(false);
  const [exportPassword, setExportPassword] = useState("");

  const [importOpen, setImportOpen] = useState(false);
  const [importing, setImporting] = useState(false);
  const [password, setPassword] = useState("");
  const [modules, setModules] = useState<ConfigBackupModules>({ ...ALL_MODULES });
  const [backup, setBackup] = useState<ConfigBackup | null>(null);
  const [fileName, setFileName] = useState("");

  const availableModules = useMemo(() => availableModulesFromBackup(backup), [backup]);
  const backupSummary = useMemo(() => summarizeBackup(backup), [backup]);

  const openExport = () => {
    setExportOpen(true);
    setExportPassword("");
  };

  const closeExport = () => {
    if (exporting) return;
    setExportOpen(false);
    setExportPassword("");
  };

  const confirmExport = async () => {
    if (!exportPassword.trim()) {
      message.error("请输入管理密码");
      return;
    }
    setExporting(true);
    try {
      const resp = await ApiPost<ConfigBackup>("/manage/config/backup/export", {
        password: exportPassword,
      });
      if (resp.code !== 0 || !resp.data) {
        message.error(resp.msg || "导出失败");
        return;
      }
      const stamp = new Date().toISOString().slice(0, 19).replace(/[:T]/g, "-");
      downloadJson(`ecohub-config-backup-${stamp}.json`, resp.data);
      message.success("配置备份已下载");
      setExportOpen(false);
      setExportPassword("");
    } finally {
      setExporting(false);
    }
  };
  const beforeUpload: UploadProps["beforeUpload"] = (file) => {
    const reader = new FileReader();
    reader.onload = () => {
      try {
        const text = String(reader.result || "");
        const parsed = JSON.parse(text) as ConfigBackup;
        if (!parsed || typeof parsed !== "object") {
          message.error("备份文件格式无效");
          return;
        }
        setBackup(parsed);
        setModules(availableModulesFromBackup(parsed));
        setFileName(file.name);
        setPassword("");
        setImportOpen(true);
      } catch {
        message.error("无法解析 JSON 备份文件");
      }
    };
    reader.onerror = () => message.error("读取文件失败");
    reader.readAsText(file);
    return false;
  };

  const closeImport = () => {
    if (importing) {
      return;
    }
    setImportOpen(false);
    setPassword("");
  };

  const confirmImport = async () => {
    if (!backup) {
      message.warning("请先选择备份文件");
      return;
    }
    if (!password.trim()) {
      message.error("请输入管理密码");
      return;
    }
    if (!Object.values(modules).some(Boolean)) {
      message.warning("请至少选择一个导入模块");
      return;
    }
    setImporting(true);
    try {
      const resp = await ApiPost("/manage/config/backup/import", {
        password,
        modules,
        backup,
      });
      if (resp.code === 0) {
        message.success(resp.msg || "配置导入成功");
        setImportOpen(false);
        setPassword("");
        window.dispatchEvent(new CustomEvent("ecohub:access-config-changed"));
        return;
      }
      message.error(resp.msg || "导入失败");
    } finally {
      setImporting(false);
    }
  };

  return (
    <div className={styles.page}>
      {embedded ? null : (
        <ManagePageHeader
          title="数据安全"
          description="备份配置、清理访问统计，或重置片库。"
        />
      )}

      <Card
        className={styles.card}
        title={
          <Space size={8} align="center">
            <CloudSyncOutlined style={{ color: "var(--ant-color-primary)" }} />
            <span>数据备份与恢复</span>
          </Space>
        }
        extra={
          !isAdmin ? (
            <Tag color="default">仅超级管理员可操作</Tag>
          ) : null
        }
      >
        <Flex vertical gap={16}>
          <div className={styles.sectionHead}>
            <div className={styles.sectionText}>
              <Typography.Text strong>导出配置</Typography.Text>
              <Typography.Text type="secondary">
                下载站点配置 JSON。迁移账号、头像、观看历史、收藏或邀请码时，请另行备份 MySQL 数据库。
              </Typography.Text>
            </div>
            <Button
              type="primary"
              icon={<DownloadOutlined />}
              disabled={!canWrite || !isAdmin}
              onClick={openExport}
            >
              导出配置
            </Button>
          </div>

          <div className={styles.sectionHead}>
            <div className={styles.sectionText}>
              <Typography.Text strong>导入配置</Typography.Text>
              <Typography.Text type="secondary">
                选择备份文件，校验通过后确认密码并按模块覆盖。导入采集站时会先停止进行中的采集。
              </Typography.Text>
            </div>
            <Upload
              accept=".json,application/json"
              showUploadList={false}
              beforeUpload={beforeUpload}
              disabled={!canWrite || !isAdmin || importing}
            >
              <Button icon={<UploadOutlined />} disabled={!canWrite || !isAdmin || importing}>
                选择备份文件
              </Button>
            </Upload>
          </div>
          {backup ? (
            <div className={styles.importPreview}>
              已选择：{fileName || "备份文件"}
              {backupSummary ? ` · ${backupSummary}` : ""}
            </div>
          ) : null}
        </Flex>
      </Card>

      <ResetSiteDataCard />

      <Modal
        title="导入配置备份"
        open={importOpen}
        onCancel={closeImport}
        onOk={() => void confirmImport()}
        okText="确认导入"
        confirmLoading={importing}
        okButtonProps={{ danger: true, disabled: !Object.values(modules).some(Boolean) }}
        destroyOnHidden
        width={520}
      >
        <Flex vertical gap={14}>
          <Alert
            type="warning"
            showIcon
            title="导入将覆盖所选模块的现有配置，且不可自动回滚"
          />
          <div>
            <Typography.Text type="secondary">导入模块</Typography.Text>
            <div className={styles.moduleGrid}>
              {MODULE_OPTIONS.map((item) => (
                <Checkbox
                  key={item.key}
                  checked={modules[item.key]}
                  disabled={!availableModules[item.key]}
                  onChange={(e) =>
                    setModules((prev) => ({ ...prev, [item.key]: e.target.checked }))
                  }
                >
                  {item.label}
                </Checkbox>
              ))}
            </div>
          </div>
          {backupSummary ? (
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {backupSummary}
            </Typography.Text>
          ) : null}
          <Input.Password
            placeholder="请输入管理密码"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            onPressEnter={() => {
              if (!importing) void confirmImport();
            }}
            autoComplete="current-password"
          />
        </Flex>
      </Modal>

      <Modal
        title="导出配置备份"
        open={exportOpen}
        onCancel={closeExport}
        onOk={() => void confirmExport()}
        okText="确认导出"
        confirmLoading={exporting}
        destroyOnHidden
        width={460}
      >
        <Flex vertical gap={14}>
          <Alert
            type="info"
            showIcon
            title="备份包含站点订阅密钥、弹幕与第三方集成凭据，导出需验证管理密码并请妥善保管"
          />
          <Input.Password
            placeholder="请输入管理密码"
            value={exportPassword}
            onChange={(e) => setExportPassword(e.target.value)}
            onPressEnter={() => {
              if (!exporting) void confirmExport();
            }}
            autoComplete="current-password"
          />
        </Flex>
      </Modal>
    </div>
  );
}
