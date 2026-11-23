"use client"
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { operationParametersAPI as api, type OperationParameter } from "../../../../packages/api-client/src/operation-parameters"
import { useAdminSession } from "./admin-boundary"
import { Badge, errorMessage, Forbidden, formatTime, LoadState, useConsoleLoad } from "./console-kit"

const labels: Record<string, string> = {
  minimum_margin_ratio: "最低毛利率", retry_multiplier: "重试系数", credit_reference_price_cny: "Credit 参考价（元）",
  marketing_regeneration: "营销报价包含的重新生成次数", member_fee_limit_single: "成员单次费用上限（Credits）", member_fee_limit_monthly: "成员每自然月费用上限（Credits）",
  user_inactive_timeout_hours: "无操作期限（小时）", user_inactive_reminder_hours: "到期前提醒（小时）",
}
const regenLabels: Record<string, string> = { script: "脚本", storyboard: "分镜", storyboardImage: "每张分镜图", voicePreview: "每段配音预览", shotVideo: "镜头视频" }
const finance = new Set(["minimum_margin_ratio", "retry_multiplier", "credit_reference_price_cny"])
function valueText(p: OperationParameter) {
  if (typeof p.value === "number") return p.key === "minimum_margin_ratio" ? `${p.value * 100}%` : String(p.value)
  return Object.entries(p.value).map(([k, v]) => `${regenLabels[k] ?? k} ${v} 次`).join("；")
}

export function OperationParametersConsole() {
  const session = useAdminSession()
  const canRead = session.permissions.includes("operation.read")
  const [selected, setSelected] = useState<string | null>(null)
  const list = useConsoleLoad(canRead ? signal => api.current(signal) : null, String(canRead))
  if (!canRead) return <Forbidden permission="operation.read" />
  return <div className="space-y-6">
    <header className="space-y-2"><h1 className="text-2xl font-semibold">运营参数</h1>
      <p className="max-w-4xl text-sm leading-6 text-muted-foreground">保存草稿后需单独发布。新值只用于之后新建的报价、新进入等待的任务和新的成员确认；已确认费用及既有等待期限保留原值。回退会建立新的草稿，再经发布生效。</p>
    </header>
    <LoadState state={list.state} permission="operation.read" onRetry={list.reload}>{items => {
      const item = items.find(p => p.key === selected) ?? items[0]
      return <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
        <section aria-label="当前生效参数" className="space-y-3"><h2 className="font-semibold">当前生效值</h2>
          <ul className="divide-y rounded-xl border">{items.map(p => <li key={p.key}>
            <button type="button" onClick={() => setSelected(p.key)} aria-current={item?.key === p.key ? "true" : undefined} className="w-full space-y-2 px-4 py-4 text-left hover:bg-muted/60 aria-[current=true]:bg-muted">
              <span className="flex justify-between gap-2 font-medium">{labels[p.key]}<Badge tone="muted">v{p.version}</Badge></span>
              <span className="block text-sm">{valueText(p)}</span><span className="block text-xs text-muted-foreground">{finance.has(p.key) ? "财务权限" : "运营配置权限"} · 生效于 {formatTime(p.publishedAt)}</span>
            </button></li>)}</ul>
        </section>
        {item && <ParameterDetail key={`${item.key}:${item.version}`} current={item} canConfigure={session.permissions.includes(finance.has(item.key) ? "finance.configure" : "operation.configure")} onPublished={list.reload} />}
      </div>
    }}</LoadState>
  </div>
}

