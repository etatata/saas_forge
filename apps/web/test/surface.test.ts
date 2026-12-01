import assert from "node:assert/strict"
import { test } from "node:test"
import { contentSecurityPolicy, routeRequest, surfaceHosts } from "../lib/surface.ts"

const hosts = surfaceHosts({ USER_ORIGIN: "https://user.example.test", ADMIN_ORIGIN: "https://admin.example.test" })

test("each host serves only its own console and API", () => {
  assert.deepEqual(routeRequest("user.example.test", "/w/abc/assets", hosts), { kind: "allow", surface: "user" })
  assert.deepEqual(routeRequest("user.example.test", "/api/v1/auth/session", hosts), { kind: "allow", surface: "user" })
  assert.deepEqual(routeRequest("admin.example.test", "/admin/login", hosts), { kind: "redirect", location: "/zh-CN/admin/login" })
  assert.deepEqual(routeRequest("admin.example.test", "/api/v1/admin/auth/session", hosts), { kind: "allow", surface: "admin" })
  for (const path of ["/zh-CN/admin/workspaces", "/en-US/admin/users", "/zh-CN/admin/admins", "/en-US/admin/activate", "/api/v1/admin/workspaces", "/api/v1/admin/users/u1", "/api/v1/admin/admins"]) {
    assert.deepEqual(routeRequest("admin.example.test", path, hosts), { kind: "allow", surface: "admin" }, path)
  }
  for (const path of ["/admin", "/admin/login", "/admin/activate", "/admin/workspaces", "/api/v1/admin/auth/session", "/api/v1/admin", "/api/v1/admin/workspaces", "/api/v1/admin/users", "/api/v1/admin/admins"]) {
    assert.deepEqual(routeRequest("user.example.test", path, hosts), { kind: "reject" }, path)
  }
  for (const path of ["/login", "/spaces", "/w/abc", "/api/v1/auth/session", "/api/v1/workspaces", "/administrator"]) {
    assert.deepEqual(routeRequest("admin.example.test", path, hosts), { kind: "reject" }, path)
  }
})

test("admin root opens the admin console and shared build assets stay available", () => {
  assert.deepEqual(routeRequest("admin.example.test", "/", hosts), { kind: "redirect", location: "/zh-CN/admin" })
  assert.deepEqual(routeRequest("admin.example.test", "/_next/static/chunk.js", hosts), { kind: "allow", surface: "admin" })
  assert.deepEqual(routeRequest("user.example.test", "/favicon.ico", hosts), { kind: "allow", surface: "user" })
})

test("unknown, missing or port-mismatched hosts are rejected", () => {
  assert.deepEqual(routeRequest("evil.example.test", "/login", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest(null, "/login", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest("user.example.test:8443", "/login", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest("USER.example.test", "/login", hosts), { kind: "allow", surface: "user" })
})

test("local defaults use two loopback hostnames on one dev server", () => {
  const local = surfaceHosts({})
  assert.deepEqual(local, { user: "localhost:3000", admin: "admin.localhost:3000" })
  assert.deepEqual(routeRequest("admin.localhost:3000", "/admin", local), { kind: "redirect", location: "/zh-CN/admin" })
})

test("origins sharing a hostname cannot be split by rewrites and are refused", () => {
  assert.throws(() => surfaceHosts({ USER_ORIGIN: "http://localhost:3000", ADMIN_ORIGIN: "http://localhost:3001" }))
  assert.throws(() => surfaceHosts({ USER_ORIGIN: "http://localhost:3000/app", ADMIN_ORIGIN: "http://admin.localhost:3000" }))
})

test("admin policy is stricter than user policy", () => {
  const admin = contentSecurityPolicy("admin", "n0nce", false)
  const user = contentSecurityPolicy("user", "n0nce", false)
  assert.match(admin, /script-src 'self' 'nonce-n0nce' 'strict-dynamic';/)
  assert.match(admin, /frame-ancestors 'none'/)
  assert.match(admin, /media-src 'none'/)
  assert.doesNotMatch(admin, /blob:/)
  assert.match(user, /media-src 'self' blob:/)
  assert.match(user, /frame-ancestors 'self'/)
  assert.doesNotMatch(user, /unsafe-eval/)
  assert.match(contentSecurityPolicy("user", "n0nce", true), /'unsafe-eval'/)
})

test("only exact configured file origins reach user media and connections",()=>{
  const allowed="https://files.example.test,http://127.0.0.1:8123,https://*.example.test,https://bad.test/path,file:///tmp"
  const policy=contentSecurityPolicy("user","n0nce",true,allowed)
  for (const directive of ["connect-src","img-src","media-src"]) {
    const value=policy.split("; ").find(x=>x.startsWith(directive))!
    assert.ok(value.includes("https://files.example.test") && value.includes("http://127.0.0.1:8123"))
  }
  assert.doesNotMatch(policy,/\*\.example|bad\.test|file:\/\//)
  assert.doesNotMatch(contentSecurityPolicy("user","n",false,allowed),/127\.0\.0\.1/)
  assert.doesNotMatch(contentSecurityPolicy("admin","n",true,allowed),/files\.example|127\.0\.0\.1/)
})
