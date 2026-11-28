import assert from "node:assert/strict"
import test from "node:test"
import { legacyLocalePath, localeAuthPath, localeOAuthCallbackPath } from "../lib/locale-auth.ts"

test("localeAuthPath keeps supported locale and return path", () => {
  assert.equal(localeAuthPath("en-US", "login", "/en-US/app"), "/en-US/login?returnTo=%2Fen-US%2Fapp")
})

test("localeAuthPath falls back to zh-CN and drops unsafe return path", () => {
  assert.equal(localeAuthPath("fr-FR", "register", "https://evil.example"), "/zh-CN/register")
})

test("legacyLocalePath preserves invitation token and safe return path", () => {
  assert.equal(legacyLocalePath("register", { token: "invite-1", returnTo: "/zh-CN/app" }), "/zh-CN/register?token=invite-1&returnTo=%2Fzh-CN%2Fapp")
})

test("localeOAuthCallbackPath keeps a safe return path", () => {
  assert.equal(localeOAuthCallbackPath("en-US", "/en-US/app"), "/en-US/oauth/callback?returnTo=%2Fen-US%2Fapp")
})
