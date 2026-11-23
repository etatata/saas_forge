import test from "node:test"
import assert from "node:assert/strict"

import { resolveLocale } from "../lib/i18n.ts"

test("unsupported locales fall back to zh-CN", () => {
  assert.equal(resolveLocale("fr-FR"), "zh-CN")
  assert.equal(resolveLocale("en-US"), "en-US")
})
