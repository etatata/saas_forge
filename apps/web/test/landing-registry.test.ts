import assert from "node:assert/strict"
import test from "node:test"

import { issuePreviewToken, previewResponseHeaders, verifyPreviewToken } from "../lib/landing/preview.ts"
import { landingTemplateRegistry, resolveLandingTemplate, validateLandingTemplate } from "../lib/landing/templates.ts"
import { publicSiteDesign } from "../lib/site-design.ts"

test("landing registry falls back for unknown and unsupported template keys", () => {
  assert.equal(resolveLandingTemplate("missing", "en-US").key, "default")
  assert.equal(resolveLandingTemplate("default", "fr-FR").key, "default")
  assert.deepEqual(validateLandingTemplate(landingTemplateRegistry.default), [])
})

test("public site design exposes only the minimum published fields", () => {
  assert.deepEqual(Object.keys(publicSiteDesign("en-US")).sort(), ["locale", "templateKey", "themeKey", "version"])
})

test("preview tokens are short lived and scope-bound", () => {
  const scope = { environment: "test", scopeType: "global" as const, scopeId: "global", locale: "en-US" as const }
  const token = issuePreviewToken(scope, 60, 100)
  assert.equal(verifyPreviewToken(token, scope, 120), true)
  assert.equal(verifyPreviewToken(token, { ...scope, locale: "zh-CN" }), false)
  assert.equal(verifyPreviewToken(token, scope, 161), false)
  assert.equal(previewResponseHeaders()["X-Robots-Tag"], "noindex, nofollow, noarchive")
})
