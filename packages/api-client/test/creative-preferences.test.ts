import assert from "node:assert/strict"
import { test } from "node:test"
import { evaluatePreferences } from "../src/creative-preferences.ts"

const matrix = {
  supported: { aspectRatio: ["auto", "16:9", "9:16"], duration: ["smart_duration", "6s"], resolution: ["auto", "720p"] },
  recommended: { aspectRatio: "9:16", duration: "6s", resolution: "720p" },
  combinations: [{ aspectRatio: "9:16", duration: "6s", resolution: "720p" }, { aspectRatio: "16:9", duration: "6s", resolution: "720p" }],
}

test("prompt specification wins over defaults without creating a conflict", () => {
  const result = evaluatePreferences({ prompt: "做一条 16:9 的视频", explicit: {}, matrix })
  assert.equal(result.preferences.aspectRatio, "16:9")
  assert.equal(result.candidates.duration, "smart_duration")
  assert.deepEqual(result.conflicts, [])
})

test("explicit preference conflict requires confirmation and never silently degrades", () => {
  const result = evaluatePreferences({ prompt: "做一条 16:9 的视频", explicit: { aspectRatio: "9:16" }, matrix })
  assert.equal(result.preferences.aspectRatio, "9:16")
  assert.equal(result.requiresConfirmation, true)
  assert.equal(result.conflicts[0]?.field, "aspectRatio")
})

test("unsupported values remain visible as a blocked combination", () => {
  const result = evaluatePreferences({ prompt: "做一条 4:3 的视频", explicit: {}, matrix })
  assert.equal(result.preferences.aspectRatio, "4:3")
  assert.equal(result.requiresConfirmation, true)
  assert.match(result.conflicts[0]?.message ?? "", /不支持/)
})
