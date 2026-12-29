import { test } from "node:test";
import assert from "node:assert/strict";
import { sessionFor } from "../session.mjs";

test("同账号并发请求共享一次换取，旧请求的 401 不重复刷新", async () => {
  let calls = 0;
  const access = sessionFor("http://localhost", "demo", async (url, init) => {
    calls++;
    assert.equal(
      init.headers.Authorization,
      calls === 1 ? "Bearer demo" : "Bearer r1",
    );
    return {
      ok: true,
      json: async () => ({
        access_token: "a" + calls,
        refresh_token: "r" + calls,
        expires_at: Date.now() / 1000 + 300,
      }),
    };
  });
  await Promise.all(Array.from({ length: 16 }, () => access()));
  assert.equal(calls, 1);
  assert.equal(await access("a1"), "a2");
  assert.equal(await access("a1"), "a2");
  assert.equal(calls, 2);
});
