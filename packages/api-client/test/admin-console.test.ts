import assert from "node:assert/strict"
import { test } from "node:test"
import { AuthError, type AuthSession } from "../src/auth.ts"
import { AdminSessionBoundary } from "../src/admin-boundary.ts"
import { adminConsoleAPI, completeAdminActivation, consoleSections, consoleNavigationGroups, runWithStepUp, startAdminActivation } from "../src/admin-console.ts"

type Call = { url: string; init?: RequestInit }
function mockFetch(handler: (url: string, init?: RequestInit) => Response) {
  const calls: Call[] = []
  const original = globalThis.fetch
  globalThis.fetch = async (input, init) => { const url = String(input); calls.push({ url, init }); return handler(url, init) }
  return { calls, restore: () => { globalThis.fetch = original } }
}

test("user queries are read from the admin host with origin referrer and bound search", async () => {
  const mock = mockFetch(() => Response.json({ items: [], pageInfo: { nextCursor: null } }))
  try {
    await adminConsoleAPI.users("owner@example.com", "next", new AbortController().signal)
    await adminConsoleAPI.workspaces("", null, new AbortController().signal)
  } finally { mock.restore() }
  assert.equal(mock.calls[0].url, "/api/v1/admin/users?limit=20&q=owner%40example.com&cursor=next")
  assert.equal(mock.calls[0].init?.method, "GET")
  assert.equal(mock.calls[0].init?.referrerPolicy, "origin")
  assert.equal(mock.calls[0].init?.credentials, "same-origin")
  assert.equal(mock.calls[1].url, "/api/v1/admin/workspaces?limit=20")
})

test("payment console keeps payment and refund actions on separate admin endpoints", async () => {
  const mock = mockFetch(url => url.endsWith("/csrf") ? Response.json({ csrfToken: "admin-csrf" }) : Response.json({ id: "order-1", status: "paid" }))
  try {
    await adminConsoleAPI.paymentOrder("order-1", new AbortController().signal)
    await adminConsoleAPI.workspacePaymentOrders("workspace-1", new AbortController().signal)
    await adminConsoleAPI.refund("refund-1", new AbortController().signal)
    await adminConsoleAPI.reissuePayment("order-1")
    await adminConsoleAPI.approveRefund("refund-1", true)
    await adminConsoleAPI.recordRefundResult("refund-1", { providerRefundId: "provider-1", refundedMinor: 4900, success: true })
  } finally { mock.restore() }
  assert.deepEqual(mock.calls.map(call => call.url), [
    "/api/v1/admin/payment-orders/order-1",
    "/api/v1/admin/workspaces/workspace-1/payment-orders",
    "/api/v1/admin/refunds/refund-1",
    "/api/v1/admin/auth/csrf",
    "/api/v1/admin/payment-orders/order-1/reissue",
    "/api/v1/admin/auth/csrf",
    "/api/v1/admin/refunds/refund-1/approve",
    "/api/v1/admin/auth/csrf",
    "/api/v1/admin/refunds/refund-1/result",
  ])
  assert.deepEqual(JSON.parse(String(mock.calls[6].init?.body)), { approved: true })
  assert.deepEqual(JSON.parse(String(mock.calls[8].init?.body)), { providerRefundId: "provider-1", refundedMinor: 4900, success: true })
})

test("high-risk writes use the admin CSRF token and send the audit reason", async () => {
  const mock = mockFetch(url => url.endsWith("/csrf") ? Response.json({ csrfToken: "admin-csrf" }) : Response.json({ id: "u1", status: "disabled" }))
  try {
    await adminConsoleAPI.setUserStatus("u1", true, "违规", new AbortController().signal)
    await adminConsoleAPI.restrictWorkspace("w1", false, "核实", new AbortController().signal)
    await adminConsoleAPI.setPermissions("a1", ["user.read"], "调整", new AbortController().signal)
    await adminConsoleAPI.provision("new@example.com", ["user.read"], "入职", new AbortController().signal)
  } finally { mock.restore() }
  const writes = mock.calls.filter(call => !call.url.endsWith("/csrf"))
  assert.deepEqual(mock.calls.filter(call => call.url.endsWith("/csrf")).map(call => call.url), Array(4).fill("/api/v1/admin/auth/csrf"))
  assert.deepEqual(writes.map(call => call.url), ["/api/v1/admin/users/u1/disable", "/api/v1/admin/workspaces/w1/unrestrict", "/api/v1/admin/admins/a1/permissions", "/api/v1/admin/admins"])
  assert.equal((writes[0].init?.headers as Record<string, string>)["X-CSRF-Token"], "admin-csrf")
  assert.deepEqual(JSON.parse(String(writes[0].init?.body)), { reason: "违规" })
  assert.deepEqual(JSON.parse(String(writes[2].init?.body)), { permissions: ["user.read"], reason: "调整" })
  assert.deepEqual(JSON.parse(String(writes[3].init?.body)), { email: "new@example.com", permissions: ["user.read"], reason: "入职" })
})

