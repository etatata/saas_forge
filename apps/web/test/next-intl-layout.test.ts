import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const layout = readFileSync(new URL("../app/[locale]/layout.tsx", import.meta.url), "utf8")
const formatter = readFileSync(new URL("../lib/intl-format.ts", import.meta.url), "utf8")

test("user locale layout provides the active next-intl messages", () => {
  assert.match(layout, /NextIntlClientProvider/)
  assert.match(layout, /loadMessages/)
  assert.match(layout, /messages=/)
  assert.match(layout, /locale=/)
})

test("formatting entry points are available for server and client components", () => {
  assert.match(formatter, /getFormatter/)
  assert.match(formatter, /useFormatter/)
})
