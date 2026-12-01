import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"

function read(path: string) {
  return readFileSync(new URL(`../${path}`, import.meta.url), "utf8")
}

test("representative user surfaces use the next-intl client hook", () => {
  for (const path of [
    "components/user-sidebar.tsx",
    "components/user-console/user-console.tsx",
    "components/auth/auth-panel.tsx",
    "components/workspaces/team-settings.tsx",
    "components/billing/billing-usage.tsx",
    "components/notifications/notification-inbox.tsx",
  ]) {
    assert.match(read(path), /useTranslations|useFormatter/, path)
  }
})

test("user API error codes are translated at the page boundary", () => {
  assert.match(read("components/user-console/user-console.tsx"), /AuthError|errors\./)
  assert.match(read("components/auth/auth-panel.tsx"), /AuthError|errors\./)
})