test("activation exchanges the emailed token without a session", async () => {
  const mock = mockFetch(url => url.endsWith("/csrf") ? Response.json({ csrfToken: "admin-csrf" }) : url.endsWith("/start") ? Response.json({ email: "new@example.com", secret: "SECRET", otpauthUri: "otpauth://totp/x" }) : new Response(null, { status: 204 }))
  try {
    const enrollment = await startAdminActivation("t".repeat(43))
    assert.equal(enrollment.secret, "SECRET")
    await completeAdminActivation("t".repeat(43), "a-long-passphrase", "123456")
  } finally { mock.restore() }
  const writes = mock.calls.filter(call => !call.url.endsWith("/csrf"))
  assert.deepEqual(writes.map(call => call.url), ["/api/v1/admin/auth/activation/start", "/api/v1/admin/auth/activation/complete"])
  assert.deepEqual(JSON.parse(String(writes[1].init?.body)), { token: "t".repeat(43), newPassword: "a-long-passphrase", code: "123456" })
})

test("console errors keep their codes and readable Chinese messages", async () => {
  const mock = mockFetch(url => url.endsWith("/csrf") ? Response.json({ csrfToken: "admin-csrf" }) : Response.json({ code: "LAST_ADMIN_MANAGER_REQUIRED" }, { status: 409 }))
  try {
    await assert.rejects(adminConsoleAPI.setAdminStatus("a1", true, "离职", new AbortController().signal), (error: unknown) => error instanceof AuthError && error.code === "LAST_ADMIN_MANAGER_REQUIRED" && /admin\.manage/.test(error.message))
  } finally { mock.restore() }
  assert.match(new AuthError("WORKSPACE_RESTRICTED").message, /空间已被平台限制/)
  assert.match(new AuthError("ADMIN_SELF_CHANGE_FORBIDDEN").message, /自己/)
})

test("step-up retries the action once after a successful reauthentication", async () => {
  let attempts = 0
  let prompts = 0
  const result = await runWithStepUp(async () => { attempts++; if (attempts === 1) throw new AuthError("REAUTHENTICATION_REQUIRED"); return "done" }, async () => { prompts++; return true })
  assert.equal(result, "done"); assert.equal(attempts, 2); assert.equal(prompts, 1)
  attempts = 0
  await assert.rejects(runWithStepUp(async () => { attempts++; throw new AuthError("REAUTHENTICATION_REQUIRED") }, async () => false), (error: unknown) => error instanceof AuthError && error.code === "REAUTHENTICATION_REQUIRED")
  assert.equal(attempts, 1)
  await assert.rejects(runWithStepUp(async () => { throw new AuthError("FORBIDDEN") }, async () => { throw new Error("must not prompt") }), (error: unknown) => error instanceof AuthError && error.code === "FORBIDDEN")
})

test("navigation shows only sections the current admin holds", () => {
  assert.deepEqual(consoleSections(["user.read"]).map(section => section.href), ["/admin", "/admin/workspaces", "/admin/users"])
  assert.deepEqual(consoleSections(["admin.manage"]).map(section => section.href), ["/admin", "/admin/admins"])
  assert.deepEqual(consoleSections(["payment.read"]).map(section => section.href), ["/admin", "/admin/orders", "/admin/refunds"])
  assert.deepEqual(consoleSections(["refund.approve"]).map(section => section.href), ["/admin"])
  assert.deepEqual(consoleSections([]).map(section => section.href), ["/admin"])
  assert.deepEqual(consoleSections(["user.manage"]).map(section => section.href), ["/admin"])
})

test("generic admin navigation excludes retired vertical product entries", () => {
  const paths = consoleSections(["content.read", "video_task.read", "ai_call.read"]).map(section => section.href)
  assert.equal(paths.some(path => ["/admin/system-assets", "/admin/video-tasks", "/admin/skills"].includes(path)), false)
})

test("admin session boundary exposes the current permissions", async () => {
  const session: AuthSession = { userId: "a1", email: "a1@example.test", identityDomain: "admin", permissions: ["user.read"], expiresAt: "2026-11-08T00:00:00Z", reauthenticatedAt: null }
  const guard = new AdminSessionBoundary({ async session() { return session } })
  await guard.check()
  assert.deepEqual(guard.snapshot().permissions, ["user.read"])
})

test("navigation classifies catalog and account entries without changing their permission gates", () => {
  assert.deepEqual(consoleSections(["catalog.read", "user.read", "operation.read"]).map(section => [section.href, section.group]), [
    ["/admin", null],
    ["/admin/workspaces", "accounts"],
    ["/admin/users", "accounts"],
    ["/admin/capabilities", "ai"],
    ["/admin/providers", "ai"],
    ["/admin/operating-parameters", "settings"],
  ])
})

test("grouped navigation hides empty and unauthorized groups and retains the overview separately", () => {
  assert.deepEqual(consoleNavigationGroups([]), [])
  assert.deepEqual(consoleNavigationGroups(["user.manage"]), [])
  const groups = consoleNavigationGroups(["operation.read", "user.read"])
  assert.deepEqual(groups.map(group => group.id), ["accounts", "settings"])
  assert.deepEqual(groups.flatMap(group => group.items.map(item => item.href)), ["/admin/workspaces", "/admin/users", "/admin/operating-parameters"])
  const catalog = consoleNavigationGroups(["catalog.read"])
  assert.deepEqual(catalog.map(group => group.id), ["ai"])
  assert.notEqual(catalog[0].items[0].available, false)
})
