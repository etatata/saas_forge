import assert from "node:assert/strict"
import { test } from "node:test"
import { contentSecurityPolicy, routeRequest, surfaceHosts } from "../lib/surface.ts"

const hosts = surfaceHosts({ MERCHANT_ORIGIN: "https://merchant.example.test", ADMIN_ORIGIN: "https://admin.example.test" })

test("each host serves only its own console and API", () => {
  assert.deepEqual(routeRequest("merchant.example.test", "/w/abc/assets", hosts), { kind: "allow", surface: "merchant" })
  assert.deepEqual(routeRequest("merchant.example.test", "/api/v1/auth/session", hosts), { kind: "allow", surface: "merchant" })
  assert.deepEqual(routeRequest("admin.example.test", "/admin/login", hosts), { kind: "allow", surface: "admin" })
  assert.deepEqual(routeRequest("admin.example.test", "/api/v1/admin/auth/session", hosts), { kind: "allow", surface: "admin" })
  for (const path of ["/admin/workspaces", "/admin/users", "/admin/admins", "/admin/activate", "/api/v1/admin/workspaces", "/api/v1/admin/merchant-users/u1", "/api/v1/admin/admins"]) {
    assert.deepEqual(routeRequest("admin.example.test", path, hosts), { kind: "allow", surface: "admin" }, path)
  }
  for (const path of ["/admin", "/admin/login", "/admin/activate", "/admin/workspaces", "/api/v1/admin/auth/session", "/api/v1/admin", "/api/v1/admin/workspaces", "/api/v1/admin/merchant-users", "/api/v1/admin/admins"]) {
    assert.deepEqual(routeRequest("merchant.example.test", path, hosts), { kind: "reject" }, path)
  }
  for (const path of ["/login", "/spaces", "/w/abc", "/api/v1/auth/session", "/api/v1/workspaces", "/administrator"]) {
    assert.deepEqual(routeRequest("admin.example.test", path, hosts), { kind: "reject" }, path)
  }
})

test("admin root opens the admin console and shared build assets stay available", () => {
  assert.deepEqual(routeRequest("admin.example.test", "/", hosts), { kind: "redirect", location: "/admin" })
  assert.deepEqual(routeRequest("admin.example.test", "/_next/static/chunk.js", hosts), { kind: "allow", surface: "admin" })
  assert.deepEqual(routeRequest("merchant.example.test", "/favicon.ico", hosts), { kind: "allow", surface: "merchant" })
})

test("unknown, missing or port-mismatched hosts are rejected", () => {
  assert.deepEqual(routeRequest("evil.example.test", "/login", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest(null, "/login", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest("merchant.example.test:8443", "/login", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest("MERCHANT.example.test", "/login", hosts), { kind: "allow", surface: "merchant" })
})

test("local defaults use two loopback hostnames on one dev server", () => {
  const local = surfaceHosts({})
  assert.deepEqual(local, { merchant: "localhost:3000", admin: "admin.localhost:3000" })
  assert.deepEqual(routeRequest("admin.localhost:3000", "/admin", local), { kind: "allow", surface: "admin" })
})

test("origins sharing a hostname cannot be split by rewrites and are refused", () => {
  assert.throws(() => surfaceHosts({ MERCHANT_ORIGIN: "http://localhost:3000", ADMIN_ORIGIN: "http://localhost:3001" }))
  assert.throws(() => surfaceHosts({ MERCHANT_ORIGIN: "http://localhost:3000/app", ADMIN_ORIGIN: "http://admin.localhost:3000" }))
})

test("admin policy is stricter than merchant policy", () => {
  const admin = contentSecurityPolicy("admin", "n0nce", false)
  const merchant = contentSecurityPolicy("merchant", "n0nce", false)
  assert.match(admin, /script-src 'self' 'nonce-n0nce' 'strict-dynamic';/)
  assert.match(admin, /frame-ancestors 'none'/)
  assert.match(admin, /media-src 'none'/)
  assert.doesNotMatch(admin, /blob:/)
  assert.match(merchant, /media-src 'self' blob:/)
  assert.match(merchant, /frame-ancestors 'self'/)
  assert.doesNotMatch(merchant, /unsafe-eval/)
  assert.match(contentSecurityPolicy("merchant", "n0nce", true), /'unsafe-eval'/)
})
