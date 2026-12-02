"use client"

import { Bell, Boxes, Coins, Compass, Settings, UserRound } from "lucide-react"
import Link from "next/link"
import { useDefaultWorkspace } from "@/components/auth/default-workspace-context"
import { userAppPath, userWorkspacePath } from "@/lib/user-surface"
import { useTranslations } from "@/lib/intl-hooks"

type Section = "settings" | "team" | "account" | "billing" | "notifications" | "ai" | "credits"
export function UserSidebar({ workspaceId, section, beforeNavigate, locale }: {
  workspaceId?: string
  section: Section
  beforeNavigate?: () => boolean
  locale?: string
}) {
  const t = useTranslations("userConsole")
  const { workspace } = useDefaultWorkspace()
  const defaultId = locale ? workspace?.id : workspaceId
  const base = defaultId ? userWorkspacePath(locale ?? "zh-CN", defaultId) : null
  const linkClass = (active: boolean) => `flex min-h-11 items-center gap-2 rounded-lg px-3 py-2 text-sm outline-none transition-colors focus-visible:ring-3 focus-visible:ring-ring/50 active:bg-muted ${active ? "bg-primary/10 font-medium text-primary" : "hover:bg-muted"}`
  const home = userAppPath(locale ?? "zh-CN")
  const dashboard = base && locale ? `${base}/ai` : home
  const settingsId = (section === "settings" || section === "team") && workspaceId ? workspaceId : defaultId
  const settings = settingsId ? userWorkspacePath(locale ?? "zh-CN", settingsId, "settings") : undefined
  return <aside className="flex flex-col gap-8 border-b p-5 md:min-h-svh md:border-r md:border-b-0" onClickCapture={event => {
    if (event.target instanceof Element && event.target.closest("a[href]") && beforeNavigate && !beforeNavigate()) event.preventDefault()
  }}>
    <Link href={dashboard} className="flex items-center gap-2 text-xl font-semibold">SaaSForge</Link>
    <nav aria-label={t("mainNavigation")} className="grid gap-2">
      {locale ? <>
        <Link href={dashboard} aria-current={!base ? "page" : undefined} className={linkClass(!base)}><Compass className="size-4" />{t("title")}</Link>
        <Link href={base ? `${base}/ai` : `${home}/ai`} aria-current={section === "ai" ? "page" : undefined} className={linkClass(section === "ai")}><Boxes className="size-4" />{t("ai")}</Link>
        <Link href={base ? `${base}/credits` : `${home}/credits`} aria-current={section === "credits" ? "page" : undefined} className={linkClass(section === "credits")}><Coins className="size-4" />{t("credits")}</Link>
        {base && <Link href={`${base}/notifications`} aria-current={section === "notifications" ? "page" : undefined} className={linkClass(section === "notifications")}><Bell className="size-4" aria-hidden="true" />{t("notifications")}</Link>}
      </> : <>
        <p role="status" className="rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">{t("legacyNotice")}</p>
        <Link href={home} className={linkClass(false)}>{t("backToWorkspace")}</Link>
      </>}
    </nav>
    <nav aria-label={t("accountNavigation")} className="mt-auto grid gap-2">
      {locale ? <Link href={base ? `${base}/billing` : `${home}/billing`} aria-current={section === "billing" ? "page" : undefined} className={linkClass(section === "billing")}><Coins className="size-4" />{t("billing")}</Link> : base && <Link href={`${base}/billing`} aria-current={section === "billing" ? "page" : undefined} className={linkClass(section === "billing")}><Coins className="size-4" />{t("billing")}</Link>}
      {settings && <Link href={settings} aria-current={section === "settings" ? "page" : undefined} className={linkClass(section === "settings")}><Settings className="size-4" />{t("settings")}</Link>}
      <Link href={`${home}/account`} aria-current={section === "account" ? "page" : undefined} className={linkClass(section === "account")}><UserRound className="size-4" />{t("account")}</Link>
    </nav>
  </aside>
}
