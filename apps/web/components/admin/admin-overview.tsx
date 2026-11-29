"use client"
import { consoleNavigationGroups } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { createAdminLocaleValue } from "./admin-locale-provider"
import { adminLocalePath } from "@/lib/admin-locale"

export function AdminOverview() {
  const { permissions } = useAdminSession()
  const locale = /^\/admin\/(zh-CN|en-US)(?:\/|$)/.exec(typeof window === "undefined" ? "" : window.location.pathname)?.[1] ?? "zh-CN"
  const { messages } = createAdminLocaleValue(locale)
  const groups = consoleNavigationGroups(permissions)
  return <div className="space-y-6"><header className="space-y-2"><h1 className="text-2xl font-semibold">{locale === "en-US" ? "Admin console" : "运营后台"}</h1><p className="text-sm text-muted-foreground">{locale === "en-US" ? "Choose a module to review current data. The server checks permissions for every action." : "选择业务模块查看当前数据。操作权限由服务端实时核对。"}</p></header>
    {groups.length ? <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">{groups.map(group => <section key={group.id} className="space-y-3 rounded-xl border p-5"><h2 className="font-semibold">{messages.navigation.groups[group.id]}</h2><ul className="space-y-2">{group.items.map(item => <li key={item.href}>{item.available === false ? <span className="text-sm text-muted-foreground">{messages.navigation.sections[item.id]} · {locale === "en-US" ? "Unavailable" : "暂未开放"}</span> : <a className="text-sm text-primary underline" href={adminLocalePath(locale, item.href)}>{messages.navigation.sections[item.id]}</a>}</li>)}</ul></section>)}</div> : <p className="text-sm text-muted-foreground">{messages.common.noPermission}</p>}
    <a href={adminLocalePath(locale, "login")} className="text-sm text-primary underline">{messages.common.accountSecurity}</a></div>
}
