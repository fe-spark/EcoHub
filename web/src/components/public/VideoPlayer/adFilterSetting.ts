import type Artplayer from "artplayer";
import { writeAdFilterEnabled } from "@/lib/playAdFilterSettings";

const AD_FILTER_ICON = `<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10"/><path d="m9 12 2 2 4-4"/></svg>`;

/**
 * 构造 Artplayer 设置面板中的「广告过滤」开关配置项
 */
export function createAdFilterSettingItem(
  initialEnabled: boolean,
  onToggle: (nextEnabled: boolean, art: Artplayer) => void,
) {
  return {
    name: "adFilter",
    html: "广告过滤",
    icon: AD_FILTER_ICON,
    tooltip: initialEnabled ? "开启" : "关闭",
    switch: initialEnabled,
    onSwitch(this: Artplayer, item: { switch?: boolean; tooltip?: string }) {
      const nextEnabled = !item.switch;
      writeAdFilterEnabled(nextEnabled);
      item.tooltip = nextEnabled ? "开启" : "关闭";
      onToggle(nextEnabled, this);
      return nextEnabled;
    },
  };
}
