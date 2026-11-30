"use client"

import { formatCredits } from "@/lib/admin-catalog-format"
import { adminLocalePath } from "@/lib/admin-locale"
import { useEffect, useRef, useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { buildCreditInput, creditFailureRecovery, creditOperationsAPI, type CreditDraft, type CreditInput, type CreditPage, type CreditReceipt, type CreditSourcePage } from "../../../../packages/api-client/src/credit-operations"
import { useAdminSession } from "./admin-boundary"
import { Detail, Empty, errorMessage, Forbidden, formatTime, LoadState, useAdminCopy, useConsoleLoad, useStepUp } from "./console-kit"

const kinds = { trial: "credits.kind.trial", compensation: "credits.kind.compensation", adjustment: "credits.kind.adjustment" } as const
const selectStyle = "h-10 w-full rounded-md border bg-background px-3 text-sm disabled:opacity-60"

export function CreditAdjustmentsConsole() {
  const { permissions } = useAdminSession()
  const { locale, t } = useAdminCopy()
  const [workspace, setWorkspace] = useState("")
  const [locked, setLocked] = useState(false)
  if (!permissions.includes("credits.read")) return <Forbidden permission="credits.read" />
  function query(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!locked) setWorkspace(String(new FormData(event.currentTarget).get("workspace") ?? "").trim())
  }
  return <div className="space-y-6">
    <header className="space-y-2"><h1 className="text-2xl font-semibold tracking-tight">{t("credits.title")}</h1><p className="max-w-3xl text-sm leading-6 text-muted-foreground">{t("credits.description")}</p></header>
    <form onSubmit={query} className="flex max-w-3xl items-end gap-3">
      <label className="grid flex-1 gap-2 text-sm">{t("credits.workspaceId")}<Input name="workspace" required pattern="[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}" disabled={locked} placeholder={t("credits.workspacePlaceholder")} /></label>
      <Button type="submit" variant="outline" disabled={locked}>{t("credits.query")}</Button>
    </form>
    <a href={adminLocalePath(locale, permissions.includes("user.read") ? "workspaces" : "")} className="inline-block text-sm underline">{permissions.includes("user.read") ? t("credits.backToWorkspaces") : t("credits.backToOverview")}</a>
    {workspace ? <CreditWorkspace key={workspace} workspaceId={workspace} canAdjust={permissions.includes("credits.adjust")} onLock={setLocked} /> : <Empty>{t("credits.emptyPrompt")}</Empty>}
  </div>
}

function CreditWorkspace({ workspaceId, canAdjust, onLock }: { workspaceId: string; canAdjust: boolean; onLock: (value: boolean) => void }) {
  const { locale, t } = useAdminCopy()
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
    } catch (reason) { setError(errorMessage(reason, locale)) } finally { setLoading(false) }
  }
  async function refresh() {
    if (data.state.status !== "ready") { data.reload(); return }
    if (loading) return
    setLoading(true); setError("")
    try {
      const [history, sources] = await Promise.all([creditOperationsAPI.history(workspaceId, null), creditOperationsAPI.sources(workspaceId, null)])
      setHistoryMore(null); setSourcesMore(null); data.replace({ history, sources })
    } catch (reason) { setError(errorMessage(reason, locale)) } finally { setLoading(false) }
  }
  return <LoadState state={data.state} permission="credits.read" onRetry={refresh}>{result => {
    const history = [...result.history.items, ...historyMore?.items ?? []]
    const sources = [...result.sources.items, ...sourcesMore?.items ?? []]
    const historyCursor = historyMore ? historyMore.pageInfo.nextCursor : result.history.pageInfo.nextCursor
    const sourceCursor = sourcesMore ? sourcesMore.pageInfo.nextCursor : result.sources.pageInfo.nextCursor
    return <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
      <section aria-label={t("credits.title")} className="space-y-4 rounded-xl border p-5">
        {canAdjust ? <CreditAction workspaceId={workspaceId} sources={sources} onLock={onLock} onChanged={refresh} /> : <p className="text-sm text-muted-foreground">{t("credits.readOnly")}</p>}
        {sourceCursor && <Button variant="outline" disabled={loading} onClick={() => void more("sources", sourceCursor)}>{t("credits.loadMoreSources")}</Button>}
        {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      </section>
      <section aria-label={t("credits.operationHistory")} className="space-y-4 rounded-xl border p-5">
        <div className="flex items-center justify-between gap-3"><h2 className="text-lg font-semibold">{t("credits.operationHistory")}</h2><Button size="sm" variant="outline" onClick={refresh}>{t("credits.refresh")}</Button></div>
        <p className="text-xs text-muted-foreground">{t("credits.readAt", { date: formatTime(historyMore?.readAt ?? result.history.readAt, locale) })}</p>
        {history.length ? <ul className="divide-y">{history.map(receipt => <li key={receipt.id} className="py-4"><Receipt receipt={receipt} /></li>)}</ul> : <Empty>{t("credits.emptyHistory")}</Empty>}
        {historyCursor && <Button variant="outline" disabled={loading} onClick={() => void more("history", historyCursor)}>{t("credits.loadMoreRecords")}</Button>}
      </section>
    </div>
  }}</LoadState>
}

