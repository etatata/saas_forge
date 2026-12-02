import assert from "node:assert/strict"
import test from "node:test"
import "./admin-render-hooks.ts"
import { createElement, type ReactNode } from "react"
import { renderToStaticMarkup } from "react-dom/server"
import { adminTranslate, withAdminIntl } from "./admin-intl-provider.ts"

import { AuthError } from "../../../packages/api-client/src/auth.ts"

const { AdminShell } = await import("../components/admin/admin-shell.tsx")
const kit = await import("../components/admin/console-kit.tsx")

test("AdminShell renders English navigation and locale-aware account link", () => {
  const html = renderToStaticMarkup(withAdminIntl("en-US", createElement(AdminShell as unknown as (props: { email: string; permissions: readonly string[]; locale?: string }) => ReactNode, { email: "admin@example.test", permissions: ["user.read"], locale: "en-US" }, createElement("p", null, "content"))))
  assert.match(html, /Admin navigation/)
  assert.match(html, /Workspaces/)
  assert.match(html, /\/en-US\/admin\/login/)
  assert.match(html, /aria-controls="admin-mobile-navigation"/)
  assert.match(html, /aria-expanded="false"/)
  assert.doesNotMatch(html, /max-h-40/)
})

test("console kit maps admin errors, permissions and common states by locale", () => {
  const translate = (key: string) => adminTranslate("en-US", key)
  assert.equal(kit.errorMessage(new AuthError("FORBIDDEN"), "en-US", translate), "This account is not allowed to perform this action.")
  assert.equal(kit.permissionLabel("user.read", "en-US", translate), "User lookup")
  assert.match(kit.formatTime("2026-01-02T03:04:05Z", "en-US"), /2026/)
  assert.match(renderToStaticMarkup(withAdminIntl("en-US", createElement(kit.Forbidden, { permission: "user.read", locale: "en-US" }))), /User lookup/)
  const loadState = kit.LoadState as unknown as (props: { state: unknown; permission: string; locale?: string; onRetry: () => void }) => ReactNode
  assert.match(renderToStaticMarkup(withAdminIntl("en-US", createElement(loadState, { state: { status: "loading" }, permission: "user.read", locale: "en-US", onRetry: () => {} }, null))), /Loading/)
  assert.match(renderToStaticMarkup(withAdminIntl("en-US", createElement(loadState, { state: { status: "error", message: "network" }, permission: "user.read", locale: "en-US", onRetry: () => {} }, null))), /Retry/)
})


test("recoverable admin API errors explain the next step in each language", () => {
  for (const [locale, sourceHint, mailHint] of [
    ["en-US", /refresh.*credit sources/i, /mail.*contact/i],
    ["zh-CN", /刷新.*来源/, /邮件.*联系/],
  ] as const) {
    const translate = (key: string) => adminTranslate(locale, key)
    assert.match(kit.errorMessage(new AuthError("CREDIT_SOURCE_UNAVAILABLE"), locale, translate), sourceHint)
    assert.match(kit.errorMessage(new AuthError("EMAIL_DELIVERY_UNAVAILABLE"), locale, translate), mailHint)
  }
})
