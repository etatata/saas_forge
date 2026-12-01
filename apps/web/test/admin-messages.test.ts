import assert from "node:assert/strict"
import test from "node:test"

import { adminTranslate } from "./admin-intl-provider.ts"

test("admin message namespaces cover navigation, permissions and stable error codes in both locales", () => {
  assert.equal(adminTranslate("zh-CN", "navigation.groups.accounts"), "用户与账号")
  assert.equal(adminTranslate("en-US", "navigation.groups.accounts"), "Accounts")
  assert.equal(adminTranslate("zh-CN", "permissions.user.read"), "用户查询")
  assert.equal(adminTranslate("en-US", "permissions.user.read"), "User lookup")
  assert.equal(adminTranslate("zh-CN", "errors.FORBIDDEN"), "当前账号没有此操作权限。")
  assert.equal(adminTranslate("en-US", "errors.FORBIDDEN"), "This account is not allowed to perform this action.")
})

test("admin message keys resolve through the next-intl namespace", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    assert.notEqual(adminTranslate(locale, "errors.FORBIDDEN"), "errors.FORBIDDEN")
    assert.notEqual(adminTranslate(locale, "common.retry"), "common.retry")
    assert.notEqual(adminTranslate(locale, "business.content.slug"), "business.content.slug")
    assert.notEqual(adminTranslate(locale, "business.content.seoTitle"), "business.content.seoTitle")
    assert.notEqual(adminTranslate(locale, "business.content.publish"), "business.content.publish")
    assert.notEqual(adminTranslate(locale, "business.content.archive"), "business.content.archive")
  }
})
