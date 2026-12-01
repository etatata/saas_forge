import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

function read(path: string) {
  return readFileSync(new URL(`../${path}`, import.meta.url), "utf8")
}

test("public locale pages consume next-intl messages", () => {
  for (const path of [
    "app/[locale]/(public)/layout.tsx",
    "app/[locale]/(public)/pricing/page.tsx",
    "app/[locale]/(public)/blog/page.tsx",
    "app/[locale]/(public)/docs/page.tsx",
    "app/[locale]/(public)/login/page.tsx",
  ]) {
    assert.match(read(path), /getTranslations|useTranslations/, path)
  }
})

test("public locale pages do not embed fixed Chinese navigation copy", () => {
  for (const path of [
    "app/[locale]/(public)/layout.tsx",
    "app/[locale]/(public)/pricing/page.tsx",
    "app/[locale]/(public)/blog/page.tsx",
    "app/[locale]/(public)/docs/page.tsx",
    "app/[locale]/(public)/login/page.tsx",
  ]) {
    assert.doesNotMatch(read(path), /(?:定价|博客|文档|控制台|登录|产品文档|站点导航)/, path)
  }
})

test("public navigation uses the locale-aware link boundary", () => {
  const layout = read("app/[locale]/(public)/layout.tsx")
  assert.match(layout, /@\/i18n\/navigation/)
  assert.match(layout, /locale=\{locale\}/)
  assert.doesNotMatch(layout, /href=\{`\/\$\{locale\}\//)
})
