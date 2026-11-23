"use client"
import { useEffect, useRef, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { buildCreditInput, creditFailureRecovery, creditOperationsAPI, type CreditDraft, type CreditInput, type CreditPage, type CreditReceipt, type CreditSourcePage } from "../../../../packages/api-client/src/credit-operations"
import { useAdminSession } from "./admin-boundary"
import { Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, useConsoleLoad, useStepUp } from "./console-kit"

const kinds = { trial: "试用发放", compensation: "补偿", adjustment: "人工调整" }
const selectStyle = "h-10 w-full rounded-md border bg-background px-3 text-sm disabled:opacity-60"

export function CreditAdjustmentsConsole() {
  const { permissions } = useAdminSession()
  const [workspace, setWorkspace] = useState("")
  const [locked, setLocked] = useState(false)
  if (!permissions.includes("credits.read")) return <Forbidden permission="credits.read" />
  function query(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!locked) setWorkspace(String(new FormData(event.currentTarget).get("workspace") ?? "").trim())
  }
  return <div className="space-y-6">
    <header className="space-y-2"><h1 className="text-2xl font-semibold tracking-tight">额度发放与调整</h1><p className="max-w-3xl text-sm leading-6 text-muted-foreground">发放受控试用、补偿或人工调整。扣减必须指定原非购买批次，只能使用其当前可用额度。</p></header>
    <form onSubmit={query} className="flex max-w-3xl items-end gap-3">
      <label className="grid flex-1 gap-2 text-sm">目标空间 ID<Input name="workspace" required pattern="[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}" disabled={locked} placeholder="完整空间 ID，可从商家空间详情复制" /></label>
      <Button type="submit" variant="outline" disabled={locked}>查询空间操作</Button>
    </form>
    <a href={permissions.includes("merchant.read") ? "/admin/workspaces" : "/admin"} className="inline-block text-sm underline">{permissions.includes("merchant.read") ? "返回商家空间" : "返回后台概览"}</a>
    {workspace ? <CreditWorkspace key={workspace} workspaceId={workspace} canAdjust={permissions.includes("credits.adjust")} onLock={setLocked} /> : <Empty>输入目标空间 ID 后，查询原业务记录及可用来源。</Empty>}
  </div>
}

