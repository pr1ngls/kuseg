import { test } from "node:test";
import assert from "node:assert/strict";
import { recognize } from "../src/discovery.ts";
import { parseInput } from "../src/yaml.ts";

test("only the base image name is sent for recognition", () => {
  const docs = parseInput(`kind: Pod
spec:
  containers:
    - image: private.invalid:5000/acme/postgres:16@sha256:secret
`);
  assert.equal(docs[0].spec.containers[0].image, "postgres");
  assert.doesNotMatch(JSON.stringify(docs), /private|acme|secret/);
});

test("traffic identifies roles without creating graph edges or trusting drops", () => {
  const graph = { nodes: ["web", "api", "db", "other"].map(id => ({ id })), edges: [] };
  const flow = (from, to, tracked, forwarded) => ({
    edge: {from, to, port: 8080, protocol: "TCP"}, tracked, forwarded, dropped: 1,
  });
  const result = recognize(graph, {db: {role:"PostgreSQL", status:"likely"}}, {
    flows: [flow("web","api",1,0), flow("api","db",0,1), flow("other","api",0,0)],
  });
  assert.equal(result.get("web").title, "Клиент");
  assert.equal(result.get("api").title, "Клиент и сервер");
  assert.equal(result.get("db").activity, "Сервер");
  assert.equal(result.get("db").title, "PostgreSQL ?");
  assert.equal(result.get("other").title, "Роль неизвестна");
  assert.deepEqual(graph.edges, []);
});
