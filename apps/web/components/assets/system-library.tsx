"use client"

import { MerchantSidebar } from "@/components/merchant-sidebar"

import { useEffect, useState, useSyncExternalStore } from "react"
import { ChevronUp, Image as ImageIcon, Info, LoaderCircle, Lock, Music, Search, Waves } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { SystemAssetsStore, type SystemAssetFilter } from "../../../../packages/api-client/src/system-assets-store"
import { readSystemAssetPreview, type ProjectSystemAsset, type SystemAsset } from "../../../../packages/api-client/src/system-assets"

const kinds: [SystemAssetFilter["kind"], string][] = [["", "全部"], ["music", "音乐"], ["sound_effect", "音效"], ["image", "图片"]]
const kindLabel: Record<SystemAsset["kind"], string> = { music: "音乐", sound_effect: "音效", image: "图片" }
const stateLabel: Record<ProjectSystemAsset["state"], string> = { usable: "可用", archived: "已下架", not_usable: "已不可用于生成", closed: "暂未开放" }
const stateTone: Record<ProjectSystemAsset["state"], string> = { usable: "bg-emerald-100 text-emerald-800", archived: "bg-destructive/10 text-destructive", not_usable: "bg-amber-100 text-amber-800", closed: "bg-muted text-muted-foreground" }
const usable = (item: SystemAsset) => item.generationPurposes.includes("marketing")
const scopeLabel = (item: SystemAsset) => item.previewable && usable(item) ? "可试听 · 可选入营销项目" : item.previewable ? "仅试听，不可选入" : usable(item) ? "可选入营销项目（不开放试听）" : "仅浏览"

function KindIcon({ kind }: { kind: SystemAsset["kind"] }) {
  const Icon = kind === "music" ? Music : kind === "sound_effect" ? Waves : ImageIcon
  return <span className="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary"><Icon className="size-5" /></span>
}

function Preview({ workspaceId, item }: { workspaceId: string; item: SystemAsset }) {
  const [url, setUrl] = useState("")
  const [error, setError] = useState("")
  useEffect(() => {
    const request = new AbortController()
    let active = true, objectUrl = ""
    void readSystemAssetPreview(workspaceId, item.id, request.signal)
      .then(blob => { if (active) { objectUrl = URL.createObjectURL(blob); setUrl(objectUrl) } })
      .catch(e => { if (active) setError(e instanceof Error ? e.message : "预览加载失败") })
    return () => { active = false; request.abort(); if (objectUrl) URL.revokeObjectURL(objectUrl) }
  }, [workspaceId, item.id])
  if (error) return <p role="alert" className="text-sm text-destructive">预览加载失败：{error}</p>
  if (!url) return <div role="status" className="flex items-center gap-2 text-sm text-muted-foreground"><LoaderCircle className="size-4 animate-spin" />正在加载预览</div>
  // 私有鉴权代理不交给共享图片优化缓存。
  if (item.kind === "image") return <img src={url} alt={`${item.name} 预览`} className="max-h-64 rounded-lg border object-contain" />
  return <audio aria-label={`${item.name} 试听`} src={url} controls preload="metadata" className="w-full" />
}

