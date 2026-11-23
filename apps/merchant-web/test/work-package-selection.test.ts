import assert from "node:assert/strict"
import test from "node:test"

const { workPackageItem } = await import("../../../packages/api-client/src/works.ts")

test("builds a fixed package selection from one exact work version", () => {
  const item = workPackageItem({
    taskId: "task-1",
    workVersionId: "version-1",
    file: { fileId: "file-1", fileVersionId: "file-version-1", sha256: "a".repeat(64) },
  })
  assert.deepEqual(item, {
    taskId: "task-1",
    workVersionId: "version-1",
    fileId: "file-1",
    fileVersionId: "file-version-1",
    sha256: "a".repeat(64),
  })
})

test("does not add a work version without an exact output file", () => {
  assert.equal(workPackageItem({ taskId: "task-1", workVersionId: "version-1" }), null)
})
