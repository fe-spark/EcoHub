export interface DanmakuCandidate {
  animeId?: number;
  animeTitle: string;
  episodeId?: number;
  episodeTitle?: string;
  episodeCount: number;
}

/** GET /film/danmaku 响应顶层的 meta：本站和全网弹幕各多少条，全网弹幕拉取结果 */
export interface DanmakuMeta {
  local: number;
  network: number;
  networkStatus: "disabled" | "ok" | "empty" | "error";
  networkReason?: string;
  networkCached?: boolean;
  matchedAnimeId?: number;
  matchedAnime?: string;
  candidates?: DanmakuCandidate[];
}

/** 状态点颜色：加载中 / 正常 / 没有全网弹幕 / 失败；none 不显示状态点 */
export type DanmakuStatusTone = "loading" | "ok" | "warn" | "error" | "none";

/**
 * 弹幕加载状态，显示在弹幕输入框上：
 * placeholder 是输入框里的灰字，title 是鼠标悬停时的完整说明（含失败原因），tone 决定输入框左侧状态点的颜色。
 */
export interface DanmakuStatus {
  placeholder: string;
  title: string;
  tone: DanmakuStatusTone;
}

/** 插件自带的输入框占位文字，没有任何弹幕时沿用 */
export const DEFAULT_DANMAKU_PLACEHOLDER = "发个友善的弹幕见证当下";

export const DANMAKU_LOADING_STATUS: DanmakuStatus = {
  placeholder: "弹幕加载中…",
  title: "弹幕加载中…",
  tone: "loading",
};

/** 把后端完整原因压成适合控制条窄输入框的短句；完整文本保留在悬停 title */
export function compactDanmakuReason(raw?: string): string {
  const s = (raw || "").trim();
  if (!s) return "未知原因";
  if (s.includes("超时")) return "请求超时";
  if (s.includes("无法连接")) return "连接失败";
  if (s.includes("鉴权失败")) return "鉴权失败";
  if (s.includes("拒绝访问")) return "接口拒绝访问";
  if (s.includes("无法解析")) return "返回格式异常";
  if (s.includes("并发繁忙")) return "请求繁忙，稍后再试";
  if (s.includes("过于频繁")) return "请求频繁，稍后再试";
  if (s.includes("未配置")) return "未配置弹幕源";
  if (s.includes("代理配置")) return "代理配置异常";
  if (s.includes("地址无效")) return "接口地址无效";
  const httpMatch = s.match(/HTTP\s*(\d+)/i);
  if (httpMatch) return `接口 HTTP ${httpMatch[1]}`;
  if (s.includes("多个同名候选")) return "多个同名候选";
  if (s.includes("未找到第")) return s.replace(/^.*?，/, "");
  return s.replace(/^(弹幕接口|全网弹幕)/, "").trim() || s;
}

/** 接口本身失败（非 0 返回码或网络错误） */
export function danmakuRequestFailedStatus(msg?: string): DanmakuStatus {
  const reason = msg || "未知原因";
  return { placeholder: `加载失败：${compactDanmakuReason(reason)}`, title: `弹幕加载失败：${reason}`, tone: "error" };
}

/** 弹幕列表装载完成后的状态。total 是本站和全网合计条数 */
export function danmakuLoadedStatus(total: number, meta?: DanmakuMeta | null): DanmakuStatus {
  const say = total > 0 ? `共 ${total} 条弹幕，说点什么吧` : DEFAULT_DANMAKU_PLACEHOLDER;
  switch (meta?.networkStatus) {
    case "ok": {
      const matched = meta.matchedAnime ? ` · ${meta.matchedAnime}` : "";
      return { placeholder: say, title: `已加载 ${total} 条弹幕（全网 ${meta.network} 条${matched}）`, tone: "ok" };
    }
    case "empty": {
      const reason = meta.networkReason ? `：${meta.networkReason}` : "";
      const hasCandidates = (meta.candidates?.length ?? 0) > 0;
      const ambiguous = hasCandidates && Boolean(meta.networkReason?.includes("多个同名候选"));
      if (ambiguous) {
        return {
          placeholder: total > 0 ? `共 ${total} 条弹幕（多同名候选）` : "存在多个同名候选",
          title: `${total > 0 ? `已加载 ${total} 条弹幕，` : ""}${meta.networkReason || "存在多个同名候选"}`,
          tone: "warn",
        };
      }
      if (hasCandidates) {
        return {
          placeholder: total > 0 ? `共 ${total} 条弹幕（未匹配）` : "未匹配到全网弹幕",
          title: `${total > 0 ? `已加载 ${total} 条弹幕，` : ""}未找到全网弹幕${reason}`,
          tone: "warn",
        };
      }
      return {
        placeholder: total > 0 ? `共 ${total} 条弹幕，无全网弹幕` : "暂无全网弹幕，发一条吧",
        title: `${total > 0 ? `已加载 ${total} 条弹幕，` : ""}未找到全网弹幕${reason}`,
        tone: "warn",
      };
    }
    case "error": {
      const reason = meta.networkReason || "未知原因";
      return {
        placeholder: compactDanmakuReason(reason),
        title: `全网弹幕加载失败：${reason}${total > 0 ? `（已加载本站 ${total} 条）` : ""}`,
        tone: "error",
      };
    }
    default:
      // 没开全网弹幕（或老接口没有 meta）：只报本站条数，不显示状态点
      return { placeholder: say, title: total > 0 ? `已加载 ${total} 条弹幕` : "", tone: "none" };
  }
}

