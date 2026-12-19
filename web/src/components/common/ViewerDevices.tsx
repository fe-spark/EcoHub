"use client";

import {
  CloseOutlined,
  DesktopOutlined,
  GlobalOutlined,
  MobileOutlined,
  TabletOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import { useEffect, useState } from "react";
import { Alert, Button, Modal, Popconfirm, Spin, Tag } from "antd";
import { ApiGet } from "@/lib/client-api";
import { accountRequest, needsRecovery, type ViewerAccount } from "@/lib/viewer-account";
import styles from "./ViewerDevices.module.less";

const deviceIcons = {
  phone: MobileOutlined,
  tablet: TabletOutlined,
  tv: VideoCameraOutlined,
  desktop: DesktopOutlined,
};

const modalClassNames = {
  mask: styles.modalMask,
  wrapper: styles.modalWrapper,
  container: styles.modalContainer,
  body: styles.modalBody,
};

type Device = {
  deviceType?: keyof typeof deviceIcons;
  id: string;
  label: string;
  signedInAt: string;
  current: boolean;
};

export function ViewerDevices({
  account,
  managed,
  onClose,
}: {
  account: Pick<ViewerAccount, "id">;
  managed?: boolean;
  onClose: () => void;
}) {
  const [devices, setDevices] = useState<Device[] | null>(null);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const [removing, setRemoving] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    const request = managed
      ? ApiGet<Device[]>("/manage/viewer/devices/" + account.id, undefined, undefined, {
          signal: controller.signal,
        }).then((response) => {
          if (response.code) throw Error(response.msg);
          return response.data;
        })
      : accountRequest<Device[]>(account, "/devices", { signal: controller.signal });
    request
      .then((rows) => setDevices(rows.sort((a, b) => Number(b.current) - Number(a.current))))
      .catch((error) => {
        if (!needsRecovery(error) && !controller.signal.aborted) setError("无法读取登录设备，请重试");
      });
    return () => controller.abort();
  }, [account, managed, reload]);

  async function remove(id: string) {
    setRemoving(id);
    setError("");
    try {
      await accountRequest(account, `/devices/${id}`, { method: "DELETE" });
      setDevices(
        (value) => value?.filter((device) => (id === "others" ? device.current : device.id !== id)) ?? null,
      );
    } catch (error) {
      if (!needsRecovery(error)) setError("无法退出该设备，请重试");
    } finally {
      setRemoving("");
    }
  }

  const canKickOthers = !managed && devices && devices.length > 1;

  return (
    <Modal
      open
      centered
      closable={false}
      footer={null}
      width="min(460px, calc(100vw - 32px))"
      zIndex={1250}
      className={styles.modal}
      classNames={modalClassNames}
      onCancel={onClose}
    >
      <div className={styles.shell}>
        <div className={styles.head}>
          <div className={styles.headLeft}>
            <div className={styles.iconBadge}>
              <DesktopOutlined />
            </div>
            <h3 className={styles.title}>登录设备</h3>
          </div>
          <div className={styles.headRight}>
            {devices ? <span className={styles.countPill}>{devices.length} 台</span> : null}
            <Button
              type="text"
              size="small"
              icon={<CloseOutlined />}
              className={styles.closeBtn}
              aria-label="关闭"
              onClick={onClose}
            />
          </div>
        </div>

        {error && (
          <Alert
            type="error"
            showIcon
            title={error}
            style={{ marginBottom: 12 }}
            action={
              <Button size="small" onClick={() => setReload((value) => value + 1)}>
                重试
              </Button>
            }
          />
        )}

        {devices ? (
          devices.length === 0 ? (
            <p className={styles.empty}>暂无登录设备</p>
          ) : (
            <ul className={styles.list}>
              {devices.map((device) => {
                const Icon = device.deviceType ? deviceIcons[device.deviceType] : GlobalOutlined;
                const [title, ...details] = device.label.split(" · ");
                const meta = [...details, new Date(device.signedInAt).toLocaleString()].join(" · ");
                return (
                  <li
                    key={device.id}
                    className={`${styles.item} ${device.current ? styles.itemCurrent : ""}`}
                  >
                    <div
                      className={`${styles.deviceIcon} ${device.current ? styles.deviceIconCurrent : ""}`}
                    >
                      <Icon aria-hidden />
                    </div>
                    <div className={styles.deviceInfo}>
                      <div className={styles.deviceTitleRow}>
                        <span className={styles.deviceName}>
                          {title} · {device.id.slice(-4)}
                        </span>
                        {device.current && <Tag className={styles.currentTag}>当前设备</Tag>}
                      </div>
                      <span className={styles.deviceMeta}>{meta}</span>
                    </div>
                    {!device.current && !managed && (
                      <Popconfirm
                        title="退出该设备？"
                        okText="退出"
                        cancelText="取消"
                        okButtonProps={{ danger: true }}
                        onConfirm={() => remove(device.id)}
                      >
                        <Button
                          size="small"
                          type="text"
                          danger
                          loading={removing === device.id}
                          disabled={removing !== "" && removing !== device.id}
                        >
                          退出
                        </Button>
                      </Popconfirm>
                    )}
                  </li>
                );
              })}
            </ul>
          )
        ) : (
          !error && (
            <div className={styles.loadingWrap}>
              <Spin />
            </div>
          )
        )}

        <div className={`${styles.footer} ${canKickOthers ? "" : styles.footerEnd}`}>
          {canKickOthers && (
            <Popconfirm
              title="退出其他所有设备？"
              okText="退出"
              cancelText="取消"
              okButtonProps={{ danger: true }}
              onConfirm={() => remove("others")}
            >
              <Button type="text" danger disabled={!!removing}>
                退出其他设备
              </Button>
            </Popconfirm>
          )}
          <Button onClick={onClose}>完成</Button>
        </div>
      </div>
    </Modal>
  );
}
