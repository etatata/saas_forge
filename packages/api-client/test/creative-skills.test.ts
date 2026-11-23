import assert from "node:assert/strict"
import { test } from "node:test"
import { creativeSkillsAPI } from "../src/creative-skills.ts"

test("creative skill search is workspace scoped and favorite uses merchant CSRF", async () => {
  const calls: { url: string; init?: RequestInit }[] = []
  const original = globalThis.fetch
  globalThis.fetch = async (input, init) => {
    const url = String(input)
    calls.push({ url, init })
    if (url.endsWith("/csrf")) return Response.json({ csrfToken: "merchant-csrf" })
    if (init?.method === "POST") return Response.json({ favorited: true })
    return Response.json([{ id: "s/1", code: "marketing", versionId: "v1", version: 1, workflow: "marketing_video", name: "营销视频", description: "卖点视频", favorite: false, available: true }])
  }
  try {
    const result = await creativeSkillsAPI.search("w/1", "营销")
    assert.equal(result[0].code, "marketing")
    await creativeSkillsAPI.favorite("w/1", "s/1")
  } finally { globalThis.fetch = original }
  assert.equal(calls[0].url, "/api/v1/workspaces/w%2F1/creative-skills?q=%E8%90%A5%E9%94%80")
  const write = calls.find(call => call.init?.method === "POST")!
  assert.equal(write.url, "/api/v1/workspaces/w%2F1/creative-skills/s%2F1/favorite")
  assert.equal(write.init?.method, "POST")
  assert.equal((write.init?.headers as Record<string, string>)["X-CSRF-Token"], "merchant-csrf")
})
