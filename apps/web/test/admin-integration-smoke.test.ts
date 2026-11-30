import assert from "node:assert/strict"
import { existsSync, readFileSync } from "node:fs"
import test from "node:test"

import { AdminSessionBoundary } from "../../../packages/api-client/src/admin-boundary.ts"
import type { AuthSession } from "../../../packages/api-client/src/auth.ts"
import { consoleSections } from "../../../packages/api-client/src/admin-console.ts"
import { adminLocalePath, legacyAdminRedirect } from "../lib/admin-locale.ts"
import { routeRequest, surfaceHosts } from "../lib/surface.ts"
import { adminSmokePath, adminSmokeRoutes } from "./admin-smoke-fixtures.ts"

const root = new URL("../", import.meta.url)
const read = (path: string) => readFileSync(new URL(path, root), "utf8")
const hosts = surfaceHosts({ USER_ORIGIN: "https://user.example.test", ADMIN_ORIGIN: "https://admin.example.test" })
const session = (identityDomain: "user" | "admin", permissions: string[] = []): AuthSession => ({
  userId: "admin-1",
  email: "admin@example.test",
  identityDomain,
  permissions,
  expiresAt: "2026-11-30T00:00:00Z",
  reauthenticatedAt: null,
})

test("Admin smoke matrix resolves both locales across auth, overview, console and detail routes", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    for (const suffix of [...adminSmokeRoutes.auth, ...adminSmokeRoutes.console]) {
      assert.equal(adminSmokePath(locale, suffix), adminLocalePath(locale, suffix))
      assert.match(adminSmokePath(locale, suffix), new RegExp(`^/admin/${locale}(?:/|$)`))
    }
  }

  const login = read("app/admin/[locale]/(auth)/login/page.tsx")
  const activation = read("app/admin/[locale]/(auth)/activate/page.tsx")
  const reset = read("app/admin/[locale]/(auth)/reset-password/page.tsx")
  const verify = read("app/admin/[locale]/(auth)/verify-email/page.tsx")
  assert.match(login, /AuthPanel domain="admin" locale=\{locale\}/)
  assert.match(activation, /AdminActivation locale=\{locale\}/)
  assert.match(reset, /AuthPanel domain="admin" locale=\{locale\} mode="reset_password"/)
  assert.match(verify, /AuthPanel domain="admin" locale=\{locale\} mode="verify_email"/)
  assert.match(read("app/admin/[locale]/(console)/layout.tsx"), /AdminBoundary/)
  assert.match(read("app/admin/[locale]/(console)/page.tsx"), /AdminOverview/)
})
test("Admin smoke keeps deep query context and permanently redirects legacy URLs", () => {
  const query = new URLSearchParams([
    ["token", "invite 1"],
    ["returnTo", "/admin/en-US/ai-calls/attempt-1?callWorkspaceId=w1"],
    ["status", "active"],
    ["status", "pending"],
  ])
  assert.deepEqual(legacyAdminRedirect("/admin/login", query), {
    status: 308,
    location: "/admin/zh-CN/login?token=invite+1&returnTo=%2Fadmin%2Fen-US%2Fai-calls%2Fattempt-1%3FcallWorkspaceId%3Dw1&status=active&status=pending",
  })
  assert.deepEqual(legacyAdminRedirect("/admin/activate", new URLSearchParams("token=a%2Bb%2Fc&returnTo=https%3A%2F%2Fevil.example")), {
    status: 308,
    location: "/admin/zh-CN/activate?token=a%2Bb%2Fc",
  })

  const detail = read("app/admin/[locale]/(console)/ai-calls/[id]/page.tsx")
  assert.match(detail, /searchParams: Promise<CallSearchParams>/)
  assert.match(detail, /callWorkspaceId/)
  assert.match(detail, /returnCallList === "1"/)
  assert.match(detail, /costAsOf/)
  assert.match(detail, /costSnapshotId/)
  assert.match(detail, /costEventId/)
})

test("Admin host rejects user sessions and filters navigation by stable permissions", async () => {
  assert.deepEqual(routeRequest(hosts.admin, "/admin/en-US", hosts), { kind: "allow", surface: "admin" })
  assert.deepEqual(routeRequest(hosts.admin, "/api/v1/admin/auth/session", hosts), { kind: "allow", surface: "admin" })
  assert.deepEqual(routeRequest(hosts.user, "/admin/en-US", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest(hosts.user, "/api/v1/admin/auth/session", hosts), { kind: "reject" })
  assert.deepEqual(consoleSections(["user.read"]).map(section => section.href), ["/admin", "/admin/workspaces", "/admin/users"])
  assert.deepEqual(consoleSections(["admin.manage"]).map(section => section.href), ["/admin", "/admin/admins"])
  assert.deepEqual(consoleSections([]).map(section => section.href), ["/admin"])

  const user = new AdminSessionBoundary({ async session() { return session("user") } }, { locale: "en-US", pathname: "/admin/en-US/users?status=active" })
  await user.check()
  assert.equal(user.snapshot().status, "blocked")
  assert.equal(user.snapshot().destination, "/admin/en-US/login?returnTo=%2Fadmin%2Fen-US%2Fusers%3Fstatus%3Dactive")

  const admin = new AdminSessionBoundary({ async session() { return session("admin", ["user.read"]) } }, { locale: "zh-CN", pathname: "/admin/zh-CN/users" })
  await admin.check()
  assert.equal(admin.snapshot().status, "allowed")
  assert.deepEqual(admin.snapshot().permissions, ["user.read"])

  const sharedAdminSession = { async session() { return session("admin", ["user.read"]) } }
  const english = new AdminSessionBoundary(sharedAdminSession, { locale: "en-US", pathname: "/admin/en-US/users" })
  await english.check()
  assert.equal(english.snapshot().status, "allowed")
  assert.deepEqual(english.snapshot().permissions, ["user.read"])
})

test("retired admin consoles have no routes or navigation entries", () => {
  const links = consoleSections(["content.read", "content.configure", "operation.read"]).map(section => section.href)
  assert.ok(links.includes("/admin/design"))
  for (const slug of ["templates", "explore-content", "operating-parameters"]) {
    assert.ok(!links.some(href => href === `/admin/${slug}`))
    assert.deepEqual(routeRequest(hosts.admin, `/admin/${slug}`, hosts), { kind: "reject" })
    for (const group of ["(console)", "[locale]/(console)"]) {
      assert.equal(existsSync(new URL(`app/admin/${group}/${slug}/page.tsx`, root)), false)
    }
  }
})
