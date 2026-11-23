import assert from "node:assert/strict"
import test from "node:test"
import { submitMarketingRequest } from "../src/marketing-requests.ts"
import { siteJSON } from "../src/auth.ts"

test("accepted marketing requests expose their recoverable receipt without automatic resubmission", async () => {
  const original = globalThis.fetch
  let submissions = 0
  const receipt = { workspaceId: "space", projectRef: "project", requestId: "request", videoTaskId: "task", projectRevision: "0", kind: "single", status: "awaiting_confirmation", createdAt: "2026-11-12T00:00:00Z" }
  globalThis.fetch = async (input, options) => {
    if (String(input).endsWith("/csrf")) return Response.json({ csrfToken: "synthetic-merchant-csrf" })
    submissions++
    assert.equal(new Headers(options?.headers).get("Idempotency-Key"), "recoverable-request")
    return Response.json(receipt, { status: 202 })
  }
  try {
    const result = await submitMarketingRequest("space", "project", { draftId: "main", revision: "1", licenseRegion: "CN" }, "recoverable-request")
    assert.deepEqual(result, receipt)
    assert.equal(submissions, 1)
  } finally {
    globalThis.fetch = original
  }
})

test("bodyless accepted responses retain the existing empty acknowledgement behavior", async () => {
  const transport: typeof fetch = async input => String(input).endsWith("/csrf") ? Response.json({ csrfToken: "synthetic-merchant-csrf" }) : new Response(null, { status: 202 })
  assert.equal(await siteJSON("merchant", "/api/v1/auth/email/request", "POST", {}, {}, undefined, transport), undefined)
})
