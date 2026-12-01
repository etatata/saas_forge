import assert from "node:assert/strict"
import test from "node:test"

import { adminTranslate } from "./admin-intl-provider.ts"

test("business admin messages cover users, workspaces and admins in both locales", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    assert.notEqual(adminTranslate(locale, "business.users.title"), "business.users.title")
    assert.notEqual(adminTranslate(locale, "business.workspaces.title"), "business.workspaces.title")
    assert.notEqual(adminTranslate(locale, "business.admins.title"), "business.admins.title")
    assert.notEqual(adminTranslate(locale, "common.loadMore"), "common.loadMore")
  }
  assert.equal(adminTranslate("en-US", "business.users.title"), "User accounts")
  assert.equal(adminTranslate("en-US", "business.admins.title"), "Admin accounts")
})
