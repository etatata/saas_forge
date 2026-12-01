import test from "node:test"
import assert from "node:assert/strict"

import { loadMessages } from "../i18n/request.ts"

test("next-intl messages resolve both supported locales", async () => {
  const en = await loadMessages("en-US") as any
  const zh = await loadMessages("zh-CN") as any
  assert.equal(en.auth.signIn, "Sign in")
  assert.equal(zh.auth.signIn, "登录")
})
