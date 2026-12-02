"use client"

import { NativeSelect } from "@/components/ui/native-select"
import { useDefaultWorkspace } from "@/components/auth/default-workspace-context"
import { UserSidebar } from "@/components/user-sidebar"

import { useEffect, useRef, useState, useSyncExternalStore, type FormEvent } from "react"
import { useTranslations } from "next-intl"
import { Building2, Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { WorkspaceStore } from "../../../../packages/api-client/src/workspace-store"
import type { UiMessage } from "../../../../packages/api-client/src/ui-message"
import { workspaceAPI } from "../../../../packages/api-client/src/workspaces"
import { WorkspaceFiles } from "./workspace-files"
import { RestrictionNotice } from "./restriction-notice"
import { userWorkspacePath } from "@/lib/user-surface"
import { localeAuthPath } from "@/lib/locale-auth"

export function WorkspaceSettings({ workspaceId, locale }: { workspaceId?: string; locale?: string }) {
  const t = useTranslations("workspace")
  const { setDefault } = useDefaultWorkspace()
  const [store] = useState(() => new WorkspaceStore({ ...workspaceAPI, setDefault }, (id, replace) => {
    const path = userWorkspacePath(locale ?? "zh-CN", id, "settings")
    if (replace) window.location.replace(path)
    else window.location.assign(path)
  }))
  const state = useSyncExternalStore(store.subscribe, store.snapshot, store.snapshot)
  const [creating, setCreating] = useState(false)
  const [createName, setCreateName] = useState("")
  const dialog = useRef<HTMLDialogElement>(null)
  const switchDialog = useRef<HTMLDialogElement>(null)
  const createButton = useRef<HTMLButtonElement>(null)
  const messageText = (message: UiMessage | null) => message ? t(message.key as never, message.values as never) : ""
  const roleText = (role: "owner" | "admin" | "member") => t(`settingsPage.roles.${role}` as never)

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
    if (await store.create(createName)) { setCreateName(""); setCreating(false) }
  }
  const current = state.current
  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <UserSidebar locale={locale} workspaceId={current?.id} section="settings" />
      <main className="min-w-0 space-y-8 p-6 lg:p-10">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <label className="flex items-center gap-2 text-sm">
            <Building2 className="size-4" />
            <span className="sr-only">{t("settingsPage.selectWorkspace" as never)}</span>
            <NativeSelect aria-label={t("settingsPage.selectWorkspace" as never)} value={current?.id ?? ""} disabled={state.pending || !current} onChange={event => void store.requestSwitch(event.target.value)} className="max-w-64">
              {!current && <option value="">{t("settingsPage.selectWorkspacePlaceholder" as never)}</option>}
              {state.spaces.map(space => <option key={space.id} value={space.id}>{space.name}</option>)}
            </NativeSelect>
          </label>
          {current && <span className="text-sm text-muted-foreground">{roleText(current.role)}</span>}
        </header>
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div><h1 className="text-3xl font-semibold tracking-tight">{t("settingsPage.title" as never)}</h1><p className="mt-2 text-muted-foreground">{t("settingsPage.description" as never)}</p></div>
          <Button ref={createButton} disabled={state.pending || !current} onClick={() => setCreating(true)}><Plus />{t("settingsPage.addWorkspace" as never)}</Button>
        </div>
        {state.error && <p role="alert" className="rounded-lg border border-destructive p-4 text-sm text-destructive">{messageText(state.error)}</p>}
        {state.notice && <p role="status" className="rounded-lg bg-muted p-4 text-sm">{messageText(state.notice)}</p>}
        {!current ? <section className="rounded-xl border p-6">
          <p className="mb-4 text-sm text-muted-foreground">{state.pending ? t("settingsPage.loading" as never) : state.authRequired ? t("settingsPage.authRequired" as never) : messageText(state.error) || t("errors.connection" as never)}</p>
          {state.authRequired ? <a href={localeAuthPath(locale ?? "zh-CN", "login", userWorkspacePath(locale ?? "zh-CN", workspaceId ?? "", "settings"))} className="text-sm underline">{t("settingsPage.goToLogin" as never)}</a> : <Button disabled={state.pending} variant="outline" onClick={() => void store.start(workspaceId)}>{t("settingsPage.reload" as never)}</Button>}
        </section> : <>
          <section aria-label={t("settingsPage.listLabel" as never)} className="overflow-x-auto rounded-xl border">
            <table className="w-full text-left text-sm"><thead className="border-b bg-muted/30"><tr><th className="p-4">{t("settingsPage.list.workspace" as never)}</th><th className="p-4">{t("settingsPage.list.members" as never)}</th><th className="p-4">{t("settingsPage.list.role" as never)}</th><th className="p-4">{t("settingsPage.list.actions" as never)}</th></tr></thead>
              <tbody>{state.spaces.map(space => <tr key={space.id} className="border-b last:border-b-0"><td className="p-4"><span className="inline-flex items-center gap-3"><span className="grid size-10 shrink-0 place-items-center rounded-lg bg-primary/10 font-semibold text-primary">{Array.from(space.name)[0]}</span><span>{space.name}{space.id === current.id && <span className="ml-3 inline-block rounded bg-primary/10 px-2 py-1 text-xs text-primary">{t("settingsPage.list.current" as never)}</span>}</span></span></td><td className="p-4">{space.memberCount}</td><td className="p-4">{roleText(space.role)}</td><td className="p-4"><Button variant="outline" disabled={state.pending || space.id === current.id} onClick={() => void store.requestSwitch(space.id)}>{space.id === current.id ? t("settingsPage.list.current" as never) : t("settingsPage.list.switch" as never)}</Button></td></tr>)}</tbody>
            </table>
            {state.nextCursor && <div className="border-t p-4"><Button variant="outline" disabled={state.pending} onClick={() => void store.loadMore()}>{t("settingsPage.list.loadMore" as never)}</Button></div>}
          </section>
          <WorkspaceFiles key={current.id} workspaceId={current.id} locale={locale} />
          <section aria-labelledby="space-details" className="max-w-2xl space-y-5 rounded-xl border p-6">
            <div><h2 id="space-details" className="font-semibold">{t("settingsPage.details.title" as never)}</h2><p className="mt-1 text-sm text-muted-foreground">{t("settingsPage.details.description" as never)}</p></div>
            {current.restricted && <RestrictionNotice />}
            <form className="space-y-4" onSubmit={event => { event.preventDefault(); void store.save() }}>
              <label className="grid gap-2 text-sm">{t("settingsPage.details.name" as never)}<Input name="workspaceName" value={state.draft} disabled={state.pending || current.role === "member"} onValueChange={value => store.edit(value)} aria-describedby="space-name-help" required /></label>
              <p id="space-name-help" className="text-xs text-muted-foreground">{messageText({ key: "settingsPage.details.nameHelp", values: { count: Array.from(state.draft.trim()).length } })}</p>
              <div className="flex flex-wrap gap-3"><Button type="submit" disabled={state.pending || current.role === "member" || !store.isDirty()}>{t("settingsPage.details.saveName" as never)}</Button><Button type="button" variant="outline" disabled={state.pending} onClick={() => void store.refresh()}>{t("settingsPage.details.refresh" as never)}</Button></div>
            </form>
          </section>
        </>}
      </main>
      <dialog ref={dialog} aria-labelledby="create-space-title" onCancel={event => { if (state.pending) event.preventDefault(); else setCreating(false) }} onClose={() => { setCreating(false); createButton.current?.focus() }} className="m-auto w-[min(92vw,420px)] space-y-5 rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/40">
        <h2 id="create-space-title" className="text-xl font-semibold">{t("settingsPage.create.title" as never)}</h2>
        <p className="text-sm text-muted-foreground">{t("settingsPage.create.description" as never)}</p>
        {state.error && <p role="alert" className="text-sm text-destructive">{messageText(state.error)}</p>}
        <form className="space-y-4" onSubmit={create}>
          <label className="grid gap-2 text-sm">{t("settingsPage.create.name" as never)}<Input name="newWorkspaceName" value={createName} onValueChange={setCreateName} disabled={state.pending} required autoFocus /></label>
          <p className="text-xs text-muted-foreground">{t("settingsPage.create.nameHelp" as never)}</p>
          <div className="flex gap-3"><Button type="submit" disabled={state.pending}>{state.pending ? t("settingsPage.create.submitting" as never) : t("settingsPage.create.submit" as never)}</Button><Button type="button" variant="outline" disabled={state.pending} onClick={() => setCreating(false)}>{t("settingsPage.create.cancel" as never)}</Button></div>
        </form>
      </dialog>
      <dialog ref={switchDialog} aria-labelledby="switch-space-title" onCancel={event => { event.preventDefault(); if (!state.pending) void store.resolveSwitch("cancel") }} className="m-auto w-[min(92vw,480px)] space-y-5 rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/40">
        <h2 id="switch-space-title" className="text-xl font-semibold">{t("settingsPage.switchDialog.title" as never)}</h2><p className="text-sm text-muted-foreground">{t("settingsPage.switchDialog.description" as never)}</p>
        {state.error && <p role="alert" className="text-sm text-destructive">{messageText(state.error)}</p>}
        <div className="flex flex-wrap gap-3"><Button disabled={state.pending} onClick={() => void store.resolveSwitch("save")}>{t("settingsPage.switchDialog.save" as never)}</Button><Button variant="outline" disabled={state.pending} onClick={() => void store.resolveSwitch("discard")}>{t("settingsPage.switchDialog.discard" as never)}</Button><Button variant="ghost" disabled={state.pending} onClick={() => void store.resolveSwitch("cancel")}>{t("settingsPage.switchDialog.cancel" as never)}</Button></div>
      </dialog>
    </div>
  )
}
