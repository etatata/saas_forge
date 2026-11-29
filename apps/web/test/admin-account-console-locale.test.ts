import assert from "node:assert/strict"
import test from "node:test"
import { readFileSync } from "node:fs"

const read = (file: string) => readFileSync(new URL(`../components/admin/${file}`, import.meta.url), "utf8")

test("account consoles use the locale copy boundary for visible messages", () => {
  for (const file of ["users-console.tsx", "workspaces-console.tsx", "admins-console.tsx"]) {
    const source = read(file)
    assert.match(source, /useAdminCopy/)
    assert.match(source, /t\(/)
    assert.match(source, /errorMessage\([^)]*locale/)
  }
})

test("account console deep links retain the active admin locale", () => {
  assert.match(read("workspaces-console.tsx"), /adminLocalePath\(locale/)
  assert.doesNotMatch(read("workspaces-console.tsx"), /href=\{`\/admin\//)
})
