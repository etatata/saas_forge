import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { join } from "node:path"
import test from "node:test"
import { isRetiredMerchantPath } from "../lib/merchant-surface-retirement.ts"

const webRoot = join(import.meta.dirname, "..")

test("legacy user navigation does not expose retired merchant routes", () => {
  const sidebar = readFileSync(join(webRoot, "components/merchant-sidebar.tsx"), "utf8")
  for (const route of ["creative", "projects", "assets", "works"]) {
    assert.equal(sidebar.includes(`\`\${base}/${route}`), false, `legacy sidebar still links ${route}`)
  }
})

test("public sitemap has no retired merchant route", () => {
  const sitemap = readFileSync(join(webRoot, "app/sitemap.ts"), "utf8")
  for (const route of ["creative", "projects", "assets", "works", "storyboard", "shots", "marketing"]) {
    assert.equal(sitemap.includes(route), false, `sitemap still references ${route}`)
  }
})

test("robots excludes the legacy workspace prefix", () => {
  const robots = readFileSync(join(webRoot, "app/robots.ts"), "utf8")
  assert.match(robots, /"\/w"/)
})

test("retired merchant paths are identified before legacy pages mount", () => {
  assert.equal(isRetiredMerchantPath("/w/space-1/creative"), true)
  assert.equal(isRetiredMerchantPath("/w/space-1/projects/project-1/storyboard"), true)
  assert.equal(isRetiredMerchantPath("/w/space-1/assets/materials"), true)
  assert.equal(isRetiredMerchantPath("/w/space-1/billing"), false)
  assert.equal(isRetiredMerchantPath("/zh-CN/app/workspaces/space-1/ai"), false)
})

test("retired merchant page entries redirect to the locale console", () => {
  const pages = [
    "app/(merchant)/w/[wid]/creative/page.tsx",
    "app/(merchant)/w/[wid]/projects/page.tsx",
    "app/(merchant)/w/[wid]/projects/[pid]/review/page.tsx",
    "app/(merchant)/w/[wid]/projects/[pid]/shots/page.tsx",
    "app/(merchant)/w/[wid]/projects/[pid]/storyboard/page.tsx",
    "app/(merchant)/w/[wid]/works/page.tsx",
    "app/(merchant)/w/[wid]/assets/materials/page.tsx",
    "app/(merchant)/w/[wid]/assets/products/page.tsx",
    "app/(merchant)/w/[wid]/assets/stores/page.tsx",
    "app/(merchant)/w/[wid]/assets/brands/page.tsx",
    "app/(merchant)/w/[wid]/assets/characters/page.tsx",
    "app/(merchant)/w/[wid]/assets/system/page.tsx",
  ]
  for (const page of pages) {
    assert.match(readFileSync(join(webRoot, page), "utf8"), /redirect\("\/zh-CN\/app"\)/, page)
  }
})
