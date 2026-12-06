/** 清除 HTML 标签并解码常见字符实体，用于前台简介纯文本展示 */
export function stripHtmlText(raw?: string | null): string {
  if (!raw) return "";
  return String(raw)
    .replace(/<[^>]+>/g, "")
    .replace(/&quot;|&#34;/gi, '"')
    .replace(/&apos;|&#39;/gi, "'")
    .replace(/&amp;/gi, "&")
    .replace(/&lt;/gi, "<")
    .replace(/&gt;/gi, ">")
    .replace(/&nbsp;/gi, " ")
    .replace(/\s+/g, " ")
    .trim();
}
