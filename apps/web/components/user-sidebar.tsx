"use client"

import { Bell, Boxes, Coins, Compass, Settings, UserRound } from "lucide-react"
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
  const linkClass = (active: boolean) => `flex items-center gap-2 rounded-lg px-3 py-2 text-sm ${active ? "bg-primary/10 font-medium text-primary" : "hover:bg-muted"}`
  const home = userAppPath(locale ?? "zh-CN")
  const dashboard = base && locale ? `${base}/ai` : home
  const settingsId = (section === "settings" || section === "team") && workspaceId ? workspaceId : defaultId
  const settings = settingsId ? userWorkspacePath(locale ?? "zh-CN", settingsId, "settings") : undefined
  return <aside className="flex flex-col gap-8 border-b p-5 md:min-h-svh md:border-r md:border-b-0" onClickCapture={event => {
    if (event.target instanceof Element && event.target.closest("a[href]") && beforeNavigate && !beforeNavigate()) event.preventDefault()
  }}>
    <a href={dashboard} className="flex items-center gap-2 text-xl font-semibold">SaaSForge</a>
    <nav aria-label={t("mainNavigation")} className="grid gap-2">
      {locale ? <>
        <a href={dashboard} aria-current={!base ? "page" : undefined} className={linkClass(!base)}><Compass className="size-4" />{t("title")}</a>
        <a href={base ? `${base}/ai` : `${home}/ai`} aria-current={section === "ai" ? "page" : undefined} className={linkClass(section === "ai")}><Boxes className="size-4" />{t("ai")}</a>
        <a href={base ? `${base}/credits` : `${home}/credits`} aria-current={section === "credits" ? "page" : undefined} className={linkClass(section === "credits")}><Coins className="size-4" />{t("credits")}</a>
        {base && <a href={`${base}/notifications`} aria-current={section === "notifications" ? "page" : undefined} className={linkClass(section === "notifications")}><Bell className="size-4" aria-hidden="true" />{t("notifications")}</a>}
      </> : <>
        <p role="status" className="rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">{t("legacyNotice")}</p>
        <a href={home} className={linkClass(false)}>{t("backToWorkspace")}</a>
      </>}
    </nav>
    <nav aria-label={t("accountNavigation")} className="mt-auto grid gap-2">
      {locale ? <a href={base ? `${base}/billing` : `${home}/billing`} aria-current={section === "billing" ? "page" : undefined} className={linkClass(section === "billing")}><Coins className="size-4" />{t("billing")}</a> : base && <a href={`${base}/billing`} aria-current={section === "billing" ? "page" : undefined} className={linkClass(section === "billing")}><Coins className="size-4" />{t("billing")}</a>}
      {settings && <a href={settings} aria-current={section === "settings" ? "page" : undefined} className={linkClass(section === "settings")}><Settings className="size-4" />{t("settings")}</a>}
      <a href={`${home}/account`} aria-current={section === "account" ? "page" : undefined} className={linkClass(section === "account")}><UserRound className="size-4" />{t("account")}</a>
    </nav>
  </aside>
}
