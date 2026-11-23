import assert from "node:assert/strict"
import { test } from "node:test"
import { workInspectionPlaybackURL, type WorkInspectionView } from "../src/works.ts"

test("inspection playback keeps the precise review purpose and file", () => {
  const view: WorkInspectionView = {
    taskId: "task", workVersionId: "work", file: { fileId: "file", fileVersionId: "version", sha256: "a".repeat(64) },
    specDigest: "b".repeat(64), durationMs: 30000, status: "ready", playbackRequestable: true,
    window: { startMs: 0, endMs: 18250, full: false }, evidence: [],
  }
  const url = new URL(workInspectionPlaybackURL("workspace", "project", view), "https://merchant.test")
  assert.equal(url.pathname, "/api/v1/workspaces/workspace/projects/project/works/work/file")
  assert.deepEqual(Object.fromEntries(url.searchParams), { ...view.file, taskId: "task", purpose: "review_playback" })
  assert.equal(url.hash, "#t=0,18.25")

  const short = { ...view, durationMs: 6000, window: { startMs: 0, endMs: 6000, full: true } }
  assert.equal(new URL(workInspectionPlaybackURL("workspace", "project", short), url).hash, "")
  assert.throws(() => workInspectionPlaybackURL("workspace", "project", { ...view, playbackRequestable: false }), { code: "FORBIDDEN" })
})
