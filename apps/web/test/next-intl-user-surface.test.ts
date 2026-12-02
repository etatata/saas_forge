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

test("login treats AUTH_REQUIRED as an expected signed-out session", () => {
  const source = read("components/auth/auth-panel.tsx")
  assert.match(source, /reason\.code === "UNAUTHENTICATED" \|\| reason\.code === "AUTH_REQUIRED"/)
})

test("representative user surfaces do not embed locale-specific UI copy", () => {
  for (const path of [
    "components/user-console/user-console.tsx",
    "components/billing/billing-usage.tsx",
    "components/notifications/notification-inbox.tsx",
    "components/workspaces/team-settings.tsx",
    "components/user-console/default-workspace-entry.tsx",
    "components/auth/user-boundary.tsx",
  ]) {
    const source = read(path)
    assert.doesNotMatch(source, /(?:暂无|正在|当前会话|工作空间|邀请成员|团队与访问|用量与计费|站内通知)/, path)
  }
})
