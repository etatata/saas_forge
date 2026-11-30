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
  await page.getByRole("link", { name: "English", exact: true }).click()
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

for (const waitForPage of [false, true]) {
  test(`one-time sign-in finishes in the chosen language when the request settles ${waitForPage ? "after" : "during"} navigation`, async ({ page }) => {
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
      await page.getByRole("link", { name: "English", exact: true }).click({ noWaitAfter: true })
      if (waitForPage) {
        await expect(page.getByRole("heading", { name: "Magic link", exact: true })).toBeVisible()
        await expect(page.locator("html")).toHaveAttribute("lang", "en-US")
      }
    } finally {
      release.resolve()
    }
    await expect(page).toHaveURL(origin + "/en-US/login")
    expect(attempts).toBe(1)
  })
}
