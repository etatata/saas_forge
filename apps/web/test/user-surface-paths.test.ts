import assert from "node:assert/strict"
import test from "node:test"
import { userAppPath, userWorkspacePath } from "../lib/user-surface.ts"

test("userAppPath keeps supported locale in the console entry", () => {
  assert.equal(userAppPath("en-US"), "/en-US/app")
  assert.equal(userAppPath("fr-FR"), "/en-US/app")
})

test("userWorkspacePath encodes workspace identifiers under the locale console", () => {
  assert.equal(userWorkspacePath("en-US", "space/one", "settings/team"), "/en-US/app/workspaces/space%2Fone/settings/team")
})

test("userWorkspacePath covers the account, billing and notification page-plan routes", () => {
  assert.equal(userAppPath("zh-CN") + "/account", "/zh-CN/app/account")
  assert.equal(userWorkspacePath("zh-CN", "space", "billing"), "/zh-CN/app/workspaces/space/billing")
  assert.equal(userWorkspacePath("zh-CN", "space", "notifications"), "/zh-CN/app/workspaces/space/notifications")
})

test("userWorkspacePath covers the canonical console resource routes", () => {
  assert.equal(userWorkspacePath("en-US", "space", "credits"), "/en-US/app/workspaces/space/credits")
  assert.equal(userWorkspacePath("en-US", "space", "ai"), "/en-US/app/workspaces/space/ai")
  assert.equal(userWorkspacePath("en-US", "space", "ai/runs"), "/en-US/app/workspaces/space/ai/runs")
})
