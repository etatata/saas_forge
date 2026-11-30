import { chooseLanguage } from "./language-dropdown.mjs";
import { expect, test } from "@playwright/test"

const origin = process.env.USER_ORIGIN ?? "http://localhost:3000"

test("password sign-in follows the selected language and deep link only after successful authentication", async ({ page }) => {
  const session = { identityDomain: "user", userId: "user-fixture", email: "user@example.test" }
  let accepted = false
  await page.route("**/api/v1/auth/session", route => route.fulfill({ status: 401, json: { code: "UNAUTHENTICATED" } }))
  await page.route("**/api/v1/auth/csrf", route => route.fulfill({ json: { csrfToken: "fixture" } }))
  await page.route("**/api/v1/auth/login", route => route.fulfill(accepted
    ? { json: session }
    : { status: 401, json: { code: "UNAUTHENTICATED" } }))
  const destination = "/pricing?plan=starter#options"
  const login = locale => origin + "/" + locale + "/login?" + new URLSearchParams({ returnTo: "/" + locale + destination })
  await page.goto(login("zh-CN"))
  await chooseLanguage(page, "English")
  await expect(page).toHaveURL(login("en-US"))
  const form = page.locator("form").filter({ has: page.locator('input[name="password"]') }).first()
  await form.locator('input[name="email"]').fill(session.email)
  await form.locator('input[name="password"]').fill("local-fixture")
  await form.locator('[type="submit"]').click()
  await expect(page.getByRole("main").getByRole("alert")).toBeVisible()
  await expect(page).toHaveURL(login("en-US"))
  accepted = true
  await form.locator('[type="submit"]').click()
  await expect(page).toHaveURL(origin + "/en-US" + destination)
})

const signedInFixture = { identityDomain: "user", userId: "user-fixture", email: "user@example.test" }
const defaultPath = "/en-US/app/workspaces/preferred/ai"
async function stubWorkspace(page) {
  let ensures = 0
  await page.route("**/api/v1/auth/session", route => route.fulfill({ json: signedInFixture }))
  await page.route("**/api/v1/auth/csrf", route => route.fulfill({ json: { csrfToken: "fixture" } }))
  await page.route("**/api/v1/workspaces/ensure", route => { ensures++; return route.fulfill({ json: { id: "preferred", role: "owner" } }) })
  await page.route("**/api/v1/workspaces/preferred", route => route.fulfill({ json: { id: "preferred", role: "owner" } }))
  return () => ensures
}

test("password sign-in resolves the default workspace for a foreign-locale return", async ({ page }) => {
  const ensureCount = await stubWorkspace(page)
  let authenticated = false
  await page.route("**/api/v1/auth/session", route => route.fulfill(authenticated ? { json: signedInFixture } : { status: 401, json: { code: "UNAUTHENTICATED" } }))
  await page.route("**/api/v1/auth/login", route => { authenticated = true; return route.fulfill({ json: signedInFixture }) })
  await page.goto(origin + "/en-US/login?returnTo=%2Fzh-CN%2Fpricing")
  const form = page.locator("form").filter({ has: page.locator('input[name="password"]') }).first()
  await form.locator('input[name="email"]').fill(signedInFixture.email)
  await form.locator('input[name="password"]').fill("local-fixture")
  await form.locator('[type="submit"]').click()
  await expect(page).toHaveURL(origin + defaultPath)
  await expect(page.locator('aside a[href="/en-US/app/workspaces/preferred/notifications"]')).toBeVisible()
  expect(ensureCount()).toBe(1)
})

test("OAuth completion consumes one authorization and opens the default workspace", async ({ page }) => {
  await stubWorkspace(page)
  let callbacks = 0
  await page.route("**/api/v1/auth/oauth/google/callback?*", route => route.fulfill(++callbacks === 1 ? { json: { status: "authenticated" } } : { status: 400, json: { code: "INVALID_INPUT" } }))
  await page.addInitScript(uri => sessionStorage.setItem("saasforge.oauth", JSON.stringify({ provider: "google", redirectURI: uri, codeVerifier: "fixture" })), origin + "/en-US/oauth/callback")
  await page.goto(origin + "/en-US/oauth/callback?code=fixture&state=fixture")
  await expect(page).toHaveURL(origin + defaultPath)
  expect(callbacks).toBe(1)
})

