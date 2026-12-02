import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const source = readFileSync(new URL("../components/admin/admin-shell.tsx", import.meta.url), "utf8")

test("admin shell defines a keyboard-safe mobile navigation boundary", () => {
  assert.match(source, /aria-controls=\"admin-mobile-navigation\"/)
  assert.match(source, /aria-expanded=\{mobileOpen\}/)
  assert.match(source, /event\.key === \"Escape\"/)
  assert.match(source, /menuButton\.current\?\.focus\(\)/)
  assert.match(source, /id=\"admin-mobile-navigation\"/)
  assert.match(source, /min-h-11/)
  assert.doesNotMatch(source, /max-h-40/)
})
