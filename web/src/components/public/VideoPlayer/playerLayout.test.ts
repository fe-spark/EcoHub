import assert from "node:assert/strict";
import { test } from "node:test";
import { bindLivePlaybackMode } from "./playerLayout";

interface MockVideo {
  paused: boolean;
  listeners: Map<string, Array<(event: any) => void>>;
  addEventListener: (type: string, fn: (event: any) => void, capture?: boolean) => void;
  removeEventListener: (type: string, fn: (event: any) => void, capture?: boolean) => void;
  dispatchClick: () => { stopped: boolean };
}

function createMockVideo(paused: boolean): MockVideo {
  const listeners = new Map<string, Array<(event: any) => void>>();
  return {
    paused,
    listeners,
    addEventListener(type, fn) {
      const list = listeners.get(type) ?? [];
      list.push(fn);
      listeners.set(type, list);
    },
    removeEventListener(type, fn) {
      const list = listeners.get(type) ?? [];
      listeners.set(
        type,
        list.filter((item) => item !== fn),
      );
    },
    dispatchClick() {
      let stopped = false;
      const event = {
        stopImmediatePropagation() {
          stopped = true;
        },
      };
      for (const fn of [...(listeners.get("click") ?? [])]) {
        fn(event);
      }
      return { stopped };
    },
  };
}

function createMockArt(paused: boolean, withPlayAndPause = true) {
  const video = createMockVideo(paused);
  const removed: string[] = [];
  const emitted: string[] = [];
  const controls: { playAndPause?: HTMLElement; remove: (name: string) => void } = {
    ...(withPlayAndPause ? { playAndPause: {} as HTMLElement } : {}),
    remove(name: string) {
      removed.push(name);
      if (name === "playAndPause") {
        delete controls.playAndPause;
      }
    },
  };
  const art = {
    fullscreen: false,
    controls,
    setting: { show: true },
    template: { $video: video as unknown as HTMLVideoElement },
    emit(name: string) {
      emitted.push(name);
    },
  };
  return { art, video, removed, emitted };
}

test("bindLivePlaybackMode removes playAndPause control when present", () => {
  const { art, removed } = createMockArt(false, true);
  const unbind = bindLivePlaybackMode(art);
  assert.deepEqual(removed, ["playAndPause"]);
  assert.equal(art.controls.playAndPause, undefined);
  unbind();
});

test("bindLivePlaybackMode allows click through when paused (blocked autoplay)", () => {
  const { art, video, emitted } = createMockArt(true);
  const unbind = bindLivePlaybackMode(art);
  const res = video.dispatchClick();
  assert.equal(res.stopped, false);
  assert.deepEqual(emitted, []);
  unbind();
});

test("bindLivePlaybackMode intercepts click pause when playing and supports double-click fullscreen", () => {
  const { art, video, emitted } = createMockArt(false);
  const unbind = bindLivePlaybackMode(art, { dbclickTime: 300, dbclickFullscreen: true });

  const first = video.dispatchClick();
  assert.equal(first.stopped, true);
  assert.deepEqual(emitted, ["click"]);
  assert.equal(art.setting.show, false);
  assert.equal(art.fullscreen, false);

  const second = video.dispatchClick();
  assert.equal(second.stopped, true);
  assert.deepEqual(emitted, ["click", "dblclick"]);
  assert.equal(art.fullscreen, true);

  unbind();
  assert.equal((video.listeners.get("click") ?? []).length, 0);
});