function CreditAction({ workspaceId, sources, onLock, onChanged }: { workspaceId: string; sources: CreditSourcePage["items"]; onLock: (value: boolean) => void; onChanged: () => void }) {
  const { locale, t } = useAdminCopy()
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
    try { setIntent(buildCreditInput(draft)); setReview(true) } catch { setError(t("credits.invalidInput")) }
  }
  async function perform() {
    if (!intent || pending) return
    const original = intent
    setReview(false); setPending(true); setError(""); setRejected(false)
    try { const result = await run(() => creditOperationsAPI.adjust(original)); setReceipt(result); onChanged() }
    catch (reason) {
      setError(reason instanceof AuthError && reason.code === "INSUFFICIENT_CREDITS" ? t("credits.insufficient") : errorMessage(reason, locale))
      const recovery = creditFailureRecovery(uncertain.current, reason)
      uncertain.current = recovery.uncertain
      setRejected(recovery.canEdit)
    } finally { setPending(false) }
  }
  return <div className="space-y-4">
    {dialog}
    <h2 className="text-lg font-semibold">{t("credits.newOperation")}</h2>
    <p className="break-all text-xs text-muted-foreground">{t("credits.targetWorkspace", { workspaceId })}</p>
    {receipt ? <div role="status" className="space-y-3 rounded-lg border p-4"><p className="font-medium">{t("credits.receiptReceived")}</p><Receipt receipt={receipt} /><Button variant="outline" onClick={() => { setReceipt(null); setIntent(null); uncertain.current = false; setDraft(value => ({ ...value, businessRef: "", amount: "", reason: "", evidenceRef: "" })) }}>{t("credits.nextOperation")}</Button></div> : <>
      <form onSubmit={prepare} className="space-y-4">
        <fieldset disabled={intent !== null} className="space-y-4 disabled:opacity-70">
          <label className="grid gap-2 text-sm">{t("credits.businessRef")}<Input value={draft.businessRef} onChange={event => change({ businessRef: event.target.value })} required maxLength={128} pattern="[A-Za-z0-9][A-Za-z0-9_.:\-]*" placeholder={t("credits.businessRefPlaceholder")} /></label>
          <p className="text-xs leading-5 text-muted-foreground">{t("credits.retrySameInput")}</p>
          <label className="grid gap-2 text-sm">{t("credits.kind")}<select className={selectStyle} value={draft.kind} onChange={event => change({ kind: event.target.value as CreditDraft["kind"], direction: "credit", sourceLotId: "" })}>{Object.entries(kinds).map(([value, key]) => <option key={value} value={value}>{t(key)}</option>)}</select></label>
          {draft.kind === "adjustment" && <label className="grid gap-2 text-sm">{t("credits.direction")}<select className={selectStyle} value={draft.direction} onChange={event => change({ direction: event.target.value as CreditDraft["direction"], sourceLotId: "" })}><option value="credit">{t("credits.increase")}</option><option value="debit">{t("credits.decrease")}</option></select></label>}
          {draft.direction === "debit" && <label className="grid gap-2 text-sm">{t("credits.sourceLot")}<select required className={selectStyle} value={draft.sourceLotId} onChange={event => change({ sourceLotId: event.target.value })}><option value="">{t("credits.selectSourceLot")}</option>{sources.map(source => <option key={source.receipt.posting.lotId} value={source.receipt.posting.lotId} disabled={source.availableCredits === "0"}>{t(kinds[source.receipt.request.input.kind])} · {source.receipt.request.input.businessRef} · {t("credits.available", { credits: formatCredits(source.availableCredits, locale) })} · {source.receipt.posting.lotId}</option>)}</select><span className="text-xs leading-5 text-muted-foreground">{t("credits.sourceRestriction")}</span></label>}
          <label className="grid gap-2 text-sm">{t("credits.amount")}<Input inputMode="numeric" value={draft.amount} onChange={event => change({ amount: event.target.value })} required pattern="[1-9][0-9]*" maxLength={19} /></label>
          <label className="grid gap-2 text-sm">{t("credits.reason")}<Input value={draft.reason} onChange={event => change({ reason: event.target.value })} required maxLength={500} /></label>
          <label className="grid gap-2 text-sm">{t("credits.evidence")}<Input value={draft.evidenceRef} onChange={event => change({ evidenceRef: event.target.value })} required maxLength={256} pattern="[A-Za-z0-9][A-Za-z0-9_.:\-]*" placeholder={t("credits.evidencePlaceholder")} /></label>
          <Button type="submit">{t("credits.review")}</Button>
        </fieldset>
      </form>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {intent && !review && <div className="space-y-3 rounded-lg bg-muted/50 p-3 text-sm"><p>{pending ? t("credits.pending") : rejected ? t("credits.rejected") : t("credits.uncertain")}</p><Button disabled={pending} onClick={() => void perform()}>{t("credits.retry")}</Button>{rejected && <Button variant="outline" disabled={pending} onClick={() => { setIntent(null); setError(""); setRejected(false) }}>{t("credits.edit")}</Button>}</div>}
    </>}
    {review && intent && <CreditConfirmation input={intent} onCancel={() => { setReview(false); setIntent(null) }} onConfirm={() => void perform()} />}
  </div>
}

