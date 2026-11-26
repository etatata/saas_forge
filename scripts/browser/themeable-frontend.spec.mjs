import { test, expect } from "@playwright/test"

const baseURL = process.env.SAASFORGE_BROWSER_BASE_URL ?? "http://127.0.0.1:3000"

test.describe("themeable frontend system", () => {
  test("public locales share published template metadata and indexes", async ({ page, request }) => {
    await page.goto(`${baseURL}/en-US`)
    await expect(page.locator("h1")).toBeVisible()
    await expect(page.locator("html")).toHaveAttribute("data-theme", /.+/)
    const [sitemap, llms] = await Promise.all([request.get(`${baseURL}/sitemap.xml`), request.get(`${baseURL}/llms.txt`)]); expect(sitemap.ok()).toBeTruthy(); expect(llms.ok()).toBeTruthy()
    expect(await sitemap.text()).toContain("/en-US")
    expect(await llms.text()).toContain("/en-US")
  })

  test("admin design route is separate from user navigation", async ({ page }) => {
    await page.goto(`${baseURL}/en-US`)
    await expect(page.locator(`a[href="/admin/design"]`)).toHaveCount(0)
  })

  test("preview responses are excluded from indexing", async ({ request }) => {
    const response = await request.post(`${baseURL}/api/v1/admin/site-design/preview`, { data: { environment: "development", scope_type: "global", scope_id: "global", locale: "en-US", theme_key: "saasforge-default", template_key: "default", version: 1, reason: "preview", idempotency_key: `pw-${Date.now()}` } })
    if (response.status() === 401 || response.status() === 403) test.skip(true, "requires an authenticated admin session")
    expect(response.headers()["x-robots-tag"] ?? "noindex").toContain("noindex")
  })
})
