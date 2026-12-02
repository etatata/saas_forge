import assert from "node:assert/strict"
import test from "node:test"
import { readFileSync } from "node:fs"

import {
  localeForPathname,
  localeRequestHeader,
  requestHeadersForPathname,
  resolveDocumentLocale,
} from "../lib/i18n.ts"
import { adminLocaleMetadata, adminPageMetadata } from "../lib/admin-metadata.ts"

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8")

test("request locale parsing covers user and admin canonical paths", () => {
  assert.equal(localeForPathname("/en-US/pricing"), "en-US")
  assert.equal(localeForPathname("/en-US/admin/users"), "en-US")
  assert.equal(localeForPathname("/zh-CN/admin/users"), "zh-CN")
  assert.equal(localeForPathname("/login"), "en-US")
})

test("proxy request headers overwrite client locale values with the path locale", () => {
  const incoming = new Headers([[localeRequestHeader, "en-US"]])
  const forwarded = requestHeadersForPathname("/zh-CN/admin/users", incoming)
  assert.equal(forwarded.get(localeRequestHeader), "zh-CN")
})

test("document locale accepts trusted values and falls back to en-US", () => {
  assert.equal(resolveDocumentLocale("en-US"), "en-US")
  assert.equal(resolveDocumentLocale("fr-FR"), "en-US")
  assert.equal(resolveDocumentLocale(null), "en-US")
})

test("admin metadata is localized and always noindex", () => {
  const en = adminLocaleMetadata("en-US")
  const zh = adminLocaleMetadata("zh-CN")
  assert.deepEqual(en.title, { default: "SaaSForge Admin", template: "%s · SaaSForge Admin" })
  assert.deepEqual(zh.title, { default: "SaaSForge 后台", template: "%s · SaaSForge 后台" })
  assert.equal(en.description, "SaaSForge administration console")
  assert.equal(zh.description, "SaaSForge 运营管理后台")
  assert.deepEqual(en.robots, { index: false, follow: false })
  assert.deepEqual(zh.robots, { index: false, follow: false })
  assert.deepEqual(en.alternates, {
    canonical: "/en-US/admin",
    languages: { "zh-CN": "/zh-CN/admin", "en-US": "/en-US/admin" },
  })
})

test("locale metadata and HTML language are wired through the request boundary", () => {
  const root = read("app/layout.tsx")
  const robots = read("app/robots.ts")
  const proxy = read("proxy.ts")
  const adminLayout = read("app/[locale]/(admin)/admin/layout.tsx")
  assert.match(root, /localeRequestHeader/)
  assert.match(root, /lang=\{locale\}/)
  assert.match(proxy, /requestHeadersForPathname/)
  assert.match(adminLayout, /generateMetadata/)
  assert.match(adminLayout, /adminLocaleMetadata/)
  assert.match(robots, /zh-CN\/admin/)
  assert.match(robots, /en-US\/admin/)
})

test("admin page metadata keeps locale alternates on deep routes", async () => {
  const metadata = await adminPageMetadata("users", "users")({ params: Promise.resolve({ locale: "en-US" }) })
  assert.deepEqual(metadata.alternates, {
    canonical: "/en-US/admin/users",
    languages: { "zh-CN": "/zh-CN/admin/users", "en-US": "/en-US/admin/users" },
  })
})
