import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8")

test("the locale boundary only owns locale messages", () => {
  const source = read("app/[locale]/layout.tsx")
  assert.match(source, /NextIntlClientProvider/)
  assert.doesNotMatch(source, /DefaultWorkspaceSession|UserBoundary|LocaleSwitcher|<header/)
})

test("public and user route groups own user session context", () => {
  const publicLayout = read("app/[locale]/(public)/layout.tsx")
  const userLayout = read("app/[locale]/(user)/layout.tsx")
  assert.match(publicLayout, /DefaultWorkspaceSession/)
  assert.match(userLayout, /DefaultWorkspaceSession/)
})

test("admin route group does not import user session or workspace context", () => {
  const adminLayout = read("app/[locale]/(admin)/admin/layout.tsx")
  const consoleLayout = read("app/[locale]/(admin)/admin/(console)/layout.tsx")
  assert.doesNotMatch(adminLayout, /DefaultWorkspaceSession|UserBoundary/)
  assert.doesNotMatch(consoleLayout, /DefaultWorkspaceSession|WorkspaceProvider/)
})
