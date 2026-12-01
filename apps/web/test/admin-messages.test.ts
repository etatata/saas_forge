import assert from "node:assert/strict"
import test from "node:test"

import { adminErrorMessage, formatAdminMessage, getAdminMessage, getAdminMessages } from "../lib/admin-messages.ts"

test("admin message catalogs cover navigation, permissions and stable error codes in both locales", () => {
  const zh = getAdminMessages("zh-CN")
  const en = getAdminMessages("en-US")
  assert.equal(zh.navigation.groups.accounts, "用户与账号")
  assert.equal(en.navigation.groups.accounts, "Accounts")
  assert.equal(zh.permissions["user.read"], "用户查询")
  assert.equal(en.permissions["user.read"], "User lookup")
  assert.equal(adminErrorMessage("zh-CN", "FORBIDDEN"), "当前账号没有此操作权限。")
  assert.equal(adminErrorMessage("en-US", "FORBIDDEN"), "This account is not allowed to perform this action.")
  assert.equal(getAdminMessage("en-US", "permissions.user.read"), "User lookup")
})

test("admin message lookup falls back for unsupported locales, unknown codes and missing parameters", () => {
  assert.deepEqual(getAdminMessages("fr-FR"), getAdminMessages("zh-CN"))
  assert.equal(adminErrorMessage("en-US", "UNKNOWN_CODE"), "The operation could not be completed.")
  assert.equal(formatAdminMessage("{name} needs {name} approval", { name: "Rina" }), "Rina needs Rina approval")
  assert.equal(formatAdminMessage("Missing {value}", {}), "Missing {value}")
})

test("flat error and common keys resolve through the same lookup used by the provider", () => {
  for (const locale of ["zh-CN", "en-US"]) {
    assert.equal(getAdminMessage(locale, "errors.FORBIDDEN"), adminErrorMessage(locale, "FORBIDDEN"))
    assert.equal(getAdminMessage(locale, "common.retry"), getAdminMessages(locale).common.retry)
  }
})

test("localized content publishing copy exists in both supported locales", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    assert.notEqual(getAdminMessage(locale, "business.content.locale"), "business.content.locale")
    assert.notEqual(getAdminMessage(locale, "business.content.seoTitle"), "business.content.seoTitle")
    assert.notEqual(getAdminMessage(locale, "business.content.publish"), "business.content.publish")
    assert.notEqual(getAdminMessage(locale, "business.content.archive"), "business.content.archive")
  }
})
