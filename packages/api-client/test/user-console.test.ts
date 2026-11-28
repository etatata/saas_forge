import assert from "node:assert/strict"
import test from "node:test"
import { getUserSubscription, listUserAIRuns, listUserCatalogSkills, readUserCredits } from "../src/user-console.ts"

test("user console client uses workspace-scoped canonical routes", async () => {
  const original = globalThis.fetch
  const calls: string[] = []
  globalThis.fetch = async (input) => {
    calls.push(String(input))
    return Response.json({ workspaceId: "space/one", items: [], nextCursor: null })
  }
  try {
    await listUserCatalogSkills("space/one", "cursor/1")
    await listUserAIRuns("space/one", "cursor/2")
    await readUserCredits("space/one", "cursor/3")
    await getUserSubscription("space/one")
    assert.deepEqual(calls, [
      "/api/v1/workspaces/space%2Fone/catalog/skills?cursor=cursor%2F1",
      "/api/v1/workspaces/space%2Fone/ai/runs?cursor=cursor%2F2",
      "/api/v1/workspaces/space%2Fone/credits?cursor=cursor%2F3",
      "/api/v1/workspaces/space%2Fone/subscription",
    ])
  } finally {
    globalThis.fetch = original
  }
})

test("user console client omits empty cursors", async () => {
  const original = globalThis.fetch
  const calls: string[] = []
  globalThis.fetch = async (input) => {
    calls.push(String(input))
    return Response.json({ items: [], nextCursor: null })
  }
  try {
    await listUserCatalogSkills("space", "")
    await listUserAIRuns("space", "")
    await readUserCredits("space", "")
    assert.deepEqual(calls, [
      "/api/v1/workspaces/space/catalog/skills",
      "/api/v1/workspaces/space/ai/runs",
      "/api/v1/workspaces/space/credits",
    ])
  } finally {
    globalThis.fetch = original
  }
})
