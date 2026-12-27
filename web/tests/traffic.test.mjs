import { test } from "node:test";
import assert from "node:assert/strict";
import { observedLinks, rate } from "../src/traffic.ts";
test("skip counter resets, stale times and pod changes", () => {
  const a = { pod: "x", rx: 100, tx: 30, at: "2026-01-01T00:00:00Z" };
  const b = { ...a, rx: 160, tx: 10, at: "2026-01-01T00:00:15Z" };
  assert.equal(rate(a, b, "rx"), 4);
  assert.equal(rate(a, b, "tx"), undefined);
  assert.equal(rate(b, b, "rx"), undefined);
  assert.equal(rate(a, { ...b, pod: "other" }, "rx"), undefined);
});
test("overlay excludes drops and does not change policy inputs", () => {
  const edge = { from: "x", to: "y", protocol: "TCP", port: 8080 };
  const graph = [edge];
  const flows = [{ edge, forwarded: 1, tracked: 0 }, {
    edge: { ...edge, port: 53 },
    forwarded: 0,
    tracked: 0,
    dropped: 5,
  }, { edge: { ...edge, port: 80 }, forwarded: 0, tracked: 2 }];
  assert.deepEqual(observedLinks(graph, { flows }), [flows[2].edge]);
  assert.deepEqual(graph, [edge]);
});
