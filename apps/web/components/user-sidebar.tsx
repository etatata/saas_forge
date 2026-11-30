"use client"

import { Bell, Boxes, Coins, Compass, Settings, UserRound, Users } from "lucide-react"
import { useDefaultWorkspace } from "@/components/auth/default-workspace-context"
import { userAppPath, userWorkspacePath } from "@/lib/user-surface"

type Section = "settings" | "team" | "account" | "billing" | "notifications" | "ai" | "credits"
export function UserSidebar({ workspaceId, section, beforeNavigate, locale }: {
  workspaceId?: string
  section: Section
  beforeNavigate?: () => boolean
  locale?: string
}) {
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
    <nav aria-label="主导航" className="grid gap-2">
      {locale ? <>
        <a href={dashboard} aria-current={!base ? "page" : undefined} className={linkClass(!base)}><Compass className="size-4" />控制台</a>
        <a href={base ? `${base}/ai` : `${home}/ai`} aria-current={section === "ai" ? "page" : undefined} className={linkClass(section === "ai")}><Boxes className="size-4" />AI 目录与运行</a>
        <a href={base ? `${base}/credits` : `${home}/credits`} aria-current={section === "credits" ? "page" : undefined} className={linkClass(section === "credits")}><Coins className="size-4" />Credits</a>
        {base && <a href={`${base}/notifications`} aria-current={section === "notifications" ? "page" : undefined} className={linkClass(section === "notifications")}><Bell className="size-4" aria-hidden="true" />通知</a>}
      </> : <>
        <p role="status" className="rounded-lg bg-muted px-3 py-2 text-sm text-muted-foreground">旧业务入口已下线，请使用新版用户控制台。</p>
        <a href={home} className={linkClass(false)}>返回工作空间</a>
      </>}
    </nav>
    <nav aria-label="账号导航" className="mt-auto grid gap-2">
      {locale ? <a href={base ? `${base}/billing` : `${home}/billing`} aria-current={section === "billing" ? "page" : undefined} className={linkClass(section === "billing")}><Coins className="size-4" />订阅与账单</a> : base && <a href={`${base}/billing`} aria-current={section === "billing" ? "page" : undefined} className={linkClass(section === "billing")}><Coins className="size-4" />用量与计费</a>}
      {settings && <a href={settings} aria-current={section === "settings" ? "page" : undefined} className={linkClass(section === "settings")}><Settings className="size-4" />空间设置</a>}
      {settings && <a href={`${settings}/team`} aria-current={section === "team" ? "page" : undefined} className={linkClass(section === "team")}><Users className="size-4" />团队与访问</a>}
      <a href={`${home}/account`} aria-current={section === "account" ? "page" : undefined} className={linkClass(section === "account")}><UserRound className="size-4" />账号与安全</a>
    </nav>
  </aside>
}
