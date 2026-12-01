"use client";

import React, { useMemo } from "react";
import { Checkbox, Space, Tag } from "antd";
import styles from "./index.module.less";

export interface SourceOption {
  id: string;
  name: string;
  state: boolean;
  format: string;
  sort: number;
  isPrimary: boolean;
}

export function normalizeIdList(raw?: unknown): string[] {
  if (!Array.isArray(raw)) return [];
  const seen = new Set<string>();
  for (const item of raw) {
    const id = String(item ?? "").trim();
    if (id) seen.add(id);
  }
  return Array.from(seen).sort();
}

interface SourceCheckboxGridProps {
  value?: string[];
  onChange?: (next: string[]) => void;
  options: SourceOption[];
  lockedPrimary?: SourceOption | null;
  disabled?: boolean;
  showFormat?: boolean;
  showPrimaryTag?: boolean;
}

export default function SourceCheckboxGrid({
  value,
  onChange,
  options,
  lockedPrimary,
  disabled,
  showFormat = false,
  showPrimaryTag = false,
}: SourceCheckboxGridProps) {
  const selectedSet = useMemo(() => new Set(normalizeIdList(value)), [value]);

  const toggle = (id: string, checked: boolean) => {
    const next = new Set(selectedSet);
    if (checked) {
      next.add(id);
    } else {
      next.delete(id);
    }
    onChange?.(Array.from(next).sort());
  };

  return (
    <div className={styles.sourceGrid}>
      {lockedPrimary && (
        <div className={styles.sourceOption}>
          <Checkbox checked disabled>
            <Space size={4} wrap>
              <span>{lockedPrimary.name || lockedPrimary.id}</span>
              <Tag color="blue">主站</Tag>
            </Space>
          </Checkbox>
        </div>
      )}
      {options.map((src) => (
        <div key={src.id} className={styles.sourceOption}>
          <Checkbox
            checked={selectedSet.has(src.id)}
            disabled={disabled}
            onChange={(e) => toggle(src.id, e.target.checked)}
          >
            <Space size={4} wrap>
              <span>{src.name || src.id}</span>
              {showPrimaryTag && src.isPrimary && <Tag color="blue">主站</Tag>}
              {showFormat && (
                <Tag color={src.format === "xml" ? "orange" : "green"}>
                  {src.format.toUpperCase()}
                </Tag>
              )}
              {!src.state && <Tag color="default">停用</Tag>}
            </Space>
          </Checkbox>
        </div>
      ))}
    </div>
  );
}
