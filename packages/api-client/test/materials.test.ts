import test from "node:test"
import assert from "node:assert/strict"
import { readMaterialPreview, uploadMaterialFile } from "../src/materials.ts"

test("a rejected media validation remains a failed upload outcome", async () => {
  const original = globalThis.fetch
  globalThis.fetch = async (input) => {
    const path = String(input)
    if (path.endsWith("/csrf")) return Response.json({ csrfToken: "local-test" })
    if (path.endsWith("/content")) return new Response(null, { status: 204 })
    if (path.endsWith("/complete")) return Response.json({ id: "upload-a", state: "rejected", failureCode: "MEDIA_INVALID" })
    return Response.json({ id: "upload-a", state: "awaiting_upload" }, { status: 201 })
  }
  try {
    await assert.rejects(uploadMaterialFile("space-a", new File(["invalid"], "broken.png", { type: "image/png" }), "intent-a"))
  } finally { globalThis.fetch = original }
})

test("private previews supply an origin referrer without sharing cached media", async () => {
  const original = globalThis.fetch
  globalThis.fetch = async (input, init) => {
    assert.equal(String(input), "/api/v1/workspaces/space-a/uploads/upload-a/preview?versionId=version-a")
    if (init?.referrerPolicy !== "origin" || init?.credentials !== "same-origin" || init?.cache !== "no-store") return Response.json({ code: "ORIGIN_REJECTED" }, { status: 403 })
    return new Response("private-media", { headers: { "Content-Type": "image/png" } })
  }
  try {
    const blob = await readMaterialPreview("space-a", { id: "upload-a", versionId: "version-a" }, new AbortController().signal)
    assert.equal(await blob.text(), "private-media")
    assert.equal(blob.type, "image/png")
  } finally { globalThis.fetch = original }
})
