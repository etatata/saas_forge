"use client"
import { useState, type FormEvent } from "react"
import { formatCatalogCny } from "@/lib/admin-catalog-format"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { operationParametersAPI as api, type OperationParameter } from "../../../../packages/api-client/src/operation-parameters"
import { useAdminSession } from "./admin-boundary"
import { Badge, errorMessage, Forbidden, formatTime, LoadState, permissionLabel, useAdminCopy, useConsoleLoad } from "./console-kit"

const finance = new Set(["minimum_margin_ratio", "retry_multiplier", "credit_reference_price_cny"])
const knownParameters = new Set([
  ...finance, "member_fee_limit_single", "member_fee_limit_monthly",
  "user_inactive_timeout_hours", "user_inactive_reminder_hours",
])

function parameterLabel(key: string, t: (key: string) => string) {
  return knownParameters.has(key) ? t(`parameters.${key}`) : key
}

function valueText(parameter: OperationParameter, locale: string) {
  const { key, value } = parameter
  const number = new Intl.NumberFormat(locale, { maximumFractionDigits: 12 })
  if (typeof value === "number") {
    if (key === "minimum_margin_ratio") return new Intl.NumberFormat(locale, { style: "percent", maximumFractionDigits: 6 }).format(value)
    if (key === "credit_reference_price_cny") return formatCatalogCny(value, locale)
    return number.format(value)
  }
  const entries = Object.entries(value).map(([name, item]) => `${name} ${typeof item === "number" ? number.format(item) : item}`)
  return new Intl.ListFormat(locale).format(entries)
}

export function OperationParametersConsole() {
  const { locale, t } = useAdminCopy()
  const session = useAdminSession()
  const canRead = session.permissions.includes("operation.read")
  const [selected, setSelected] = useState<string | null>(null)
  const list = useConsoleLoad(canRead ? signal => api.current(signal) : null, String(canRead))
  if (!canRead) return <Forbidden permission="operation.read" />
  return <div className="space-y-6">
    <header className="space-y-2"><h1 className="text-2xl font-semibold">{t("parameters.title")}</h1>
      <p className="max-w-4xl text-sm leading-6 text-muted-foreground">{t("parameters.description")}</p>
    </header>
    <LoadState state={list.state} permission="operation.read" onRetry={list.reload}>{items => {
      const item = items.find(p => p.key === selected) ?? items[0]
      return <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
        <section aria-label={t("parameters.current")} className="space-y-3"><h2 className="font-semibold">{t("parameters.current")}</h2>
          <ul className="divide-y rounded-xl border">{items.map(p => <li key={p.key}>
            <button type="button" onClick={() => setSelected(p.key)} aria-current={item?.key === p.key ? "true" : undefined} className="w-full space-y-2 px-4 py-4 text-left hover:bg-muted/60 aria-[current=true]:bg-muted">
              <span className="flex justify-between gap-2 font-medium">{parameterLabel(p.key, t)}<Badge tone="muted">v{p.version}</Badge></span>
              <span className="block text-sm">{valueText(p, locale)}</span><span className="block text-xs text-muted-foreground">{finance.has(p.key) ? t("parameters.finance") : t("parameters.operations")} · {t("parameters.effective")} {formatTime(p.publishedAt, locale)}</span>
            </button></li>)}</ul>
        </section>
        {item && <ParameterDetail key={`${item.key}:${item.version}`} current={item} canConfigure={session.permissions.includes(finance.has(item.key) ? "finance.configure" : "operation.configure")} onPublished={list.reload} />}
      </div>
    }}</LoadState>
  </div>
}

