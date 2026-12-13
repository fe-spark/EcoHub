"use client";

import { DesktopOutlined, MobileOutlined, TabletOutlined, VideoCameraOutlined, GlobalOutlined } from "@ant-design/icons";
import { useEffect, useState } from "react";
import { Alert, Button, Flex, Modal, Popconfirm, Space, Spin, Tag } from "antd";
import { ApiGet } from "@/lib/client-api";
import { accountRequest, needsRecovery, type ViewerAccount } from "@/lib/viewer-account";

const deviceIcons = {
  phone: MobileOutlined, tablet: TabletOutlined, tv: VideoCameraOutlined, desktop: DesktopOutlined,
};

function DeviceLabel({ device }: { device: Device }) {
  const Icon = device.deviceType ? deviceIcons[device.deviceType] : GlobalOutlined;
  const [title, ...details] = device.label.split(" · ");
  return (
    <Space>
      <Icon aria-hidden style={{ fontSize: 20 }} />
      <Space orientation="vertical" size={0}>
        <strong>{title} · {device.id.slice(-4)}</strong>
        {details.length > 0 && <span>{details.join(" · ")}</span>}
      </Space>
    </Space>
  );
}

type Device = { deviceType?: keyof typeof deviceIcons; id: string; label: string; signedInAt: string; current: boolean };

export function ViewerDevices({
  account,
  managed,
  onClose,
}: {
  account: Pick<ViewerAccount, "id" | "deviceLimit">;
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

  return (
    <Modal
      open
      title="登录设备"
      width={470}
      zIndex={1250}
      onCancel={onClose}
      footer={<Button onClick={onClose}>完成</Button>}
    >
      <Space orientation="vertical" style={{ display: "flex" }}>
        {error && (
          <Alert
            type="error"
            title={error}
            action={
              <Button size="small" onClick={() => setReload((value) => value + 1)}>
                重试
              </Button>
            }
          />
        )}
        {devices && account.deviceLimit && (
          <p>
            已登录 {devices.length} / {account.deviceLimit} 台
          </p>
        )}
        {!managed && devices && devices.length > 1 && (
          <Popconfirm title="退出其他所有设备？" onConfirm={() => remove("others")}>
            <Button disabled={!!removing}>退出其他所有设备</Button>
          </Popconfirm>
        )}
        {devices?.length === 0 && <p>暂无登录设备</p>}
        {devices ? (
          <ul style={{ listStyle: "none", padding: 0, margin: 0, maxHeight: "50vh", overflow: "auto" }}>
            {devices.map((device) => (
              <li
                key={device.id}
                style={{ padding: "10px 0", borderTop: "1px solid var(--ant-color-border-secondary)" }}
              >
                <Flex justify="space-between" align="center" gap={8}>
                  <Space orientation="vertical" size={2}>
                    <DeviceLabel device={device} />
                    <span>登录于 {new Date(device.signedInAt).toLocaleString()}</span>
                  </Space>
                  {device.current ? (
                    <Tag>当前设备</Tag>
                  ) : (
                    !managed && (
                      <Popconfirm
                        title="让这台设备退出登录？"
                        okText="退出设备"
                        cancelText="取消"
                        onConfirm={() => remove(device.id)}
                      >
                        <Button size="small" danger disabled={removing !== ""}>
                          退出设备
                        </Button>
                      </Popconfirm>
                    )
                  )}
                </Flex>
              </li>
            ))}
          </ul>
        ) : (
          !error && <Spin description="正在读取设备…" />
        )}
      </Space>
    </Modal>
  );
}
