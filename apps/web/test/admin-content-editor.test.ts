import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

const component = readFileSync(new URL("../components/admin/content-editor.tsx", import.meta.url), "utf8")
const messages = readFileSync(new URL("../messages/en-US.json", import.meta.url), "utf8")

test("localized content editor exposes locale, slug and SEO fields", () => {
  assert.match(component, /NativeSelect/)
  for (const field of ["locale", "slug", "seoTitle", "seoDescription", "ogTitle", "ogDescription", "ogImage"]) {
    assert.match(component, new RegExp(`content\\.${field}`))
  }
  assert.match(component, /\/api\/v1\/admin\/content\/publish/)
})

test("localized content editor removes the legacy editorial actions", () => {
  for (const legacy of ["content.save", "content.review", "content.approve", "publish-localized"]) {
    assert.doesNotMatch(component, new RegExp(legacy.replace(/[.*+?^${}()|[\\]\\]/g, "\\$&")))
  }
  assert.match(messages, /"content\.(?:locale|localeLabel)"\s*:/)
  assert.match(messages, /"content\.seoTitle"\s*:/)
})

test("localized content publish does not run through step-up while archive does", () => {
  const publishStart = component.indexOf("function publish()")
  const archiveStart = component.indexOf("function archive()")
  const action = component.slice(component.indexOf("async function action"), publishStart)
  const publish = component.slice(publishStart, archiveStart)
  assert.match(action, /requiresStepUp/)
  assert.match(action, /requiresStepUp\s*\?\s*step\.run/)
  assert.match(publish, /,\s*false\s*\)/)
})

test("localized content publish omits an empty optional Open Graph image", () => {
  const seo = component.slice(component.indexOf("function seoPayload"), component.indexOf("function publish"))
  assert.match(seo, /if \(ogImage\.trim\(\)\)\s+seo\.ogImage\s*=/)
})
