import assert from "node:assert/strict"
import test from "node:test"

import { defaultSiteConfig, resolveSiteConfig } from "../lib/site-config.ts"

test("site config keeps a reusable SaaSForge default", () => {
  const config = resolveSiteConfig()
  assert.equal(config.brandName, "SaaSForge")
  assert.deepEqual(config.locales, ["zh-CN", "en-US"])
  assert.deepEqual(config.providerDefaults, ["openrouter", "replicate", "fal.ai"])
  assert.deepEqual(config.plans.map((plan) => plan.monthlyPrice), [19, 49, 149])
  assert.equal(config.seo.title["en-US"], "SaaSForge SaaS Template")
  assert.deepEqual(defaultSiteConfig, config)
})

test("site config accepts brand, pricing, locale, SEO and provider overrides", () => {
  const config = resolveSiteConfig({
    brandName: "Acme Cloud",
    locales: ["en-US"],
    providerDefaults: ["custom-provider"],
    seo: {
      title: { "zh-CN": "Acme", "en-US": "Acme Cloud" },
      description: { "zh-CN": "Acme", "en-US": "A configurable SaaS" },
      indexable: false,
    },
    plans: [{ key: "team", name: { "zh-CN": "团队版", "en-US": "Team" }, monthlyPrice: 99, description: { "zh-CN": "团队", "en-US": "For teams" } }],
  })
  assert.equal(config.brandName, "Acme Cloud")
  assert.deepEqual(config.locales, ["en-US"])
  assert.deepEqual(config.providerDefaults, ["custom-provider"])
  assert.deepEqual(config.plans, [{ key: "team", name: { "zh-CN": "团队版", "en-US": "Team" }, monthlyPrice: 99, description: { "zh-CN": "团队", "en-US": "For teams" } }])
  assert.equal(config.seo.indexable, false)
})
