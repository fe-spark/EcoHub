export interface DanmakuAnimeRef {
  animeId?: number;
  animeTitle?: string;
}

export interface DanmakuCandidate {
  animeId?: number;
  animeTitle: string;
  episodeId?: number;
  episodeTitle?: string;
  episodeCount: number;
}

/** 按 animeId 优先、片名兜底匹配弹幕候选条目 */
export function matchesDanmakuAnime(
  candidate: DanmakuCandidate,
  target?: DanmakuAnimeRef | null,
): boolean {
  if (!target) return false;
  if (target.animeId && candidate.animeId) {
    return target.animeId === candidate.animeId;
  }
  return Boolean(target.animeTitle) && candidate.animeTitle === target.animeTitle;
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
  if (s.includes("超时") || /timeout/i.test(s)) return "请求超时";
  if (s.includes("无法连接") || /network\s*error/i.test(s)) return "连接失败";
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

/** 构造请求失败时的弹幕元信息，保留既有候选列表以便用户在候选面板中切换或重试 */
export function buildDanmakuErrorMeta(
  reason: string | undefined,
  prevMeta: DanmakuMeta | null,
  loadingTarget: DanmakuAnimeRef | null,
): DanmakuMeta {
  return {
    local: prevMeta?.local ?? 0,
    network: 0,
    networkStatus: "error",
    networkReason: reason || "未知原因",
    matchedAnimeId: loadingTarget?.animeId ?? prevMeta?.matchedAnimeId,
    matchedAnime: loadingTarget?.animeTitle ?? prevMeta?.matchedAnime,
    candidates: prevMeta?.candidates,
  };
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
