"use client";

import { useState, useEffect, useRef, useLayoutEffect } from "react";
import { Avatar, Dropdown, Space, type MenuProps } from "antd";
import { UserOutlined } from "@ant-design/icons";
import styles from "./HeaderAccountDropdown.module.less";

export function HeaderAccountDropdown({
  name,
  avatar,
  menu,
  popupZIndex,
}: {
  name: string;
  avatar?: string;
  menu: MenuProps;
  popupZIndex?: number;
}) {
  const [open, setOpen] = useState(false);
  const layer = useRef<HTMLDivElement | null>(null);
  // A browser top-layer host keeps the menu above composited video surfaces.
  useEffect(() => {
    if (!popupZIndex || typeof HTMLElement.prototype.showPopover !== "function") return;
    const host = document.createElement("div");
    host.popover = "manual";
    Object.assign(host.style, {
      position: "fixed",
      inset: "0",
      width: "auto",
      height: "auto",
      margin: "0",
      padding: "0",
      border: "none",
      overflow: "visible",
      background: "transparent",
      pointerEvents: "none",
    });
    document.body.appendChild(host);
    layer.current = host;
    return () => {
      layer.current = null;
      host.remove();
    };
  }, [popupZIndex]);
  useLayoutEffect(() => {
    const host = layer.current;
    if (!host) return;
    if (open) host.showPopover();
    else if (host.matches(":popover-open")) host.hidePopover();
  }, [open]);
  return (
    <Dropdown
      getPopupContainer={popupZIndex ? () => layer.current ?? document.body : undefined}
      open={open}
      onOpenChange={setOpen}
      menu={{
        ...menu,
        onClick: (event) => {
          setOpen(false);
          menu.onClick?.(event);
        },
      }}
      placement="bottomRight"
      trigger={["click"]}
      arrow
      autoFocus
      destroyOnHidden
      styles={{ root: { zIndex: popupZIndex, pointerEvents: "auto" } }}
    >
      <button
        type="button"
        className={styles.trigger}
        aria-label="账号菜单"
        aria-haspopup="menu"
        aria-expanded={open}
      >
        <Space size="small">
          <Avatar
            src={avatar?.trim() && avatar !== "empty" ? avatar.trim() : undefined}
            icon={<UserOutlined />}
            style={{ backgroundColor: "#1890ff" }}
            aria-hidden="true"
          />
          <span className={styles.name}>{name}</span>
        </Space>
      </button>
    </Dropdown>
  );
}