export function SystemLibrary({ workspaceId }: { workspaceId: string }) {
  const [store] = useState(() => new SystemAssetsStore(workspaceId))
  const data = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  const [query, setQuery] = useState("")
  const [kind, setKind] = useState<SystemAssetFilter["kind"]>("")
  const [expanded, setExpanded] = useState("")
  useEffect(() => { void store.load({ kind, q: query }) }, [store, kind, query])
  useEffect(() => { void store.loadProjects() }, [store])
  useEffect(() => () => store.dispose(), [store])
  if (data.denied) return <main className="p-8"><p role="alert">{data.error || "身份或空间权限已变化，请重新加载页面。"}</p><a href="/spaces" className="mt-4 inline-block underline">返回空间列表</a></main>
  const tabs = [["materials", "素材"], ["products", "商品"], ["stores", "门店"], ["brands", "品牌"], ["characters", "角色"], ["system", "系统资料"]]
  const project = data.projects.find(p => p.id === data.projectId)
  const projectPicker = (label: string) => <label className="flex flex-wrap items-center gap-2 text-sm"><span className="font-medium">{label}</span>
    <select value={data.projectId} disabled={data.pending || data.projects.length === 0} onChange={e => void store.chooseProject(e.target.value)} className="min-w-48 rounded-lg border bg-background px-2 py-1.5">
      {data.projects.length === 0 && <option value="">当前空间还没有项目</option>}
      {data.projects.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
    </select>
  </label>
  return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
    <MerchantSidebar workspaceId={workspaceId} section="assets" assetPage="system" />
    <main className="min-w-0 space-y-6 p-6 lg:p-10">
      <header><h1 className="text-3xl font-semibold">资产</h1></header>
      <nav aria-label="资产分类" className="flex gap-6 border-b pb-3">{tabs.map(([path, label]) => <a key={path} href={`/w/${workspaceId}/assets/${path}`} aria-current={path === "system" ? "page" : undefined} className={path === "system" ? "font-semibold text-primary" : "text-muted-foreground"}>{label}</a>)}</nav>
      {data.open === false && <section aria-label="系统资料" className="grid place-items-center gap-3 rounded-2xl border p-12 text-center">
        <Lock className="size-10 text-muted-foreground" />
        <h2 className="text-xl font-semibold">暂未开放</h2>
        <p className="max-w-md text-sm text-muted-foreground">平台尚未开放系统资料。开放后可在此试听平台提供的音乐、音效和图片，并把允许生成使用的资料选入本空间项目。</p>
        {data.error && <p role="alert" className="text-sm text-destructive">{data.error}</p>}
      </section>}
      {data.open === false && data.projects.length > 0 && projectPicker("查看项目")}
      {data.open !== false && <>
        <p className="text-sm text-muted-foreground">浏览平台提供的系统资料。试听/预览不代表可以使用；只有标注“可选入”的资料能加入本空间项目用于营销生成。</p>
        <div className="flex flex-wrap items-center gap-3">
          <label className="relative max-w-sm flex-1"><span className="sr-only">搜索系统资料</span><Search className="absolute left-3 top-2.5 size-4 text-muted-foreground" /><Input value={query} maxLength={100} onValueChange={setQuery} placeholder="搜索系统资料" className="pl-9" /></label>
          <div role="group" aria-label="资料类型" className="flex flex-wrap gap-2">{kinds.map(([value, label]) => <Button key={value || "all"} type="button" size="sm" variant={kind === value ? "secondary" : "outline"} aria-pressed={kind === value} onClick={() => { setKind(value); setExpanded("") }}>{label}</Button>)}</div>
        </div>
        {projectPicker("选入目标项目")}
        {data.error && <p role="alert" className="rounded-lg border border-destructive p-3 text-sm text-destructive">{data.error}</p>}
        {data.notice && <p role="status" className="rounded-lg bg-emerald-50 p-3 text-sm">{data.notice}</p>}
        <section aria-label="系统资料列表" aria-busy={data.pending} className="overflow-x-auto rounded-2xl border">
          <table className="w-full min-w-[640px] text-sm">
            <thead className="border-b text-left"><tr><th className="p-4 font-medium">资料名称</th><th className="p-4 font-medium">类型</th><th className="p-4 font-medium">使用范围</th><th className="p-4 font-medium">操作</th></tr></thead>
            <tbody>
              {data.items.length === 0 && !data.pending && data.open && <tr><td colSpan={4} className="p-6 text-center text-muted-foreground">{query || kind ? "没有匹配的系统资料" : "暂无可浏览的系统资料"}</td></tr>}
              {data.items.flatMap(item => {
                const open = expanded === item.id
                return [<tr key={item.id} className="border-b last:border-b-0">
                  <td className="p-4"><span className="flex items-center gap-3"><KindIcon kind={item.kind} /><span className="font-medium">{item.name}</span></span></td>
                  <td className="p-4">{kindLabel[item.kind]}</td>
                  <td className="p-4 text-muted-foreground">{scopeLabel(item)}</td>
                  <td className="p-4"><span className="flex items-center gap-2">
                    <Button type="button" variant="ghost" size="sm" disabled={!item.previewable} title={item.previewable ? undefined : "未开放试听/预览"} aria-expanded={open} onClick={() => setExpanded(open ? "" : item.id)}>{open ? <><ChevronUp />收起</> : "预览"}</Button>
                    <Button type="button" variant="outline" size="sm" disabled={data.pending || !usable(item) || !project} title={usable(item) ? undefined : "仅开放试听，不能选入项目"} onClick={() => void store.select(item.id)}>选入项目</Button>
                  </span></td>
                </tr>, open && <tr key={`${item.id}-preview`} className="border-b bg-muted/30"><td colSpan={4} className="p-4"><Preview workspaceId={workspaceId} item={item} /></td></tr>]
              })}
            </tbody>
          </table>
          {data.nextCursor && <div className="border-t p-3"><Button variant="outline" size="sm" disabled={data.pending} onClick={() => void store.loadMore()}>加载更多</Button></div>}
        </section>
      </>}
      {project && <section aria-label="项目中的系统资料" className="space-y-3 rounded-2xl border p-5">
        <h2 className="text-lg font-semibold">「{project.name}」中的系统资料</h2>
        {data.references.length === 0 && <p className="text-sm text-muted-foreground">该项目尚未选入系统资料。</p>}
        {data.references.map(ref => <div key={`${ref.assetId}:${ref.purpose}`} className="space-y-2 rounded-xl border p-3 text-sm">
          <div className="flex flex-wrap items-center gap-3"><KindIcon kind={ref.kind} /><span className="font-medium">{ref.name}</span><span className="text-muted-foreground">{kindLabel[ref.kind]} · 营销用途</span><span className={`ml-auto rounded-full px-2 py-0.5 text-xs ${stateTone[ref.state]}`}>{stateLabel[ref.state]}</span></div>
          {(ref.state === "archived" || ref.state === "not_usable") && <div className="rounded-lg bg-amber-50 p-3">
            <p>该资料{ref.state === "archived" ? "已下架" : "已不可用于生成"}，已选入的引用保留但不能用于新的生成提交。{ref.alternatives.length ? "可选入以下同类型资料替代：" : "暂无同类型可替代资料。"}</p>
            {ref.alternatives.length > 0 && <ul className="mt-2 grid gap-2">{ref.alternatives.map(alt => <li key={alt.id} className="flex items-center gap-2"><span className="flex-1">{alt.name}</span><Button type="button" size="sm" variant="outline" disabled={data.pending} onClick={() => void store.select(alt.id)}>选入替代项</Button></li>)}</ul>}
          </div>}
          {ref.state === "closed" && <p className="text-muted-foreground">系统资料暂未开放，引用保留，开放前不能用于生成提交。</p>}
        </div>)}
        <p className="flex items-center gap-1 text-xs text-muted-foreground"><Info className="size-3.5" />选入会记录精确文件版本；提交生成前须重新执行授权检查。</p>
      </section>}
    </main>
  </div>
}