export function CreditConfirmation({ input, onCancel, onConfirm }: { input: CreditInput; onCancel: () => void; onConfirm: () => void }) {
  const { locale, t } = useAdminCopy()
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => { ref.current?.showModal() }, [])
  return <dialog ref={ref} aria-labelledby="credit-confirm-title" onCancel={event => { event.preventDefault(); onCancel() }} className="m-auto w-full max-w-lg space-y-4 rounded-xl border bg-card p-6 text-card-foreground shadow-lg backdrop:bg-black/40">
    <h2 id="credit-confirm-title" className="text-lg font-semibold">{t("credits.confirmTitle")}</h2>
    <dl className="grid gap-3"><Detail label={t("credits.space")}>{input.workspaceId}</Detail><Detail label={t("credits.businessRef")}>{input.businessRef}</Detail><Detail label={t("credits.operation")}>{t(kinds[input.kind])} · {new Intl.NumberFormat(locale, { signDisplay: "always" }).format(BigInt(input.credits))} {t("payments.credits")}</Detail>{input.sourceLotId && <Detail label={t("credits.sourceLotShort")}>{input.sourceLotId}</Detail>}<Detail label={t("credits.reason")}>{input.reason}</Detail><Detail label={t("credits.approval")}>{input.evidenceRef}</Detail></dl>
    <p className="text-sm text-muted-foreground">{t("credits.confirmed")}</p>
    <div className="flex gap-3"><Button onClick={onConfirm}>{t("credits.confirm")}</Button><Button variant="outline" onClick={onCancel}>{t("credits.back")}</Button></div>
  </dialog>
}

function Receipt({ receipt }: { receipt: CreditReceipt }) {
  const { locale, t } = useAdminCopy()
  const { input } = receipt.request
  return <div className="space-y-2 break-all text-sm"><p className="font-medium">{t(kinds[input.kind])} · {new Intl.NumberFormat(locale, { signDisplay: "always" }).format(BigInt(input.credits))} {t("payments.credits")}</p><dl className="grid gap-2"><Detail label={t("credits.businessRef")}>{input.businessRef}</Detail><Detail label={t("credits.originalActor")}>{receipt.request.actorId} · {formatTime(receipt.recordedAt, locale)}</Detail><Detail label={t("credits.sourceLotShort")}>{receipt.posting.lotId}</Detail><Detail label={t("credits.ledger")}>{receipt.posting.ledgerId}</Detail><Detail label={t("credits.reasonEvidence")}>{input.reason} · {input.evidenceRef}</Detail></dl></div>
}
