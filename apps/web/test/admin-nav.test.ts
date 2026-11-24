import test from "node:test"
import assert from "node:assert/strict"

import { adminNavigation } from "../lib/admin-nav.ts"

test("admin navigation is permission aware", () => {
  assert.equal(adminNavigation("support").some((item) => item.href === "/admin/billing"), false)
  assert.equal(adminNavigation("admin").some((item) => item.href === "/admin/billing"), true)
})
