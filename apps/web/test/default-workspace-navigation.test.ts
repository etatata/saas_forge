import assert from "node:assert/strict"
import { test } from "node:test"
import { authenticatedDestination } from "../lib/default-workspace-navigation.ts"

test("a same-locale deep link keeps query and fragment without resolving a default", async () => {
  const target = "/en-US/app/workspaces/other/billing?filter=a%2Fb#status"
  assert.equal(await authenticatedDestination("en-US", target, async () => { throw Error("unexpected lookup") }), target)
})

test("missing, foreign-locale, normalized cross-locale and external destinations resolve the session's workspace", async () => {
  for (const path of [null, "/zh-CN/app", "/en-US/../zh-CN/app", "//outside.example", "/outside-locales"]) {
    assert.equal(await authenticatedDestination("en-US", path, async () => "space+A"), "/en-US/app/workspaces/space%2BA/ai")
  }
})
