import { test } from "node:test";
import assert from "node:assert/strict";
import { inventory, parseInput } from "../src/yaml.ts";
import {
  allowedEdges,
  minimalPolicy,
  scenarios,
  status,
} from "../src/reach.ts";

test("local inventory keeps policies and destination ports without env, annotations or host ports", () => {
  const model = inventory(parseInput(`kind: Deployment
metadata: {name: api}
spec:
  template:
    metadata: {labels: {app: api}}
    spec:
      containers:
        - ports: [{name: http, containerPort: 8090, hostPort: 9090}]
          env: [{name: URL, value: 'http://private'}]
---
kind: NetworkPolicy
metadata: {name: lockdown, annotations: {owner: private}}
spec: {podSelector: {}}
`));
  assert.equal(model.pods[0].node, "default/Deployment/api");
  assert.deepEqual(model.pods[0].ports, [{
    name: "http",
    protocol: "TCP",
    containerPort: 8090,
  }]);
  assert.equal(model.policies[0].metadata.namespace, "default");
  assert.deepEqual(model.policies[0].spec.podSelector, {});
  assert.doesNotMatch(JSON.stringify(model), /private|9090/);
  assert.throws(() =>
    parseInput(
      "kind: NetworkPolicy\nmetadata: {name: typo}\nspec: {podSelector: {}, ingres: []}",
    )
  );
});
test("BFS filter excludes partial, unknown and missing replica pairs", () => {
  const counts = [
    { allowed: 3, denied: 0, unknown: 0 },
    { allowed: 2, denied: 1, unknown: 0 },
    { allowed: 1, denied: 0, unknown: 1 },
    { allowed: 0, denied: 0, unknown: 0 },
    { allowed: 0, denied: 1, unknown: 0 },
  ];
  assert.deepEqual(counts.map(status), [
    "Разрешено",
    "Частично",
    "Неизвестно",
    "Неизвестно",
    "Запрещено",
  ]);
  const edges = counts.map((_, i) => ({
    from: "a",
    to: "b",
    protocol: "TCP",
    port: 80 + i,
  }));
  assert.deepEqual(
    allowedEdges(edges, {
      rows: edges.map((edge, i) => ({ edge, after: counts[i] })),
    }),
    [edges[0]],
  );
  assert.deepEqual(scenarios({ edges: [edges[0]] }, edges).edges, edges);
  assert.deepEqual(
    minimalPolicy({
      metadata: { name: "x", namespace: "ns", resourceVersion: "2" },
      spec: null,
    }),
    { metadata: { name: "x", namespace: "ns" }, spec: null },
  );
});
