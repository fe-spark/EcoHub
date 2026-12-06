import assert from "node:assert/strict";
import { test } from "node:test";
import {
  hasVisibleCategoryTags,
  isDefaultSortValue,
  normalizeFilterSearchParams,
  resolveActiveTagValue,
} from "./filter-params";

test("normalizeFilterSearchParams 过滤内部参数并将大小写筛选项归一", () => {
  const normalized = normalizeFilterSearchParams({
    _rsc: "abc",
    source: "master",
    Pid: "4",
    category: "28",
    sort: "year",
    area: ["中国大陆", "日本"],
    empty: "",
  });

  assert.deepEqual(normalized, {
    pid: "4",
    Category: "28",
    Sort: "year",
    Area: "中国大陆",
  });
});

test("filter-params 正确处理默认排序与二级分类可见性", () => {
  assert.equal(isDefaultSortValue("Sort", "update_stamp"), true);
  assert.equal(isDefaultSortValue("Sort", "hits"), false);
  assert.equal(resolveActiveTagValue("Sort", ""), "update_stamp");
  assert.equal(resolveActiveTagValue("Category", ""), "");
  assert.equal(hasVisibleCategoryTags([{ Name: "全部", Value: "" }]), false);
  assert.equal(
    hasVisibleCategoryTags([
      { Name: "全部", Value: "" },
      { Name: "中国动漫", Value: "28" },
    ]),
    true,
  );
});
