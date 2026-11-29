"use client"
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { tierPricingAPI as api, MarginBlockedError, type TierDraft, type TierRelease, type MarginCheck } from "../../../../packages/api-client/src/tier-pricing"
import { useAdminSession } from "./admin-boundary"
import { Badge, Empty, errorMessage, Forbidden, formatTime, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"
import { adminLocalePath } from "@/lib/admin-locale"

export function MarginSummary({ margin }: { margin: MarginCheck }) {
  return <dl className="grid grid-cols-2 gap-3 rounded-lg bg-muted/50 p-4 text-sm">
    <div><dt className="text-muted-foreground">最高验证单位成本</dt><dd>¥{margin.costPerUnitCny}</dd></div><div><dt className="text-muted-foreground">每 Credit 净人民币价</dt><dd>¥{margin.revenuePerCreditCny}</dd></div>
    <div><dt className="text-muted-foreground">毛利率 / 最低要求</dt><dd>{(Number(margin.marginRatio) * 100).toFixed(2)}% / {(Number(margin.minimumMarginRatio) * 100).toFixed(2)}%</dd></div>
    <div><dt className="text-muted-foreground">建议单价</dt><dd>{margin.suggestedCredits} Credits / 单位</dd></div>
  </dl>
}
export function CapabilitiesConsole() {
  const session = useAdminSession(), canRead = session.permissions.includes("catalog.read")
  const { locale, t } = useAdminCopy()
  const list = useConsoleLoad(canRead ? signal => api.list(signal) : null, String(canRead))
  const [selected, setSelected] = useState<string | null>(null), [creating, setCreating] = useState(false)
  const [query, setQuery] = useState(""), [publication, setPublication] = useState("")
  if (!canRead) return <Forbidden permission="catalog.read" />
  const canConfigure = session.permissions.includes("catalog.configure"), canPublish = session.permissions.includes("route.publish") && session.permissions.includes("price.publish")
  return <div className="space-y-6"><header className="flex flex-wrap justify-between gap-4"><div className="space-y-2"><h1 className="text-2xl font-semibold">{t("capabilities.title")}</h1><p className="text-sm text-muted-foreground">{t("capabilities.description")}</p></div>{canConfigure && <Button onClick={() => { setCreating(true); setSelected(null) }}>{t("capabilities.create")}</Button>}</header>
    <div className="flex flex-wrap gap-3"><Input aria-label={t("capabilities.search")} placeholder={t("capabilities.search")} value={query} onChange={e => setQuery(e.target.value)} className="max-w-sm" /><select aria-label={t("capabilities.allStates")} className="rounded-lg border bg-background px-3 text-sm" value={publication} onChange={e => setPublication(e.target.value)}><option value="">{t("capabilities.allStates")}</option><option value="published">{t("capabilities.published")}</option><option value="draft">{t("capabilities.draft")}</option></select></div>
    {creating && <TierEditor key="new" onClose={() => setCreating(false)} onSaved={r => { setCreating(false); setSelected(r.tierId); list.reload() }} />}
    <LoadState state={list.state} permission="catalog.read" onRetry={list.reload}>{items => {
      const filtered = items.filter(r => (!publication || r.state === publication) && `${r.draft.capabilityCode} ${r.draft.capabilityName} ${r.draft.tierName}`.toLowerCase().includes(query.toLowerCase()))
      const active = items.find(r => r.tierId === selected) ?? filtered[0]
      return <div className="grid gap-6 xl:grid-cols-[minmax(0,0.9fr)_minmax(0,1.2fr)]"><section className="overflow-x-auto rounded-xl border"><table className="w-full text-left text-sm"><thead className="bg-muted"><tr><th className="p-3">{locale === "en-US" ? "Capability / tier" : "能力 / 档位"}</th><th className="p-3">{locale === "en-US" ? "Current price" : "当前单价"}</th><th className="p-3">{locale === "en-US" ? "Status" : "状态"}</th></tr></thead><tbody>{filtered.map(r => { const live = r.state === "published" ? r : r.published; return <tr key={r.tierId} className={active?.tierId === r.tierId ? "bg-primary/10" : "border-t"}><td className="p-3"><button onClick={() => { setSelected(r.tierId); setCreating(false) }} className="text-left font-medium">{r.draft.capabilityName}<span className="block text-xs text-muted-foreground">{r.draft.tierName}</span></button></td><td className="p-3">{live ? `${live.draft.creditsPerUnit} / ${live.draft.unit}` : t("capabilities.unpublished")}</td><td className="p-3"><Badge tone={r.state === "published" ? "muted" : "default"}>{r.state === "published" ? t("capabilities.published") : t("capabilities.draft")}</Badge></td></tr> })}</tbody></table>{!filtered.length && <Empty>{t("capabilities.empty")}</Empty>}</section>
      {active && <TierDetail key={`${active.id}:${active.revision}`} release={active} canConfigure={canConfigure} canPublish={canPublish} canFinance={session.permissions.includes("finance.configure")} onChanged={list.reload} />}</div>
    }}</LoadState>
  </div>
}
function TierDetail({ release, canConfigure, canPublish, canFinance, onChanged }: { release: TierRelease; canConfigure: boolean; canPublish: boolean; canFinance: boolean; onChanged: () => void }) {
  const { locale, t } = useAdminCopy()
  const [editing, setEditing] = useState(false), [showHistory, setShowHistory] = useState(false), [confirming, setConfirming] = useState(false)
  const [pending, setPending] = useState(false), [error, setError] = useState(""), [margin, setMargin] = useState<MarginCheck | null>(release.margin)
  const history = useConsoleLoad(showHistory ? signal => api.history(release.tierId, signal) : null, release.tierId)
  async function publish(event: FormEvent<HTMLFormElement>) {
    event.preventDefault(); if (pending) return; const reason = String(new FormData(event.currentTarget).get("reason") ?? "").trim()
    setPending(true); setError("")
    try { await api.publish(release, reason); onChanged() } catch (e) { if (e instanceof MarginBlockedError) setMargin(e.check); setError(errorMessage(e, locale)) } finally { setPending(false) }
  }
  if (editing) return <TierEditor initial={release} onClose={() => setEditing(false)} onSaved={() => { setEditing(false); onChanged() }} />
  return <section className="space-y-4 rounded-xl border p-5"><div className="flex flex-wrap justify-between gap-2"><div><h2 className="text-lg font-semibold">{release.draft.capabilityName} · {release.draft.tierName}</h2><p className="font-mono text-xs text-muted-foreground">{release.draft.capabilityCode} / {release.draft.tierCode}</p></div>{canConfigure && <Button variant="outline" onClick={() => setEditing(true)}>编辑草稿</Button>}</div>
    <p className="text-sm">{release.state === "draft" ? "草稿单价" : "已发布单价"}：{release.draft.creditsPerUnit} Credits / {release.draft.unit}</p>
    <dl className="text-xs text-muted-foreground"><dt>价格版本</dt><dd className="break-all">{release.priceVersionId}</dd></dl>
    <h3 className="text-sm font-medium">默认 / 可选模型</h3><ul className="space-y-2">{release.draft.models.map((m, i) => <li key={`${m.provider}:${m.model}`} className="flex flex-wrap justify-between gap-2 rounded-lg bg-muted/50 p-3 text-sm"><span>{m.provider} / {m.model}</span><Badge tone="muted">{i === 0 ? "默认模型" : "可选模型"}</Badge><span className="w-full text-xs text-muted-foreground">{m.region} · {m.accountRef}</span></li>)}</ul>
    {release.margin ? <><p className="text-sm font-medium">按当前运营参数与套餐价复核</p><MarginSummary margin={release.margin} /></> : <p className="rounded-lg border p-3 text-sm text-muted-foreground">暂无适用于全部候选模型及当前规格的验证成本，无法给出建议价或发布。请到 <a className="underline" href={adminLocalePath(locale, "providers")}>AI 供应商</a>登记验证记录。</p>}
    {release.missing.map(m => <p key={`${m.code}:${m.field}`} className="text-sm text-destructive">{m.code === "adapter_not_enabled" ? "目标供应商或能力尚未开放" : m.code === "shared_capability_spec_change" ? "共享能力规格变更影响其他活动档位，不能局部发布" : "缺少验证成本"}{m.field ? `：${m.field}` : ""}</p>)}
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {release.state === "draft" && canPublish && !confirming && <Button disabled={!release.costVerified} onClick={() => setConfirming(true)}>核对并发布</Button>}
    {confirming && <form onSubmit={publish} className="space-y-3 rounded-lg border p-4"><h3 className="font-medium">确认发布此档位</h3><p className="text-sm">发布后新报价读取此价格版本，既有版本保留。{release.published && `当前生效单价为 ${release.published.draft.creditsPerUnit} Credits / ${release.published.draft.unit}。`}</p>{margin && !margin.passed && <><MarginSummary margin={margin} />{canFinance ? <label className="grid gap-2 text-sm">财务例外原因（必填）<Input name="reason" required maxLength={500} disabled={pending} /></label> : <p className="text-sm text-destructive">低于毛利要求，请调整单价或由具有财务权限的管理员确认。</p>}</>}
      <div className="flex gap-2"><Button type="submit" disabled={pending || (!!margin && !margin.passed && !canFinance)}>{pending ? "发布中…" : "确认发布"}</Button><Button type="button" variant="ghost" disabled={pending} onClick={() => setConfirming(false)}>取消</Button></div></form>}
    <Button variant="ghost" onClick={() => setShowHistory(v => !v)}>价格与发布版本</Button>
    {showHistory && <LoadState state={history.state} permission="catalog.read" onRetry={history.reload}>{versions => <ul className="space-y-2 text-sm">{versions.map(r => <li key={r.id} className="rounded-lg border p-3">{r.draft.creditsPerUnit} Credits / {r.draft.unit} · {r.state === "published" ? `发布于 ${formatTime(r.publishedAt, locale)}` : "草稿"}<span className="block break-all text-xs text-muted-foreground">价格版本 {r.priceVersionId}</span></li>)}</ul>}</LoadState>}
  </section>
}
function TierEditor({ initial, onClose, onSaved }: { initial?: TierRelease; onClose: () => void; onSaved: (r: TierRelease) => void }) {
  const [draft, setDraft] = useState<TierDraft>(() => initial?.draft ?? { capabilityCode: "text.generate", capabilityName: "文本生成", capabilitySpec: {}, tierCode: "", tierName: "", tierSpec: {}, creditsPerUnit: "", unit: "request", models: [{ provider: "openrouter", model: "", accountRef: "", region: "", priority: 0, verificationId: "" }] })
  const [pending, setPending] = useState(false), [error, setError] = useState("")
  const records = useConsoleLoad(signal => api.verifications(draft.capabilityCode, signal), draft.capabilityCode)
  const set = (key: keyof TierDraft, value: unknown) => setDraft(d => ({ ...d, [key]: value }))
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault(); if (pending) return; setPending(true); setError("")
    try {
      const data = new FormData(event.currentTarget)
      const next = { ...draft, capabilitySpec: JSON.parse(String(data.get("capabilitySpec"))), tierSpec: JSON.parse(String(data.get("tierSpec"))) }
      const r = initial ? await api.save(initial.tierId, initial.revision, next) : await api.create(next)
      onSaved(r)
    } catch (e) { setError(e instanceof SyntaxError ? "规格请填写有效的 JSON 对象。" : errorMessage(e)) } finally { setPending(false) }
  }
  return <form onSubmit={save} className="space-y-4 rounded-xl border p-5"><h2 className="text-lg font-semibold">{initial ? "编辑能力档位草稿" : "新增能力档位"}</h2>
    <div className="grid gap-3 sm:grid-cols-2">{[["capabilityCode", "能力标识"], ["capabilityName", "能力名称"], ["tierCode", "档位标识"], ["tierName", "档位名称"], ["unit", "计量单位"], ["creditsPerUnit", "档位单价（整数 Credits）"]].map(([key, label]) => <label key={key} className="grid gap-2 text-sm">{label}<Input value={String(draft[key as keyof TierDraft])} onChange={e => set(key as keyof TierDraft, e.target.value)} required disabled={pending || (!!initial && (key === "capabilityCode" || key === "tierCode"))} pattern={key === "creditsPerUnit" ? "[1-9][0-9]*" : undefined} maxLength={100} /></label>)}</div>
    {initial?.margin && <div className="flex flex-wrap items-center gap-3 text-sm"><span>根据已有验证成本建议 {initial.margin.suggestedCredits} Credits / 单位</span><Button type="button" variant="outline" size="sm" onClick={() => set("creditsPerUnit", initial.margin!.suggestedCredits)}>采用建议值</Button></div>}
    <p className="text-xs text-muted-foreground">未取得验证成本时不预填单价。临时填写可保存草稿，发布仍需成本及毛利校验。</p>
    <div className="grid gap-3 sm:grid-cols-2"><label className="grid gap-2 text-sm">共享能力规格<textarea key={`${initial?.id}:cap`} name="capabilitySpec" defaultValue={JSON.stringify(draft.capabilitySpec, null, 2)} required className="min-h-24 rounded-lg border bg-background p-3 font-mono text-xs" disabled={pending} /></label><label className="grid gap-2 text-sm">此档位规格<textarea name="tierSpec" defaultValue={JSON.stringify(draft.tierSpec, null, 2)} required className="min-h-24 rounded-lg border bg-background p-3 font-mono text-xs" disabled={pending} placeholder={'例如 {"resolution":"720p"}，须与实际验证一致'} /></label></div>
    <h3 className="text-sm font-medium">模型归属与路由（第一项为默认模型）</h3>
    {draft.models.map((m, index) => <fieldset key={index} disabled={pending} className="grid gap-3 rounded-lg border p-3 sm:grid-cols-2"><legend className="px-1 text-xs">{index === 0 ? "默认模型" : `可选模型 ${index}`}</legend>
      {[["provider", "供应商标识"], ["model", "模型标识"], ["accountRef", "逻辑账号"], ["region", "地域"]].map(([key, label]) => <label key={key} className="grid gap-2 text-sm">{label}<Input required maxLength={100} value={String(m[key as keyof typeof m])} onChange={e => set("models", draft.models.map((v, i) => i === index ? { ...v, [key]: e.target.value, verificationId: "" } : v))} /></label>)}
      <label className="grid gap-2 text-sm sm:col-span-2">验证成本记录<select value={m.verificationId} onChange={e => set("models", draft.models.map((v, i) => i === index ? { ...v, verificationId: e.target.value } : v))} className="h-10 rounded-lg border bg-background px-3"><option value="">待验证（仅保存草稿）</option>{records.state.status === "ready" && records.state.data.filter(v => v.provider === m.provider && v.model === m.model && v.accountRef === m.accountRef && v.region === m.region && v.state === "verified").map(v => <option key={v.id} value={v.id}>{v.verifiedAt} · {v.evidenceRef}</option>)}</select></label>
      {index > 0 && <Button type="button" variant="outline" onClick={() => set("models", [m, ...draft.models.filter((_, i) => i !== index)].map((v, i) => ({ ...v, priority: i })))}>设为默认模型</Button>}
      {index > 0 && <Button type="button" variant="ghost" onClick={() => set("models", draft.models.filter((_, i) => i !== index).map((v, i) => ({ ...v, priority: i })))}>移除此候选</Button>}
    </fieldset>)}
    <Button type="button" variant="outline" disabled={pending || draft.models.length >= 30} onClick={() => set("models", [...draft.models, { provider: "openrouter", model: "", accountRef: "", region: "", priority: draft.models.length, verificationId: "" }])}>添加可选模型</Button>
    {records.state.status === "error" && <p role="alert" className="text-sm text-destructive">验证记录加载失败。<button type="button" className="underline" onClick={records.reload}>重试</button></p>}
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    <div className="flex gap-2"><Button type="submit" disabled={pending}>{pending ? "保存中…" : "保存草稿"}</Button><Button type="button" variant="ghost" disabled={pending} onClick={onClose}>取消</Button></div>
  </form>
}
