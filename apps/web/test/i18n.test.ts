import test from "node:test"
import assert from "node:assert/strict"

import { defaultLocale, resolveLocale } from "../lib/i18n.ts"

test("unsupported locales fall back to the English default", () => {
  assert.equal(defaultLocale, "en-US")
  assert.equal(resolveLocale("fr-FR"), "en-US")
  assert.equal(resolveLocale("en-US"), "en-US")
})
