import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const source = readFileSync(new URL("../components/admin/admin-overview.tsx", import.meta.url), "utf8")

test("admin overview uses semantic theme tokens and reduced-motion feedback", () => {
  for (const token of ["bg-card", "text-card-foreground", "text-muted-foreground", "border-destructive", "focus-visible:ring-ring"]) {
    assert.match(source, new RegExp(token.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")))
  }
  assert.match(source, /motion-safe:transition-colors/)
  assert.match(source, /motion-reduce:transition-none/)
  assert.doesNotMatch(source, /(?:bg|text|border)-(?:yellow|amber)-\d+/)
})