for (const waitForPage of [false, true]) {
  test(`one-time sign-in finishes in the chosen language when the request settles ${waitForPage ? "after" : "during"} navigation`, async ({ page }) => {
    await stubWorkspace(page)
    let attempts = 0
    const started = Promise.withResolvers()
    const release = Promise.withResolvers()
    await page.route("**/api/v1/auth/magic-link/consume?*", async route => {
      const first = ++attempts === 1
      started.resolve()
      await release.promise
      await route.fulfill(first ? { json: { status: "authenticated" } } : { status: 400, json: { code: "INVALID_INPUT" } })
    })
    await page.goto(origin + "/zh-CN/magic-link?token=one-time-fixture")
    await started.promise
    try {
      await chooseLanguage(page, "English", { noWaitAfter: true })
      if (waitForPage) {
        await expect(page.getByRole("heading", { name: "Magic link", exact: true })).toBeVisible()
        await expect(page.locator("html")).toHaveAttribute("lang", "en-US")
      }
    } finally {
      release.resolve()
    }
    await expect(page).toHaveURL(origin + defaultPath)
    expect(attempts).toBe(1)
  })
}

for (const [label, target, expected] of [
  ["same-locale deep links", "/en-US/pricing?filter=team#options", "/en-US/pricing?filter=team#options"],
  ["foreign-locale returns", "/zh-CN/pricing?filter=team#options", defaultPath],
]) {
  test("magic link handles " + label, async ({ page }) => {
    await stubWorkspace(page)
    await page.route("**/api/v1/auth/magic-link/consume?*", route => route.fulfill({ json: { status: "authenticated" } }))
    await page.goto(origin + "/en-US/magic-link?" + new URLSearchParams({ token: "fixture", returnTo: target }))
    await expect(page).toHaveURL(origin + expected)
  })
}

test("an expired session on a workspace page returns through login to the full protected URL", async ({ page }) => {
  await stubWorkspace(page)
  let authenticated = false
  await page.route("**/api/v1/auth/session", route => route.fulfill(authenticated ? { json: signedInFixture } : { status: 401, json: { code: "UNAUTHENTICATED" } }))
  await page.route("**/api/v1/auth/login", route => { authenticated = true; return route.fulfill({ json: signedInFixture }) })
  const path = "/en-US/app/workspaces/preferred/settings/team?tab=members&filter=a%2Bb#invites"
  await page.goto(origin + path)
  await expect(page).toHaveURL(url => url.pathname === "/en-US/login" && url.searchParams.get("returnTo") === path)
  const form = page.locator("form").filter({ has: page.locator('input[name="password"]') }).first()
  await form.locator('input[name="email"]').fill(signedInFixture.email)
  await form.locator('input[name="password"]').fill("local-fixture")
  await form.locator('[type="submit"]').click()
  await expect(page).toHaveURL(origin + path)
})

test("registration associates password validation with the field that receives focus", async ({ page }) => {
  await page.goto(origin + "/en-US/register")
  const form = page.locator("form").filter({ has: page.locator('[name="confirmPassword"]') })
  await form.locator('[name="email"]').fill("fixture@example.test")
  const password = form.locator('[name="password"]')
  const confirmation = form.locator('[name="confirmPassword"]')
  await password.fill("short")
  await confirmation.fill("different")
  await form.locator('[type="submit"]').click()
  await expect(password).toBeFocused()
  await expect(password).toHaveAttribute("aria-invalid", "true")
  await expect(password).toHaveAccessibleDescription(/12.*72/)
  await password.fill("a-long-fixture-password")
  await form.locator('[type="submit"]').click()
  await expect(confirmation).toBeFocused()
  await expect(confirmation).toHaveAttribute("aria-invalid", "true")
  await expect(confirmation).toHaveAccessibleDescription(/match/i)
})
