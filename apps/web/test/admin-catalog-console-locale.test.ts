import assert from "node:assert/strict"
import test from "node:test"
import { readFileSync } from "node:fs"

const read = (file: string) => readFileSync(new URL(`../components/admin/${file}`, import.meta.url), "utf8")

test("catalog, content, design, and operating consoles use the admin locale copy boundary", () => {
  for (const file of ["capabilities-console.tsx", "providers-console.tsx", "content-console.tsx", "site-design-console.tsx", "operation-parameters-console.tsx"]) {
    const source = read(file)
    assert.match(source, /useAdminCopy/)
    assert.match(source, /t\(/)
  }
})

test("catalog links preserve the active admin locale", () => {
  assert.match(read("providers-console.tsx"), /adminLocalePath\(locale/)
})
