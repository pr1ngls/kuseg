import { test } from "node:test";
import assert from "node:assert/strict";
import { parseAllDocuments } from "yaml";
import { parseInput, serialize } from "../src/yaml.ts";
import { changeEdges, changes, key, layout } from "../src/model.ts";

test("import reads multiple YAML documents without a bundled file", () => {
  const docs = parseInput(`kind: Pod
metadata: {name: client}
spec:
  containers:
    - env: [{name: DEST, value: 'http://api'}]
---
kind: Service
metadata: {name: api}
spec:
  selector: {app: api}
  ports: [{port: 80}]
`);
  assert.deepEqual(docs.map((d) => d.kind), ["Pod", "Service"]);
  assert.equal(docs[0].spec.containers[0].env[0].value, "http://api");
});
test("filter unrelated secrets and strip credentials", () => {
  const docs = parseInput(`kind: List
items:
 - kind: Secret
   data: {password: private}
 - kind: Pod
   spec:
     containers:
       - env:
           - {name: PASSWORD, value: private}
           - {name: DB, value: 'postgres://username:private@db:5432/private?private=true'}
`);
  assert.doesNotMatch(JSON.stringify(docs), /private|username/);
  assert.equal(docs[1].spec.containers[0].env[0].value, "postgres://db:5432");
  assert.throws(() => parseInput("kind: ["));
  assert.throws(() => parseInput("kind: Pod\nkind: Job"));
});
test("serialization preserves label strings", () => {
  const docs = [{ label: "true" }, { label: "0001" }];
  assert.deepEqual(
    parseAllDocuments(serialize(docs)).map((d) => d.toJS()),
    docs,
  );
});
test("edit, reverse, validate, remove without mutating the old graph", () => {
  const link = {
    from: "a",
    to: "b",
    protocol: "TCP",
    port: 80,
    origin: "manual",
  };
  const edges = changeEdges([], "", link);
  assert.throws(() => changeEdges(edges, "", link));
  assert.throws(() => changeEdges(edges, "", { ...link, port: 65536 }));
  const reverse = { ...link, from: "b", to: "a" };
  assert.deepEqual(changeEdges(edges, key(link), reverse), [reverse]);
  assert.deepEqual(changeEdges(edges, key(link)), []);
  assert.deepEqual(edges, [link]);
  assert.deepEqual(changes(edges, [reverse]), {
    added: [reverse],
    removed: [link],
  });
});
test("layout handles cycles and isolated nodes", () => {
  const nodes = ["a", "b", "c"].map((id) => ({ id }));
  const pos = layout({
    nodes,
    edges: [{ from: "a", to: "b" }, { from: "b", to: "a" }],
  });
  assert.equal(
    new Set(Object.values(pos).map((p) => JSON.stringify(p))).size,
    3,
  );
});
