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
  assert.equal(localeSwitchPath("/zh-CN/pricing", "fr-FR", new URLSearchParams()), "/en-US/pricing")
  assert.equal(localeSwitchPath("/zh-CN/pricing", "en-US", new URLSearchParams(), ["zh-CN"]), null)
})

test("join preserves only the invitation token and safe, localized return path", () => {
  const query = new URLSearchParams({ token: "invite+1", returnTo: "/zh-CN?tab=account#summary", unrelated: "drop" })
  assert.equal(localeSwitchPath("/zh-CN/join", "en-US", query), "/en-US/join?token=invite%2B1&returnTo=%2Fen-US%3Ftab%3Daccount%23summary")
})

test("locale root targets keep fragments, and ordinary pages keep repeated query values", () => {
  const page = new URLSearchParams([["tag", "a"], ["returnTo", "/en-US#summary"], ["tag", "b"]])
  assert.equal(localeSwitchPath("/en-US/blog/en-US", "zh-CN", page), "/zh-CN/blog/en-US?tag=a&returnTo=%2Fzh-CN%23summary&tag=b")
  assert.equal(localeSwitchPath("/en-US/app/workspaces/acme%2Fbeta", "zh-CN", new URLSearchParams({ returnTo: "/files/manual.pdf#page=2" })), "/zh-CN/app/workspaces/acme%2Fbeta?returnTo=%2Ffiles%2Fmanual.pdf%23page%3D2")
  assert.equal(localeSwitchPath("/en-US", "zh-CN", new URLSearchParams({ returnTo: "https://outside.example/" })), "/zh-CN")
})

test("unsupported and disabled locales never generate an unconfigured destination", () => {
  assert.equal(localeSwitchPath("/en-US", "xx-YY", new URLSearchParams(), ["xx-YY", "en-US"]), "/en-US")
  assert.equal(localeSwitchPath("/en-US", "en-US", new URLSearchParams(), []), null)
})
