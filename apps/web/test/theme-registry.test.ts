import assert from "node:assert/strict"
import test from "node:test"

import { DEFAULT_THEME_KEY, SEMANTIC_TOKEN_KEYS, resolveTheme, themeRegistry, validateThemeAccessibility, validateThemeManifest } from "../lib/design-system/theme-registry.ts"

test("theme registry contains complete light and dark semantic tokens", () => {
  for (const theme of Object.values(themeRegistry)) {
    assert.deepEqual(Object.keys(theme.tokens.light).sort(), [...SEMANTIC_TOKEN_KEYS].sort())
    assert.deepEqual(Object.keys(theme.tokens.dark).sort(), [...SEMANTIC_TOKEN_KEYS].sort())
    assert.deepEqual(validateThemeManifest(theme), [])
  }
})

test("unknown theme keys fall back to the default manifest", () => {
  assert.equal(resolveTheme("unknown").key, DEFAULT_THEME_KEY)
  assert.equal(resolveTheme(null).key, DEFAULT_THEME_KEY)
})

test("accessibility validation rejects weak focus and motion metadata", () => {
  const theme = themeRegistry[DEFAULT_THEME_KEY]
  assert.deepEqual(validateThemeAccessibility(theme), [])
  assert.ok(validateThemeAccessibility({ ...theme, accessibility: { ...theme.accessibility, minimumFocusContrast: 2 } }).some((error) => error.includes("focus contrast")))
  assert.ok(validateThemeAccessibility({ ...theme, accessibility: { ...theme.accessibility, reducedMotion: "unsupported" as never } }).some((error) => error.includes("reduced motion")))
})
