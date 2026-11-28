"use client"

import { Bell, Clapperboard, Coins, Compass, Film, Folder, Settings, UserRound, Users } from "lucide-react"
import { Button } from "@/components/ui/button"
import { userAppPath, userWorkspacePath } from "@/lib/user-surface"

type Section = "creative" | "projects" | "works" | "assets" | "settings" | "team" | "account" | "billing" | "notifications" | "ai" | "credits"
const assetPages = [
  ["materials", "素材"], ["products", "商品"], ["stores", "门店"],
  ["brands", "品牌"], ["characters", "角色"], ["system", "系统资料"],
] as const

export function MerchantSidebar({ workspaceId, section, assetPage, beforeNavigate, locale }: {
  workspaceId?: string
  section: Section
  assetPage?: string
  beforeNavigate?: () => boolean
  locale?: string
}) {
  const base = workspaceId ? (locale ? userWorkspacePath(locale, workspaceId) : `/w/${encodeURIComponent(workspaceId)}`) : null
  const linkClass = (active: boolean) => `flex items-center gap-2 rounded-lg px-3 py-2 text-sm ${active ? "bg-primary/10 font-medium text-primary" : "hover:bg-muted"}`
  const home = locale ? userAppPath(locale) : "/spaces"
  const settings = base ? `${base}/settings` : home
  return <aside className="flex flex-col gap-8 border-b p-5 md:min-h-svh md:border-r md:border-b-0" onClickCapture={event => {
    if (event.target instanceof Element && event.target.closest("a[href]") && beforeNavigate && !beforeNavigate()) event.preventDefault()
  }}>
    <a href={home} className="flex items-center gap-2 text-xl font-semibold"><Clapperboard className="size-6 text-primary" />SaaSForge</a>
    <nav aria-label="主导航" className="grid gap-2">
      {locale ? <>
        <a href={home} aria-current={!base ? "page" : undefined} className={linkClass(!base)}><Compass className="size-4" />控制台</a>
        <a href={base ? `${base}/ai` : `${home}/ai`} aria-current={section === "ai" ? "page" : undefined} className={linkClass(section === "ai")}><Clapperboard className="size-4" />AI 目录与运行</a>
        <a href={base ? `${base}/credits` : `${home}/credits`} aria-current={section === "credits" ? "page" : undefined} className={linkClass(section === "credits")}><Coins className="size-4" />Credits</a>
        {base && <a href={`${base}/notifications`} aria-current={section === "notifications" ? "page" : undefined} className={linkClass(section === "notifications")}><Bell className="size-4" aria-hidden="true" />通知</a>}
      </> : <>
        <a href={base ? `${base}/creative` : "/spaces"} aria-current={section === "creative" ? "page" : undefined} title={base ? undefined : "请先选择工作空间"} className={linkClass(section === "creative")}><Clapperboard className="size-4" />创作{!base && <span className="text-xs text-muted-foreground">先选择空间</span>}</a>
        <a href={base ? `${base}/projects` : "/spaces"} aria-current={section === "projects" ? "page" : undefined} title={base ? undefined : "请先选择工作空间"} className={linkClass(section === "projects")}><Film className="size-4" />项目{!base && <span className="text-xs text-muted-foreground">先选择空间</span>}</a>
        <Button disabled variant="ghost" className="justify-start" title="暂未开放"><Compass />探索</Button>
        <a href={base ? `${base}/assets/materials` : "/spaces"} aria-current={section === "assets" ? "true" : undefined} title={base ? undefined : "请先选择工作空间"} className={linkClass(section === "assets")}><Folder className="size-4" />资产{!base && <span className="text-xs text-muted-foreground">先选择空间</span>}</a>
        {base && <nav aria-label="资产分类导航" className="ml-3 grid gap-1 border-l pl-2">{assetPages.map(([path, name]) => <a key={path} href={`${base}/assets/${path}`} aria-current={section === "assets" && assetPage === path ? "page" : undefined} className={linkClass(section === "assets" && assetPage === path)}>{name}</a>)}</nav>}
        <a href={base ? `${base}/works` : "/spaces"} aria-current={section === "works" ? "page" : undefined} className={linkClass(section === "works")}><Film className="size-4" />作品{!base && <span className="text-xs text-muted-foreground">先选择空间</span>}</a>
        {base && <a href={`${base}/notifications`} aria-current={section === "notifications" ? "page" : undefined} className={linkClass(section === "notifications")}><Bell className="size-4" aria-hidden="true" />通知</a>}
      </>}
    </nav>
    <nav aria-label="账号导航" className="mt-auto grid gap-2">
      {locale ? <a href={base ? `${base}/billing` : `${home}/billing`} aria-current={section === "billing" ? "page" : undefined} className={linkClass(section === "billing")}><Coins className="size-4" />订阅与账单</a> : base && <a href={`${base}/billing`} aria-current={section === "billing" ? "page" : undefined} className={linkClass(section === "billing")}><Coins className="size-4" />用量与计费</a>}
      <a href={settings} aria-current={section === "settings" ? "page" : undefined} className={linkClass(section === "settings")}><Settings className="size-4" />空间设置</a>
      {base && <a href={`${settings}/team`} aria-current={section === "team" ? "page" : undefined} className={linkClass(section === "team")}><Users className="size-4" />团队与访问</a>}
      <a href={locale ? `${home}/account` : "/account"} aria-current={section === "account" ? "page" : undefined} className={linkClass(section === "account")}><UserRound className="size-4" />账号与安全</a>
    </nav>
  </aside>
}
