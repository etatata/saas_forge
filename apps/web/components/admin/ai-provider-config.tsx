"use client"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { NativeSelect } from "@/components/ui/native-select"
import { adminLocalePath } from "@/lib/admin-locale"
import { platformConfigAPI as api } from "../../../../packages/api-client/src/platform-config"
import { errorMessage, LoadState, useAdminCopy, useConsoleLoad, useStepUp } from "./console-kit"

const namespaces = { openrouter: "ai-openrouter", replicate: "ai-replicate", "fal.ai": "ai-falai" } as const
export type AIProviderKey = keyof typeof namespaces
export function isAIProvider(value: unknown): value is AIProviderKey {
  return typeof value === "string" && Object.hasOwn(namespaces, value)
}

export function AIProviderConfig({initial, canWrite}: {initial: AIProviderKey; canWrite: boolean}) {
  const [selected, select] = useState(initial)
  const {t,locale} = useAdminCopy()
  return <section className="space-y-4">
    <label className="grid gap-2">{t("aiConfig.provider")}<NativeSelect value={selected} onChange={e => { if(isAIProvider(e.target.value)) select(e.target.value) }}>
      {Object.keys(namespaces).map(key => <option key={key}>{key}</option>)}
    </NativeSelect></label>
    <ConnectionEditor key={selected} provider={selected} canWrite={canWrite}/>
    <a className="underline" href={adminLocalePath(locale,"providers")}>{t("aiConfig.back")}</a>
  </section>
}

function ConnectionEditor({provider,canWrite}: {provider:AIProviderKey;canWrite:boolean}) {
  const ns=namespaces[provider]
  const {t,locale}=useAdminCopy()
  const step=useStepUp()
  const [key,setKey]=useState("")
  const [busy,setBusy]=useState(false)
  const [message,setMessage]=useState("")
  const [verified,verify]=useState<number|null>(null)
  const info=useConsoleLoad(async signal => {
    const versions=await api.history(ns,signal)
    const current = versions.items.some(version => version.state === "published") ? (await api.current(ns, signal)).revision : 0
    return {versions:versions.items,current}
  },ns)
  async function write(fn:()=>Promise<unknown>,notice:string) {
    if(busy)return
    setBusy(true);setMessage("")
    try { await step.run(fn);setMessage(notice);info.reload() }
    catch(reason){setMessage(errorMessage(reason,locale,t))}
    finally{setBusy(false)}
  }
  return <LoadState state={info.state} permission="platform-config.read" onRetry={info.reload}>{({versions,current})=><div className="space-y-4">
    {provider==="fal.ai" && <p>{t("aiConfig.fal")}</p>}
    {canWrite && <form className="grid gap-2" onSubmit={event=>{event.preventDefault();const id=crypto.randomUUID();void write(async()=>{await api.draft(ns,key?{api_key:key}:{},t("platformConfig.auditUpdate"),id);setKey("");verify(null)},t("platformConfig.draftSaved"))}}>
      <label>{t("aiConfig.replace")}<Input type="password" value={key} autoComplete="new-password" onChange={event=>setKey(event.target.value)} disabled={busy}/></label>
      <small>{t("aiConfig.retain")}</small><Button disabled={busy} type="submit">{t("platformConfig.saveDraft")}</Button>
    </form>}
    {message && <p role="status">{message}</p>}
    <h2>{t("platformConfig.history")}</h2>
    <ul>{versions.map(v=><li key={v.revision} className="flex flex-wrap items-center gap-2 border-b py-2">
      <span>v{v.revision} · {t(`platformConfig.state.${v.state}`)}</span>
      {canWrite && v.state==="draft" && <>
        <Button variant="outline" size="sm" disabled={busy} onClick={()=>{const id=crypto.randomUUID();verify(null);void write(async()=>{await api.probeAI(ns,v.revision,id);verify(v.revision)},t("platformConfig.probeSuccess"))}}>{t("platformConfig.test")}</Button>
        <Button size="sm" disabled={busy || verified!==v.revision} onClick={()=>{const id=crypto.randomUUID();void write(()=>api.publish(ns,v.revision,current,t("platformConfig.auditPublish"),id),t("platformConfig.published"))}}>{t("platformConfig.publish")}</Button></>}
      {canWrite && v.state==="published" && v.revision!==current && <Button variant="outline" size="sm" disabled={busy} onClick={()=>{const id=crypto.randomUUID();void write(()=>api.rollback(ns,v.revision,current,t("platformConfig.auditRollback"),id),t("platformConfig.rolledBack"))}}>{t("platformConfig.rollback")}</Button>}
    </li>)}</ul>{step.dialog}</div>}</LoadState>
}
