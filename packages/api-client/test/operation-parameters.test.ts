import assert from "node:assert/strict"
import { test } from "node:test"
import { consoleSections, adminPermissionDefinitions } from "../src/admin-console.ts"
import { operationParametersAPI as api } from "../src/operation-parameters.ts"

test("operation parameter writes keep expected versions and reasons with admin CSRF", async () => {
  const original = globalThis.fetch
  const calls: { url: string; init?: RequestInit }[] = []
  globalThis.fetch = async (url, init) => {
    calls.push({ url: String(url), init })
    return Response.json(String(url).endsWith("/csrf") ? { csrfToken: "parameter-csrf" } : {})
  }
  try {
    await api.save("minimum_margin_ratio", { expectedVersion: "2", value: 0.3, reason: "调整" })
    await api.publish("minimum_margin_ratio", "3")
    await api.rollback("minimum_margin_ratio", "1", "3", "恢复")
  } finally { globalThis.fetch = original }
  const writes = calls.filter(c => !c.url.endsWith("/csrf"))
  assert.equal(writes.length, 3)
  assert.deepEqual(JSON.parse(String(writes[0].init?.body)), { expectedVersion: "2", value: 0.3, reason: "调整" })
  assert.equal(writes[1].url, "/api/v1/admin/operations/parameters/minimum_margin_ratio/versions/3/publish")
  assert.deepEqual(JSON.parse(String(writes[2].init?.body)), { expectedVersion: "3", reason: "恢复" })
  for (const c of writes) {
    assert.equal(c.init?.method, "POST")
    assert.equal(c.init?.credentials, "same-origin")
    assert.equal((c.init?.headers as Record<string, string>)["X-CSRF-Token"], "parameter-csrf")
  }
})

test("operation parameter navigation and reads require the read permission", async () => {
  assert.deepEqual(consoleSections(["operation.read"]).map(s => s.href), ["/admin", "/admin/operating-parameters"])
  assert.deepEqual(consoleSections(["finance.configure", "operation.configure"]).map(s => s.href), ["/admin"])
  assert.ok(adminPermissionDefinitions.includes("finance.configure"))
  const original = globalThis.fetch
  const calls: string[] = []
  globalThis.fetch = async url => { calls.push(String(url)); return Response.json([]) }
  try { await api.current(); await api.history("member_fee_limit_single") }
  finally { globalThis.fetch = original }
  assert.deepEqual(calls, ["/api/v1/admin/operations/parameters", "/api/v1/admin/operations/parameters/member_fee_limit_single/versions"])
})
