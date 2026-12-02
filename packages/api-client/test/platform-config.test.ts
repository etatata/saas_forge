import assert from "node:assert/strict"
import test from "node:test"
import { platformConfigAPI } from "../src/platform-config.ts"

test("provider overview fills a missing item list from known providers", async () => {
  const originalFetch = globalThis.fetch
  globalThis.fetch = async () => Response.json({ providers: ["openrouter"] })
  try {
    const overview = await platformConfigAPI.providers()
    assert.deepEqual(overview.items, [{
      provider: "openrouter",
      namespace: "ai-openrouter",
      source: "unconfigured",
      revision: 0,
      probeStatus: "untested",
    }])
  } finally {
    globalThis.fetch = originalFetch
  }
})

test("provider overview preserves complete responses and unknown provider keys", async () => {
  const originalFetch = globalThis.fetch
  const response = {
    providers: ["future-provider", "openrouter"],
    items: [{
      provider: "openrouter",
      namespace: "ai-openrouter",
      source: "database",
      revision: 4,
      probeStatus: "passed",
    }],
  }
  globalThis.fetch = async () => Response.json(response)
  try {
    const overview = await platformConfigAPI.providers()
    assert.deepEqual(overview, response)
  } finally {
    globalThis.fetch = originalFetch
  }
})

test("provider overview ignores prototype keys when filling missing items", async () => {
  const originalFetch = globalThis.fetch
  globalThis.fetch = async () => Response.json({ providers: ["constructor", "toString"] })
  try {
    const overview = await platformConfigAPI.providers()
    assert.deepEqual(overview.items, [])
  } finally {
    globalThis.fetch = originalFetch
  }
})
