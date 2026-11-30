"use client"
import { consoleNavigationGroups } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { useAdminLocale } from "./admin-locale-provider"
import { adminAuthMessages } from "@/lib/admin-auth-messages"
import { adminLocalePath, localizedAdminHref } from "@/lib/admin-locale"

export function AdminOverview() {
  const { permissions } = useAdminSession()
  const { locale, messages } = useAdminLocale()
  const copy = adminAuthMessages(locale)
  const groups = consoleNavigationGroups(permissions)
  return <div className="space-y-6"><header className="space-y-2"><h1 className="text-2xl font-semibold">{messages.common.consoleName}</h1><p className="text-sm text-muted-foreground">{copy.overviewDescription}</p></header>
    {groups.length ? <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">{groups.map(group => <section key={group.id} className="space-y-3 rounded-xl border p-5"><h2 className="font-semibold">{messages.navigation.groups[group.id]}</h2><ul className="space-y-2">{group.items.map(item => <li key={item.href}>{item.available === false ? <span className="text-sm text-muted-foreground">{messages.navigation.sections[item.id]} · {copy.unavailable}</span> : <a className="text-sm text-primary underline" href={localizedAdminHref(locale, item.href)}>{messages.navigation.sections[item.id]}</a>}</li>)}</ul></section>)}</div> : <p className="text-sm text-muted-foreground">{messages.common.noPermission}</p>}
    <a href={adminLocalePath(locale, "login")} className="text-sm text-primary underline">{messages.common.accountSecurity}</a></div>
}
