import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

import { documentLocaleForPathname, localeRequestHeader, requestHeadersForPathname } from "../lib/i18n.ts"

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8")

test("document locale follows a user pathname and defaults to English without a locale", () => {
  assert.equal(documentLocaleForPathname("/en-US/pricing"), "en-US")
  assert.equal(documentLocaleForPathname("/zh-CN/blog/launch"), "zh-CN")
  assert.equal(documentLocaleForPathname("/pricing"), "en-US")
  assert.equal(documentLocaleForPathname("/en-US/admin/users"), "en-US")
  assert.equal(documentLocaleForPathname("/fr-FR/pricing"), "en-US")
})

test("request locale header is derived from the path and root layout uses it for HTML lang", () => {
  const incoming = new Headers([[localeRequestHeader, "en-US"]])
  assert.equal(requestHeadersForPathname("/zh-CN/pricing", incoming).get(localeRequestHeader), "zh-CN")
  assert.equal(requestHeadersForPathname("/en-US/pricing").get(localeRequestHeader), "en-US")
  assert.match(read("app/layout.tsx"), /resolveDocumentLocale\(requestHeaders\.get\(localeRequestHeader\)\)/)
  assert.match(read("app/layout.tsx"), /<html[\s\S]*lang=\{locale\}/)
  assert.match(read("proxy.ts"), /requestHeadersForPathname\(request\.nextUrl\.pathname, request\.headers\)/)
})
