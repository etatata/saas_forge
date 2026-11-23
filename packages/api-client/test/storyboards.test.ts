import assert from "node:assert/strict"
import { test } from "node:test"
import { storyboardAPI } from "../src/storyboards.ts"

test("storyboard writes expected revision and confirms through merchant CSRF", async () => {
  const calls: { url: string; init?: RequestInit }[] = []
  const original = globalThis.fetch
  globalThis.fetch = async (input, init) => {
    const url = String(input); calls.push({ url, init })
    if (url.endsWith("/csrf")) return Response.json({ csrfToken: "csrf" })
    if (init?.method === "POST") return new Response(null, { status: 204 })
    return Response.json({ id: "b", workspaceId: "w", projectRef: "p", revision: 1, confirmed: false, content: { shots: [] } })
  }
  try {
    await storyboardAPI.save("w", "p", { expectedRevision: "0", content: { shots: [] } })
    await storyboardAPI.confirm("w", "p", "b")
  } finally { globalThis.fetch = original }
  const save = calls.find(call => call.url.endsWith("/storyboard") && call.init?.method === "PUT")!
  assert.equal(save.url, "/api/v1/workspaces/w/projects/p/storyboard")
  assert.equal((save.init?.body as string).includes('"expectedRevision":"0"'), true)
  assert.equal(calls.at(-1)?.url, "/api/v1/workspaces/w/projects/p/storyboard/b/confirm")
  assert.equal((calls.at(-1)?.init?.headers as Record<string, string>)['X-CSRF-Token'], "csrf")
})
