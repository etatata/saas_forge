import { expect, test } from "@playwright/test"

const admin = process.env.ADMIN_ORIGIN ?? "http://admin.localhost:3000"
const user = process.env.USER_ORIGIN ?? "http://localhost:3000"
const session = { identityDomain: "admin", userId: "test-admin", email: "admin@example.test", permissions: ["user.read"], expiresAt: "2099-01-01T00:00:00Z", reauthenticatedAt: null }

test("a legacy token stays on the admin host through both languages", async ({ page, request }) => {
  const response = await request.get(admin + "/admin/activate?token=a%2Bb", { maxRedirects: 0 })
  expect(response.status()).toBe(308)
  expect(new URL(response.headers().location, admin).href).toBe(admin + "/admin/zh-CN/activate?token=a%2Bb")
  await page.goto(admin + "/admin/zh-CN/activate?token=a%2Bb")
  await page.getByRole("link", { name: "English", exact: true }).click()
  await expect(page).toHaveURL(admin + "/admin/en-US/activate?token=a%2Bb")
  await expect(page.getByRole("button", { name: "Start activation" })).toBeVisible()
  await expect(page.locator("html")).toHaveAttribute("lang", "en-US")
  await expect(page).toHaveTitle(/Activate/)
  await expect(page.locator('link[rel="canonical"]')).toHaveJSProperty("href", admin + "/admin/en-US/activate")
  await expect(page.locator('meta[name="robots"]')).toHaveAttribute("content", /noindex/)
  expect((await request.get(user + "/admin/en-US/login")).status()).toBe(404)
})

test("reset and email verification retain the token and render localized forms", async ({ page }) => {
  for (const [route, button] of [["reset-password", "Update password"], ["verify-email", "Verify email"]]) {
    await page.goto(admin + "/admin/zh-CN/" + route + "?token=link%2B1")
    await page.getByRole("link", { name: "English", exact: true }).click()
    await expect(page).toHaveURL(admin + "/admin/en-US/" + route + "?token=link%2B1")
    await expect(page.getByRole("button", { name: button, exact: true })).toBeVisible()
    await expect(page.getByRole("link", { name: "Back to sign in" })).toHaveAttribute("href", "/admin/en-US/login")
  }
})

test("admin sign-in returns to the deep resource and preserves permission-filtered navigation when switching", async ({ page }) => {
  let signedIn = false
  await page.route("**/api/v1/admin/auth/session", route => route.fulfill({ json: signedIn ? session : { ...session, identityDomain: "user" } }))
  await page.route("**/api/v1/admin/auth/csrf", route => route.fulfill({ json: { csrfToken: "test-token" } }))
  await page.route("**/api/v1/admin/auth/login", route => {
    expect(route.request().headers()["x-csrf-token"]).toBe("test-token")
    expect(route.request().postDataJSON().code).toBe("123456")
    signedIn = true
    return route.fulfill({ json: session })
  })
  const query = "?callWorkspaceId=space-1"
  const resource = "/admin/en-US/ai-calls/attempt-1" + query
  await page.goto(admin + resource)
  await expect(page).toHaveURL(admin + "/admin/en-US/login?returnTo=" + encodeURIComponent(resource))
  await page.locator('input[name="email"]').first().fill(session.email)
  await page.locator('input[name="password"]').first().fill("local-only-passphrase")
  await page.locator('input[name="code"]').first().fill("123456")
  await page.getByRole("button", { name: "Sign in", exact: true }).click()
  await expect(page).toHaveURL(admin + resource)
  const nav = page.getByRole("navigation", { name: "Admin navigation" })
  await expect(nav.getByRole("link", { name: "Workspaces" })).toBeVisible()
  await expect(nav.getByRole("link", { name: "AI calls" })).toHaveCount(0)
  await page.getByRole("link", { name: "简体中文" }).click()
  await expect(page).toHaveURL(admin + resource.replace("en-US", "zh-CN"))
  await page.locator('nav a[href="/admin/zh-CN"]').click()
  await expect(page.getByRole("main").getByRole("link", { name: "用户空间" })).toHaveAttribute("href", "/admin/zh-CN/workspaces")
})

test("direct requests receive localized initial HTML before hydration", async ({ request }) => {
  for (const [locale, title] of [["en-US", "Operating parameters"], ["zh-CN", "运营参数"]]) {
    const response = await request.get(admin + "/admin/" + locale + "/operating-parameters")
    expect(response.status()).toBe(200)
    const html = await response.text()
    expect(html).toContain('<html lang="' + locale + '"')
    expect(html).toMatch(new RegExp("<title>" + title, "i"))
    expect(html).toMatch(/<meta name="robots" content="[^"]*noindex/)
  }
})

test("the proxy redirects legacy AI call lists and details and rejects unknown locales", async ({ request }) => {
  const query = "?callWorkspaceId=space-1&status=active&status=pending"
  for (const suffix of ["/ai-calls", "/ai-calls/attempt%2B1"]) {
    const response = await request.get(admin + "/admin" + suffix + query, { maxRedirects: 0 })
    expect(response.status()).toBe(308)
    expect(new URL(response.headers().location, admin).href).toBe(admin + "/admin/zh-CN" + suffix + query)
  }
  for (const locale of ["fr", "fr-FR"]) {
    const response = await request.get(admin + "/admin/" + locale + "/ai-calls", { maxRedirects: 0 })
    expect(response.status()).toBe(404)
  }
})

test("a permitted admin switches the same workspace-scoped AI call detail between locales", async ({ page }) => {
  const attempt = {
    id: "attempt-42", workspaceId: "workspace-17", runId: "run-9", jobId: "job-51", number: "3",
    provider: "OpenRouter", model: "model-42", capability: "text", status: "succeeded", submittedAt: "2026-11-30T02:00:00Z",
  }
  const query = new URLSearchParams({ callWorkspaceId: attempt.workspaceId, returnCallList: "1", jobId: attempt.jobId })
  const suffix = "/ai-calls/" + attempt.id + "?" + query
  await page.route("**/api/v1/admin/auth/session", route => route.fulfill({ json: { ...session, permissions: ["ai_call.read"] } }))
  const locales = new Set()
  await page.route("**/api/v1/admin/ai-calls/**", route => {
    const request = route.request()
    expect(request.method()).toBe("GET")
    expect(request.url()).toBe(admin + "/api/v1/admin/ai-calls/" + attempt.id + "?workspaceId=" + attempt.workspaceId)
    locales.add(new URL(request.frame().url()).pathname.split("/")[2])
    return route.fulfill({ json: { attempt, taskId: null, evidence: { items: [], nextSequence: null } } })
  })
  await page.goto(admin + "/admin" + suffix)
  for (const [locale, title, back] of [["zh-CN", "AI 调用详情", "返回 AI 调用列表"], ["en-US", "AI call details", "Back to AI calls"]]) {
    if (locale === "en-US") await page.getByRole("link", { name: "English", exact: true }).click()
    await expect(page).toHaveURL(admin + "/admin/" + locale + suffix)
    await expect(page.getByRole("heading", { name: title })).toBeVisible()
    for (const value of [attempt.id, attempt.workspaceId, attempt.jobId, "OpenRouter · model-42"]) {
      await expect(page.getByText(value, { exact: true })).toBeVisible()
    }
    await expect(page.getByRole("link", { name: back })).toHaveAttribute("href", "/admin/" + locale + "/ai-calls?jobId=" + attempt.jobId)
  }
  expect([...locales]).toEqual(["zh-CN", "en-US"])
})
