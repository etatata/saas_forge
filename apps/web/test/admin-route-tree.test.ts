import assert from "node:assert/strict"
import { existsSync } from "node:fs"
import test from "node:test"

const root = new URL("../", import.meta.url)
const page = (path: string) => existsSync(new URL(path, root))

test("locale-first admin auth, overview, list and detail entries exist", () => {
  for (const locale of ["zh-CN", "en-US"]) {
    assert.equal(page(`app/[locale]/(admin)/admin/(auth)/login/page.tsx`), true, locale)
    assert.equal(page(`app/[locale]/(admin)/admin/(auth)/activate/page.tsx`), true, locale)
    assert.equal(page(`app/[locale]/(admin)/admin/(console)/page.tsx`), true, locale)
    assert.equal(page(`app/[locale]/(admin)/admin/(console)/users/page.tsx`), true, locale)
    assert.equal(page(`app/[locale]/(admin)/admin/(console)/ai-calls/[id]/page.tsx`), true, locale)
  }
})

test("route groups preserve the public and user URL paths", () => {
  assert.equal(page("app/[locale]/(public)/page.tsx"), true)
  assert.equal(page("app/[locale]/(public)/blog/page.tsx"), true)
  assert.equal(page("app/[locale]/(user)/app/page.tsx"), true)
  assert.equal(page("app/[locale]/(user)/app/workspaces/[wid]/settings/page.tsx"), true)
})
