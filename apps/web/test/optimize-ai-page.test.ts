import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const consoleSource = readFileSync(new URL("../components/user-console/user-console.tsx", import.meta.url), "utf8")
const sidebarSource = readFileSync(new URL("../components/user-sidebar.tsx", import.meta.url), "utf8")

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