/**
 * 把状态画到播放器控制条上，两处都画，样式按播放器宽度档位只显示其一（见 playerLayout.ts）：
 * - 输入框：灰字 + 悬停说明 + 左侧状态点（输入框显示时）
 * - 弹幕开关：右上角状态点 + 悬停说明（窄播放器收起输入框时）
 * 插件控件可能晚于状态到达才挂上，调用方在 ready 时再调一次。
 */
export function danmakuSourceControlHtml(btnClass: string, badgeClass: string): string {
  return `<button type="button" class="${btnClass}" data-ecohub-danmaku-source="1" data-tone="none" aria-label="弹幕作品"><svg viewBox="0 0 24 24" width="24" height="24" aria-hidden="true"><path fill="currentColor" fill-rule="evenodd" d="M11.989 4.828c-.47 0-.975.004-1.515.012l-1.71-2.566a1.008 1.008 0 0 0-1.678 1.118l.999 1.5c-.681.018-1.403.04-2.164.068a4.013 4.013 0 0 0-3.83 3.44c-.165 1.15-.245 2.545-.245 4.185 0 1.965.115 3.67.35 5.116a4.012 4.012 0 0 0 3.763 3.363c1.903.094 3.317.141 5.513.141h1.04c2.196 0 3.61-.047 5.513-.141a4.012 4.012 0 0 0 3.763-3.363c.235-1.446.35-3.151.35-5.116 0-1.64-.08-3.035-.245-4.184a4.013 4.013 0 0 0-3.83-3.44c-.761-.027-1.483-.05-2.164-.069l1-1.5a1.008 1.008 0 0 0-1.678-1.118l-1.71 2.566c-.54-.008-1.045-.012-1.515-.012Zm0 1.976c1.598 0 3.62.044 6.064.13.985.035 1.805.771 1.945 1.748.15 1.04.225 2.341.225 3.904 0 1.874-.11 3.474-.325 4.798-.154.949-.95 1.66-1.91 1.708a97.58 97.58 0 0 1-5.416.139h-1.146a97.58 97.58 0 0 1-5.416-.139 2.037 2.037 0 0 1-1.91-1.708c-.216-1.324-.325-2.924-.325-4.798 0-1.563.076-2.864.225-3.904.14-.977.96-1.713 1.945-1.747 2.444-.087 4.465-.13 6.063-.131Z" clip-rule="evenodd"/><path fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" d="M7.5 10.5h8.8M14.2 8.7l2.1 1.8-2.1 1.8M16.5 15.5H7.7M9.8 13.7l-2.1 1.8 2.1 1.8"/></svg><span class="${badgeClass}"></span></button>`;
}

export interface DanmakuSourceControlClasses {
  btn: string;
  badge: string;
}

export function renderDanmakuStatus(
  $player: HTMLElement | null | undefined,
  status: DanmakuStatus | null,
  onOpenPicker?: () => void,
  sourceClasses?: DanmakuSourceControlClasses,
): void {
  if (!$player) return;

  if (onOpenPicker && sourceClasses) {
    let $sourceBtn = $player.querySelector("[data-ecohub-danmaku-source='1']") as HTMLElement | null;
    if (!$sourceBtn) {
      const $config = $player.querySelector(".artplayer-plugin-danmuku .apd-config") as HTMLElement | null;
      if ($config) {
        $config.insertAdjacentHTML("afterend", danmakuSourceControlHtml(sourceClasses.btn, sourceClasses.badge));
        $sourceBtn = $player.querySelector("[data-ecohub-danmaku-source='1']") as HTMLElement | null;
        if ($sourceBtn) {
          $sourceBtn.addEventListener("click", (e) => {
            e.stopPropagation();
            onOpenPicker();
          });
        }
      }
    }
    if ($sourceBtn && status) {
      $sourceBtn.dataset.tone = status.tone;
      $sourceBtn.title = status.title || "弹幕作品";
    }
  }

  if (!status) return;
  const $input = $player.querySelector(".apd-input") as HTMLInputElement | null;
  if ($input) {
    $input.placeholder = status.placeholder;
    $input.title = status.title;
  }
  const $toggle = $player.querySelector(".apd-toggle") as HTMLElement | null;
  if ($toggle) {
    $toggle.title = status.title;
  }
}
