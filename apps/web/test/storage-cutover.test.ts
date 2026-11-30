import "./admin-render-hooks.ts"
import assert from "node:assert/strict"
import test from "node:test"
import { createElement } from "react"
import { renderToStaticMarkup } from "react-dom/server"
const { StorageFacts } = await import("../components/admin/storage-cutover.tsx")
test("operators can read phase, probe cleanup status and transfer counts in either language", () => {
  const status = {
    phase: "draining" as const,
    sourceRevision: 1,
    targetRevision: 2,
    pendingOperations: 3,
    pendingUploads: 4,
    probe: {
      revision: 2,
      status: "cleanup_failed" as const,
      expiresAt: "2026-11-30T12:00:00Z",
    },
  }
  for (const [locale, phase, probe] of [
    ["en-US", "Draining", "Cleanup failed"],
    ["zh-CN", "排空中", "清理失败"],
  ]) {
    const html = renderToStaticMarkup(
      createElement(StorageFacts, { locale, status })
    )
    assert.ok(html.includes(phase) && html.includes(probe))
    assert.match(html, />3</)
    assert.match(html, />4</)
  }
})