function CreditWorkspace({ workspaceId, canAdjust, onLock }: { workspaceId: string; canAdjust: boolean; onLock: (value: boolean) => void }) {
  const data = useConsoleLoad<{ history: CreditPage; sources: CreditSourcePage }>(async signal => {
    const [history, sources] = await Promise.all([creditOperationsAPI.history(workspaceId, null, signal), creditOperationsAPI.sources(workspaceId, null, signal)])
    return { history, sources }
  }, workspaceId)
  const [historyMore, setHistoryMore] = useState<CreditPage | null>(null)
  const [sourcesMore, setSourcesMore] = useState<CreditSourcePage | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState("")
  async function more(kind: "history" | "sources", cursor: string) {
    if (loading) return
    setLoading(true); setError("")
    try {
      if (kind === "history") {
        const next = await creditOperationsAPI.history(workspaceId, cursor)
        setHistoryMore(current => ({ ...next, items: [...current?.items ?? [], ...next.items] }))
      } else {
        const next = await creditOperationsAPI.sources(workspaceId, cursor)
        setSourcesMore(current => ({ ...next, items: [...current?.items ?? [], ...next.items] }))
      }
    } catch (reason) { setError(errorMessage(reason)) } finally { setLoading(false) }
  }
  async function refresh() {
    if (data.state.status !== "ready") { data.reload(); return }
    if (loading) return
    setLoading(true); setError("")
    try {
      const [history, sources] = await Promise.all([creditOperationsAPI.history(workspaceId, null), creditOperationsAPI.sources(workspaceId, null)])
      setHistoryMore(null); setSourcesMore(null); data.replace({ history, sources })
    } catch (reason) { setError(errorMessage(reason)) } finally { setLoading(false) }
  }
  return <LoadState state={data.state} permission="credits.read" onRetry={refresh}>{result => {
    const history = [...result.history.items, ...historyMore?.items ?? []]
    const sources = [...result.sources.items, ...sourcesMore?.items ?? []]
    const historyCursor = historyMore ? historyMore.pageInfo.nextCursor : result.history.pageInfo.nextCursor
    const sourceCursor = sourcesMore ? sourcesMore.pageInfo.nextCursor : result.sources.pageInfo.nextCursor
    return <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
      <section aria-label="额度操作" className="space-y-4 rounded-xl border p-5">
        {canAdjust ? <CreditAction workspaceId={workspaceId} sources={sources} onLock={onLock} onChanged={refresh} /> : <p className="text-sm text-muted-foreground">当前为只读访问。发放或调整需要“额度发放与调整”（credits.adjust）权限。</p>}
        {sourceCursor && <Button variant="outline" disabled={loading} onClick={() => void more("sources", sourceCursor)}>加载更多原批次</Button>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </section>
      <section aria-label="操作记录" className="space-y-4 rounded-xl border p-5">
        <div className="flex items-center justify-between gap-3"><h2 className="text-lg font-semibold">操作记录</h2><Button size="sm" variant="outline" onClick={refresh}>刷新记录</Button></div>
        <p className="text-xs text-muted-foreground">本页查询时间：{formatTime(historyMore?.readAt ?? result.history.readAt)}。回执保留原操作；当前可用额度在提交时重新核验。</p>
        {history.length ? <ul className="divide-y">{history.map(receipt => <li key={receipt.id} className="py-4"><Receipt receipt={receipt} /></li>)}</ul> : <Empty>该空间暂无额度发放或调整记录。</Empty>}
        {historyCursor && <Button variant="outline" disabled={loading} onClick={() => void more("history", historyCursor)}>加载更多记录</Button>}
      </section>
    </div>
  }}</LoadState>
}

function CreditAction({ workspaceId, sources, onLock, onChanged }: { workspaceId: string; sources: CreditSourcePage["items"]; onLock: (value: boolean) => void; onChanged: () => void }) {
  const [draft, setDraft] = useState<CreditDraft>({ workspaceId, businessRef: "", kind: "trial", amount: "", direction: "credit", sourceLotId: "", reason: "", evidenceRef: "" })
  const [intent, setIntent] = useState<CreditInput | null>(null)
  const [review, setReview] = useState(false)
  const [pending, setPending] = useState(false)
  const [receipt, setReceipt] = useState<CreditReceipt | null>(null)
  const [error, setError] = useState("")
  const [rejected, setRejected] = useState(false)
  const uncertain = useRef(false)
  const { run, dialog } = useStepUp()
  const busy = intent !== null && receipt === null
  useEffect(() => { onLock(busy); return () => onLock(false) }, [busy, onLock])
  useEffect(() => {
    if (!busy) return
    const warn = (event: BeforeUnloadEvent) => { event.preventDefault() }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [busy])
  const change = (patch: Partial<CreditDraft>) => setDraft(value => ({ ...value, ...patch }))
  function prepare(event: FormEvent) {
    event.preventDefault(); setError("")
    try { setIntent(buildCreditInput(draft)); setReview(true) } catch { setError("请填写有效的点数；扣减必须为人工调整并选择原非购买批次，点数须为范围内的正整数。") }
  }
  async function perform() {
    if (!intent || pending) return
    const original = intent
    setReview(false); setPending(true); setError(""); setRejected(false)
    try { const result = await run(() => creditOperationsAPI.adjust(original)); setReceipt(result); onChanged() }
    catch (reason) {
      setError(reason instanceof AuthError && reason.code === "INSUFFICIENT_CREDITS" ? "指定批次当前可用额度不足。请核对原批次，不会借用其他批次。" : errorMessage(reason))
      const recovery = creditFailureRecovery(uncertain.current, reason)
      uncertain.current = recovery.uncertain
      setRejected(recovery.canEdit)
    } finally { setPending(false) }
  }
  return <div className="space-y-4">
    {dialog}
    <h2 className="text-lg font-semibold">新建额度操作</h2>
    <p className="break-all text-xs text-muted-foreground">目标空间：{workspaceId}</p>
    {receipt ? <div role="status" className="space-y-3 rounded-lg border p-4"><p className="font-medium">已取得原业务回执</p><Receipt receipt={receipt} /><Button variant="outline" onClick={() => { setReceipt(null); setIntent(null); uncertain.current = false; setDraft(value => ({ ...value, businessRef: "", amount: "", reason: "", evidenceRef: "" })) }}>新建下一笔操作</Button></div> : <>
      <form onSubmit={prepare} className="space-y-4">
        <fieldset disabled={intent !== null} className="space-y-4 disabled:opacity-70">
          <label className="grid gap-2 text-sm">业务标识<Input value={draft.businessRef} onChange={event => change({ businessRef: event.target.value })} required maxLength={128} pattern="[A-Za-z0-9][A-Za-z0-9_.:\-]*" placeholder="批准单或工单对应的唯一操作标识" /></label>
          <p className="text-xs leading-5 text-muted-foreground">同一业务重试保持原标识与全部输入。新业务另用新标识。</p>
          <label className="grid gap-2 text-sm">操作类型<select className={selectStyle} value={draft.kind} onChange={event => change({ kind: event.target.value as CreditDraft["kind"], direction: "credit", sourceLotId: "" })}>{Object.entries(kinds).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
          {draft.kind === "adjustment" && <label className="grid gap-2 text-sm">调整方向<select className={selectStyle} value={draft.direction} onChange={event => change({ direction: event.target.value as CreditDraft["direction"], sourceLotId: "" })}><option value="credit">增加额度</option><option value="debit">扣减额度</option></select></label>}
          {draft.direction === "debit" && <label className="grid gap-2 text-sm">指定原非购买批次<select required className={selectStyle} value={draft.sourceLotId} onChange={event => change({ sourceLotId: event.target.value })}><option value="">请选择已核验的原批次</option>{sources.map(source => <option key={source.receipt.posting.lotId} value={source.receipt.posting.lotId} disabled={source.availableCredits === "0"}>{kinds[source.receipt.request.input.kind]} · {source.receipt.request.input.businessRef} · 可用 {source.availableCredits} 点 · {source.receipt.posting.lotId}</option>)}</select><span className="text-xs leading-5 text-muted-foreground">只限此批次当前可用额；预占、消费、退款冻结及购买额度不可扣减。列表会在提交时重新核验。</span></label>}
          <label className="grid gap-2 text-sm">点数（正整数）<Input inputMode="numeric" value={draft.amount} onChange={event => change({ amount: event.target.value })} required pattern="[1-9][0-9]*" maxLength={19} /></label>
          <label className="grid gap-2 text-sm">操作原因<Input value={draft.reason} onChange={event => change({ reason: event.target.value })} required maxLength={500} /></label>
          <label className="grid gap-2 text-sm">批准／工单引用<Input value={draft.evidenceRef} onChange={event => change({ evidenceRef: event.target.value })} required maxLength={256} pattern="[A-Za-z0-9][A-Za-z0-9_.:\-]*" placeholder="例如 approval:trial-42" /></label>
          <Button type="submit">核对并确认操作</Button>
        </fieldset>
      </form>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {intent && !review && <div className="space-y-3 rounded-lg bg-muted/50 p-3 text-sm"><p>{pending ? "正在提交原业务，请等待回执。" : rejected ? "本次请求未成功。可保留原输入重试，或核对后修改；已存在的业务不能改变原内容。" : "响应结果未确认。原请求已保留，请按原业务标识重试以恢复回执。"}</p><Button disabled={pending} onClick={() => void perform()}>按原请求重试</Button>{rejected && <Button variant="outline" disabled={pending} onClick={() => { setIntent(null); setError(""); setRejected(false) }}>返回修改</Button>}</div>}
    </>}
    {review && intent && <CreditConfirmation input={intent} onCancel={() => { setReview(false); setIntent(null) }} onConfirm={() => void perform()} />}
  </div>
}

function CreditConfirmation({ input, onCancel, onConfirm }: { input: CreditInput; onCancel: () => void; onConfirm: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => { ref.current?.showModal() }, [])
  return <dialog ref={ref} aria-labelledby="credit-confirm-title" onCancel={event => { event.preventDefault(); onCancel() }} className="m-auto w-full max-w-lg space-y-4 rounded-xl border bg-card p-6 text-card-foreground shadow-lg backdrop:bg-black/40">
    <h2 id="credit-confirm-title" className="text-lg font-semibold">确认额度操作</h2>
    <dl className="grid gap-3"><Detail label="空间">{input.workspaceId}</Detail><Detail label="业务标识">{input.businessRef}</Detail><Detail label="操作与点数">{kinds[input.kind]} · {input.credits.startsWith("-") ? input.credits : `+${input.credits}`} 点</Detail>{input.sourceLotId && <Detail label="指定原批次">{input.sourceLotId}</Detail>}<Detail label="原因">{input.reason}</Detail><Detail label="批准／工单">{input.evidenceRef}</Detail></dl>
    <p className="text-sm text-muted-foreground">确认后核验当前权限与身份。成功操作将追加不可变流水和审计。</p>
    <div className="flex gap-3"><Button onClick={onConfirm}>确认提交</Button><Button variant="outline" onClick={onCancel}>返回核对</Button></div>
  </dialog>
}

function Receipt({ receipt }: { receipt: CreditReceipt }) {
  const { input } = receipt.request
  return <div className="space-y-2 break-all text-sm"><p className="font-medium">{kinds[input.kind]} · {input.credits.startsWith("-") ? input.credits : `+${input.credits}`} 点</p><dl className="grid gap-2"><Detail label="业务标识">{input.businessRef}</Detail><Detail label="原操作者与时间">{receipt.request.actorId} · {formatTime(receipt.recordedAt)}</Detail><Detail label="原批次">{receipt.posting.lotId}</Detail><Detail label="原流水">{receipt.posting.ledgerId}</Detail><Detail label="原因／证据">{input.reason} · {input.evidenceRef}</Detail></dl></div>
}
