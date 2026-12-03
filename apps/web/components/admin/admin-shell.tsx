"use client"

import type { ReactNode } from "react"
import { useEffect, useRef, useState } from "react"
import { Activity, BookOpen, Boxes, Building2, CreditCard, FileText, KeyRound, LayoutDashboard, LifeBuoy, Receipt, Settings2, UserRound, UsersRound } from "lucide-react"
import { usePathname } from "next/navigation"
import { AdminLanguageSwitcher } from "./admin-language-switcher"
import { localizedAdminHref } from "@/lib/admin-locale"
import { cn } from "@/lib/utils"
import { useSafeTranslations } from "@/lib/intl-hooks"
import { consoleSections, consoleNavigationGroups, type ConsoleSection } from "../../../../packages/api-client/src/admin-console"

const icons: Record<string, typeof LayoutDashboard> = {
  "/admin": LayoutDashboard,
  "/admin/workspaces": Building2,
  "/admin/users": UsersRound,
  "/admin/admins": KeyRound,
  "/admin/capabilities": Boxes,
  "/admin/providers": Boxes,
  "/admin/platform-config": Settings2,
  "/admin/design": LayoutDashboard,
  "/admin/blog": FileText,
  "/admin/docs": BookOpen,
  "/admin/credit-adjustments": CreditCard,
  "/admin/orders": Receipt,
  "/admin/refunds": Receipt,
  "/admin/model-costs": Activity,
  "/admin/ai-calls": Activity,
  "/admin/tickets": LifeBuoy,
}

type NavigationProps = {
  permissions: readonly string[]
  locale: string
  pathname: string
  onNavigate?: () => void
}

function AdminNavigation({ permissions, locale, pathname, onNavigate }: NavigationProps) {
  const t = useSafeTranslations("admin")
  const renderItem = ({ href, id, available }: ConsoleSection) => {
    const Icon = icons[href] ?? Boxes
    const localizedHref = localizedAdminHref(locale, href)
    const current = pathname === localizedHref || pathname.startsWith(`${localizedHref}/`)
    const content = <><Icon className="size-4 shrink-0" aria-hidden="true" /><span>{t(`navigation.sections.${id}`)}</span></>
    if (available === false) return <div key={href} aria-disabled="true" className="flex min-h-11 items-center gap-2 rounded-lg px-3 py-2 text-sm text-muted-foreground">{content}<span className="ml-auto text-xs">{t("auth.unavailable")}</span></div>
    return <a key={href} href={localizedHref} onClick={onNavigate} aria-current={current ? "page" : undefined} className={cn("flex min-h-11 items-center gap-2 rounded-lg px-3 py-2 text-sm transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring", current ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground" : "hover:bg-sidebar-accent/60")}>{content}</a>
  }
  return <nav aria-label={t("navigation.ariaLabel")} className="h-full min-h-0 space-y-5 overflow-y-auto px-3 pb-5">
    <div>{consoleSections(permissions).filter(section => section.group === null).map(renderItem)}</div>
    {consoleNavigationGroups(permissions).map(group => <section key={group.id} aria-labelledby={`admin-nav-${group.id}`}>
      <h2 id={`admin-nav-${group.id}`} className="mb-1 px-3 text-xs font-medium tracking-wide text-muted-foreground">{t(`navigation.groups.${group.id}`)}</h2>
      <div className="space-y-1">{group.items.map(renderItem)}</div>
    </section>)}
  </nav>
}

export function AdminShell({ email, permissions, locale = "zh-CN", children }: { email: string; permissions: readonly string[]; locale?: string; children: ReactNode }) {
  const path = usePathname()
  const resolvedLocale = locale
  const t = useSafeTranslations("admin")
  const [mobileOpen, setMobileOpen] = useState(false)
  const menuButton = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (!mobileOpen) return
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setMobileOpen(false)
        menuButton.current?.focus()
      }
    }
    document.addEventListener("keydown", closeOnEscape)
    return () => document.removeEventListener("keydown", closeOnEscape)
  }, [mobileOpen])
  const closeMobile = () => setMobileOpen(false)
  return <div className="flex min-h-svh flex-col bg-background text-foreground md:flex-row">
    <header className="flex items-center justify-between border-b bg-sidebar px-4 py-3 text-sidebar-foreground md:hidden">
      <div className="flex min-w-0 items-center gap-2"><span className="truncate font-semibold">{t("common.productName")}</span><span className="rounded-md bg-sidebar-accent px-2 py-0.5 text-xs text-sidebar-accent-foreground">{t("common.consoleName")}</span></div>
      <button ref={menuButton} type="button" aria-expanded={mobileOpen} aria-controls="admin-mobile-navigation" onClick={() => setMobileOpen(value => !value)} className="min-h-11 rounded-lg border px-3 text-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">{mobileOpen ? t("navigation.close") : t("navigation.open")}</button>
    </header>
    <aside className="hidden w-64 shrink-0 flex-col border-r bg-sidebar text-sidebar-foreground md:sticky md:top-0 md:flex md:h-svh">
      <div className="flex items-center gap-2 px-5 py-5"><span className="font-semibold">{t("common.productName")}</span><span className="rounded-md bg-sidebar-accent px-2 py-0.5 text-xs text-sidebar-accent-foreground">{t("common.consoleName")}</span></div>
      <div className="px-3 pb-4"><AdminLanguageSwitcher locale={resolvedLocale} /></div>
      <div className="min-h-0 flex-1 overflow-hidden"><AdminNavigation permissions={permissions} locale={resolvedLocale} pathname={path} /></div>
      <a href={localizedAdminHref(resolvedLocale, "/admin/login")} className="flex min-h-11 items-center gap-2 border-t px-5 py-4 text-sm hover:bg-sidebar-accent/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" title={t("common.accountSecurity")}><UserRound className="size-4" aria-hidden="true" /><span className="truncate">{email}</span></a>
    </aside>
    {mobileOpen && <div className="fixed inset-0 z-40 md:hidden"><button type="button" aria-label={t("navigation.close")} className="absolute inset-0 bg-black/40" onClick={closeMobile} /><aside id="admin-mobile-navigation" className="relative flex h-full w-[min(22rem,88vw)] flex-col bg-sidebar text-sidebar-foreground shadow-xl"><div className="flex items-center justify-between border-b px-5 py-4"><span className="font-semibold">{t("navigation.ariaLabel")}</span><button type="button" aria-label={t("navigation.close")} onClick={closeMobile} className="min-h-11 rounded-lg px-3 text-sm hover:bg-sidebar-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">{t("navigation.close")}</button></div><div className="min-h-0 flex-1 overflow-hidden py-4"><AdminNavigation permissions={permissions} locale={resolvedLocale} pathname={path} onNavigate={closeMobile} /></div><a href={localizedAdminHref(resolvedLocale, "/admin/login")} onClick={closeMobile} className="flex min-h-11 items-center gap-2 border-t px-5 py-4 text-sm hover:bg-sidebar-accent/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"><UserRound className="size-4" aria-hidden="true" /><span className="truncate">{email}</span></a></aside></div>}
    <main className="min-w-0 flex-1 p-4 md:p-8">{children}</main>
  </div>
}
