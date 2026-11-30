"use client"
import type { ReactNode } from "react"
import { usePathname } from "next/navigation"
import { Building2, Boxes, Settings2, KeyRound, LayoutDashboard, UserRound, UsersRound } from "lucide-react"
import { AdminLanguageSwitcher } from "./admin-language-switcher"
import { localizedAdminHref } from "@/lib/admin-locale"
import { adminAuthMessages } from "@/lib/admin-auth-messages"
import { cn } from "@/lib/utils"
import { consoleSections, consoleNavigationGroups, type ConsoleSection } from "../../../../packages/api-client/src/admin-console"
import { createAdminLocaleValue } from "./admin-locale-provider"

const icons: Record<string, typeof LayoutDashboard> = { "/admin": LayoutDashboard, "/admin/workspaces": Building2, "/admin/users": UsersRound, "/admin/admins": KeyRound, "/admin/operating-parameters": Settings2, "/admin/capabilities": Boxes, "/admin/providers": Boxes, "/admin/templates": Boxes, "/admin/design": Boxes, "/admin/explore-content": Boxes, "/admin/orders": Boxes, "/admin/refunds": Boxes }

export function AdminShell({ email, permissions, locale = "zh-CN", children }: { email: string; permissions: readonly string[]; locale?: string; children: ReactNode }) {
  const path = usePathname()
  const { locale: resolvedLocale, messages } = createAdminLocaleValue(locale)
  const renderItem = ({ href, id, available }: ConsoleSection) => {
    const Icon = icons[href] ?? LayoutDashboard
    const localizedHref = localizedAdminHref(resolvedLocale, href)
    const current = localizedHref === "/admin/" + resolvedLocale ? path === localizedHref : path === localizedHref || path.startsWith(`${localizedHref}/`)
    const content = <><Icon className="size-4 shrink-0" /><span>{messages.navigation.sections[id]}</span></>
    if (available === false) return <div key={href} aria-disabled="true" className="flex items-center gap-2 rounded-lg px-3 py-2 text-sm text-muted-foreground">{content}<span className="ml-auto text-xs">{adminAuthMessages(resolvedLocale).unavailable}</span></div>
    return <a key={href} href={localizedHref} aria-current={current ? "page" : undefined} className={cn("flex items-center gap-2 rounded-lg px-3 py-2 text-sm", current ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground" : "hover:bg-sidebar-accent/60")}>{content}</a>
  }
  return (
    <div className="flex min-h-svh bg-background text-foreground">
      <aside className="sticky top-0 flex h-svh w-64 shrink-0 flex-col border-r bg-sidebar text-sidebar-foreground">
        <div className="flex items-center gap-2 px-5 py-5">
          <span className="font-semibold">{messages.common.productName}</span>
          <span className="rounded-md bg-sidebar-accent px-2 py-0.5 text-xs text-sidebar-accent-foreground">{messages.common.consoleName}</span>
        </div>
        <div className="px-3 pb-4"><AdminLanguageSwitcher locale={resolvedLocale} /></div>
        <nav aria-label={messages.navigation.ariaLabel} className="flex-1 space-y-5 overflow-y-auto px-3 pb-5">
          <div>{consoleSections(permissions).filter(section => section.group === null).map(renderItem)}</div>
          {consoleNavigationGroups(permissions).map(group => <section key={group.id} aria-labelledby={`admin-nav-${group.id}`}>
            <h2 id={`admin-nav-${group.id}`} className="mb-1 px-3 text-xs font-medium tracking-wide text-muted-foreground">{messages.navigation.groups[group.id]}</h2>
            <div className="space-y-1">{group.items.map(renderItem)}</div>
          </section>)}
        </nav>
        <a href={`/admin/${resolvedLocale}/login`} className="flex items-center gap-2 border-t px-5 py-4 text-sm hover:bg-sidebar-accent/60" title={messages.common.accountSecurity}>
          <UserRound className="size-4" /><span className="truncate">{email}</span>
        </a>
      </aside>
      <main className="min-w-0 flex-1 p-8">{children}</main>
    </div>
  )
}
