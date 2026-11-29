"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { useAdminSession } from "./admin-boundary"
import { Empty, Forbidden, LoadState, useConsoleLoad } from "./console-kit"
import type { components } from "../../../../packages/api-client/src/schema"
import { catalogAPI } from "../../../../packages/api-client/src/catalog"
import { siteJSON } from "../../../../packages/api-client/src/auth"

type TemplateVersion = components["schemas"]["AdminTemplateVersion"]
type Content = { id: string; code?: string; name?: string; kind?: string; status?: string; revision?: string; listed?: boolean; sortOrder?: number; fileId?: string; latest?: TemplateVersion; latestVersion?: number; latestVersionId?: string; publishedVersionId?: string | null }
const templateEndpoint = "/api/v1/admin/catalog/templates"
const fetchContent = (signal?: AbortSignal) => siteJSON("admin", templateEndpoint, "GET", undefined, {}, signal) as Promise<{ items: Content[] }>

export function ContentConsole({ kind }: { kind: "templates" | "explore" }) {
  const session = useAdminSession(), canRead = session.permissions.includes("content.read")
  const list = useConsoleLoad(canRead ? signal => fetchContent(signal) : null, `${canRead}:${kind}`)
  const [busy, setBusy] = useState<string | null>(null)
  if (!canRead) return <Forbidden permission="content.read" />
  const title = kind === "templates" ? "模板管理" : "探索内容"
  async function setListing(item: Content) {
    if (!session.permissions.includes("content.publish") || !item.latest) return
    setBusy(item.id)
    try {
      await siteJSON("admin", `${templateEndpoint}/${item.id}/listing`, "POST", { expectedRevision: item.revision, listed: !item.listed, sortOrder: item.sortOrder ?? 0, reason: item.listed ? "运营下架" : "运营上架" }, {})
      list.reload()
    } finally { setBusy(null) }
  }
  async function publish(item: Content) {
    if (!session.permissions.includes("content.publish")) return
    const version = item.latest?.id
    if (!version) return
    setBusy(item.id)
    try {
      await siteJSON("admin", `${templateEndpoint}/${item.id}/publish`, "POST", { expectedRevision: item.revision, versionId: version, reason: "后台运营发布" }, {})
      list.reload()
    } finally { setBusy(null) }
  }
  return <div className="space-y-6"><header><h1 className="text-2xl font-semibold">{title}</h1><p className="mt-2 text-sm text-muted-foreground">版本、发布状态、排序与上下架均由服务端按内容运营权限和修订号校验。</p></header><LoadState state={list.state} permission="content.read" onRetry={list.reload}>{data => <section className="overflow-x-auto rounded-xl border"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="p-3">标识</th><th className="p-3">版本</th><th className="p-3">状态</th><th className="p-3">操作</th></tr></thead><tbody>{data.items.map(item => <tr key={item.id} className="border-t"><td className="p-3 font-medium">{item.code ?? item.name ?? item.id}<span className="block text-xs text-muted-foreground">{item.kind ?? ""}</span>{item.latest?.productionProfileKey && <TemplateProfileReference version={item.latest} canReadCatalog={session.permissions.includes("catalog.read")} />}</td><td className="p-3">v{item.latest?.version ?? "—"}</td><td className="p-3">{item.listed ? "上架" : "下架"}</td><td className="p-3">{session.permissions.includes("content.publish") && <><Button size="sm" variant="outline" disabled={busy === item.id} onClick={() => setListing(item)}>{item.listed ? "下架" : "上架"}</Button>{item.latest?.state === "draft" && <Button size="sm" disabled={busy === item.id} onClick={() => publish(item)}>发布草稿</Button>}</>}</td></tr>)}</tbody></table>{!data.items.length && <Empty>暂无内容</Empty>}</section>}</LoadState></div>
}

function TemplateProfileReference({ version, canReadCatalog }: { version: TemplateVersion; canReadCatalog: boolean }) {
  const source = useConsoleLoad(canReadCatalog ? signal => catalogAPI.preview(version.skillId, version.skillVersionId, signal) : null, `${version.skillId}:${version.skillVersionId}:${version.productionProfileKey}:${canReadCatalog}`)
  if (!canReadCatalog) return <p className="mt-2 text-xs font-normal text-muted-foreground">此模板有专属规范引用，需要目录查看权限核对来源。</p>
  return <div className="mt-2 space-y-1 text-xs font-normal"><LoadState state={source.state} permission="catalog.read" onRetry={source.reload}>{data => {
    const profile = data.version.id === version.skillVersionId && data.version.state === "published" ? data.version.productionProfiles?.find(item => item.key === version.productionProfileKey) : undefined
    return profile ? <><p>专属制作规范：{profile.name}</p><p className="break-all text-muted-foreground">绑定技能版本 {data.version.id} · {profile.key}</p></> : <p role="alert">专属规范来源不可用，请核对绑定的已发布技能版本。</p>
  }}</LoadState></div>
}
