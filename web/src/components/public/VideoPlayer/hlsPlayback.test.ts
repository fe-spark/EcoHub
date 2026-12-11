import assert from "node:assert/strict";
import { test } from "node:test";
import Hls from "hls.js";
import { resolveHlsFatalErrorAction } from "./hlsPlayback";

test("清单类致命错误优先回退原流，回退后仍失败则直接上报 fatal（禁止调用 startLoad 造成死等）", () => {
  for (const details of [
    Hls.ErrorDetails.MANIFEST_LOAD_ERROR,
    Hls.ErrorDetails.MANIFEST_LOAD_TIMEOUT,
    Hls.ErrorDetails.MANIFEST_PARSING_ERROR,
  ]) {
    assert.equal(
      resolveHlsFatalErrorAction(
        { details, type: Hls.ErrorTypes.NETWORK_ERROR, networkRecoverTried: false, mediaRecoverTried: false },
        true,
      ),
      "fallback",
    );
    assert.equal(
      resolveHlsFatalErrorAction(
        { details, type: Hls.ErrorTypes.NETWORK_ERROR, networkRecoverTried: false, mediaRecoverTried: false },
        false,
      ),
      "fatal",
    );
  }
});

test("分片等非清单类网络错误先尝试 startLoad，再次失败则回退或上报 fatal", () => {
  const ctx = {
    details: Hls.ErrorDetails.FRAG_LOAD_ERROR,
    type: Hls.ErrorTypes.NETWORK_ERROR,
    networkRecoverTried: false,
    mediaRecoverTried: false,
  };
  assert.equal(resolveHlsFatalErrorAction(ctx, true), "startLoad");
  assert.equal(
    resolveHlsFatalErrorAction({ ...ctx, networkRecoverTried: true }, true),
    "fallback",
  );
  assert.equal(
    resolveHlsFatalErrorAction({ ...ctx, networkRecoverTried: true }, false),
    "fatal",
  );
});