function ParameterDetail({ current, canConfigure, onPublished }: { current: OperationParameter; canConfigure: boolean; onPublished: () => void }) {
  const { locale, t } = useAdminCopy()
  const history = useConsoleLoad(signal => api.history(current.key, signal), current.key)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")
  const [rollback, setRollback] = useState<OperationParameter | null>(null)
  const [publishing, setPublishing] = useState<OperationParameter | null>(null)
  async function act(action: () => Promise<unknown>, message: string, published = false) {
    if (pending) return
    setPending(true); setError(""); setNotice("")
    try { await action(); setNotice(message); setRollback(null); setPublishing(null); history.reload(); if (published) onPublished() }
    catch (reason) { setError(errorMessage(reason, locale)) }
    finally { setPending(false) }
  }
  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const value = Number(data.get("value"))
    void act(() => api.save(current.key, { expectedVersion: current.version, value, reason: String(data.get("reason") ?? "") }), t("parameters.draftSaved"))
  }
  return <section aria-label={t("parameters.detail")} className="space-y-5">
    <h2 className="font-semibold">{parameterLabel(current.key, t)}</h2>
    {!canConfigure && <p className="rounded-lg border p-3 text-sm text-muted-foreground">{t("parameters.readOnly", { permission: permissionLabel(finance.has(current.key) ? "finance.configure" : "operation.configure", locale) })}</p>}
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {notice && <p role="status" className="text-sm">{notice}</p>}
    {canConfigure && <form onSubmit={save} className="space-y-4 rounded-xl border p-4">
      <h3 className="text-sm font-medium">{t("parameters.draft")}</h3>
      <label className="grid gap-2 text-sm">{t("parameters.newValue")}{current.key === "minimum_margin_ratio" && t("parameters.ratioHelp")}<Input name="value" type="number" min={current.key === "user_inactive_timeout_hours" ? 1 : 0} max={current.key === "minimum_margin_ratio" ? 0.999999 : 1000000000} step={finance.has(current.key) ? "any" : 1} defaultValue={Number(current.value)} required disabled={pending} /></label>
      <label className="grid gap-2 text-sm">{t("parameters.reason")}<Input name="reason" required maxLength={500} disabled={pending} /></label>
      <Button type="submit" disabled={pending}>{pending ? t("parameters.processing") : t("parameters.save")}</Button>
    </form>}
    <h3 className="text-sm font-medium">{t("parameters.history")}</h3>
    <LoadState state={history.state} permission="operation.read" onRetry={history.reload}>{versions => <ul className="divide-y rounded-xl border">{versions.map(p => <li key={p.version} className="space-y-2 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2"><span className="text-sm font-medium">v{p.version} · {p.state === "draft" ? t("catalog.draft") : current.version === p.version ? t("parameters.currentState") : t("parameters.historicalState")}</span>
        {canConfigure && p.state === "draft" && <Button size="sm" variant="outline" disabled={pending || p.baseVersion !== current.version} onClick={() => setPublishing(p)}>{p.baseVersion !== current.version ? t("parameters.baseExpired") : t("parameters.review")}</Button>}
        {canConfigure && p.state === "published" && p.version !== current.version && <Button size="sm" variant="outline" disabled={pending} onClick={() => setRollback(p)}>{t("parameters.rollBack")}</Button>}
      </div>
      <p className="text-sm">{valueText(p, locale)}</p><p className="text-xs text-muted-foreground">{p.reason} · {p.createdBy ?? t("parameters.system")} · {t("parameters.created")} {formatTime(p.createdAt, locale)}{p.publishedAt && ` · ${t("parameters.published")} ${formatTime(p.publishedAt, locale)} (${p.publishedBy ?? t("catalog.system")})`}</p>
    </li>)}</ul>}</LoadState>
    {publishing && <div className="space-y-3 rounded-xl border p-4" role="region" aria-label={t("parameters.confirm")}>
      <h3 className="font-medium">{t("parameters.confirmVersion", { version: publishing.version })}</h3><p className="text-sm">{t("parameters.currentValue", { value: valueText(current, locale) })}</p><p className="text-sm">{t("parameters.nextValue", { value: valueText(publishing, locale) })}</p><p className="text-sm">{t("parameters.publishReason", { reason: publishing.reason })}</p>
      <div className="flex gap-2"><Button disabled={pending} onClick={() => void act(() => api.publish(current.key, publishing.version), t("parameters.publishedNotice"), true)}>{t("catalog.confirmPublish")}</Button><Button variant="ghost" disabled={pending} onClick={() => setPublishing(null)}>{t("capabilities.cancel")}</Button></div>
    </div>}
    {rollback && <form className="space-y-3 rounded-xl border p-4" onSubmit={event => { event.preventDefault(); const reason = String(new FormData(event.currentTarget).get("reason") ?? ""); void act(() => api.rollback(current.key, rollback.version, current.version, reason), t("parameters.rollbackNotice")) }}>
      <p className="text-sm">{t("parameters.rollbackFrom", { version: rollback.version, value: valueText(rollback, locale) })}</p><label className="grid gap-2 text-sm">{t("parameters.rollbackReason")}<Input name="reason" required maxLength={500} disabled={pending} /></label>
      <div className="flex gap-2"><Button type="submit" disabled={pending}>{t("parameters.rollbackDraft")}</Button><Button type="button" variant="ghost" disabled={pending} onClick={() => setRollback(null)}>{t("capabilities.cancel")}</Button></div>
    </form>}
  </section>
}
