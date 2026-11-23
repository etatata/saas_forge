"use client"

import { MerchantSidebar } from "@/components/merchant-sidebar"

import { useEffect, useRef, useState, useSyncExternalStore } from "react"
import { AudioLines, Film, Grid2X2, ImagePlus, List, LoaderCircle, Plus, Search, Tag, UploadCloud } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { MaterialsStore } from "../../../../packages/api-client/src/materials-store"
import { readMaterialPreview, type MaterialUpload } from "../../../../packages/api-client/src/materials"
import { RestrictionNotice, useWorkspaceRestricted } from "@/components/workspaces/restriction-notice"
import { WorkMaterials } from "./work-materials"

const kinds = [{ value: "", label: "全部" }, { value: "image", label: "图片" }, { value: "video", label: "视频" }, { value: "audio", label: "音频" }]
const statusLabel = (item: MaterialUpload) => ({ ready: "已就绪", rejected: "验证失败", validating: "解析中", uploaded: "待验证", awaiting_upload: "待上传" })[item.state]

export function MaterialPreview({ item, workspaceId }: { item: MaterialUpload; workspaceId: string }) {
  const [failed, setFailed] = useState(false)
  const [url, setUrl] = useState("")
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const request = new AbortController()
    let active = true, objectUrl = ""
    void readMaterialPreview(workspaceId, { id: item.id, versionId: item.versionId }, request.signal).then(blob => {
      if (!active) return
      objectUrl = URL.createObjectURL(blob); setUrl(objectUrl)
    }).catch(() => { if (active) setFailed(true) })
    return () => { active = false; request.abort(); if (objectUrl) URL.revokeObjectURL(objectUrl) }
  }, [workspaceId, item.id, item.versionId, attempt])
  if (failed) return <div className="grid h-44 place-content-center gap-2 bg-muted p-4"><p role="alert">预览加载失败</p><Button variant="outline" onClick={() => { setFailed(false); setUrl(""); setAttempt(value => value + 1) }}>重试预览</Button></div>
  if (!url) return <div role="status" className="grid h-44 place-items-center bg-muted"><LoaderCircle className="size-6 animate-spin" /><span className="sr-only">正在加载预览</span></div>
  if (item.media?.kind === "image") return <div className="relative h-44"><ImagePlus className="absolute inset-0 m-auto size-10 text-muted-foreground" />{/* 私有鉴权代理不交给共享图片优化缓存。 */}<img src={url} alt={item.name} onError={() => setFailed(true)} className="relative h-44 w-full object-cover" /></div>
  if (item.media?.kind === "video") return <video aria-label={`${item.name} 视频预览`} src={url} controls preload="metadata" onError={() => setFailed(true)} className="h-44 w-full bg-muted object-contain" />
  return <div className="flex h-44 flex-col items-center justify-center gap-4 bg-primary/5 p-4"><AudioLines className="size-10 text-primary" /><audio aria-label={`${item.name} 音频试听`} src={url} controls preload="metadata" onError={() => setFailed(true)} className="w-full" /></div>
}

