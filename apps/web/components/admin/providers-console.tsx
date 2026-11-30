"use client"
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { tierPricingAPI as api, type TierRelease } from "../../../../packages/api-client/src/tier-pricing"
import { useAdminSession } from "./admin-boundary"
import { Badge, Empty, errorMessage, Forbidden, formatTime, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"
import { formatCatalogCny } from "@/lib/admin-catalog-format"
import { adminLocalePath } from "@/lib/admin-locale"

export function ProvidersConsole() {
  const session = useAdminSession(), canRead = session.permissions.includes("catalog.read")
  const { locale, t } = useAdminCopy()
  const list = useConsoleLoad(canRead ? signal => api.list(signal) : null, String(canRead))
  const [selected, setSelected] = useState<string | null>(null), [query, setQuery] = useState("")
  if (!canRead) return <Forbidden permission="catalog.read" />
  return <div className="space-y-6"><header className="space-y-2"><h1 className="text-2xl font-semibold">{t("providers.title")}</h1><p className="text-sm text-muted-foreground">{t("providers.description")}</p></header>
    <Input aria-label={t("providers.search")} placeholder={t("providers.search")} value={query} onChange={e => setQuery(e.target.value)} className="max-w-sm" />
    <LoadState state={list.state} permission="catalog.read" onRetry={list.reload}>{items => {
      const filtered = items.filter(r => r.draft.models.some(m => `${m.provider} ${m.model}`.toLowerCase().includes(query.toLowerCase())))
      const active = items.find(r => r.tierId === selected) ?? filtered[0]
      return <><section className="overflow-x-auto rounded-xl border"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="p-3">{t("providers.models")}</th><th className="p-3">{t("providers.tier")}</th><th className="p-3">{t("providers.verification")}</th><th className="p-3">{t("catalog.action")}</th></tr></thead><tbody>{filtered.flatMap(r => r.draft.models.map(m => <tr key={`${r.id}:${m.provider}:${m.model}`} className="border-t"><td className="p-3 font-medium">{m.provider} / {m.model}<span className="block text-xs text-muted-foreground">{m.region} · {m.accountRef}</span></td><td className="p-3">{r.draft.capabilityName} / {r.draft.tierName}</td><td className="p-3"><Badge tone="muted">{r.costVerified ? t("providers.verified") : t("providers.pending")}</Badge></td><td className="p-3"><Button variant="ghost" size="sm" onClick={() => setSelected(r.tierId)}>{t("providers.view")}</Button></td></tr>))}</tbody></table>{!filtered.length && <Empty>{t("providers.empty")} <a className="underline" href={adminLocalePath(locale, "capabilities")}>{t("providers.capabilities")}</a></Empty>}</section>
        {active && <ProviderEvidence key={active.id} release={active} canConfigure={session.permissions.includes("catalog.configure")} onChanged={list.reload} />}</>
    }}</LoadState>
  </div>
}
function ProviderEvidence({ release, canConfigure, onChanged }: { release: TierRelease; canConfigure: boolean; onChanged: () => void }) {
  const { locale, t } = useAdminCopy()
  const records = useConsoleLoad(signal => api.verifications(release.draft.capabilityCode, signal), release.id)
  const [open, setOpen] = useState(false), [pending, setPending] = useState(false), [error, setError] = useState("")
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault(); if (pending) return
    const data = new FormData(event.currentTarget), model = release.draft.models[Number(data.get("model"))]
    setPending(true); setError("")
    try {
      await api.recordVerification({ objectKind: "capability", objectId: release.capabilityId, capabilityCode: release.draft.capabilityCode, provider: model.provider, model: model.model, accountRef: model.accountRef, region: model.region,
        requestId: String(data.get("requestId")), externalId: String(data.get("externalId")), evidenceRef: String(data.get("evidenceRef")),
        inputSpec: JSON.parse(String(data.get("inputSpec"))), outputSpec: JSON.parse(String(data.get("outputSpec"))), recoverySpec: JSON.parse(String(data.get("recoverySpec"))), usage: JSON.parse(String(data.get("usage"))),
        cost: { currency: "CNY", unit: release.draft.unit, unitCostCny: String(data.get("cost")), source: String(data.get("source")) }, state: "verified" })
      setOpen(false); records.reload(); onChanged()
    } catch (e) { setError(e instanceof SyntaxError ? t("providers.invalidJson") : errorMessage(e, locale)) } finally { setPending(false) }
  }
  return <section className="space-y-4 rounded-xl border p-5"><div className="flex flex-wrap justify-between gap-3"><div><h2 className="font-semibold">{release.draft.capabilityName} / {release.draft.tierName}</h2><p className="text-xs text-muted-foreground">{t("providers.evidenceHint")}</p></div>{canConfigure && !open && <Button variant="outline" onClick={() => setOpen(true)}>{t("providers.record")}</Button>}</div>
    <LoadState state={records.state} permission="catalog.read" onRetry={records.reload}>{rows => {
      const visible = rows.filter(record => record.objectId === release.capabilityId)
      return <div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="p-3">{t("providers.modelRegion")}</th><th className="p-3">{t("providers.unitCost")}</th><th className="p-3">{t("providers.verifiedAt")}</th><th className="p-3">{t("providers.evidence")}</th></tr></thead><tbody>{visible.map(v => <tr key={v.id} className="border-t"><td className="p-3">{v.model}<span className="block text-xs text-muted-foreground">{v.region} · {v.state === "verified" ? t("providers.verifiedState") : t("providers.failed")}</span></td><td className="p-3">{typeof v.cost.unitCostCny === "string" ? `${formatCatalogCny(v.cost.unitCostCny, locale)} / ${String(v.cost.unit ?? "")}` : t("providers.costPending")}</td><td className="p-3">{formatTime(v.verifiedAt, locale)}</td><td className="max-w-sm break-all p-3 text-xs">{v.evidenceRef}</td></tr>)}</tbody></table>{!visible.length && <Empty>{t("providers.emptyRecords")}</Empty>}</div>
    }}</LoadState>
    {open && <form onSubmit={submit} className="space-y-4 rounded-lg border p-4"><h3 className="font-medium">{t("providers.evidenceForm")}</h3><p className="text-sm text-muted-foreground">{t("providers.evidenceInstructions")}</p>
      <label className="grid gap-2 text-sm">{t("providers.model")}<select name="model" required disabled={pending} className="h-10 rounded-lg border bg-background px-3">{release.draft.models.map((m, i) => <option key={`${m.provider}:${m.model}`} value={i}>{m.provider} / {m.model} · {m.region} · {m.accountRef}</option>)}</select></label>
      <div className="grid gap-3 sm:grid-cols-2">{[["requestId", t("providers.requestId")], ["externalId", t("providers.externalId")], ["cost", t("providers.costLabel", { unit: release.draft.unit })], ["evidenceRef", t("providers.evidenceRef")]].map(([key, label]) => <label key={key} className="grid gap-2 text-sm">{label}<Input name={key} required maxLength={255} disabled={pending} inputMode={key === "cost" ? "decimal" : undefined} /></label>)}</div>
      <label className="grid gap-2 text-sm">{t("providers.source")}<select name="source" className="h-10 rounded-lg border bg-background px-3" disabled={pending}><option value="verified_rate">{t("providers.verifiedRate")}</option><option value="provider_reported">{t("providers.providerReported")}</option><option value="reconciled">{t("providers.reconciled")}</option></select></label>
      <div className="grid gap-3 sm:grid-cols-2">{[["inputSpec", t("providers.inputSpec")], ["outputSpec", t("providers.outputSpec")], ["recoverySpec", t("providers.recovery")], ["usage", t("providers.usage")]].map(([key, label]) => <label key={key} className="grid gap-2 text-sm">{label}<textarea name={key} required disabled={pending} placeholder={t("providers.jsonHelp")} className="min-h-24 rounded-lg border bg-background p-3 font-mono text-xs" /></label>)}</div>
      <label className="flex items-start gap-2 text-sm"><input type="checkbox" required disabled={pending} className="mt-1" />{t("providers.attest")}</label>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <div className="flex gap-2"><Button type="submit" disabled={pending}>{pending ? t("providers.recording") : t("providers.confirm")}</Button><Button type="button" variant="ghost" disabled={pending} onClick={() => setOpen(false)}>{t("capabilities.cancel")}</Button></div>
    </form>}
  </section>
}
