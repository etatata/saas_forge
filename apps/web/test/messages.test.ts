import test from "node:test"
import assert from "node:assert/strict"

import { loadMessages } from "../i18n/request.ts"

test("next-intl messages resolve both supported locales", async () => {
  const en = await loadMessages("en-US") as { auth: { signIn: string } }
  const zh = await loadMessages("zh-CN") as { auth: { signIn: string } }
  assert.equal(en.auth.signIn, "Sign in")
  assert.equal(zh.auth.signIn, "登录")
})
