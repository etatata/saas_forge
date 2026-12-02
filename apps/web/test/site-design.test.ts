import assert from "node:assert/strict"
import test from "node:test"

import { resolveAppearance, resolveTheme } from "../lib/design-system/theme-registry.ts"
import { publicSiteDesign, resolvePublishedSiteDesign, siteDesignCacheTag } from "../lib/site-design.ts"

test("appearance mode accepts light, dark and system and falls back safely", () => {
  assert.equal(resolveAppearance("light"), "light")
  assert.equal(resolveAppearance("dark"), "dark")
  assert.equal(resolveAppearance("system"), "system")
  assert.equal(resolveAppearance("solarized"), "system")
})

test("published site design isolates scope and rejects unknown theme keys", () => {
  const config = resolvePublishedSiteDesign("en-US", { scopeType: "workspace", scopeId: "workspace-a", themeKey: "unknown" as never, version: 0 })
  assert.equal(config.themeKey, resolveTheme("unknown").key)
  assert.equal(config.version, 1)
  assert.match(siteDesignCacheTag(config), /workspace:workspace-a:en-US:v1/)
  assert.deepEqual(publicSiteDesign("en-US", config), { locale: "en-US", themeKey: config.themeKey, templateKey: "default", version: 1 })
})

test("published site design defaults to the English locale", () => {
  assert.equal(resolvePublishedSiteDesign("").locale, "en-US")
  assert.equal(publicSiteDesign("").locale, "en-US")
})
