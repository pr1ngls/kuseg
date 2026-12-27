import { test } from "node:test";
import assert from "node:assert/strict";
import { post } from "../src/model.ts";

test("write key stays in the requested operation's header", async (t) => {
  const calls = [];
  t.mock.method(globalThis, "fetch", (url, options) => {
    calls.push({ url, ...options });
    return Response.json({});
  });
  const approval = { id: "plan", namespace: "shop", approved: true };
  await post("cluster/confirm", approval, undefined, "test-key");
  await post("cluster/snapshot", { context: "demo", namespace: "shop" });
  assert.equal(calls[0].url, "/api/cluster/confirm");
  assert.equal(calls[0].headers.Authorization, "Bearer test-key");
  assert.equal(calls[0].redirect, "error");
  assert.deepEqual(JSON.parse(calls[0].body), approval);
  assert.doesNotMatch(JSON.stringify(calls[1]), /test-key/);
});

test("show server refusal without automatically retrying a submission", async (t) => {
  const fetch = t.mock.method(
    globalThis,
    "fetch",
    () => Response.json({ error: "stale plan" }, { status: 400 }),
  );
  await assert.rejects(post("cluster/confirm", { id: "used" }), /stale plan/);
  assert.equal(fetch.mock.callCount(), 1);
});
