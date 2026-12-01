import assert from "node:assert/strict"
import test from "node:test"
import { readFileSync } from "node:fs"

const read = (path: string) => readFileSync(new URL(`../${path}`, import.meta.url), "utf8")

const blogList = read("app/[locale]/(public)/blog/page.tsx")
const blogDetail = read("app/[locale]/(public)/blog/[slug]/page.tsx")
const docsList = read("app/[locale]/(public)/docs/page.tsx")
const docsDetail = read("app/[locale]/(public)/docs/[slug]/page.tsx")
const metadata = read("lib/public-content-metadata.ts")
const sitemap = read("app/sitemap.ts")
const llms = read("app/llms.txt/route.ts")

test("public blog list reads published blog posts for the requested locale", () => {
  assert.match(blogList, /content_entries/)
  assert.match(blogList, /status[\s=]+["']published["']/)
  assert.match(blogList, /kind[\s=]+["']blog_post["']/)
  assert.match(blogList, /locale/)
})

test("public blog detail returns 404 for drafts and isolates locale and content type", () => {
  assert.match(blogDetail, /notFound\(\)/)
  assert.match(blogDetail, /status[\s=]+["']published["']/)
  assert.match(blogDetail, /kind[\s=]+["']blog_post["']/)
  assert.match(blogDetail, /locale/)
})

test("public docs have an independent published document collection", () => {
  assert.match(docsList, /content_entries/)
  assert.match(docsList, /status[\s=]+["']published["']/)
  assert.match(docsList, /kind[\s=]+["']documentation["']/)
  assert.doesNotMatch(docsList, /blog_post/)
})

test("published content metadata is localized and exposes canonical and alternate links", () => {
  assert.match(blogDetail, /generateMetadata/)
  assert.match(metadata, /canonical/)
  assert.match(metadata, /alternates|languages/)
  assert.match(metadata, /openGraph/)
  assert.match(blogDetail, /application\/ld\+json/)
})

test("blog and documentation metadata consume normalized SEO fields with fallbacks", () => {
  for (const detail of [blogDetail, docsDetail]) {
    assert.match(detail, /entry\.seo/)
    assert.match(detail, /contentMetadata/)
    assert.match(detail, /application\/ld\+json/)
    assert.match(detail, /robots.*index.*false|index:\s*false/)
  }
  assert.match(metadata, /description/)
  assert.match(metadata, /ogTitle|openGraph/)
})

test("blog list uses SEO description as its summary fallback", () => {
  assert.match(blogList, /contentSummary/)
  assert.match(metadata, /seo\.description|description/)
})

test("sitemap includes only published public content and excludes private surfaces", () => {
  assert.match(sitemap, /content_entries/)
  assert.match(sitemap, /status[\s=]+["']published["']/)
  assert.match(sitemap, /blog_post|documentation/)
  assert.doesNotMatch(sitemap, /admin|login|app\//)
  assert.doesNotMatch(sitemap, /(?:zh-CN|en-US)\/admin/)
})

test("llms index lists published docs and blogs while excluding drafts and private routes", () => {
  assert.match(llms, /content_entries/)
  assert.match(llms, /status[\s=]+["']published["']/)
  assert.match(llms, /blog_post|documentation/)
  assert.doesNotMatch(llms, /admin|login|app\//)
})
