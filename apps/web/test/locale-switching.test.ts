import assert from "node:assert/strict"
import test from "node:test"

import { localeSwitchPath } from "../lib/locale-auth.ts"

test("locale switching replaces only the first locale segment and preserves repeated page queries", () => {
  const query = new URLSearchParams([["tag", "launch"], ["tag", "featured"], ["page", "2"]])
  assert.equal(localeSwitchPath("/zh-CN/blog/launch", "en-US", query), "/en-US/blog/launch?tag=launch&tag=featured&page=2")
  assert.equal(localeSwitchPath("/zh-CN/app/workspaces/acme/settings/team", "en-US", new URLSearchParams()), "/en-US/app/workspaces/acme/settings/team")
})

test("locale switching keeps auth tokens and rewrites a safe returnTo locale", () => {
  const query = new URLSearchParams([
    ["token", "invite+a/b"],
    ["returnTo", "/zh-CN/app/workspaces/acme?tab=team"],
    ["unknown", "drop-me"],
  ])
  assert.equal(
    localeSwitchPath("/zh-CN/register", "en-US", query),
    "/en-US/register?token=invite%2Ba%2Fb&returnTo=%2Fen-US%2Fapp%2Fworkspaces%2Facme%3Ftab%3Dteam",
  )
})

test("locale switching drops unsafe auth returns and refuses to move an OAuth callback", () => {
  const query = new URLSearchParams([["token", "reset-1"], ["returnTo", "https://evil.example/app"]])
  assert.equal(localeSwitchPath("/zh-CN/reset-password", "en-US", query), "/en-US/reset-password?token=reset-1")
  assert.equal(localeSwitchPath("/zh-CN/verify-email", "en-US", new URLSearchParams([["returnTo", "//evil.example/app"]])), "/en-US/verify-email")
  assert.equal(localeSwitchPath("/en-US/oauth/callback", "zh-CN", new URLSearchParams("code=one&state=two")), null)
})

test("locale switching validates the target locale and supports a single enabled locale", () => {
  assert.equal(localeSwitchPath("/zh-CN/pricing", "fr-FR", new URLSearchParams()), "/zh-CN/pricing")
  assert.equal(localeSwitchPath("/zh-CN/pricing", "en-US", new URLSearchParams(), ["zh-CN"]), null)
})
