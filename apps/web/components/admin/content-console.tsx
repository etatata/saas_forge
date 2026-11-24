"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { useAdminSession } from "./admin-boundary"
import { Empty, Forbidden, LoadState, useConsoleLoad } from "./console-kit"
import type { components } from "../../../../packages/api-client/src/schema"
import { catalogAPI } from "../../../../packages/api-client/src/catalog"
import { siteJSON } from "../../../../packages/api-client/src/auth"

type TemplateVersion = components["schemas"]["AdminTemplateVersion"]
type Content = { id: string; code?: string; name?: string; kind?: string; status?: string; revision?: string; listed?: boolean; sortOrder?: number; fileId?: string; latest?: TemplateVersion; latestVersion?: number; latestVersionId?: string; publishedVersionId?: string | null }
const templateEndpoint = "/api/v1/admin/catalog/templates"
const fetchContent = (kind: "templates" | "explore" | "system-assets", signal?: AbortSignal) => siteJSON("admin", kind === "system-assets" ? "/api/v1/admin/system-assets" : templateEndpoint, "GET", undefined, {}, signal) as Promise<{ items: Content[] }>

export function ContentConsole({ kind }: { kind: "templates" | "explore" | "system-assets" }) {
  const session = useAdminSession(), canRead = session.permissions.includes("content.read")
  const list = useConsoleLoad(canRead ? signal => fetchContent(kind, signal) : null, `${canRead}:${kind}`)
  const [busy, setBusy] = useState<string | null>(null)
  const [editing, setEditing] = useState<Content | null>(null)
  const [draft, setDraft] = useState({ name: "", kind: "music", evidenceRef: "", rightsBasis: "synthetic", browsable: true, previewable: true, validFrom: "", validUntil: "9999-12-31T23:59:59Z" })
  if (!canRead) return <Forbidden permission="content.read" />
  const title = kind === "templates" ? "模板管理" : kind === "explore" ? "探索内容" : "系统资料"
  async function setListing(item: Content) {
    if (!session.permissions.includes("content.publish") || (kind !== "system-assets" && !item.latest)) return
    setBusy(item.id)
    try {
      await siteJSON("admin", kind === "system-assets" ? `/api/v1/admin/system-assets/${item.id}/listing` : `${templateEndpoint}/${item.id}/listing`, "POST", { expectedRevision: item.revision, listed: !item.listed, sortOrder: item.sortOrder ?? 0, reason: item.listed ? "运营下架" : "运营上架" }, {})
      list.reload()
    } finally { setBusy(null) }
  }
  async function publish(item: Content) {
    if (!session.permissions.includes("content.publish")) return
    const version = kind === "system-assets" ? item.latestVersionId : item.latest?.id
    if (!version) return
    setBusy(item.id)
    try {
      const path = kind === "system-assets" ? `/api/v1/admin/system-assets/${item.id}/versions/${version}/publish` : `${templateEndpoint}/${item.id}/publish`
      await siteJSON("admin", path, "POST", { expectedRevision: item.revision, versionId: version, reason: "后台运营发布" }, {})
      list.reload()
    } finally { setBusy(null) }
  }
  async function saveSystemDraft() {
    if (!editing || !draft.name.trim() || !draft.evidenceRef.trim() || !session.permissions.includes("content.configure")) return
    setBusy(editing.id)
    try {
      await siteJSON("admin", `/api/v1/admin/system-assets/${editing.id}/versions`, "POST", { name: draft.name, kind: draft.kind, fileId: editing.fileId, scope: { browsable: draft.browsable, previewable: draft.previewable, generationPurposes: ["marketing"] }, license: { rightsBasis: draft.rightsBasis, evidenceRef: draft.evidenceRef, purposes: ["marketing"], validFrom: draft.validFrom || new Date().toISOString(), validUntil: draft.validUntil } }, {})
      setEditing(null); list.reload()
    } finally { setBusy(null) }
  }
  return <div className="space-y-6"><header><h1 className="text-2xl font-semibold">{title}</h1><p className="mt-2 text-sm text-muted-foreground">版本、发布状态、排序与上下架均由服务端按内容运营权限和修订号校验。</p></header>{kind === "system-assets" && editing && <section className="grid gap-3 rounded-xl border p-4 sm:grid-cols-3"><Input aria-label="资料名称" placeholder="资料名称" value={draft.name} onChange={e => setDraft({...draft,name:e.target.value})} /><select aria-label="资料类型" className="rounded-lg border bg-background px-3" value={draft.kind} onChange={e => setDraft({...draft,kind:e.target.value})}><option value="music">音乐</option><option value="sound_effect">音效</option><option value="image">图片</option><option value="voice">音色</option><option value="character">角色</option></select><select aria-label="权利依据" className="rounded-lg border bg-background px-3" value={draft.rightsBasis} onChange={e => setDraft({...draft,rightsBasis:e.target.value})}><option value="synthetic">合成</option><option value="self_owned">自有</option></select><Input aria-label="许可证据" placeholder="许可证据引用" value={draft.evidenceRef} onChange={e => setDraft({...draft,evidenceRef:e.target.value})} /><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={draft.browsable} onChange={e => setDraft({...draft,browsable:e.target.checked})} />可浏览</label><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={draft.previewable} onChange={e => setDraft({...draft,previewable:e.target.checked})} />可预览</label><Input aria-label="许可有效期" type="datetime-local" value={draft.validUntil.slice(0,16)} onChange={e => setDraft({...draft,validUntil:e.target.value ? new Date(e.target.value).toISOString() : draft.validUntil})} /><div className="flex gap-2"><Button onClick={saveSystemDraft} disabled={busy===editing.id}>保存版本草稿</Button><Button variant="ghost" onClick={() => setEditing(null)}>取消</Button></div></section>}<LoadState state={list.state} permission="content.read" onRetry={list.reload}>{data => <section className="overflow-x-auto rounded-xl border"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="p-3">标识</th><th className="p-3">版本</th><th className="p-3">状态</th><th className="p-3">操作</th></tr></thead><tbody>{data.items.map(item => <tr key={item.id} className="border-t"><td className="p-3 font-medium">{item.code ?? item.name ?? item.id}<span className="block text-xs text-muted-foreground">{item.kind ?? ""}</span>{kind !== "system-assets" && item.latest?.productionProfileKey && <TemplateProfileReference version={item.latest} canReadCatalog={session.permissions.includes("catalog.read")} />}</td><td className="p-3">v{item.latest?.version ?? item.latestVersion ?? "—"}</td><td className="p-3">{kind === "system-assets" ? (item.status === "archived" ? "安全停用" : item.listed ? "上架" : "下架") : item.listed ? "上架" : "下架"}</td><td className="p-3">{session.permissions.includes("content.publish") && item.status !== "archived" && <><Button size="sm" variant="outline" disabled={busy === item.id} onClick={() => setListing(item)}>{item.listed ? "下架" : "上架"}</Button>{kind === "system-assets" && session.permissions.includes("content.configure") && <Button size="sm" variant="outline" onClick={() => { setEditing(item); setDraft({name:item.name ?? "", kind:item.kind ?? "music", evidenceRef: "", rightsBasis: "synthetic", browsable:true, previewable:true, validFrom:"", validUntil:"9999-12-31T23:59:59Z"}) }}>编辑版本</Button>}{((kind === "system-assets" && item.latestVersionId !== item.publishedVersionId) || (kind !== "system-assets" && item.latest?.state === "draft")) && <Button size="sm" disabled={busy === item.id} onClick={() => publish(item)}>发布草稿</Button>}</>}</td></tr>)}</tbody></table>{!data.items.length && <Empty>暂无内容</Empty>}</section>}</LoadState></div>
}

function TemplateProfileReference({ version, canReadCatalog }: { version: TemplateVersion; canReadCatalog: boolean }) {
  const source = useConsoleLoad(canReadCatalog ? signal => catalogAPI.preview(version.skillId, version.skillVersionId, signal) : null, `${version.skillId}:${version.skillVersionId}:${version.productionProfileKey}:${canReadCatalog}`)
  if (!canReadCatalog) return <p className="mt-2 text-xs font-normal text-muted-foreground">此模板有专属规范引用，需要目录查看权限核对来源。</p>
  return <div className="mt-2 space-y-1 text-xs font-normal"><LoadState state={source.state} permission="catalog.read" onRetry={source.reload}>{data => {
    const profile = data.version.id === version.skillVersionId && data.version.state === "published" ? data.version.productionProfiles?.find(item => item.key === version.productionProfileKey) : undefined
    return profile ? <><p>专属制作规范：{profile.name}</p><p className="break-all text-muted-foreground">绑定技能版本 {data.version.id} · {profile.key}</p></> : <p role="alert">专属规范来源不可用，请核对绑定的已发布技能版本。</p>
  }}</LoadState></div>
}