function ParameterDetail({ current, canConfigure, onPublished }: { current: OperationParameter; canConfigure: boolean; onPublished: () => void }) {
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
    catch (reason) { setError(errorMessage(reason)) }
    finally { setPending(false) }
  }
  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const data = new FormData(event.currentTarget)
    const value = current.key === "marketing_regeneration" ? Object.fromEntries(Object.keys(regenLabels).map(k => [k, Number(data.get(k))])) : Number(data.get("value"))
    void act(() => api.save(current.key, { expectedVersion: current.version, value, reason: String(data.get("reason") ?? "") }), "草稿已保存，当前值未改变。")
  }
  return <section aria-label="参数配置与历史" className="space-y-5">
    <h2 className="font-semibold">{labels[current.key]}</h2>
    {!canConfigure && <p className="rounded-lg border p-3 text-sm text-muted-foreground">当前账号可查看；修改此参数需要{finance.has(current.key) ? "财务参数配置" : "运营参数配置"}权限。</p>}
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {notice && <p role="status" className="text-sm">{notice}</p>}
    {canConfigure && <form onSubmit={save} className="space-y-4 rounded-xl border p-4">
      <h3 className="text-sm font-medium">创建新草稿</h3>
      {current.key === "marketing_regeneration" ? <div className="grid gap-3 sm:grid-cols-2">{Object.entries(regenLabels).map(([k, label]) => <label key={k} className="grid gap-2 text-sm">{label}（次）<Input name={k} type="number" min={0} max={1000000000} step={1} defaultValue={Number((current.value as Record<string, unknown>)[k])} required disabled={pending} /></label>)}</div> : <label className="grid gap-2 text-sm">新值{current.key === "minimum_margin_ratio" && "（小数，例如 0.30 表示 30%）"}<Input name="value" type="number" min={current.key === "user_inactive_timeout_hours" ? 1 : 0} max={current.key === "minimum_margin_ratio" ? 0.999999 : 1000000000} step={finance.has(current.key) ? "any" : 1} defaultValue={Number(current.value)} required disabled={pending} /></label>}
      <label className="grid gap-2 text-sm">修改原因<Input name="reason" required maxLength={500} disabled={pending} /></label>
      <Button type="submit" disabled={pending}>{pending ? "处理中…" : "保存草稿"}</Button>
    </form>}
    <h3 className="text-sm font-medium">草稿与历史版本（最近 100 版）</h3>
    <LoadState state={history.state} permission="operation.read" onRetry={history.reload}>{versions => <ul className="divide-y rounded-xl border">{versions.map(p => <li key={p.version} className="space-y-2 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2"><span className="text-sm font-medium">v{p.version} · {p.state === "draft" ? "草稿" : current.version === p.version ? "当前生效" : "历史发布"}</span>
        {canConfigure && p.state === "draft" && <Button size="sm" variant="outline" disabled={pending || p.baseVersion !== current.version} onClick={() => setPublishing(p)}>{p.baseVersion !== current.version ? "基础版本已过期" : "查看并发布"}</Button>}
        {canConfigure && p.state === "published" && p.version !== current.version && <Button size="sm" variant="outline" disabled={pending} onClick={() => setRollback(p)}>回退至此值</Button>}
      </div>
      <p className="text-sm">{valueText(p)}</p><p className="text-xs text-muted-foreground">{p.reason} · {p.createdBy ?? "系统预置"} · 创建 {formatTime(p.createdAt)}{p.publishedAt && ` · 发布 ${formatTime(p.publishedAt)}（${p.publishedBy ?? "系统"}）`}</p>
    </li>)}</ul>}</LoadState>
    {publishing && <div className="space-y-3 rounded-xl border p-4" role="region" aria-label="发布确认">
      <h3 className="font-medium">确认发布 v{publishing.version}</h3><p className="text-sm">当前：{valueText(current)}</p><p className="text-sm">发布后：{valueText(publishing)}</p><p className="text-sm">原因：{publishing.reason}</p>
      <div className="flex gap-2"><Button disabled={pending} onClick={() => void act(() => api.publish(current.key, publishing.version), "已发布。", true)}>确认发布</Button><Button variant="ghost" disabled={pending} onClick={() => setPublishing(null)}>取消</Button></div>
    </div>}
    {rollback && <form className="space-y-3 rounded-xl border p-4" onSubmit={event => { event.preventDefault(); const reason = String(new FormData(event.currentTarget).get("reason") ?? ""); void act(() => api.rollback(current.key, rollback.version, current.version, reason), "回退草稿已建立，请确认后发布。") }}>
      <p className="text-sm">从 v{rollback.version} 创建回退草稿：{valueText(rollback)}</p><label className="grid gap-2 text-sm">回退原因<Input name="reason" required maxLength={500} disabled={pending} /></label>
      <div className="flex gap-2"><Button type="submit" disabled={pending}>创建回退草稿</Button><Button type="button" variant="ghost" disabled={pending} onClick={() => setRollback(null)}>取消</Button></div>
    </form>}
  </section>
}
