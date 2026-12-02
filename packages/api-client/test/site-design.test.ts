import assert from "node:assert/strict"
import test from "node:test"

import { readPublicSiteDesign } from "../src/site-design.ts"

test("public site design requests default to English", async () => {
  let requested = ""
  const response = new Response(JSON.stringify({ locale: "en-US", theme_key: "saasforge-default", template_key: "default", version: 1 }), { status: 200, headers: { "content-type": "application/json" } })
  const originalFetch = globalThis.fetch
  globalThis.fetch = (async (input) => {
    requested = String(input)
    return response
  }) as typeof fetch
  let result
  try {
    result = await readPublicSiteDesign()
  } finally {
    globalThis.fetch = originalFetch
  }
  assert.equal(requested, "/api/v1/site-design?locale=en-US")
  assert.equal(result.locale, "en-US")
})
