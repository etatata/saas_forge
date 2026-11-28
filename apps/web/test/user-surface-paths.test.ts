import assert from "node:assert/strict"
import test from "node:test"
import { userAppPath, userWorkspacePath } from "../lib/user-surface.ts"

test("userAppPath keeps supported locale in the console entry", () => {
  assert.equal(userAppPath("en-US"), "/en-US/app")
  assert.equal(userAppPath("fr-FR"), "/zh-CN/app")
})

test("userWorkspacePath encodes workspace identifiers under the locale console", () => {
  assert.equal(userWorkspacePath("en-US", "space/one", "settings/team"), "/en-US/app/workspaces/space%2Fone/settings/team")
})
