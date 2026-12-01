import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8")

test("admin locale layout provides next-intl messages without changing the admin URL shape", () => {
  const layout = read("app/admin/[locale]/layout.tsx")
  assert.match(layout, /NextIntlClientProvider/)
  assert.match(layout, /loadMessages/)
  assert.match(layout, /messages=\{messages\}/)
  assert.match(layout, /AdminLocaleProvider/)
  assert.doesNotMatch(layout, /expandDottedKeys/)
})

test("admin locale boundaries keep localized metadata and noindex behavior", () => {
  const metadata = read("lib/admin-metadata.ts")
  assert.match(metadata, /robots: \{ index: false, follow: false \}/)
  assert.match(metadata, /adminLocalePath/)
})

test("next config registers the request locale loader", () => {
  const config = read("next.config.ts")
  assert.match(config, /createNextIntlPlugin/)
  assert.match(config, /i18n\/request\.ts/)
})
