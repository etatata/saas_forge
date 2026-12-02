import assert from "node:assert/strict"
import test from "node:test"
import { readdirSync } from "node:fs"

import { adminLocalePath, legacyAdminPath, legacyAdminRedirect, parseAdminLocalePath } from "../lib/admin-locale.ts"
import { routeRequest, surfaceHosts } from "../lib/surface.ts"

const hosts = surfaceHosts({ USER_ORIGIN: "https://user.example.test", ADMIN_ORIGIN: "https://admin.example.test" })

test("admin locale paths accept supported locales and preserve deep routes", () => {
  assert.deepEqual(parseAdminLocalePath("/en-US/admin/ai-calls/attempt-1"), {
    locale: "en-US",
    pathname: "/en-US/admin/ai-calls/attempt-1",
  })
  assert.equal(adminLocalePath("zh-CN", "/users"), "/zh-CN/admin/users")
  assert.equal(parseAdminLocalePath("/fr-FR/admin/users"), null)
})

test("legacy admin paths use en-US and preserve safe query parameters", () => {
  const query = new URLSearchParams([
    ["token", "invite 1"],
    ["returnTo", "/zh-CN/admin/users?status=active"],
    ["filter", "pending"],
    ["filter", "needs-review"],
  ])
  assert.equal(
    legacyAdminPath("/admin/login", query),
    "/en-US/admin/login?token=invite+1&returnTo=%2Fzh-CN%2Fadmin%2Fusers%3Fstatus%3Dactive&filter=pending&filter=needs-review",
  )
})

test("legacy returnTo keeps the locale when the old target is the localized admin root", () => {
  const query = new URLSearchParams([["returnTo", "/admin/en-US"]])
  assert.equal(legacyAdminPath("/admin/login", query), "/en-US/admin/login?returnTo=%2Fen-US%2Fadmin")
})

test("legacy admin paths drop unsafe returnTo values and keep token encoding", () => {
  const query = new URLSearchParams([
    ["token", "a+b/c"],
    ["returnTo", "https://evil.example/admin"],
    ["returnTo", "//evil.example/admin"],
  ])
  assert.equal(legacyAdminPath("/admin/activate", query), "/en-US/admin/activate?token=a%2Bb%2Fc")
})

test("admin surface redirects legacy pages but keeps API and canonical locale boundaries", () => {
  assert.deepEqual(routeRequest("admin.example.test", "/admin/login", hosts, new URLSearchParams("token=t1&returnTo=%2Fadmin%2Fusers")), {
    kind: "redirect",
    location: "/en-US/admin/login?token=t1&returnTo=%2Fen-US%2Fadmin%2Fusers",
  })
  assert.deepEqual(routeRequest("admin.example.test", "/en-US/admin/users", hosts), { kind: "allow", surface: "admin" })
  assert.deepEqual(routeRequest("admin.example.test", "/admin/fr-FR/users", hosts), { kind: "reject" })
  assert.deepEqual(routeRequest("admin.example.test", "/api/v1/admin/auth/session", hosts), { kind: "allow", surface: "admin" })
  assert.deepEqual(routeRequest("user.example.test", "/en-US/admin/users", hosts), { kind: "reject" })
})

test("admin host root and legacy pages redirect permanently to the canonical locale", () => {
  assert.deepEqual(routeRequest("admin.example.test", "/", hosts), { kind: "redirect", location: "/en-US/admin" })
  assert.deepEqual(routeRequest("admin.example.test", "/admin", hosts), { kind: "redirect", location: "/en-US/admin" })
  assert.deepEqual(routeRequest("admin.example.test", "/admin/en-US/users", hosts, new URLSearchParams("filter=active")), {
    kind: "redirect",
    location: "/en-US/admin/users?filter=active",
  })
  assert.deepEqual(legacyAdminRedirect("/admin/login", new URLSearchParams("token=invite-1&returnTo=%2Fadmin%2Fusers")), {
    status: 308,
    location: "/en-US/admin/login?token=invite-1&returnTo=%2Fen-US%2Fadmin%2Fusers",
  })
})

test("return paths stay inside the admin UI, including after URL normalization", () => {
  for (const target of ["/en-US/app", "/api/v1/admin/auth/session", "/admin/../elsewhere"]) {
    const path = legacyAdminPath("/admin/login", new URLSearchParams({ returnTo: target }))
    assert.equal(path, "/en-US/admin/login")
  }
})

test("every canonical App Router page accepts locale-first URLs and redirects legacy URLs", () => {
  for (const group of ["(auth)", "(console)"]) {
    const root = new URL(`../app/[locale]/(admin)/admin/${group}/`, import.meta.url)
    for (const file of readdirSync(root, { recursive: true, encoding: "utf8" })) {
      if (file !== "page.tsx" && !file.endsWith("/page.tsx")) continue
      const suffix = file.replace(/(?:^|\/)page\.tsx$/, "").replace("[id]", "attempt%2B1")
      const path = suffix ? `/admin/${suffix}` : "/admin"
      const query = new URLSearchParams("filter=one&filter=two&callWorkspaceId=space-1")
      const location = adminLocalePath("en-US", suffix) + "?" + query
      assert.deepEqual(routeRequest(hosts.admin, path, hosts, query), { kind: "redirect", location }, path)
      assert.deepEqual(routeRequest(hosts.user, path, hosts, query), { kind: "reject" }, path)
      assert.deepEqual(routeRequest(hosts.admin, adminLocalePath("zh-CN", suffix), hosts), { kind: "allow", surface: "admin" })
    }
  }
})

test("unregistered locale segments cannot enter the admin page tree", () => {
  for (const locale of ["fr", "fr-FR", "es-419", "zh-Hant-TW"]) {
    assert.deepEqual(routeRequest(hosts.admin, `/${locale}/admin/users`, hosts), { kind: "reject" })
    assert.deepEqual(routeRequest(hosts.admin, `/admin/${locale}/users`, hosts), { kind: "reject" })
  }
})
