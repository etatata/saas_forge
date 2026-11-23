import test from "node:test"
import assert from "node:assert/strict"

import { getMessages } from "../lib/messages.ts"

test("messages resolve both supported locales and default unknown locales", () => {
  assert.equal(getMessages("en-US").signIn, "Sign in")
  assert.equal(getMessages("zh-CN").signIn, "登录")
  assert.equal(getMessages("fr-FR").signIn, "登录")
})
