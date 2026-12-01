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
