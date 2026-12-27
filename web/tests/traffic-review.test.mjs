import { test } from "node:test";
import assert from "node:assert/strict";
import { evidence, mergeTraffic, stale } from "../src/traffic.ts";
import { atRisk, filterLinks, reviewTraffic } from "../src/trafficReview.ts";

const time = (s) => new Date(s * 1000).toISOString();
const edge = (port) => ({
  from: "shop/Pod/web",
  to: "shop/Pod/api",
  protocol: "TCP",
  port,
  origin: "traffic",
});
const sample = (at, n) => ({
  source: "conntrack",
  first: time(at),
  last: time(at),
  unmatched: 0,
  skipped: 0,
  replies: 0,
  flows: n
    ? [{
      edge: edge(8090),
      first: time(at),
      last: time(at),
      tracked: n,
      forwarded: 0,
      dropped: 0,
    }]
    : [],
});
test("duplicate reads, gaps and peak connection count", () => {
  let r = mergeTraffic(undefined, sample(1, 2));
  r = mergeTraffic(r, sample(31, 5));
  r = mergeTraffic(r, sample(31, 5));
  r = mergeTraffic(r, sample(61, 0));
  assert.equal(r.history.length, 3);
  assert.equal(r.flows[0].samples, 2);
  assert.equal(r.flows[0].tracked, 5);
  assert.equal(r.flows[0].last, time(31));
  assert.equal(r.flows[0].first, time(1));
  assert.equal(r.last, time(61));
  assert.equal(stale(r, 122000), true);
  assert.equal(stale(r, 75000), false);
  const expired = mergeTraffic(r, sample(932, 0));
  assert.equal(expired.flows.length, 0);
  assert.equal(r.flows[0].samples, 2);
});
test("history is bounded and Hubble replaces conntrack", () => {
  let r;
  for (let i = 0; i < 36; i++) r = mergeTraffic(r, sample(i, 1));
  assert.equal(r.history.length, 30);
  assert.equal(r.flows[0].samples, 30);
  assert.equal(r.flows[0].first, time(6));
  const hubble = { ...sample(80, 0), source: "hubble" };
  assert.deepEqual(mergeTraffic(r, hubble), hubble);
  assert.equal(mergeTraffic(hubble, sample(81, 1)).history.length, 1);
});
test("distinguish denied, mixed, unmodelled and dropped-only events", () => {
  const flows = [1, 2, 3, 4, 5, 6].map((port) => ({
    edge: edge(port),
    tracked: 0,
    forwarded: port === 2 ? 0 : 1,
    dropped: port === 2 ? 1 : 0,
  }));
  const traffic = { flows, outside: [{ count: 4 }, { count: 7 }] };
  const rows = flows.map(({ edge }) => ({
    edge,
    before: {
      allowed: edge.port === 3 ? 0 : 1,
      denied: [3, 4].includes(edge.port) ? 1 : 0,
      unknown: edge.port === 5 ? 1 : 0,
    },
  }));
  const report = reviewTraffic([edge(1), edge(2), edge(7)], traffic, { rows });
  assert.deepEqual(report.findings.map((f) => [f.flow.edge.port, f.category]), [
    [3, "conflict"],
    [2, "drops"],
    [4, "partial"],
    [6, "missing"],
    [5, "unknown"],
  ]);
  assert.deepEqual(report.unobserved, [edge(2), edge(7)]);
  assert.equal(report.outside, 11);
  assert.equal(
    reviewTraffic([], traffic).findings.some((f) => f.category === "missing"),
    false,
  );
});
test("impact flags only losses for observed, non-drop traffic", () => {
  const observations = evidence(sample(10, 1));
  const expected = { edge: edge(8090), lost: 1 };
  assert.deepEqual(
    atRisk({ rows: [expected, { edge: edge(443), lost: 2 }] }, observations),
    [expected],
  );
  assert.deepEqual(
    atRisk({ rows: [{ edge: edge(8090), lost: 0 }] }, observations),
    [],
  );
});

test("search unobserved links beyond the first page by multiple terms", () => {
  const links = Array.from({ length: 101 }, (_, i) => edge(8000 + i));
  assert.deepEqual(filterLinks(links, "  API web   8100/tcp "), [links[100]]);
  assert.deepEqual(filterLinks(links, "web udp"), []);
  assert.deepEqual(filterLinks(links, "  "), links);
});
