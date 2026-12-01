import assert from "node:assert/strict"
import { existsSync, readFileSync } from "node:fs"
import test from "node:test"

import { localeSwitchPath } from "../lib/locale-auth.ts"
import { userConsoleLoginPath, userWorkspacePath } from "../lib/user-surface.ts"
import { userLocaleSmokePaths } from "./user-locale-smoke-fixtures.ts"

const appRoot = new URL("../", import.meta.url)
const read = (path: string) => readFileSync(new URL(path, appRoot), "utf8")

test("public and auth user routes remain available under both locales", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    for (const route of userLocaleSmokePaths.public) assert.match(route(locale), new RegExp(`^/${locale}(?:/|$)`))
  }
  assert.ok(existsSync(new URL("../app/[locale]/(public)/page.tsx", import.meta.url)))
  assert.ok(existsSync(new URL("../app/[locale]/(public)/pricing/page.tsx", import.meta.url)))
  assert.ok(existsSync(new URL("../app/[locale]/(public)/blog/[slug]/page.tsx", import.meta.url)))
  assert.ok(existsSync(new URL("../app/[locale]/(public)/login/page.tsx", import.meta.url)))
  assert.ok(existsSync(new URL("../app/[locale]/(public)/register/page.tsx", import.meta.url)))
  assert.ok(existsSync(new URL("../app/[locale]/(public)/magic-link/page.tsx", import.meta.url)))

  assert.match(read("app/[locale]/(public)/page.tsx"), /resolveLandingTemplate[\s\S]*design\.locale/)
  assert.match(read("app/[locale]/(public)/pricing/page.tsx"), /siteConfigForLocale/)
  assert.match(read("app/[locale]/(public)/blog/[slug]/page.tsx"), /locale, slug/)
  assert.match(read("app/[locale]/(public)/login/page.tsx"), /AuthPanel domain="user" locale=\{locale\}/)
  assert.match(read("app/[locale]/(public)/register/page.tsx"), /searchParams[\s\S]*token/)
  assert.match(read("app/[locale]/(public)/register/page.tsx"), /InvitedRegistration locale=\{config\.locale\}/)
  assert.match(read("app/[locale]/(public)/magic-link/page.tsx"), /MagicLinkForm locale=/)
})

test("protected user console and workspace paths preserve locale, session and resource context", () => {
  for (const locale of ["zh-CN", "en-US"] as const) {
    assert.equal(userLocaleSmokePaths.app(locale), `/${locale}/app`)
    const login = new URL(userConsoleLoginPath(locale, "", { tab: "recent" }), "https://user.example.test")
    assert.equal(login.pathname, `/${locale}/login`)
    assert.equal(login.searchParams.get("returnTo"), `/${locale}/app?tab=recent`)
    assert.equal(userWorkspacePath(locale, "acme", "settings/team"), `/${locale}/app/workspaces/acme/settings/team`)
    assert.equal(localeSwitchPath(`/${locale}/app/workspaces/acme/settings/team`, locale === "en-US" ? "zh-CN" : "en-US", new URLSearchParams()), `/${locale === "en-US" ? "zh-CN" : "en-US"}/app/workspaces/acme/settings/team`)
  }

  assert.match(read("app/[locale]/(user)/app/layout.tsx"), /UserBoundary/)
  assert.match(read("app/[locale]/(user)/app/page.tsx"), /requireUserSession\(locale, "", searchParams\)/)
  assert.match(read("app/[locale]/(user)/app/workspaces/[wid]/settings/team/page.tsx"), /locale.*wid|wid.*locale/)
  assert.match(read("components/auth/user-boundary.tsx"), /SessionBoundary|onSessionChange\("user"\)/)
  assert.match(read("lib/session.ts"), /redirect\(userConsoleLoginPath\(locale, section, await searchParams\)\)/)
})

test("the shared locale layout exposes the switcher while keeping callback and user routes separate", () => {
  const layout = read("app/[locale]/(public)/layout.tsx")
  assert.match(layout, /LocaleSwitcher/)
  assert.match(layout, /Suspense/)
  assert.match(read("app/[locale]/(public)/oauth/callback/page.tsx"), /AuthPanel|OAuth|callback/i)
})
