import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8")

test("locale layout provides next-intl messages and the admin layout preserves its provider boundary", () => {
  const localeLayout = read("app/[locale]/layout.tsx")
  const layout = read("app/[locale]/(admin)/admin/layout.tsx")
  assert.match(localeLayout, /NextIntlClientProvider/)
  assert.match(layout, /loadMessages/)
  assert.match(layout, /messages\.admin/)
  assert.match(layout, /AdminLocaleProvider/)
  assert.doesNotMatch(localeLayout, /DefaultWorkspaceSession/)
  assert.doesNotMatch(layout, /DefaultWorkspaceSession|UserBoundary/)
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
