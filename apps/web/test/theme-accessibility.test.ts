import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

import { DEFAULT_THEME_KEY, themeRegistry, validatePublishedTheme } from "../lib/design-system/theme-registry.ts"

test("the default theme satisfies publication accessibility metadata", () => {
  assert.deepEqual(validatePublishedTheme(themeRegistry[DEFAULT_THEME_KEY]), [])
})

test("global styles expose focus, disabled and reduced-motion rules", () => {
  const css = readFileSync(new URL("../app/globals.css", import.meta.url), "utf8")
  assert.match(css, /:focus-visible/)
  assert.match(css, /:disabled/)
  assert.match(css, /prefers-reduced-motion/)
})
