import assert from "node:assert/strict"
import test from "node:test"

import { adminLocaleMetadata } from "../lib/admin-metadata.ts"
import { adminLocalePath, legacyAdminPath, parseAdminLocalePath } from "../lib/admin-locale.ts"
import { routeRequest, surfaceHosts } from "../lib/surface.ts"

const hosts = surfaceHosts({ USER_ORIGIN: "https://user.example.test", ADMIN_ORIGIN: "https://admin.example.test" })

test("Admin helpers use a locale-first canonical path", () => {
  assert.equal(adminLocalePath("en-US", "users"), "/en-US/admin/users")
  assert.deepEqual(parseAdminLocalePath("/en-US/admin/users"), { locale: "en-US", pathname: "/en-US/admin/users" })
})

test("legacy Admin paths redirect to locale-first URLs with safe query parameters", () => {
  const query = new URLSearchParams({ token: "invite-1", returnTo: "/admin/en-US/users", filter: "active" })
  assert.equal(legacyAdminPath("/admin/login", query), "/en-US/admin/login?token=invite-1&returnTo=%2Fen-US%2Fadmin%2Fusers&filter=active")
  assert.deepEqual(routeRequest("admin.example.test", "/admin/en-US/users", hosts), { kind: "redirect", location: "/en-US/admin/users" })
  assert.deepEqual(routeRequest("admin.example.test", "/en-US/admin/users", hosts), { kind: "allow", surface: "admin" })
})

test("locale-first Admin pages stay isolated from the User Host", () => {
  assert.deepEqual(routeRequest("user.example.test", "/en-US/admin/users", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest("admin.example.test", "/api/v1/admin/users", hosts), { kind: "allow", surface: "admin" })
})

test("Admin metadata uses locale-first canonical URLs", () => {
  assert.deepEqual(adminLocaleMetadata("en-US").alternates, {
    canonical: "/en-US/admin",
    languages: { "zh-CN": "/zh-CN/admin", "en-US": "/en-US/admin" },
  })
})
