"use client"

import { MerchantSidebar } from "@/components/merchant-sidebar"

import { useEffect, useRef, useState, useSyncExternalStore, type FormEvent } from "react"
import { Building2, Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { WorkspaceStore } from "../../../../packages/api-client/src/workspace-store"
import { workspaceAPI } from "../../../../packages/api-client/src/workspaces"
import { RestrictionNotice } from "./restriction-notice"
import { userWorkspacePath } from "@/lib/user-surface"
import { localeAuthPath } from "@/lib/locale-auth"

const roles = { owner: "所有者", admin: "管理员", member: "成员" }
export function WorkspaceSettings({ workspaceId, locale }: { workspaceId?: string; locale?: string }) {
  const [store] = useState(() => new WorkspaceStore(workspaceAPI, (id, replace) => {
    const path = locale ? userWorkspacePath(locale, id, "settings") : `/w/${encodeURIComponent(id)}/settings`
    if (replace) window.location.replace(path)
    // Full navigation clears the previous workspace's in-memory data after a verified switch.
    // eslint-disable-next-line @next/next/no-location-assign-relative-destination
    else window.location.assign(path)
  }))
  const state = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  const [creating, setCreating] = useState(false)
  const [createName, setCreateName] = useState("")
  const dialog = useRef<HTMLDialogElement>(null)
  const switchDialog = useRef<HTMLDialogElement>(null)
  const createButton = useRef<HTMLButtonElement>(null)
  useEffect(() => { void store.start(workspaceId); return () => store.dispose() }, [store, workspaceId])
  useEffect(() => {
    const warn = (event: BeforeUnloadEvent) => { if (store.isDirty()) { event.preventDefault(); event.returnValue = "" } }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [store])
  useEffect(() => {
    if (creating && !dialog.current?.open) dialog.current?.showModal()
    else if (!creating && dialog.current?.open) dialog.current?.close()
  }, [creating])
  const needsSwitchChoice = !!state.target && !!state.current && state.draft !== state.current.name
  useEffect(() => {
    if (needsSwitchChoice && !creating && !switchDialog.current?.open) switchDialog.current?.showModal()
    else if ((!needsSwitchChoice || creating) && switchDialog.current?.open) switchDialog.current?.close()
  }, [needsSwitchChoice, creating])
  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    // The modal closes before a switch-choice modal is opened; input stays on errors.
    if (await store.create(createName)) { setCreateName(""); setCreating(false) }
  }
  const current = state.current
  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <MerchantSidebar locale={locale} workspaceId={current?.id} section="settings" />
      <main className="min-w-0 space-y-8 p-6 lg:p-10">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <label className="flex items-center gap-2 text-sm"><Building2 className="size-4" /><span className="sr-only">切换工作空间</span><select aria-label="切换工作空间" value={current?.id ?? ""} disabled={state.pending || !current} onChange={event => void store.requestSwitch(event.target.value)} className="max-w-64 rounded-lg border bg-background px-3 py-2">
            {!current && <option value="">请选择空间</option>}
            {state.spaces.map(space => <option key={space.id} value={space.id}>{space.name}</option>)}
          </select></label>
          {current && <span className="text-sm text-muted-foreground">{roles[current.role]}</span>}
        </header>
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div><h1 className="text-3xl font-semibold tracking-tight">空间设置</h1><p className="mt-2 text-muted-foreground">管理你的工作空间。</p></div>
          <Button ref={createButton} disabled={state.pending || !current} onClick={() => setCreating(true)}><Plus />添加空间</Button>
        </div>
        {state.error && <p role="alert" className="rounded-lg border border-destructive p-4 text-sm text-destructive">{state.error}</p>}
        {state.notice && <p role="status" className="rounded-lg bg-muted p-4 text-sm">{state.notice}</p>}
          {!current ? <section className="rounded-xl border p-6"><p className="mb-4 text-sm text-muted-foreground">{state.pending ? "正在读取工作空间…" : state.authRequired ? "使用受邀账号登录后进入工作空间。" : "未能读取工作空间，可保留当前地址重试。"}</p>
          {state.authRequired ? <a href={locale ? localeAuthPath(locale, "login", userWorkspacePath(locale, workspaceId ?? "", "settings")) : "/login"} className="text-sm underline">前往登录</a> : <Button disabled={state.pending} variant="outline" onClick={() => void store.start(workspaceId)}>重新读取</Button>}
        </section> : <>
          <div className="flex gap-6 border-b pb-3 text-sm"><span className="font-semibold text-primary">空间列表</span><a href={locale ? userWorkspacePath(locale, current.id, "settings/team") : `/w/${encodeURIComponent(current.id)}/settings/team`}>团队与访问</a></div>
          <section aria-label="工作空间列表" className="overflow-x-auto rounded-xl border">
            <table className="w-full text-left text-sm"><thead className="border-b bg-muted/30"><tr><th className="p-4">工作空间</th><th className="p-4">成员</th><th className="p-4">我的角色</th><th className="p-4">操作</th></tr></thead>
              <tbody>{state.spaces.map(space => <tr key={space.id} className="border-b last:border-b-0"><td className="p-4"><span className="inline-flex items-center gap-3"><span className="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 font-semibold text-primary">{Array.from(space.name)[0]}</span><span>{space.name}{space.id === current.id && <span className="ml-3 inline-block rounded bg-primary/10 px-2 py-1 text-xs text-primary">当前空间</span>}</span></span></td><td className="p-4">{space.memberCount}</td><td className="p-4">{roles[space.role]}</td><td className="p-4"><Button variant="outline" disabled={state.pending || space.id === current.id} onClick={() => void store.requestSwitch(space.id)}>{space.id === current.id ? "当前空间" : "切换"}</Button></td></tr>)}</tbody>
            </table>
            {state.nextCursor && <div className="border-t p-4"><Button variant="outline" disabled={state.pending} onClick={() => void store.loadMore()}>加载更多空间</Button></div>}
          </section>
          <section aria-labelledby="space-details" className="max-w-2xl space-y-5 rounded-xl border p-6">
            <div><h2 id="space-details" className="font-semibold">当前空间信息</h2><p className="mt-1 text-sm text-muted-foreground">资源与 Credits 归属于当前空间，仅所有者可以确认费用。</p></div>
            {current.restricted && <RestrictionNotice />}
            <form className="space-y-4" onSubmit={event => { event.preventDefault(); void store.save() }}>
              <label className="grid gap-2 text-sm">空间名称<Input name="workspaceName" value={state.draft} disabled={state.pending || current.role === "member"} onValueChange={value => store.edit(value)} aria-describedby="space-name-help" required /></label>
              <p id="space-name-help" className="text-xs text-muted-foreground">去除首尾空白后 1–80 字（当前 {Array.from(state.draft.trim()).length} 字）。</p>
              <div className="flex flex-wrap gap-3"><Button type="submit" disabled={state.pending || current.role === "member" || !store.isDirty()}>保存名称</Button><Button type="button" variant="outline" disabled={state.pending} onClick={() => void store.refresh()}>刷新信息并保留输入</Button></div>
            </form>
          </section>
        </>}
      </main>
      <dialog ref={dialog} aria-labelledby="create-space-title" onCancel={event => { if (state.pending) event.preventDefault(); else setCreating(false) }} onClose={() => { setCreating(false); createButton.current?.focus() }} className="m-auto w-[min(92vw,420px)] space-y-5 rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/40">
        <h2 id="create-space-title" className="text-xl font-semibold">添加空间</h2>
        <p className="text-sm text-muted-foreground">创建后你将成为该空间的所有者。</p>
        {state.error && <p role="alert" className="text-sm text-destructive">{state.error}</p>}
        <form className="space-y-4" onSubmit={create}>
          <label className="grid gap-2 text-sm">新空间名称<Input name="newWorkspaceName" value={createName} onValueChange={setCreateName} disabled={state.pending} required autoFocus /></label>
          <p className="text-xs text-muted-foreground">去除首尾空白后 1–80 字。</p>
          <div className="flex gap-3"><Button type="submit" disabled={state.pending}>{state.pending ? "创建中…" : "创建空间"}</Button><Button type="button" variant="outline" disabled={state.pending} onClick={() => setCreating(false)}>取消</Button></div>
        </form>
      </dialog>
      <dialog ref={switchDialog} aria-labelledby="switch-space-title" onCancel={event => { event.preventDefault(); if (!state.pending) void store.resolveSwitch("cancel") }} className="m-auto w-[min(92vw,480px)] space-y-5 rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/40">
        <h2 id="switch-space-title" className="text-xl font-semibold">当前空间有未保存修改</h2><p className="text-sm text-muted-foreground">请选择如何处理，再切换工作空间。</p>
        {state.error && <p role="alert" className="text-sm text-destructive">{state.error}</p>}
        <div className="flex flex-wrap gap-3"><Button disabled={state.pending} onClick={() => void store.resolveSwitch("save")}>保存并切换</Button><Button variant="outline" disabled={state.pending} onClick={() => void store.resolveSwitch("discard")}>放弃修改并切换</Button><Button variant="ghost" disabled={state.pending} onClick={() => void store.resolveSwitch("cancel")}>取消切换</Button></div>
      </dialog>
    </div>
  )
}
