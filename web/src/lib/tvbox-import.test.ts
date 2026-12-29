import assert from "node:assert/strict";
import { test } from "node:test";
import {
  buildApiDedupeKey,
  normalizeCollectApiUrl,
  parseTVBoxSitesJson,
  sanitizeSiteName,
  stripJsonCommentsAndTrailingCommas,
  truncateToUtf8Bytes,
  utf8ByteLength,
} from "./tvbox-import";

test("stripJsonCommentsAndTrailingCommas 保留 URL 中的双斜杠并移除注释和尾逗号", () => {
  const raw = `\uFEFF{
    // 顶部注释
    "sites": [
      {
        "name": "测试//源",
        "type": 1,
        "api": "https://example.com/api.php/provide/vod/", /* 行内注释 */
      },
    ],
  }`;
  const parsed = JSON.parse(stripJsonCommentsAndTrailingCommas(raw));
  assert.equal(parsed.sites.length, 1);
  assert.equal(parsed.sites[0].name, "测试//源");
  assert.equal(parsed.sites[0].api, "https://example.com/api.php/provide/vod/");
});

test("normalizeCollectApiUrl 与 buildApiDedupeKey 正确规范化和查重", () => {
  assert.equal(
    normalizeCollectApiUrl("https://www.iqiyizyapi.com/api.php/provide/vod/?ac=list&pg=1"),
    "https://www.iqiyizyapi.com/api.php/provide/vod/",
  );
  assert.equal(
    normalizeCollectApiUrl("https://a.test/vod?foo=1&ac=videolist&bar=2"),
    "https://a.test/vod?foo=1&bar=2",
  );
  assert.equal(normalizeCollectApiUrl("./js/drpy2.min.js"), null);
  assert.equal(normalizeCollectApiUrl("csp_Douban"), null);
  assert.equal(
    buildApiDedupeKey("http://Example.com/api.php/provide/vod/?ac=list"),
    buildApiDedupeKey("https://example.com/api.php/provide/vod"),
  );
});

test("sanitizeSiteName 与 truncateToUtf8Bytes 按中文字符边界清洗截断", () => {
  assert.equal(sanitizeSiteName("🔥┃红牛资源┃采集"), "红牛资源");
  assert.equal(sanitizeSiteName("   ", "BackupKey", "https://a.test/vod"), "BackupKey");
  const truncated = truncateToUtf8Bytes("一二三四五六七八", 20);
  assert.equal(truncated, "一二三四五六");
  assert.ok(utf8ByteLength(truncated) <= 20);
});

test("parseTVBoxSitesJson 过滤插件源、无效地址并统计重复与已有站点", () => {
  const raw = JSON.stringify({
    sites: [
      { key: "hn", name: "🔥┃红牛资源┃采集", type: 1, api: "https://hn.test/api.php/provide/vod/?ac=list", searchable: 1 },
      { key: "hn_dup", name: "红牛镜像", type: "1", api: "http://hn.test/api.php/provide/vod" },
      { key: "xml_src", name: "旧版XML源", type: "0", api: "https://xml.test/api.php/provide/vod/at/xml/", searchable: 0 },
      { key: "exist", name: "已存在资源站非常非常长名称", type: 1, api: "https://exist.test/api.php/provide/vod/" },
      { key: "plugin", name: "豆瓣", type: 3, api: "csp_Douban" },
      { key: "bad_api", name: "本地路径", type: 1, api: "./js/test.js" },
      { key: "remote_py", name: "远程插件", type: 4, api: "https://py.test/api" },
    ],
  });

  const result = parseTVBoxSitesJson(raw, {
    existingApis: ["http://exist.test/api.php/provide/vod"],
    maxNameBytes: 20,
  });

  assert.equal(result.error, undefined);
  assert.deepEqual(result.stats, {
    total: 7,
    matched: 3,
    filteredPlugin: 2,
    filteredInvalidApi: 1,
    dedupedInPayload: 1,
    existingMatched: 1,
  });
  assert.equal(result.items[0]?.name, "红牛资源");
  assert.equal(result.items[0]?.format, "json");
  assert.equal(result.items[0]?.searchable, true);
  assert.equal(result.items[0]?.alreadyExists, false);
  assert.equal(result.items[1]?.format, "xml");
  assert.equal(result.items[1]?.searchable, false);
  assert.equal(result.items[2]?.alreadyExists, true);
  assert.ok(utf8ByteLength(result.items[2]!.name) <= 20);
});

test("parseTVBoxSitesJson 对空文本、非法 JSON、缺少 sites 和多仓配置返回明确错误", () => {
  assert.ok(parseTVBoxSitesJson("   ").error);
  assert.ok(parseTVBoxSitesJson("{broken").error);
  assert.ok(parseTVBoxSitesJson('{"lives": []}').error);
  assert.match(
    parseTVBoxSitesJson('{"urls":[{"url":"http://a.test/1.json"}]}').error || "",
    /多仓/,
  );
});
