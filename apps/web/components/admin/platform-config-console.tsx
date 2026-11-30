"use client"
import { StorageCutover } from "./storage-cutover"
import { formatNumber } from "@/lib/format"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { platformConfigAPI, storageCutoverAPI, type PlatformConfigVersion } from "../../../../packages/api-client/src/platform-config"
import { useAdminSession } from "./admin-boundary"
import { useAdminCopy, useStepUp } from "./console-kit"

const namespaces = ["storage", "mail", "oauth", "platform"] as const
export function PlatformConfigConsole() {
  const session = useAdminSession()
  const step = useStepUp()
  const { t } = useAdminCopy()
  const [namespace, setNamespace] = useState<(typeof namespaces)[number]>("storage")
  const [current, setCurrent] = useState<PlatformConfigVersion | null>(null)
  const [history, setHistory] = useState<PlatformConfigVersion[]>([])
  const [payload, setPayload] = useState("{}")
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
      setCurrent(value); setHistory(versions.items ?? []); setPayload(JSON.stringify(value?.payload ?? {}, null, 2)); setStatus("")
    } catch { setStatus(t("platformConfig.readError")) }
  }
  async function save() {
    if (!canWrite) return
    try {
      const data = JSON.parse(payload)
      const key = crypto.randomUUID()
      const draft = await step.run(() => platformConfigAPI.draft(namespace, data, t("platformConfig.auditUpdate"), key))
      setHistory(items => [draft, ...items.filter(item => item.revision !== draft.revision)])
      setPayload(JSON.stringify(draft.payload, null, 2))
      setStatus(t("platformConfig.draftSaved"))
    } catch { setStatus(t("platformConfig.draftError")) }
  }
  async function probe() { if (!canWrite) return; try { await platformConfigAPI.test(namespace, JSON.parse(payload)); setStatus(t("platformConfig.probeSuccess")) } catch { setStatus(t("platformConfig.probeFailure")) } }
  async function publish(version: PlatformConfigVersion) { if (!canWrite || !current) return; try { const result = await platformConfigAPI.publish(namespace, version.revision, current.revision, version.reason || t("platformConfig.auditPublish"), `publish-${namespace}-${version.revision}`); setCurrent(result); await load(); setStatus(t("platformConfig.published")) } catch { setStatus(t("platformConfig.publishFailure")) } }
  async function rollback(version: PlatformConfigVersion) { if (!canWrite || !current) return; try { const result = await platformConfigAPI.rollback(namespace, version.revision, current.revision, t("platformConfig.auditRollback"), `rollback-${namespace}-${version.revision}`); setCurrent(result); await load(); setStatus(t("platformConfig.rolledBack")) } catch { setStatus(t("platformConfig.rollbackFailure")) } }
  const namespaceLabels: Record<(typeof namespaces)[number], string> = { storage: t("platformConfig.storage"), mail: t("platformConfig.mail"), oauth: t("platformConfig.oauth"), platform: t("platformConfig.platform") }
  return <div className="space-y-6"><header><h1 className="text-2xl font-semibold">{t("platformConfig.title")}</h1><p className="text-sm text-muted-foreground">{t("platformConfig.description")}</p></header>
    {!canRead ? <p role="alert">{t("platformConfig.noPermission")}</p> : <><div className="flex flex-wrap gap-2" role="tablist">{namespaces.map(item => <Button key={item} variant={item === namespace ? "default" : "outline"} onClick={() => { setNamespace(item); setCurrent(null); setHistory([]); setPayload("{}"); setStatus("") }}>{namespaceLabels[item]}</Button>)}</div>
      <section className="space-y-4 rounded-xl border p-5"><div className="flex items-center justify-between"><h2 className="font-semibold">{namespaceLabels[namespace]} {t("platformConfig.currentVersion")}</h2><Button variant="outline" onClick={() => void load()}>{t("platformConfig.read")}</Button></div>{current && <p className="text-sm text-muted-foreground"><PlatformConfigVersionLabel version={current} /></p>}<label className="grid gap-2 text-sm">{t("platformConfig.configJson")}<textarea className="min-h-64 rounded-md border bg-background p-3 font-mono text-sm" value={payload} onChange={event => setPayload(event.target.value)} disabled={!canWrite} /></label>{canWrite && <div className="flex gap-2"><Button onClick={() => void save()}>{t("platformConfig.saveDraft")}</Button>{namespace !== "storage" && <Button variant="outline" onClick={() => void probe()}>{t("platformConfig.test")}</Button>}</div>}{status && <p role="status" className="text-sm">{status}</p>}</section>
      {namespace === "storage" && <StorageCutover canWrite={canWrite} versions={history} reload={load} />}
      {history.length > 0 && <section className="space-y-3"><h2 className="font-semibold">{t("platformConfig.history")}</h2><ul className="divide-y rounded-xl border">{history.map(version => <li key={version.revision} className="flex flex-wrap items-center justify-between gap-3 p-4"><span className="text-sm"><PlatformConfigVersionLabel version={version} /></span><span className="flex gap-2">{namespace !== "storage" && canWrite && version.state === "draft" && <Button size="sm" onClick={() => void publish(version)}>{t("platformConfig.publish")}</Button>}{namespace !== "storage" && canWrite && version.state === "published" && current && version.revision !== current.revision && <Button size="sm" variant="outline" onClick={() => void rollback(version)}>{t("platformConfig.rollback")}</Button>}</span></li>)}</ul></section>}</>}
  {step.dialog}</div>
}

export function PlatformConfigVersionLabel({ version }: { version: Pick<PlatformConfigVersion, "revision" | "state" | "reason"> }) {
  const { locale, t } = useAdminCopy()
  return <>{t("platformConfig.revision", { value: formatNumber(version.revision, locale) })} · {t(`platformConfig.state.${version.state}`)} · {version.reason}</>
}
