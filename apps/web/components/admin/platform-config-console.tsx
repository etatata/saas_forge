"use client"
import { AIProviderConfig, isAIProvider } from "./ai-provider-config"
import { StorageCutover } from "./storage-cutover"
import { formatNumber } from "@/lib/format"
import { useRef, useState } from "react"
import { FormField } from "@/components/ui/form-field"
import { Textarea } from "@/components/ui/textarea"
import { Button } from "@/components/ui/button"
import { platformConfigAPI, storageCutoverAPI, type PlatformConfigVersion } from "../../../../packages/api-client/src/platform-config"
import { useAdminSession } from "./admin-boundary"
import { useAdminCopy, useStepUp } from "./console-kit"

const namespaces = ["storage", "mail", "oauth", "platform"] as const
export function PlatformConfigConsole({provider}: {provider?:string} = {}) {
  const [showAI,setShowAI]=useState(isAIProvider(provider))
  const session = useAdminSession()
  const step = useStepUp()
  const { t } = useAdminCopy()
  const [namespace, setNamespace] = useState<(typeof namespaces)[number]>("storage")
  const [current, setCurrent] = useState<PlatformConfigVersion | null>(null)
  const [history, setHistory] = useState<PlatformConfigVersion[]>([])
  const [payload, setPayload] = useState("{}")
  const editor = useRef<HTMLTextAreaElement>(null)
  const [fieldError, setFieldError] = useState("")
  const [savedRevision, setSavedRevision] = useState<number | null>(null)
  const [verified, setVerified] = useState(false)
  function resetDraft() { setSavedRevision(null); setVerified(false); setFieldError("") }
  const [busy, setBusy] = useState("")
  async function run(action: string, perform: () => Promise<void>) {
    if (busy) return
    setBusy(action)
    try { await perform() } finally { setBusy("") }
  }
  function readPayload(): Record<string, unknown> | null {
    try {
      const value = JSON.parse(payload)
      if (value && typeof value === "object" && !Array.isArray(value)) return value
    } catch { /* Show the same field error for malformed JSON and invalid root types. */ }
    setStatus("")
    setFieldError(t("platformConfig.invalidPayload"))
    editor.current?.focus()
    return null
  }
  const [status, setStatus] = useState("")
  const canRead = session.permissions.includes("platform-config.read")
  const canWrite = session.permissions.includes("platform-config.configure")
  async function load() {
    if (!canRead) return
    setStatus(t("platformConfig.loading"))
    try {
      const currentVersion = namespace === "storage"
        ? storageCutoverAPI.status(0).then(state => state.sourceRevision ? platformConfigAPI.current(namespace) : null)
        : platformConfigAPI.current(namespace)
      const [value, versions] = await Promise.all([currentVersion, platformConfigAPI.history(namespace)])
      resetDraft(); setCurrent(value); setHistory(versions.items ?? []); setPayload(JSON.stringify(value?.payload ?? {}, null, 2)); setStatus("")
    } catch { setStatus(t("platformConfig.readError")) }
  }
  async function save() {
    if (!canWrite) return
    try {
      const data = readPayload()
      if (!data) return
      const key = crypto.randomUUID()
      const draft = await step.run(() => platformConfigAPI.draft(namespace, data, t("platformConfig.auditUpdate"), key))
      setHistory(items => [draft, ...items.filter(item => item.revision !== draft.revision)])
      setSavedRevision(draft.revision); setVerified(false)
      setPayload(JSON.stringify(draft.payload, null, 2))
      setStatus(t("platformConfig.draftSaved"))
    } catch { setStatus(t("platformConfig.draftError")) }
  }
  async function probe() { if (!canWrite) return; try { const data = readPayload(); if (!data) return; setVerified(false); await platformConfigAPI.test(namespace, data); setVerified(true); setStatus(t("platformConfig.probeSuccess")) } catch { setStatus(t("platformConfig.probeFailure")) } }
  async function publish(version: PlatformConfigVersion) { if (!canWrite || !current) return; try { const result = await platformConfigAPI.publish(namespace, version.revision, current.revision, version.reason || t("platformConfig.auditPublish"), `publish-${namespace}-${version.revision}`); setCurrent(result); await load(); setStatus(t("platformConfig.published")) } catch { setStatus(t("platformConfig.publishFailure")) } }
  async function rollback(version: PlatformConfigVersion) { if (!canWrite || !current) return; try { const result = await platformConfigAPI.rollback(namespace, version.revision, current.revision, t("platformConfig.auditRollback"), `rollback-${namespace}-${version.revision}`); setCurrent(result); await load(); setStatus(t("platformConfig.rolledBack")) } catch { setStatus(t("platformConfig.rollbackFailure")) } }
  const namespaceLabels: Record<(typeof namespaces)[number], string> = { storage: t("platformConfig.storage"), mail: t("platformConfig.mail"), oauth: t("platformConfig.oauth"), platform: t("platformConfig.platform") }
  return <div className="space-y-6"><header><h1 className="text-2xl font-semibold">{t("platformConfig.title")}</h1><p className="text-sm text-muted-foreground">{t("platformConfig.description")}</p></header>
    {!canRead ? <p role="alert">{t("platformConfig.noPermission")}</p> : <><div className="flex flex-wrap gap-2" role="group" aria-label={t("platformConfig.title")}>{namespaces.map(item => <Button key={item} disabled={Boolean(busy)} aria-pressed={!showAI && item === namespace} variant={!showAI && item === namespace ? "secondary" : "outline"} onClick={() => { setShowAI(false);setNamespace(item); resetDraft(); setCurrent(null); setHistory([]); setPayload("{}"); setStatus("") }}>{namespaceLabels[item]}</Button>)}<Button variant={showAI?"secondary":"outline"} aria-pressed={showAI} disabled={Boolean(busy)} onClick={()=>setShowAI(true)}>{t("aiConfig.group")}</Button></div>
      {showAI ? <AIProviderConfig initial={isAIProvider(provider)?provider:"openrouter"} canWrite={canWrite}/> : <><section className="space-y-4 rounded-xl border p-5"><div className="flex items-center justify-between"><h2 className="font-semibold">{namespaceLabels[namespace]} {t("platformConfig.currentVersion")}</h2><Button variant="outline" disabled={Boolean(busy)} onClick={() => void run("load", load)}>{t("platformConfig.read")}</Button></div>{current && <p className="text-sm text-muted-foreground"><PlatformConfigVersionLabel version={current} /></p>}<FormField id="platform-config-json" label={t("platformConfig.configJson")} error={fieldError}>
        <Textarea ref={editor} className="min-h-64 font-mono" value={payload} readOnly={!canWrite || Boolean(busy)} onChange={event => { setPayload(event.target.value); resetDraft(); setStatus("") }} />
      </FormField>{canWrite && <div className="flex gap-2"><Button variant={savedRevision === null ? "default" : "outline"} disabled={Boolean(busy)} onClick={() => void run("save", save)}>{busy === "save" ? t("platformConfig.saving") : t("platformConfig.saveDraft")}</Button>{namespace !== "storage" && <Button variant={savedRevision !== null && !verified ? "default" : "outline"} disabled={Boolean(busy)} onClick={() => void run("probe", probe)}>{t("platformConfig.test")}</Button>}</div>}{status && <p role="status" className="text-sm">{status}</p>}</section>
      {namespace === "storage" && <StorageCutover canWrite={canWrite} versions={history} reload={load} />}
      {history.length > 0 && <section className="space-y-3"><h2 className="font-semibold">{t("platformConfig.history")}</h2><ul className="divide-y rounded-xl border">{history.map(version => <li key={version.revision} className="flex flex-wrap items-center justify-between gap-3 p-4"><span className="text-sm"><PlatformConfigVersionLabel version={version} /></span><span className="flex gap-2">{namespace !== "storage" && canWrite && version.state === "draft" && <Button size="sm" variant={verified && version.revision === savedRevision ? "default" : "outline"} disabled={Boolean(busy) || !current} onClick={() => void run("publish", () => publish(version))}>{t("platformConfig.publish")}</Button>}{namespace !== "storage" && canWrite && version.state === "published" && current && version.revision !== current.revision && <Button size="sm" variant="outline" disabled={Boolean(busy)} onClick={() => void run("rollback", () => rollback(version))}>{t("platformConfig.rollback")}</Button>}</span></li>)}</ul></section>}</>}</>}
  {step.dialog}</div>
}

export function PlatformConfigVersionLabel({ version }: { version: Pick<PlatformConfigVersion, "revision" | "state" | "reason"> }) {
  const { locale, t } = useAdminCopy()
  return <>{t("platformConfig.revision", { value: formatNumber(version.revision, locale) })} · {t(`platformConfig.state.${version.state}`)} · {version.reason}</>
}
