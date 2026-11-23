import assert from "node:assert/strict"
import test from "node:test"
import { evaluatePreferences } from "../src/creative-preferences.ts"

const matrix = {
  supported: { aspectRatio: ["auto", "9:16", "16:9"], duration: ["smart_duration", "6s", "10s"], resolution: ["auto", "720p", "1080p"] },
  recommended: { aspectRatio: "9:16", duration: "6s", resolution: "720p" },
  combinations: [{ aspectRatio: "9:16", duration: "6s", resolution: "720p" }, { aspectRatio: "16:9", duration: "6s", resolution: "720p" }, { aspectRatio: "16:9", duration: "10s", resolution: "1080p" }],
}

test("published combination check rejects a Cartesian product of individually supported values", () => {
  const result = evaluatePreferences({ prompt: "商品", explicit: { aspectRatio: "9:16", duration: "10s", resolution: "720p" }, matrix })
  assert.equal(result.canApply, false)
  assert.ok(result.conflicts.some(item => item.kind === "unsupported"))
})

test("Chinese description is recognized and is distinct from explicit and published sources", () => {
  const result = evaluatePreferences({ prompt: "生成6秒的16:9商品视频", explicit: {}, matrix })
  assert.equal(result.canApply, true)
  assert.equal(result.preferences.aspectRatio, "16:9")
  assert.equal(result.preferences.duration, "6s")
  assert.deepEqual(result.sources, { aspectRatio: "prompt", duration: "prompt", resolution: "recommended" })
})

test("only an exact conflict choice between two supported combinations can be acknowledged", () => {
  const input = { prompt: "生成16:9商品视频", explicit: { aspectRatio: "9:16" }, matrix }
  assert.equal(evaluatePreferences(input).canApply, false)
  assert.equal(evaluatePreferences({ ...input, resolutions: { aspectRatio: { described: "16:9", selected: "9:16" } } }).canApply, true)
  const unsupported = evaluatePreferences({ ...input, prompt: "生成4:3商品视频", resolutions: { aspectRatio: { described: "4:3", selected: "9:16" } } })
  assert.equal(unsupported.canApply, false)
  assert.ok(unsupported.conflicts.some(item => item.kind === "unsupported"))
})

test("missing support never falls back to example options", () => {
  const result = evaluatePreferences({ prompt: "商品", explicit: { resolution: "720p" } })
  assert.equal(result.canApply, false)
  assert.equal(result.supportKnown, false)
  assert.equal(result.preferences.resolution, "720p")
})
