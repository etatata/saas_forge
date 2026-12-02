import assert from "node:assert/strict"
import test from "node:test"
import { legacyLocalePath, localeAuthPath, localeOAuthCallbackPath, safeReturnTo } from "../lib/locale-auth.ts"

test("localeAuthPath keeps supported locale and return path", () => {
  assert.equal(localeAuthPath("en-US", "login", "/en-US/app"), "/en-US/login?returnTo=%2Fen-US%2Fapp")
})

test("localeAuthPath falls back to English and drops unsafe return path", () => {
  assert.equal(localeAuthPath("fr-FR", "register", "https://evil.example"), "/en-US/register")
})

test("legacyLocalePath preserves invitation token and safe return path", () => {
  assert.equal(legacyLocalePath("register", { token: "invite-1", returnTo: "/zh-CN/app" }), "/en-US/register?token=invite-1&returnTo=%2Fzh-CN%2Fapp")
})

test("localeOAuthCallbackPath keeps a safe return path", () => {
  assert.equal(localeOAuthCallbackPath("en-US", "/en-US/app"), "/en-US/oauth/callback?returnTo=%2Fen-US%2Fapp")
})

test("auth and OAuth URL builders share the browser's same-origin return path boundary", () => {
  const safe = "/files/details?label=a%2Fb#part-2"
  assert.equal(safeReturnTo(safe), safe)
  assert.equal(new URL(localeOAuthCallbackPath("en-US", safe), "https://user.example").searchParams.get("returnTo"), safe)
  for (const value of ["//outside.example/", "/\\outside.example", "/\t/outside.example"]) {
    assert.equal(localeAuthPath("en-US", "login", value), "/en-US/login")
    assert.equal(localeOAuthCallbackPath("en-US", value), "/en-US/oauth/callback")
    assert.equal(safeReturnTo(value), "")
  }
})
