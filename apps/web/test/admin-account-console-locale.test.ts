import assert from "node:assert/strict"
import test from "node:test"
import { readFileSync } from "node:fs"
import "./admin-render-hooks.ts"
import * as moduleAPI from "node:module"
import { createElement, type ReactNode } from "react"
import { renderToStaticMarkup } from "react-dom/server"

const read = (file: string) => readFileSync(new URL(`../components/admin/${file}`, import.meta.url), "utf8")

test("account consoles use the locale copy boundary for visible messages", () => {
  for (const file of ["users-console.tsx", "workspaces-console.tsx", "admins-console.tsx"]) {
    const source = read(file)
    assert.match(source, /useAdminCopy/)
    assert.match(source, /t\(/)
    assert.match(source, /errorMessage\([^)]*locale/)
  }
})

test("account console deep links retain the active admin locale", () => {
  assert.match(read("workspaces-console.tsx"), /adminLocalePath\(locale/)
  assert.doesNotMatch(read("workspaces-console.tsx"), /href=\{`\/admin\//)
})

test("member table headings and financial amounts come from the active locale", () => {
  const source = read("workspaces-console.tsx")
  assert.doesNotMatch(source, />邮箱（脱敏）<|>角色<|>账号状态<|>加入时间</)
  assert.match(source, /formatCurrency\(order.price.amountMinor, order.price.currency, locale\)/)
})

type Resolve = (specifier: string, context: { parentURL?: string }) => { url: string; shortCircuit?: boolean }
const { registerHooks } = moduleAPI as typeof moduleAPI & { registerHooks(hooks: { resolve(specifier: string, context: { parentURL?: string }, next: Resolve): ReturnType<Resolve> }): unknown }
registerHooks({
  resolve(specifier, context, next) {
    if (specifier === "./console-kit") return { url: new URL("./admin-catalog-load-fixture.ts", import.meta.url).href, shortCircuit: true }
    if (specifier === "./admin-boundary") return { url: "data:text/javascript,export function useAdminSession(){return {userId:'me',permissions:['user.read','admin.manage','payment.read']}}", shortCircuit: true }
    if (specifier === "./tickets-console") return { url: "data:text/javascript,export function WorkspaceTicketList(){return null}", shortCircuit: true }
    return next(specifier, context)
  },
})

const { responses } = await import("./admin-catalog-load-fixture.ts")
const { UsersConsole } = await import("../components/admin/users-console.tsx")
const { WorkspacesConsole } = await import("../components/admin/workspaces-console.tsx")
const { AdminsConsole } = await import("../components/admin/admins-console.tsx")
const { AdminLocaleContext, createAdminLocaleValue } = await import("../components/admin/admin-locale-provider.tsx")

function render(locale: string, child: ReactNode) {
  return renderToStaticMarkup(createElement(AdminLocaleContext.Provider, { value: createAdminLocaleValue(locale) }, child))
}

for (const locale of ["zh-CN", "en-US"] as const) {
  test(`user counts and verification states use ${locale}`, () => {
    responses.set("true:", { items: [
      { id: "user", workspaceCount: 1234, emailVerified: true },
      { id: "other", workspaceCount: 1, emailVerified: false },
    ], pageInfo: {} })
    const html = render(locale, createElement(UsersConsole))
    assert.ok(html.includes(locale === "en-US" ? "1,234 workspaces" : "1,234 个空间"))
    assert.ok(html.includes(locale === "en-US" ? "1 workspace ·" : "1 个空间"))
    assert.ok(html.includes(locale === "en-US" ? "Email verified" : "邮箱已验证"))
  })

  test(`workspace and admin account lists use ${locale} counts and statuses`, () => {
    responses.set("true:", { items: [{ id: "space", name: "Alpha", memberCount: 1, restricted: true }], pageInfo: {} })
    const workspace = render(locale, createElement(WorkspacesConsole))
    assert.ok(workspace.includes(locale === "en-US" ? "1 member ·" : "1 名成员"))
    assert.ok(workspace.includes(locale === "en-US" ? "Restricted" : "已限制"))
    responses.set("true", { items: [{ id: "id", email: "admin@example.test", permissions: ["user.read"], status: "pending" }], pageInfo: {} })
    const admins = render(locale, createElement(AdminsConsole))
    assert.ok(admins.includes(locale === "en-US" ? "Pending activation" : "待激活"))
    assert.ok(admins.includes(locale === "en-US" ? "User lookup" : "用户查询"))
  })
}

test("account role, invitation, ledger and audit labels resolve stable API codes", async () => {
  const { accountEnumLabel } = await import("../lib/admin-account-messages.ts")
  for (const locale of ["zh-CN", "en-US"] as const) {
    const context = createAdminLocaleValue(locale)
    const translate = (key: string) => context.t(`business.${key}`)
    for (const [group, code, zh, en] of [
      ["role", "owner", "所有者", "Owner"],
      ["invitationKind", "workspace", "空间邀请", "Workspace invitation"],
      ["invitationStatus", "expired", "已过期", "Expired"],
      ["ledger", "generation_release", "释放生成预占", "Generation release"],
      ["audit", "admin_activation_resend", "重发激活邮件", "Resend activation email"],
    ] as const) {
      assert.equal(accountEnumLabel(group, code, translate), locale === "en-US" ? en : zh)
      assert.equal(accountEnumLabel(group, "new_code", translate), "new_code")
    }
  }
})
