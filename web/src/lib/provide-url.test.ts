import assert from "node:assert/strict";
import { test } from "node:test";
import { buildProvideSubscribeUrl, resolveProvideOrigin } from "./provide-url";

test("resolveProvideOrigin 优先使用配置的 siteUrl，保留端口并剥离路径与非法协议", () => {
  assert.equal(
    resolveProvideOrigin("https://tv.example.com///", "http://192.168.1.10:3000"),
    "https://tv.example.com",
  );
  assert.equal(
    resolveProvideOrigin("https://eco.example.test:8443/ecohub", "http://192.168.1.10:3000"),
    "https://eco.example.test:8443",
  );
  assert.equal(
    resolveProvideOrigin("   ", "http://192.168.1.10:3000/"),
    "http://192.168.1.10:3000",
  );
  assert.equal(
    resolveProvideOrigin("javascript:alert(1)", "http://192.168.1.10:3000/manage"),
    "http://192.168.1.10:3000",
  );
});

test("buildProvideSubscribeUrl 配置密钥且开启 withKey 时附带 key，否则不附带", () => {
  assert.equal(
    buildProvideSubscribeUrl("/api/provide/live", {
      siteUrl: "https://tv.example.com/",
      fallbackOrigin: "http://127.0.0.1:3000",
      provideKey: "abc+123",
      withKey: true,
    }),
    "https://tv.example.com/api/provide/live?key=abc%2B123",
  );

  assert.equal(
    buildProvideSubscribeUrl("/api/provide/live", {
      siteUrl: "",
      fallbackOrigin: "http://192.168.1.20:3000",
      provideKey: "",
      withKey: true,
    }),
    "http://192.168.1.20:3000/api/provide/live",
  );

  assert.equal(
    buildProvideSubscribeUrl("/api/provide/live", {
      siteUrl: "https://tv.example.com/",
      provideKey: "abc+123",
      withKey: false,
    }),
    "https://tv.example.com/api/provide/live",
  );
});
