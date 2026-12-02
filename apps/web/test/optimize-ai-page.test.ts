import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import { resolveAppearance, themeRegistry } from "../lib/design-system/theme-registry.ts"

const consoleSource = readFileSync(new URL("../components/user-console/user-console.tsx", import.meta.url), "utf8")
const sidebarSource = readFileSync(new URL("../components/user-sidebar.tsx", import.meta.url), "utf8")
const buttonSource = readFileSync(new URL("../components/ui/button.tsx", import.meta.url), "utf8")
const globalsSource = readFileSync(new URL("../app/globals.css", import.meta.url), "utf8")

test("workspace page queries avoid render-phase synchronization and guard stale responses", () => {
  assert.doesNotMatch(consoleSource, /if \(query\.scope !== scope \|\| query\.workspaceId !== workspaceId\) \{\s*setQuery\(/)
  assert.match(consoleSource, /queryKey/)
  assert.match(consoleSource, /latestQueryKey/)
  assert.match(consoleSource, /AbortController/)
  assert.match(consoleSource, /signal\.aborted/)
})

test("workspace sidebar uses client navigation for internal links", () => {
  assert.match(sidebarSource, /from "next\/link"/)
  assert.match(sidebarSource, /<Link /)
  assert.match(sidebarSource, /beforeNavigate/)
  assert.match(sidebarSource, /aria-current/)
})

test("AI surface styles use semantic states across registered themes", () => {
  assert.deepEqual(Object.keys(themeRegistry).sort(), ["saasforge-default", "saasforge-midnight"])
  assert.equal(resolveAppearance("system"), "system")
  assert.match(consoleSource, /bg-background/)
  assert.match(consoleSource, /bg-card/)
  assert.match(consoleSource, /text-muted-foreground/)
  assert.match(consoleSource, /text-destructive/)
  assert.match(consoleSource, /hover:border-ring/)
  assert.match(consoleSource, /border-destructive/)
  assert.match(sidebarSource, /active:bg-muted/)
  assert.doesNotMatch(consoleSource, /#[0-9a-f]{3,8}\b|rgba?\(/i)
  assert.doesNotMatch(sidebarSource, /#[0-9a-f]{3,8}\b|rgba?\(/i)
  assert.match(globalsSource, /prefers-reduced-motion/)
  assert.match(globalsSource, /:focus-visible/)
  assert.match(globalsSource, /:disabled/)
})

test("AI surface layout contains long content and keeps table scroll local", () => {
  assert.match(consoleSource, /min-w-0/)
  assert.match(consoleSource, /overflow-x-clip/)
  assert.match(consoleSource, /sm:grid-cols-2/)
  assert.match(consoleSource, /break-words/)
  assert.match(consoleSource, /overflow-x-auto/)
  assert.match(consoleSource, /break-all/)
  assert.match(consoleSource, /min-w-\[38rem\]/)
})

test("AI surface controls expose touch targets and keyboard focus", () => {
  assert.match(sidebarSource, /min-h-11/)
  assert.match(sidebarSource, /focus-visible:ring-3/)
  assert.match(consoleSource, /<Button[^>]+variant="outline"/)
  assert.match(buttonSource, /pointer-coarse:min-h-11/)
  assert.match(buttonSource, /focus-visible:ring-3/)
})
