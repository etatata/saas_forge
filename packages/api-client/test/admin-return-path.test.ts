import assert from "node:assert/strict"
import test from "node:test"

import { safeAdminReturnTo } from "../src/admin-return-path.ts"

test("safe admin return paths accept both canonical and legacy same-origin forms", () => {
  for (const value of [
    "/zh-CN/admin/users?status=active",
    "/en-US/admin/ai-calls/attempt-1",
    "/admin/users?status=active",
    "/admin/en-US/users",
  ]) assert.equal(safeAdminReturnTo(value), true, value)
})

test("unsafe admin return paths reject external origins, traversal and non-admin surfaces", () => {
  for (const value of [
    "https://evil.example/admin",
    "//evil.example/admin",
    "/en-US/app",
    "/api/v1/admin/users",
    "/admin/../users",
    "/zh-CN/admin/../users",
    "/zh-CN/admin\\users",
  ]) assert.equal(safeAdminReturnTo(value), false, value)
})
