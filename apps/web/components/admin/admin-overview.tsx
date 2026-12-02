"use client"

import { Activity, AlertTriangle, ArrowRight, Boxes, Clock3, LayoutDashboard, Settings2, UsersRound } from "lucide-react"
import { useLocale } from "next-intl"
import { adminConsoleAPI, consoleSectionDefinitions, type AdminOverviewItem } from "../../../../packages/api-client/src/admin-console"
import { localizedAdminHref } from "@/lib/admin-locale"
import { Button } from "@/components/ui/button"
import { useSafeTranslations } from "@/lib/intl-hooks"
import { useAdminSession } from "./admin-boundary"
import { useConsoleLoad } from "./console-kit"

export const overviewSectionKeys = ["attention", "health", "recent"] as const
export type OverviewSectionKey = (typeof overviewSectionKeys)[number]
type OverviewStatus = AdminOverviewItem["status"]
type Translate = (key: string, params?: Record<string, string | number | Date>) => string

const sectionIcons = {
  attention: AlertTriangle,
  health: Activity,
  recent: Clock3,
} satisfies Record<OverviewSectionKey, typeof Activity>

const destinationIcons: Record<string, typeof LayoutDashboard> = {
  admins: Settings2,
  users: UsersRound,
  workspaces: LayoutDashboard,
  providers: Boxes,
  capabilities: Boxes,
  platformConfig: Settings2,
}

function sectionDefinition(key: string) {
  return consoleSectionDefinitions.find(section => section.id === key)
}

export function overviewDestinationHref(locale: string, item: Pick<AdminOverviewItem, "status" | "sectionKey">) {
  if (item.status !== "ready" || !item.sectionKey) return null
  const section = sectionDefinition(item.sectionKey)
  return section ? localizedAdminHref(locale, section.href) : null
}

export function overviewDestinationLabel(key: string, translate: Translate) {
  return translate(sectionDefinition(key)?.labelKey ?? `overview.items.${key}`)
}

export function overviewStatusLabel(status: OverviewStatus, translate: Translate) {
  return translate(`overview.status.${status}`)
}

function formatUpdatedAt(value: string | null | undefined, locale: string) {
  if (!value) return null
  const date = new Date(value)
  return Number.isNaN(date.valueOf()) ? null : date.toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" })
}

function itemSummary(item: AdminOverviewItem, locale: string, translate: Translate) {
  if (item.count !== undefined) return translate("overview.count", { count: item.count })
  const updated = formatUpdatedAt(item.updatedAt, locale)
  return updated ? translate("overview.updatedAt", { time: updated }) : null
}

export function AdminOverviewSection({ section, items, onRetry }: { section: OverviewSectionKey; items: AdminOverviewItem[]; onRetry: () => void }) {
  const locale = useLocale()
  const t = useSafeTranslations("admin")
  const Icon = sectionIcons[section]
  return (
    <section aria-labelledby={`admin-overview-${section}`} className="space-y-3 rounded-xl border bg-card p-5 text-card-foreground">
      <div className="flex items-center justify-between gap-3">
        <h2 id={`admin-overview-${section}`} className="flex items-center gap-2 font-semibold"><Icon className="size-4 text-muted-foreground" aria-hidden="true" />{t(`overview.sections.${section}`)}</h2>
        {items.length > 0 && <span className="text-xs text-muted-foreground">{t("overview.itemCount", { count: items.length })}</span>}
      </div>
      {items.length === 0 ? <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">{t("overview.empty")}</p> : <ul className="space-y-3">{items.map(item => {
        const summary = itemSummary(item, locale, t)
        const isRecoverable = item.status === "error" || item.status === "unavailable"
        return <li key={`${section}-${item.key}`} className="flex flex-wrap items-start justify-between gap-3 rounded-lg border p-3">
          <div className="min-w-0 space-y-1">
            <p className="font-medium">{overviewDestinationLabel(item.key, t)}</p>
            <p className="text-sm text-muted-foreground">{overviewStatusLabel(item.status, t)}{summary ? ` · ${summary}` : ""}</p>
          </div>
          {isRecoverable && <Button type="button" variant="outline" size="sm" onClick={onRetry}>{t("common.retry")}</Button>}
        </li>
      })}</ul>}
    </section>
  )
}

function AdminOverviewDestinations({ items }: { items: AdminOverviewItem[] }) {
  const locale = useLocale()
  const t = useSafeTranslations("admin")
  const visible = items.filter(item => overviewDestinationHref(locale, item))
  return <section aria-labelledby="admin-overview-destinations" className="space-y-3 rounded-xl border bg-card p-5 text-card-foreground">
    <div className="flex items-center justify-between gap-3">
      <h2 id="admin-overview-destinations" className="flex items-center gap-2 font-semibold"><ArrowRight className="size-4 text-muted-foreground" aria-hidden="true" />{t("overview.destinations")}</h2>
      <span className="text-xs text-muted-foreground">{t("overview.itemCount", { count: visible.length })}</span>
    </div>
    {visible.length === 0 ? <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">{t("common.noPermission")}</p> : <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">{visible.map(item => {
      const href = overviewDestinationHref(locale, item)
      if (!href) return null
      const Icon = destinationIcons[item.key] ?? Boxes
      return <a key={item.key} href={href} className="group flex min-h-11 items-center justify-between gap-3 rounded-lg border p-3 text-sm motion-safe:transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">
        <span className="flex min-w-0 items-center gap-2"><Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" /><span className="truncate">{overviewDestinationLabel(item.key, t)}</span></span>
        <ArrowRight className="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 motion-reduce:transition-none" aria-hidden="true" />
      </a>
    })}</div>}
  </section>
}

export function AdminOverview() {
  const { permissions } = useAdminSession()
  const locale = useLocale()
  const t = useSafeTranslations("admin")
  const load = useConsoleLoad(signal => adminConsoleAPI.overview(signal), `overview:${permissions.join(",")}`)
  if (load.state.status === "loading") return <div className="space-y-6"><header className="space-y-2"><h1 className="text-2xl font-semibold">{t("common.consoleName")}</h1><p className="text-sm text-muted-foreground">{t("overview.description")}</p></header><p role="status" className="text-sm text-muted-foreground">{t("common.loading")}</p></div>
  if (load.state.status === "forbidden" || load.state.status === "error") return <div className="space-y-6"><header className="space-y-2"><h1 className="text-2xl font-semibold">{t("common.consoleName")}</h1><p className="text-sm text-muted-foreground">{t("overview.description")}</p></header><div role="alert" className="flex flex-wrap items-center gap-3 rounded-xl border border-destructive p-4 text-sm text-destructive">{load.state.status === "forbidden" ? t("common.noPermission") : load.state.message}<Button type="button" variant="outline" size="sm" onClick={load.reload}>{t("common.retry")}</Button></div></div>
  const data = load.state.data
  return <div className="space-y-6">
    <header className="space-y-2"><p className="text-sm font-medium text-primary">{t("overview.eyebrow")}</p><h1 className="text-2xl font-semibold tracking-tight">{t("common.consoleName")}</h1><p className="max-w-2xl text-sm text-muted-foreground">{t("overview.description")}</p></header>
    <div className="grid gap-4 xl:grid-cols-3">{overviewSectionKeys.map(section => <AdminOverviewSection key={section} section={section} items={data[section]} onRetry={load.reload} />)}</div>
    <AdminOverviewDestinations items={data.destinations} />
    <a href={localizedAdminHref(locale, "/admin/login")} className="inline-flex min-h-11 items-center rounded-lg px-1 text-sm text-muted-foreground underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring">{t("common.accountSecurity")}</a>
  </div>
}
