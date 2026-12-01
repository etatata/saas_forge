import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

test("all unscoped console routes enter the corresponding section through the default workspace", () => {
  for (const [path, section] of [["", "ai"], ["ai/", "ai"], ["ai/runs/", "ai/runs"], ["credits/", "credits"], ["billing/", "billing"]]) {
    const source = readFileSync(new URL(`../app/[locale]/(user)/app/${path}page.tsx`, import.meta.url), "utf8")
    assert.ok(source.includes(`requireUserSession(locale, "${path.replace(/\/$/, "")}", searchParams)`), path)
    assert.ok(source.includes(`<DefaultWorkspaceEntry locale={locale} section="${section}"`), path)
  }
})

test("an unscoped sign-in return retains the selected section and repeated query values", async () => {
  const { userConsoleLoginPath } = await import("../lib/user-surface.ts")
  const url = new URL(userConsoleLoginPath("en-US", "credits", { filter: ["open", "closed"], search: "a+b" }), "https://user.example.test")
  assert.equal(url.pathname, "/en-US/login")
  assert.equal(url.searchParams.get("returnTo"), "/en-US/app/credits?filter=open&filter=closed&search=a%2Bb")
})
