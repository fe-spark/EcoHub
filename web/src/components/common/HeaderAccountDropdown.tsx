"use client";

import { useState, useEffect, useRef, useLayoutEffect } from "react";
import { Avatar, Dropdown, Space, type MenuProps } from "antd";
import { UserOutlined } from "@ant-design/icons";
import styles from "./HeaderAccountDropdown.module.less";

export function HeaderAccountDropdown({
  name,
  subtitle,
  avatar,
  menu,
  popupZIndex,
}: {
  name: string;
  subtitle?: string;
  avatar?: string;
  menu: { items: MenuProps["items"]; onClick?: (info: { key: string }) => void };
  popupZIndex?: number;
}) {
  const [open, setOpen] = useState(false);
  const layer = useRef<HTMLDivElement | null>(null);
  const avatarSrc = avatar?.trim() && avatar !== "empty" ? avatar.trim() : undefined;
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
    if (open) {
      if (!host.matches(":popover-open")) host.showPopover();
    } else if (host.matches(":popover-open")) {
      host.hidePopover();
    }
  }, [open]);

  const panel = (
    <div className={styles.panel} role="menu">
      <div className={styles.panelHeader}>
        <Avatar size={36} className={styles.avatar} src={avatarSrc} icon={<UserOutlined />} aria-hidden="true" />
        <div className={styles.panelIdentity}>
          <span className={styles.panelName}>{name}</span>
          {subtitle && <span className={styles.panelMeta}>{subtitle}</span>}
        </div>
      </div>
      <div className={styles.panelList}>
        {(menu.items ?? []).map((item, index) => {
          if (!item) return null;
          if ("type" in item && item.type === "divider") {
            return <div key={`divider-${index}`} className={styles.panelDivider} role="separator" />;
          }
          if (!("label" in item) || !item.key) return null;
          const danger = "danger" in item && Boolean(item.danger);
          const disabled = "disabled" in item && Boolean(item.disabled);
          const icon = "icon" in item ? item.icon : null;
          const key = String(item.key);
          return (
            <button
              key={key}
              type="button"
              role="menuitem"
              disabled={disabled}
              className={`${styles.panelItem} ${danger ? styles.panelItemDanger : ""}`}
              onClick={() => {
                setOpen(false);
                menu.onClick?.({ key });
              }}
            >
              {icon && <span className={styles.panelItemIcon}>{icon}</span>}
              <span>{item.label}</span>
            </button>
          );
        })}
      </div>
    </div>
  );

  return (
    <Dropdown
      getPopupContainer={popupZIndex ? () => layer.current ?? document.body : undefined}
      open={open}
      onOpenChange={setOpen}
      popupRender={() => panel}
      placement="bottomRight"
      align={{ offset: [0, 12] }}
      trigger={["click"]}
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
        <Space size={8}>
          <Avatar
            size={30}
            className={styles.avatar}
            src={avatarSrc}
            icon={<UserOutlined />}
            aria-hidden="true"
          />
          <span className={styles.name}>{name}</span>
        </Space>
      </button>
    </Dropdown>
  );
}
