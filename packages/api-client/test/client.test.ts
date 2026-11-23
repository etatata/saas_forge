import assert from "node:assert/strict"
import test from "node:test"
import { createAPIClient } from "../src/index.ts"

// Removing no-store or forwarding credentials cross-origin would expose private session data.
test("session requests prohibit caching and use only same-origin credentials", async () => {
  let request: Request | undefined
  const client = createAPIClient({
    baseUrl: "https://merchant.example.test/api/v1",
    fetch: async (input: Request) => {
      request = input
      return Response.json({
        userId: "91b5e785-bf44-4cd6-8a7b-4291fbc99000",
        identityDomain: "merchant",
        permissions: [],
      })
    },
  })
  const result = await client.GET("/auth/session")
  assert.equal(request?.url, "https://merchant.example.test/api/v1/auth/session")
  assert.equal(request?.cache, "no-store")
  assert.equal(request?.credentials, "same-origin")
  assert.equal(result.data?.identityDomain, "merchant")
})

// Automatic retries can duplicate non-idempotent confirmation and payment operations.
test("failed requests preserve structured errors and are not retried", async () => {
  let attempts = 0
  const client = createAPIClient({
    baseUrl: "https://merchant.example.test/api/v1",
    fetch: async () => {
      attempts++
      return Response.json({
        code: "UNAUTHENTICATED",
        messageKey: "auth.required",
        params: {},
        details: [],
        requestId: "request-1",
      }, { status: 401 })
    },
  })
  const result = await client.GET("/auth/session")
  assert.equal(attempts, 1)
  assert.equal(result.error?.code, "UNAUTHENTICATED")
  assert.equal(result.error?.requestId, "request-1")
  assert.equal(result.response.status, 401)
})
