"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { useAdminSession } from "./admin-boundary"
import { Empty, errorMessage, Forbidden, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"
import type { components } from "../../../../packages/api-client/src/schema"
import { siteJSON } from "../../../../packages/api-client/src/auth"

type TemplateVersion = components["schemas"]["AdminTemplateVersion"]
type Content = { id: string; code?: string; name?: string; kind?: string; status?: string; revision?: string; listed?: boolean; sortOrder?: number; fileId?: string; latest?: TemplateVersion; latestVersion?: number; latestVersionId?: string; publishedVersionId?: string | null }
const templateEndpoint = "/api/v1/admin/catalog/templates"
const fetchContent = (signal?: AbortSignal) => siteJSON("admin", templateEndpoint, "GET", undefined, {}, signal) as Promise<{ items: Content[] }>

export function ContentConsole({ kind }: { kind: "templates" | "explore" }) {
  const { locale, t } = useAdminCopy()
  const session = useAdminSession(), canRead = session.permissions.includes("content.read")
  const list = useConsoleLoad(canRead ? signal => fetchContent(signal) : null, `${canRead}:${kind}`)
  const [actionError, setActionError] = useState("")
  const [busy, setBusy] = useState<string | null>(null)
  if (!canRead) return <Forbidden permission="content.read" />
  const title = kind === "templates" ? t("content.templates") : t("content.explore")
  async function setListing(item: Content) {
    if (!session.permissions.includes("content.publish") || !item.latest) return
    setActionError("")
    setBusy(item.id)
    try {
      await siteJSON("admin", `${templateEndpoint}/${item.id}/listing`, "POST", { expectedRevision: item.revision, listed: !item.listed, sortOrder: item.sortOrder ?? 0, reason: item.listed ? "运营下架" : "运营上架" }, {})
      list.reload()
    } catch (error) { setActionError(errorMessage(error, locale)) } finally { setBusy(null) }
  }
  async function publish(item: Content) {
    if (!session.permissions.includes("content.publish")) return
    const version = item.latest?.id
    if (!version) return
    setActionError("")
    setBusy(item.id)
    try {
      await siteJSON("admin", `${templateEndpoint}/${item.id}/publish`, "POST", { expectedRevision: item.revision, versionId: version, reason: "后台运营发布" }, {})
      list.reload()
    } catch (error) { setActionError(errorMessage(error, locale)) } finally { setBusy(null) }
  }
  return <div className="space-y-6"><header><h1 className="text-2xl font-semibold">{title}</h1><p className="mt-2 text-sm text-muted-foreground">{t("content.description")}</p></header>{actionError && <p role="alert" className="text-sm text-destructive">{actionError}</p>}<LoadState state={list.state} permission="content.read" onRetry={list.reload}>{data => <section className="overflow-x-auto rounded-xl border"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="p-3">{t("content.identifier")}</th><th className="p-3">{t("catalog.version")}</th><th className="p-3">{t("catalog.status")}</th><th className="p-3">{t("catalog.action")}</th></tr></thead><tbody>{data.items.map(item => <tr key={item.id} className="border-t"><td className="p-3 font-medium">{item.code ?? item.name ?? item.id}<span className="block text-xs text-muted-foreground">{item.kind ?? ""}</span></td><td className="p-3">v{item.latest?.version ?? "—"}</td><td className="p-3">{item.listed ? (t("content.listed")) : (t("content.unlisted"))}</td><td className="p-3">{session.permissions.includes("content.publish") && <><Button size="sm" variant="outline" disabled={busy === item.id} onClick={() => setListing(item)}>{item.listed ? t("content.unlist") : t("content.list")}</Button>{item.latest?.state === "draft" && <Button size="sm" disabled={busy === item.id} onClick={() => publish(item)}>{t("content.publish")}</Button>}</>}</td></tr>)}</tbody></table>{!data.items.length && <Empty>{t("content.empty")}</Empty>}</section>}</LoadState></div>
}
