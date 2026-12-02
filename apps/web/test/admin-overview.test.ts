import assert from "node:assert/strict"
import test from "node:test"
import "./admin-render-hooks.ts"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { adminTranslate, withAdminIntl } from "./admin-intl-provider.ts"

const overview = await import("../components/admin/admin-overview.tsx")

test("overview metadata keeps destinations permission-scoped and locale-aware", () => {
  assert.deepEqual(overview.overviewSectionKeys, ["attention", "health", "recent"])
  assert.equal(overview.overviewDestinationHref("en-US", { key: "users", status: "ready", sectionKey: "users" }), "/en-US/admin/users")
  assert.equal(overview.overviewDestinationHref("zh-CN", { key: "users", status: "unavailable", sectionKey: "users" }), null)
  assert.equal(overview.overviewDestinationLabel("users", (key: string) => adminTranslate("en-US", key)), "User accounts")
})

test("overview sections render unavailable and empty states with retry affordance", () => {
  const html = renderToStaticMarkup(withAdminIntl("en-US", createElement(overview.AdminOverviewSection, {
    section: "health",
    items: [{ key: "operations", status: "unavailable" }],
    onRetry: () => {},
  })))
  assert.match(html, /System health/)
  assert.match(html, /Unavailable/)
  assert.match(html, /Retry/)

  const empty = renderToStaticMarkup(withAdminIntl("zh-CN", createElement(overview.AdminOverviewSection, {
    section: "recent",
    items: [],
    onRetry: () => {},
  })))
  assert.match(empty, /最近活动/)
  assert.match(empty, /暂无需要展示/)
})

test("overview status labels stay within the localized admin catalog", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    const translate = (key: string) => adminTranslate(locale, key)
    assert.notEqual(overview.overviewStatusLabel("ready", translate), "overview.status.ready")
    assert.notEqual(overview.overviewStatusLabel("unavailable", translate), "overview.status.unavailable")
    assert.notEqual(overview.overviewStatusLabel("error", translate), "overview.status.error")
  }
})
