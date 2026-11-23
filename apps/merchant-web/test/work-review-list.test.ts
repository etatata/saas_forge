import assert from "node:assert/strict"
import test from "node:test"
import { workTaskLabel } from "../components/creative/work-review-label.ts"

test("labels batch review entries with their stable variant identity", () => {
  assert.equal(workTaskLabel({ taskKind: "variant", variantKey: "summer" }), "批量变体 · summer")
  assert.equal(workTaskLabel({ taskKind: "batch_parent", variantKey: "" }), "批量父任务")
  assert.equal(workTaskLabel({ taskKind: "single", variantKey: "" }), "单片")
})
