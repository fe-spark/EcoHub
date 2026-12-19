"use client";

import { useEffect, useImperativeHandle, useRef, useState, type Ref } from "react";
import { Avatar, Button, Slider } from "antd";
import { CameraOutlined, UserOutlined } from "@ant-design/icons";
import { avatarBitmap } from "./avatar-bitmap";
import styles from "./ViewerProfile.module.less";

const AVATAR_SIZE = 192;

function draw(canvas: HTMLCanvasElement, image: ImageBitmap, position: { x: number; y: number }, side: number) {
  const paint = canvas.getContext("2d");
  if (!paint) return false;
  paint.fillStyle = "#fff";
  paint.fillRect(0, 0, AVATAR_SIZE, AVATAR_SIZE);
  paint.drawImage(
    image,
    ((image.width - side) * position.x) / 100,
    ((image.height - side) * position.y) / 100,
    side,
    side,
    0,
    0,
    AVATAR_SIZE,
    AVATAR_SIZE,
  );
  return true;
}

export type AvatarEditorHandle = {
  encode: () => Promise<Blob | null>;
  removed: () => boolean;
  changed: () => boolean;
};

export function AvatarEditor({
  ref,
  initialAvatar,
  disabled,
  onProcessingChange,
}: {
  ref: Ref<AvatarEditorHandle>;
  initialAvatar: string;
  disabled: boolean;
  onProcessingChange: (processing: boolean) => void;
}) {
  const [bitmap, setBitmap] = useState<ImageBitmap | null>(null);
  const [offset, setOffset] = useState({ x: 50, y: 50 });
  const [zoom, setZoom] = useState(1);
  const [processing, setProcessing] = useState(false);
  const [remove, setRemove] = useState(false);
  const [error, setError] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const preview = useRef<HTMLCanvasElement>(null);
  const loadingFile = useRef<AbortController | null>(null);
  const drag = useRef<{ x: number; y: number; offset: typeof offset } | null>(null);
  const side = bitmap ? Math.min(bitmap.width, bitmap.height) / zoom : 0;
  const travel = bitmap ? bitmap.width !== bitmap.height || zoom > 1 : false;

  useEffect(() => () => bitmap?.close(), [bitmap]);
  useEffect(
    () => () => {
      loadingFile.current?.abort();
      onProcessingChange(false);
    },
    [onProcessingChange],
  );

  useEffect(() => {
    if (bitmap && preview.current) draw(preview.current, bitmap, offset, side);
  }, [bitmap, offset, side]);

  useImperativeHandle(
    ref,
    () => ({
      removed: () => remove,
      changed: () => remove || !!bitmap,
      async encode() {
        if (!bitmap) return null;
        const canvas = document.createElement("canvas");
        canvas.width = canvas.height = AVATAR_SIZE;
        if (!draw(canvas, bitmap, offset, side)) throw new Error("无法处理头像");
        const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/jpeg", 0.83));
        if (!blob) throw new Error("无法处理头像");
        if (blob.size > 64 * 1024) throw new Error("压缩后头像仍超过 64 KiB，请更换图片");
        return blob;
      },
    }),
    [bitmap, offset, remove, side],
  );

  async function choose(file?: File) {
    if (!file) return;
    if (!["image/jpeg", "image/png", "image/webp"].includes(file.type) || file.size > 8 * 1024 * 1024) {
      setError("请选择不超过 8 MB 的 JPG、PNG 或 WebP 图片");
      return;
    }
    loadingFile.current?.abort();
    const task = new AbortController();
    loadingFile.current = task;
    setError("");
    setProcessing(true);
    onProcessingChange(true);
    try {
      const image = await avatarBitmap(file, task.signal);
      if (task.signal.aborted || loadingFile.current !== task) {
        image.close();
        return;
      }
      setBitmap(image);
      setOffset({ x: 50, y: 50 });
      setZoom(1);
      setRemove(false);
    } catch (err) {
      if (!task.signal.aborted && loadingFile.current === task)
        setError(
          err instanceof RangeError && err.message === "图片过大"
            ? "图片超过 2500 万像素或单边超过 10000 像素，请缩小后重试"
            : "无法读取图片，请重新选择",
        );
    } finally {
      if (loadingFile.current === task) {
        loadingFile.current = null;
        setProcessing(false);
        onProcessingChange(false);
      }
    }
  }

  return (
    <section className={styles.avatarEditor} aria-label="头像设置">
      {bitmap ? (
        <canvas
          ref={preview}
          width={AVATAR_SIZE}
          height={AVATAR_SIZE}
          aria-label="头像裁剪预览"
          role="img"
          className={travel && !disabled ? styles.cropPreview : styles.previewCanvas}
          onPointerDown={(event) => {
            if (!travel || disabled || processing || !event.isPrimary || event.button !== 0) return;
            event.currentTarget.setPointerCapture(event.pointerId);
            drag.current = { x: event.clientX, y: event.clientY, offset };
          }}
          onPointerMove={(event) => {
            if (!drag.current || !event.isPrimary) return;
            const start = drag.current;
            const scale = side / event.currentTarget.clientWidth;
            const move = (before: number, delta: number, size: number) =>
              size <= side ? 50 : Math.min(100, Math.max(0, before - ((delta * scale) / (size - side)) * 100));
            setOffset({
              x: move(start.offset.x, event.clientX - start.x, bitmap.width),
              y: move(start.offset.y, event.clientY - start.y, bitmap.height),
            });
          }}
          onLostPointerCapture={() => {
            drag.current = null;
          }}
        />
      ) : (
        <button
          type="button"
          className={styles.avatarTrigger}
          disabled={disabled || processing}
          aria-label={initialAvatar && !remove ? "更换头像" : "上传头像"}
          onClick={() => input.current?.click()}
        >
          <Avatar
            size={76}
            src={remove ? undefined : initialAvatar || undefined}
            icon={<UserOutlined />}
            alt="头像预览"
            style={{
              background: "color-mix(in srgb, var(--primary-color, #fa8c16) 14%, transparent)",
              color: "var(--primary-color, #fa8c16)",
            }}
          />
          <span className={styles.cameraBadge} aria-hidden>
            <CameraOutlined />
          </span>
        </button>
      )}
      {(bitmap || remove || initialAvatar) && (
        <div className={styles.avatarActions}>
          {bitmap && (
            <Button size="small" type="text" disabled={processing || disabled} onClick={() => input.current?.click()}>
              重选
            </Button>
          )}
          <Button
            size="small"
            type="text"
            danger={!bitmap && !remove}
            disabled={processing || disabled}
            onClick={() => {
              loadingFile.current?.abort();
              loadingFile.current = null;
              setProcessing(false);
              onProcessingChange(false);
              setError("");
              setBitmap(null);
              setRemove(!bitmap && !remove);
            }}
          >
            {bitmap ? "撤回" : remove ? "恢复" : "移除头像"}
          </Button>
        </div>
      )}
      {error && (
        <p className={styles.avatarError} role="alert">
          {error}
        </p>
      )}
      {!error && remove && (
        <p className={styles.fileHint} role="status">
          保存后恢复默认头像
        </p>
      )}
      {bitmap && (
        <div className={styles.cropControls}>
          <span className={styles.fileHint}>缩放 {zoom.toFixed(1)}×</span>
          <Slider
            aria-label="头像缩放"
            min={1}
            max={3}
            step={0.1}
            value={zoom}
            onChange={setZoom}
            disabled={disabled || processing}
          />
          {(["x", "y"] as const).map(
            (axis) =>
              (axis === "x" ? bitmap.width : bitmap.height) > side && (
                <Slider
                  key={axis}
                  aria-label={axis === "x" ? "水平取景" : "垂直取景"}
                  value={offset[axis]}
                  onChange={(value) => setOffset((prev) => ({ ...prev, [axis]: value }))}
                  tooltip={{ open: false }}
                  disabled={disabled || processing}
                />
              ),
          )}
        </div>
      )}
      <input
        ref={input}
        type="file"
        hidden
        style={{ display: "none" }}
        accept="image/jpeg,image/png,image/webp"
        onChange={(event) => {
          void choose(event.target.files?.[0]);
          event.target.value = "";
        }}
      />
    </section>
  );
}
