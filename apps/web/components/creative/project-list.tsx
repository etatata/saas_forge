"use client"

import { useEffect, useState, useSyncExternalStore } from "react"
import { CircleAlert, LoaderCircle } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { MerchantSidebar } from "@/components/merchant-sidebar"
import { ProjectListStore, type ProjectListState } from "../../../../packages/api-client/src/project-list-store"

export function ProjectList({ workspaceId }: { workspaceId: string }) {
  return <Projects key={workspaceId} workspaceId={workspaceId} />
}
function Projects({ workspaceId }: { workspaceId: string }) {
  const [store] = useState(() => new ProjectListStore(workspaceId))
  const state = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  useEffect(() => { void store.load(); return () => store.dispose() }, [store])
  return <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]"><MerchantSidebar workspaceId={workspaceId} section="projects" /><main className="min-w-0 space-y-8 p-6 lg:p-10"><header><p className="text-sm font-medium text-primary">Projects</p><h1 className="text-3xl font-semibold tracking-tight">项目</h1><p className="mt-2 text-sm text-muted-foreground">从项目进入版本化脚本与分镜编辑。</p></header><ProjectListContent workspaceId={workspaceId} state={state} onRead={() => void store.load()} onMore={() => void store.load(true)} onSearch={store.search.bind(store)} /></main></div>
}
export function ProjectListContent({ workspaceId, state, onRead, onMore, onSearch }: { workspaceId: string; state: ProjectListState; onRead: () => void; onMore: () => void; onSearch: (query: string) => void }) {
  const base = `/w/${encodeURIComponent(workspaceId)}`
  const matches = state.items.filter(item => item.name.toLocaleLowerCase().includes(state.query.trim().toLocaleLowerCase()))
  return <section aria-label="项目列表" aria-busy={state.loading} className="space-y-4">
    <div className="flex flex-wrap gap-3"><Input aria-label="筛选已读取项目" placeholder="筛选已读取项目" value={state.query} disabled={state.denied || !state.loaded} onValueChange={onSearch} className="max-w-sm" /><Button variant="outline" disabled={state.loading} onClick={onRead}>{state.error ? "重试读取" : "刷新项目"}</Button></div>
    {state.loading && <p role="status" className="flex items-center gap-2 text-sm text-muted-foreground"><LoaderCircle className="size-4 animate-spin" />正在读取项目…</p>}
    {state.error && <p role="alert" className="flex items-center gap-2 rounded-lg border border-destructive/40 p-3 text-sm text-destructive"><CircleAlert className="size-4 shrink-0" />{state.stale ? "未刷新：" : ""}{state.error}</p>}
    {state.denied ? <a className="text-sm text-primary underline" href="/spaces">返回可访问空间</a> : state.loaded && <>
      {state.loading && <p className="text-sm text-muted-foreground">以下为上次读取的项目，正在重新核对。</p>}
      {!state.items.length && !state.error && !state.loading ? <div className="space-y-3 rounded-2xl border p-6 text-sm text-muted-foreground"><p>暂无项目。先从资料页面创建项目，再从这里进入分镜。</p><a className="text-primary underline" href={`${base}/assets/products`}>前往商品资料</a></div> : matches.length ? <ul className="grid gap-3 sm:grid-cols-2">{matches.map(project => <li key={project.id} className="rounded-2xl border p-5"><h2 className="font-medium">{project.name}</h2><p className="mt-1 text-xs text-muted-foreground">修订 {project.revision}{project.confirmationRequired ? " · 需要重新确认" : ""}</p><a className="mt-4 inline-block text-sm text-primary underline" href={`${base}/projects/${encodeURIComponent(project.id)}/storyboard`}>打开分镜</a></li>)}</ul> : state.items.length > 0 && <div className="space-y-3 rounded-2xl border p-6 text-sm"><p>已读取项目中没有匹配结果。</p><Button variant="outline" onClick={() => onSearch("")}>清除筛选</Button></div>}
      {state.nextCursor && <Button variant="outline" disabled={state.loading || state.stale} onClick={onMore}>加载更多项目</Button>}
    </>}
  </section>
}
