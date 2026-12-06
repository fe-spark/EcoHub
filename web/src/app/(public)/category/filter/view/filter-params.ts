export const DEFAULT_SORT_VALUE = "update_stamp";

const CANONICAL_FILTER_KEYS: Record<string, string> = {
  pid: "pid",
  category: "Category",
  cid: "Category",
  plot: "Plot",
  area: "Area",
  language: "Language",
  year: "Year",
  sort: "Sort",
  current: "current",
};

export function normalizeTagValue(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

export function isDefaultSortValue(key: string, value: string): boolean {
  return key === "Sort" && (value === DEFAULT_SORT_VALUE || value === "default");
}

export function resolveActiveTagValue(key: string, raw: string): string {
  return key === "Sort" ? raw || DEFAULT_SORT_VALUE : raw;
}

/** Category 只有「全部」时不算可展示的筛选维度 */
export function hasVisibleCategoryTags(tags: unknown[] | undefined): boolean {
  return (tags?.length ?? 0) > 1;
}

/** 过滤 Next 内部参数并将大小写混用的筛选项键名归一为规范键 */
export function normalizeFilterSearchParams(
  rawParams: Record<string, string | string[] | undefined>,
): Record<string, string> {
  return Object.fromEntries(
    Object.entries(rawParams).flatMap(([key, value]) => {
      if (key.startsWith("_") || key.toLowerCase() === "source") {
        return [];
      }
      const val = Array.isArray(value) ? (value[0] ?? "") : (value ?? "");
      if (!val) {
        return [];
      }
      const canonicalKey = CANONICAL_FILTER_KEYS[key.toLowerCase()] ?? key;
      return [[canonicalKey, val]];
    }),
  );
}
