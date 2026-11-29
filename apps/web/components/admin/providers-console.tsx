"use client"
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { tierPricingAPI as api, type TierRelease } from "../../../../packages/api-client/src/tier-pricing"
import { useAdminSession } from "./admin-boundary"
import { Badge, Empty, errorMessage, Forbidden, formatTime, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"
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
      return <><section className="overflow-x-auto rounded-xl border"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="p-3">{locale === "en-US" ? "Provider / model" : "供应商 / 模型"}</th><th className="p-3">{locale === "en-US" ? "Capability tier" : "所属能力档位"}</th><th className="p-3">{locale === "en-US" ? "Verification" : "验证状态"}</th><th className="p-3">{locale === "en-US" ? "Action" : "操作"}</th></tr></thead><tbody>{filtered.flatMap(r => r.draft.models.map(m => <tr key={`${r.id}:${m.provider}:${m.model}`} className="border-t"><td className="p-3 font-medium">{m.provider} / {m.model}<span className="block text-xs text-muted-foreground">{m.region} · {m.accountRef}</span></td><td className="p-3">{r.draft.capabilityName} / {r.draft.tierName}</td><td className="p-3"><Badge tone="muted">{r.costVerified ? t("providers.verified") : t("providers.pending")}</Badge></td><td className="p-3"><Button variant="ghost" size="sm" onClick={() => setSelected(r.tierId)}>{t("providers.view")}</Button></td></tr>))}</tbody></table>{!filtered.length && <Empty>{t("providers.empty")} <a className="underline" href={adminLocalePath(locale, "capabilities")}>{locale === "en-US" ? "AI capabilities" : "AI 能力"}</a></Empty>}</section>
        {active && <ProviderEvidence key={active.id} release={active} canConfigure={session.permissions.includes("catalog.configure")} onChanged={list.reload} />}</>
    }}</LoadState>
  </div>
}
function ProviderEvidence({ release, canConfigure, onChanged }: { release: TierRelease; canConfigure: boolean; onChanged: () => void }) {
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
    } catch (e) { setError(e instanceof SyntaxError ? "规格、恢复与用量须填写有效 JSON 对象。" : errorMessage(e)) } finally { setPending(false) }
  }
  return <section className="space-y-4 rounded-xl border p-5"><div className="flex flex-wrap justify-between gap-3"><div><h2 className="font-semibold">{release.draft.capabilityName} / {release.draft.tierName}</h2><p className="text-xs text-muted-foreground">新增证据后须在能力档位草稿中选用，再经发布校验。</p></div>{canConfigure && !open && <Button variant="outline" onClick={() => setOpen(true)}>登记验证成本</Button>}</div>
    <LoadState state={records.state} permission="catalog.read" onRetry={records.reload}>{rows => <div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="p-3">模型 / 地域</th><th className="p-3">人民币单位成本</th><th className="p-3">验证时间</th><th className="p-3">证据</th></tr></thead><tbody>{rows.filter(v => v.objectId === release.capabilityId).map(v => <tr key={v.id} className="border-t"><td className="p-3">{v.model}<span className="block text-xs text-muted-foreground">{v.region} · {v.state === "verified" ? "已验证" : "未通过"}</span></td><td className="p-3">{typeof v.cost.unitCostCny === "string" ? `¥${v.cost.unitCostCny} / ${String(v.cost.unit ?? "")}` : "费用待确认"}</td><td className="p-3">{formatTime(v.verifiedAt)}</td><td className="max-w-sm break-all p-3 text-xs">{v.evidenceRef}</td></tr>)}</tbody></table>{!rows.length && <Empty>暂无验证记录。</Empty>}</div>}</LoadState>
    {open && <form onSubmit={submit} className="space-y-4 rounded-lg border p-4"><h3 className="font-medium">登记目标账号实测证据</h3><p className="text-sm text-muted-foreground">仅填实际取得的数据。输入与实际输出必须覆盖能力及档位声明的规格；请求值不能代替实际输出。金额为此计量单位的人民币成本，未知费用暂不登记为已验证。</p>
      <label className="grid gap-2 text-sm">模型<select name="model" required disabled={pending} className="h-10 rounded-lg border bg-background px-3">{release.draft.models.map((m, i) => <option key={`${m.provider}:${m.model}`} value={i}>{m.provider} / {m.model} · {m.region} · {m.accountRef}</option>)}</select></label>
      <div className="grid gap-3 sm:grid-cols-2">{[["requestId", "供应商请求 ID"], ["externalId", "外部任务 ID"], ["cost", `人民币单位成本（元 / ${release.draft.unit}）`], ["evidenceRef", "受控验证证据引用"]].map(([key, label]) => <label key={key} className="grid gap-2 text-sm">{label}<Input name={key} required maxLength={255} disabled={pending} inputMode={key === "cost" ? "decimal" : undefined} /></label>)}</div>
      <label className="grid gap-2 text-sm">费用依据<select name="source" className="h-10 rounded-lg border bg-background px-3" disabled={pending}><option value="verified_rate">已核实的单位费率</option><option value="provider_reported">供应商报告实际费用</option><option value="reconciled">已对账费用</option></select></label>
      <div className="grid gap-3 sm:grid-cols-2">{[["inputSpec", "真实请求规格"], ["outputSpec", "实际产出规格"], ["recoverySpec", "查询及恢复能力证据"], ["usage", "实际用量"]].map(([key, label]) => <label key={key} className="grid gap-2 text-sm">{label}<textarea name={key} required disabled={pending} placeholder="填写实际取得的 JSON 对象，不含凭证或临时链接" className="min-h-24 rounded-lg border bg-background p-3 font-mono text-xs" /></label>)}</div>
      <label className="flex items-start gap-2 text-sm"><input type="checkbox" required disabled={pending} className="mt-1" />已核对目标账号、地域、实际输出规格、用量和费用来源，内容不含密钥、签名 URL 或临时产物链接。</label>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      <div className="flex gap-2"><Button type="submit" disabled={pending}>{pending ? "登记中…" : "确认登记"}</Button><Button type="button" variant="ghost" disabled={pending} onClick={() => setOpen(false)}>取消</Button></div>
    </form>}
  </section>
}
