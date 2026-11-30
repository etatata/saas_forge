import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const admin = new URL("../components/admin/", import.meta.url)
test("user list search actions rely on the shared field size", () => {
  const kit = readFileSync(new URL("console-kit.tsx", admin), "utf8")
  const search = kit.slice(kit.indexOf("export function SearchBar"), kit.indexOf("function StepUpDialog"))
  assert.match(search, /size="field"/)
  assert.doesNotMatch(search, /\bh-10\b/)
})
test("settings categories expose selection without claiming the primary action", () => {
  const settings = readFileSync(new URL("platform-config-console.tsx", admin), "utf8")
  assert.doesNotMatch(settings, /item === namespace \? "default"/)
  assert.match(settings, /aria-(?:pressed|selected|current)=/)
})
