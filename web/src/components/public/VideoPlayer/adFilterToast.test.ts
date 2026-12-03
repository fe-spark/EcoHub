import assert from "node:assert/strict";
import { test } from "node:test";
import { createAdFilterToast, type AdFilterToastClasses } from "./adFilterToast";

const CLASSES: AdFilterToastClasses = {
  root: "root",
  visible: "visible",
  warn: "warn",
  icon: "icon",
  text: "text",
};

function createFakeContainer() {
  class FakeClassList {
    private set = new Set<string>();
    add(...tokens: string[]) {
      tokens.forEach((t) => this.set.add(t));
    }
    remove(...tokens: string[]) {
      tokens.forEach((t) => this.set.delete(t));
    }
    toggle(token: string, force?: boolean) {
      if (force === undefined) {
        if (this.set.has(token)) this.set.delete(token);
        else this.set.add(token);
      } else if (force) {
        this.set.add(token);
      } else {
        this.set.delete(token);
      }
    }
    contains(token: string) {
      return this.set.has(token);
    }
  }

  class FakeElement {
    className = "";
    classList = new FakeClassList();
    children: FakeElement[] = [];
    parent: FakeElement | null = null;
    textContent = "";
    innerHTML = "";
    attrs: Record<string, string> = {};
    ownerDocument: { createElement: (tag: string) => FakeElement };

    constructor(doc: { createElement: (tag: string) => FakeElement }) {
      this.ownerDocument = doc;
    }

    setAttribute(name: string, value: string) {
      this.attrs[name] = value;
    }

    appendChild(child: FakeElement) {
      child.parent = this;
      this.children.push(child);
      return child;
    }

    remove() {
      if (!this.parent) return;
      this.parent.children = this.parent.children.filter((c) => c !== this);
      this.parent = null;
    }
  }

  const doc = {
    createElement: () => new FakeElement(doc),
  };
  const container = new FakeElement(doc);
  return {
    container: container as unknown as HTMLElement,
    getToastRoot: () => container.children[0] ?? null,
    getTextEl: () => container.children[0]?.children[1] ?? null,
  };
}

test("waitForPlaying 为 true 时首帧起播前暂不显示，起播后展示并到期自动隐藏", async () => {
  const { container, getToastRoot, getTextEl } = createFakeContainer();
  const toast = createAdFilterToast(container, CLASSES);

  toast.show({
    text: "已跳过 3 段插播广告 · 约 15 秒",
    durationMs: 30,
    waitForPlaying: true,
  });

  assert.equal(getToastRoot()?.classList.contains("visible"), false);

  toast.markPlaying();
  assert.equal(getToastRoot()?.classList.contains("visible"), true);
  assert.equal(getTextEl()?.textContent, "已跳过 3 段插播广告 · 约 15 秒");

  await new Promise((r) => setTimeout(r, 50));
  assert.equal(getToastRoot()?.classList.contains("visible"), false);

  toast.destroy();
  assert.equal(getToastRoot(), null);
});

test("立即提示与警告样式可正常切换并清理定时器", () => {
  const { container, getToastRoot, getTextEl } = createFakeContainer();
  const toast = createAdFilterToast(container, CLASSES);

  toast.show({
    text: "广告过滤异常，已自动切回原流",
    tone: "warn",
    durationMs: 5000,
  });

  assert.equal(getToastRoot()?.classList.contains("visible"), true);
  assert.equal(getToastRoot()?.classList.contains("warn"), true);
  assert.equal(getTextEl()?.textContent, "广告过滤异常，已自动切回原流");

  toast.destroy();
  assert.equal(getToastRoot(), null);
});
