import assert from "node:assert/strict"
import test from "node:test"

import { getAdminMessage } from "../lib/admin-messages.ts"

test("business admin messages cover users, workspaces and admins in both locales", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    assert.notEqual(getAdminMessage(locale, "business.users.title"), "business.users.title")
    assert.notEqual(getAdminMessage(locale, "business.workspaces.title"), "business.workspaces.title")
    assert.notEqual(getAdminMessage(locale, "business.admins.title"), "business.admins.title")
    assert.notEqual(getAdminMessage(locale, "common.loadMore"), "common.loadMore")
  }
  assert.equal(getAdminMessage("en-US", "business.users.title"), "User accounts")
  assert.equal(getAdminMessage("en-US", "business.admins.title"), "Admin accounts")
})
