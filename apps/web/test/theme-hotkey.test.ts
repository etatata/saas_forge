import assert from "node:assert/strict"
import test from "node:test"

import { matchesThemeHotkey } from "../lib/theme-hotkey.ts"

test("theme hotkey ignores keyboard events without a key", () => {
  assert.equal(matchesThemeHotkey({ key: undefined }), false)
})

test("theme hotkey matches an unmodified D key", () => {
  assert.equal(matchesThemeHotkey({ key: "D" }), true)
  assert.equal(matchesThemeHotkey({ key: "d", ctrlKey: true }), false)
})
