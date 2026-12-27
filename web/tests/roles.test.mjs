import { test } from "node:test";
import assert from "node:assert/strict";
import { roleIcon } from "../src/roles.ts";

test("inferred roles use distinct icons", () => {
  for (const [role, icon] of [
    ["Бэкенд", "backend"], ["Фронтенд", "frontend"], ["API", "api"],
    ["База данных", "database"], ["PostgreSQL", "database"], ["MongoDB", "database"],
  ]) {
    assert.equal(roleIcon({profile: {role, status: "supported"}}), icon);
  }
  assert.equal(roleIcon({title:"Redis ?", profile:{role:"Redis", status:"likely"}}), "cache");
  assert.equal(roleIcon({title:"Спорная роль", profile:{status:"conflict"}, activity:"Клиент"}), "workload");
  assert.equal(roleIcon({title:"Сервер", activity:"Сервер"}), "workload");
  assert.equal(roleIcon({title:"Клиент", activity:"Клиент"}), "client");
});
