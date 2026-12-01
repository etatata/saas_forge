"use client"
import type { ReactNode } from "react"
import { useContext } from "react"
import { usePathname } from "next/navigation"
import { Building2, Boxes, KeyRound, LayoutDashboard, UserRound, UsersRound } from "lucide-react"
import { AdminLanguageSwitcher } from "./admin-language-switcher"
import { localizedAdminHref } from "@/lib/admin-locale"
import { cn } from "@/lib/utils"
import { useSafeTranslations } from "@/lib/intl-hooks"
import { consoleSections, consoleNavigationGroups, type ConsoleSection } from "../../../../packages/api-client/src/admin-console"
import { AdminLocaleContext, createAdminLocaleValue } from "./admin-locale-provider"

const icons: Record<string, typeof LayoutDashboard> = { "/admin": LayoutDashboard, "/admin/workspaces": Building2, "/admin/users": UsersRound, "/admin/admins": KeyRound, "/admin/capabilities": Boxes, "/admin/providers": Boxes, "/admin/design": Boxes, "/admin/orders": Boxes, "/admin/refunds": Boxes }

export function AdminShell({ email, permissions, locale = "zh-CN", children }: { email: string; permissions: readonly string[]; locale?: string; children: ReactNode }) {
  const path = usePathname()
  const context = useContext(AdminLocaleContext)
  const fallback = createAdminLocaleValue(locale)
  const nextT = useSafeTranslations("admin")
  const resolvedLocale = context?.locale ?? fallback.locale
  const t = context?.t ?? (context ? nextT as typeof fallback.t : (key: string, params?: Parameters<typeof fallback.t>[1]) => key === "navigation.ariaLabel" ? fallback.messages.navigation.ariaLabel : fallback.t(key, params))
  const renderItem = ({ href, id, available }: ConsoleSection) => {
    const Icon = icons[href] ?? LayoutDashboard
    const localizedHref = localizedAdminHref(resolvedLocale, href)
    const current = localizedHref === "/admin/" + resolvedLocale ? path === localizedHref : path === localizedHref || path.startsWith(`${localizedHref}/`)
    const content = <><Icon className="size-4 shrink-0" /><span>{t(`navigation.sections.${id}`)}</span></>
    if (available === false) return <div key={href} aria-disabled="true" className="flex items-center gap-2 rounded-lg px-3 py-2 text-sm text-muted-foreground">{content}<span className="ml-auto text-xs">{t("auth.unavailable")}</span></div>
    return <a key={href} href={localizedHref} aria-current={current ? "page" : undefined} className={cn("flex items-center gap-2 rounded-lg px-3 py-2 text-sm", current ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground" : "hover:bg-sidebar-accent/60")}>{content}</a>
  }
  return (
    <div className="flex min-h-svh flex-col md:flex-row bg-background text-foreground">
      <aside className="flex w-full shrink-0 flex-col border-b md:sticky md:top-0 md:h-svh md:w-64 md:border-r bg-sidebar text-sidebar-foreground">
        <div className="flex items-center gap-2 px-5 py-5">
          <span className="font-semibold">{t("common.productName")}</span>
          <span className="rounded-md bg-sidebar-accent px-2 py-0.5 text-xs text-sidebar-accent-foreground">{t("common.consoleName")}</span>
        </div>
        <div className="px-3 pb-4"><AdminLanguageSwitcher locale={resolvedLocale} /></div>
        <nav aria-label={t("navigation.ariaLabel")} className="max-h-40 space-y-5 overflow-y-auto md:max-h-none md:flex-1 px-3 pb-5">
          <div>{consoleSections(permissions).filter(section => section.group === null).map(renderItem)}</div>
          {consoleNavigationGroups(permissions).map(group => <section key={group.id} aria-labelledby={`admin-nav-${group.id}`}>
            <h2 id={`admin-nav-${group.id}`} className="mb-1 px-3 text-xs font-medium tracking-wide text-muted-foreground">{t(`navigation.groups.${group.id}`)}</h2>
            <div className="space-y-1">{group.items.map(renderItem)}</div>
          </section>)}
        </nav>
        <a href={`/admin/${resolvedLocale}/login`} className="flex items-center gap-2 border-t px-5 py-4 text-sm hover:bg-sidebar-accent/60" title={t("common.accountSecurity")}>
          <UserRound className="size-4" /><span className="truncate">{email}</span>
        </a>
      </aside>
      <main className="min-w-0 flex-1 p-4 md:p-8">{children}</main>
    </div>
  )
}