export function MaterialsLibrary({ workspaceId }: { workspaceId: string }) {
  const [store] = useState(() => new MaterialsStore(workspaceId))
  const data = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  const [query, setQuery] = useState("")
  const [kind, setKind] = useState("")
  const [folderId, setFolderId] = useState("")
  const [tag, setTag] = useState("")
  const [state, setState] = useState("")
  const [view, setView] = useState<"grid" | "list">("grid")
  const [newFolder, setNewFolder] = useState("")
  const [editing, setEditing] = useState(false)
  const [targetFolder, setTargetFolder] = useState("keep")
  const [tags, setTags] = useState("")
  const input = useRef<HTMLInputElement>(null)
  const restricted = useWorkspaceRestricted(workspaceId)
  useEffect(() => { void store.load({ q: query, kind, folderId, tag, state }) }, [store, query, kind, folderId, tag, state])
  useEffect(() => () => store.dispose(), [store])
  const selected = data.items.filter(item => data.selected.includes(item.id))
  const mutationPending = data.pending && !data.loading
  const filtersActive = !!(query || kind || folderId || tag || state)
  const refresh = () => store.load({ q: query, kind, folderId, tag, state })

  return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
    <MerchantSidebar workspaceId={workspaceId} section="assets" assetPage="materials" />
    <main className="min-w-0 space-y-6 p-6 lg:p-10">
      <header className="flex flex-wrap items-center justify-between gap-4">
        <div><h1 className="text-3xl font-semibold tracking-tight">素材</h1><p className="mt-2 text-sm text-muted-foreground">上传并整理图片、视频和音频，选择已就绪素材用于营销。</p></div>
        <input ref={input} type="file" aria-label="选择上传素材" multiple accept="image/png,image/jpeg,audio/wav,video/mp4" hidden onChange={event => { const files = Array.from(event.target.files ?? []); event.target.value = ""; void store.upload(files) }} />
        <Button onClick={() => input.current?.click()} disabled={data.pending || restricted} title={restricted ? "空间已被平台限制" : undefined}><UploadCloud />上传素材</Button>
      </header>
      {restricted && <RestrictionNotice />}
      <nav aria-label="资产分类" className="flex gap-6 border-b pb-3"><a href={`/w/${workspaceId}/assets/materials`} aria-current="page" className="font-semibold text-primary">素材</a><a href={`/w/${workspaceId}/assets/products`}>商品</a><a href={`/w/${workspaceId}/assets/stores`}>门店</a><a href={`/w/${workspaceId}/assets/brands`}>品牌</a><a href={`/w/${workspaceId}/assets/characters`}>角色</a><a href={`/w/${workspaceId}/assets/system`}>系统资料</a></nav>
      <div className="flex flex-wrap gap-3">
        <label className="relative min-w-60 flex-1"><span className="sr-only">搜索素材名称</span><Search className="absolute left-3 top-2.5 size-4 text-muted-foreground" /><Input value={query} onValueChange={setQuery} placeholder="搜索素材名称" disabled={mutationPending} className="pl-9" /></label>
        <Input aria-label="按标签筛选" value={tag} onValueChange={setTag} placeholder="标签" disabled={mutationPending} className="w-32" />
        <select aria-label="素材状态" value={state} disabled={mutationPending} onChange={event => setState(event.target.value)} className="rounded-lg border bg-background px-3"><option value="">全部状态</option><option value="ready">已就绪</option><option value="validating">解析中</option><option value="uploaded">待验证</option><option value="awaiting_upload">待上传</option><option value="rejected">验证失败</option></select>
        <select aria-label="素材目录" value={folderId} disabled={mutationPending} onChange={event => setFolderId(event.target.value)} className="rounded-lg border bg-background px-3"><option value="">全部目录</option>{data.folders.map(folder => <option key={folder.id} value={folder.id}>{folder.name}</option>)}</select>
        <Button variant="outline" disabled={data.pending} onClick={() => void refresh()}>刷新</Button>
      </div>
      <form className="flex max-w-md gap-2" onSubmit={event => { event.preventDefault(); if (newFolder.trim()) void store.createFolder(newFolder.trim()) }}>
        <Input aria-label="新目录名称" value={newFolder} onValueChange={setNewFolder} maxLength={80} placeholder="新目录名称" />
        <Button type="submit" variant="outline" disabled={data.pending || !newFolder.trim()}><Plus />新建目录</Button>
      </form>
      <div className="flex flex-wrap items-center gap-2 border-b pb-3">
        {kinds.map(option => <Button key={option.value} disabled={mutationPending} variant={kind === option.value ? "default" : "outline"} onClick={() => setKind(option.value)}>{option.label}</Button>)}
        <div className="ml-auto flex gap-2"><Button variant="outline" aria-label="网格视图" aria-pressed={view === "grid"} onClick={() => setView("grid")}><Grid2X2 /></Button><Button variant="outline" aria-label="列表视图" aria-pressed={view === "list"} onClick={() => setView("list")}><List /></Button></div>
      </div>
      {data.error && <div role="alert" className="flex flex-wrap items-center gap-3 rounded-lg border border-destructive p-3 text-sm text-destructive"><span>{data.error}</span><Button variant="outline" disabled={data.pending} onClick={() => void refresh()}>重新加载</Button><a href="/spaces" className="underline">返回空间列表</a></div>}
      {data.outcomes.length > 0 && <section aria-label="逐项处理结果" aria-live="polite" className="space-y-2 rounded-xl border p-4"><h2 className="font-semibold">处理结果</h2>{data.outcomes.map(result => <div key={result.id} className="flex flex-wrap items-center gap-3 text-sm"><span className="break-all font-medium">{result.name}</span><span className={result.status === "error" ? "text-destructive" : "text-muted-foreground"}>{result.message}</span>{result.status === "error" && result.file && <Button size="sm" variant="outline" disabled={data.pending} onClick={() => void store.retryUpload(result.id)}>重试此文件</Button>}</div>)}</section>}
      {data.loading && <p role="status" className="flex items-center gap-2"><LoaderCircle className="size-4 animate-spin" />正在加载素材…</p>}
      {!data.loading && data.items.length === 0 && !data.error && <section className="rounded-2xl border border-dashed p-12 text-center"><ImagePlus className="mx-auto mb-4 size-10 text-muted-foreground" /><h2 className="font-semibold">{filtersActive ? "没有匹配的素材" : "还没有素材"}</h2><p className="mt-2 text-sm text-muted-foreground">支持 PNG、JPEG、WAV 和 MP4。失败项保留，成功项可继续使用。</p>{filtersActive && <Button className="mt-4" variant="outline" onClick={() => { setQuery(""); setKind(""); setFolderId(""); setTag(""); setState("") }}>清除筛选</Button>}</section>}
      <section aria-label="素材列表" aria-busy={data.loading} className={view === "grid" ? "grid gap-5 sm:grid-cols-2 xl:grid-cols-3" : "grid gap-3"}>
        {data.items.map(item => <article key={item.id} className={`overflow-hidden rounded-2xl border bg-card shadow-sm ${data.selected.includes(item.id) ? "ring-2 ring-primary" : ""} ${view === "list" ? "sm:grid sm:grid-cols-[240px_1fr]" : ""}`}>
          {item.state === "ready" ? <MaterialPreview key={item.versionId} item={item} workspaceId={workspaceId} /> : <div className="flex h-44 items-center justify-center bg-muted"><Film className="size-12 text-muted-foreground" /></div>}
          <div className="space-y-3 p-4"><label className="flex items-start gap-3"><input type="checkbox" aria-label={`选择 ${item.name}`} checked={data.selected.includes(item.id)} disabled={data.pending || item.state !== "ready"} onChange={() => store.select(item.id)} className="mt-1 size-4" /><span className="min-w-0"><span className="block break-all font-semibold">{item.name}</span><span className="mt-1 block text-xs text-muted-foreground">{item.media?.kind ?? "待解析"} · {item.byteSize ? `${Math.round(item.byteSize / 1024)} KB` : "等待上传"}</span></span></label>
            <span className="inline-flex rounded-full bg-muted px-2 py-1 text-xs">{statusLabel(item)}</span>
            {!!item.tags?.length && <p className="text-xs text-muted-foreground">{item.tags.join(" · ")}</p>}
            {item.failureCode && <p className="text-xs text-destructive">{item.failureCode === "MEDIA_INVALID" ? "文件无法解析，请检查格式或重新上传。" : item.failureCode === "DIGEST_MISMATCH" ? "文件内容与上传摘要不符，请重新上传。" : "验证服务暂不可用，请重试。"}</p>}
            {(item.state === "rejected" || item.state === "uploaded") && <Button variant="outline" size="sm" disabled={data.pending} onClick={() => void store.retry(item)}>重试验证</Button>}
          </div>
        </article>)}
      </section>
      {data.nextCursor && <Button variant="outline" disabled={data.pending} onClick={() => void store.loadMore()}>加载更多素材</Button>}
      {!filtersActive && <WorkMaterials workspaceId={workspaceId} />}
      {editing && <section aria-label="编辑目录和标签" className="space-y-3 rounded-xl border p-4"><h2 className="font-semibold">整理所选素材</h2><label className="block text-sm">目录<select value={targetFolder} onChange={event => setTargetFolder(event.target.value)} className="ml-3 rounded border bg-background p-2"><option value="keep">保持各自目录</option><option value="">移出目录</option>{data.folders.map(folder => <option key={folder.id} value={folder.id}>{folder.name}</option>)}</select></label><Input aria-label="素材标签" value={tags} onValueChange={setTags} placeholder="标签用逗号分隔；留空清除标签" /><div className="flex gap-3"><Button disabled={data.pending || !selected.length} onClick={() => void store.organize(targetFolder === "keep" ? undefined : targetFolder || null, tags.split(/[,，]/).map(tag => tag.trim()).filter(Boolean))}>保存目录和标签</Button><Button variant="outline" onClick={() => setEditing(false)}>关闭</Button></div><p className="text-xs text-muted-foreground">冲突时保留填写内容；刷新核对后重新选择素材再保存。</p></section>}
      <footer className="sticky bottom-4 flex flex-wrap items-center gap-3 rounded-2xl border bg-background/95 p-4 shadow-lg backdrop-blur"><span className="mr-auto text-sm">已选 {selected.length} 项 · 当前显示 {data.items.length} 项</span><Button variant="outline" disabled={!selected.length || data.pending} onClick={() => setEditing(true)}><Tag />归类/标签</Button><Button disabled={!selected.length || data.pending || selected.some(item => item.state !== "ready")} onClick={() => void store.useSelected()}>用于营销</Button></footer>
    </main>
  </div>
}
