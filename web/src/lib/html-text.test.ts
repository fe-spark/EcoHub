import assert from "node:assert/strict";
import { test } from "node:test";
import { stripHtmlText } from "./html-text";

test("stripHtmlText 剥离 HTML 标签并解码常见字符实体", () => {
  assert.equal(
    stripHtmlText("<p>穿越到武魂未觉醒的&quot;废物&quot;少爷身上&nbsp;。</p>"),
    '穿越到武魂未觉醒的"废物"少爷身上 。',
  );
  assert.equal(
    stripHtmlText("苍蓝传承WELSH &amp; SHED&#39;S &lt;OVA&gt;"),
    "苍蓝传承WELSH & SHED'S <OVA>",
  );
  assert.equal(stripHtmlText("  &QUOT;Test&QUOT;  "), '"Test"');
  assert.equal(stripHtmlText(undefined), "");
  assert.equal(stripHtmlText(null), "");
});
