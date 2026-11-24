"use client"

import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { creativeAccessLost, creativeError } from "../../../../packages/api-client/src/creative-errors"
import { taskInputSupplements, type TaskInputSupplement } from "../../../../packages/api-client/src/task-input-supplements"
import { MarketingTotalQuoteCard } from "./marketing-total-quote"

export function TaskInputSupplements({ workspaceId, projectId, disabled, onAccessLost }: {
  workspaceId: string
  projectId: string
  disabled: boolean
  onAccessLost: (error: unknown) => boolean
}) {
  const [round, setRound] = useState(0)
  const [result, setResult] = useState<{ round: number; items: TaskInputSupplement[]; error?: string } | null>(null)
  const refresh = () => setRound(value => value + 1)
  useEffect(() => {
    const controller = new AbortController()
    void taskInputSupplements.list(workspaceId, projectId, controller.signal).then(({ items }) => {
      if (!controller.signal.aborted) setResult({ round, items })
    }).catch(error => {
      if (!controller.signal.aborted && !onAccessLost(error)) {
        setResult({ round, items: [], error: creativeError(error, "任务补件", "读取") })
      }
    })
    return () => controller.abort()
  }, [workspaceId, projectId, round, onAccessLost])
  if (!result || (!result.items.length && !result.error)) return null
  const loading = result.round !== round
  return <section aria-label="任务补资料" className="space-y-4 rounded-2xl border p-5">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="font-semibold">任务补资料</h2>
      <Button type="button" variant="outline" size="sm" disabled={loading} onClick={refresh}>刷新补件</Button>
    </div>
    {loading ? <p role="status" className="text-sm text-muted-foreground">正在读取补件…</p> : <>
      {result.error && <p role="alert" className="text-sm text-destructive">{result.error}</p>}
      {result.items.map(view => <MerchantSupplement key={`${view.taskId}:${view.revision}:${view.submission?.id ?? ""}:${view.review?.id ?? ""}`}
        view={view} disabled={disabled} onChanged={refresh} onAccessLost={onAccessLost} />)}
    </>}
  </section>
}

function MerchantSupplement({ view, disabled, onChanged, onAccessLost }: {
  view: TaskInputSupplement
  disabled: boolean
  onChanged: () => void
  onAccessLost: (error: unknown) => boolean
}) {
  const { workspaceId, projectId, taskId, request, submission, review, revision } = view
  const [text, setText] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const attempted = useRef<{ text: string; id: string } | null>(null)
  async function submit() {
    const body = text.trim()
    if (busy || disabled || !view.canSubmit || !request || !body) return
    if (attempted.current?.text !== body) attempted.current = { text: body, id: crypto.randomUUID() }
    setBusy(true)
    setError("")
    try {
      await taskInputSupplements.submit(workspaceId, projectId, taskId, {
        actionId: attempted.current.id, requestId: request.id, revision, text: body, ...(submission ? { submissionId: submission.id } : {}),
      })
      onChanged()
    } catch (reason) {
      if (!creativeAccessLost(reason) || !onAccessLost(reason)) {
        setError(reason instanceof AuthError && reason.code === "CONFLICT" ? "补件或任务状态已更新，请刷新后核对。" : creativeError(reason, "补件", "提交"))
      }
    } finally {
      setBusy(false)
    }
  }
  if (!request) return null
  return <article id={`task-input-${taskId}`} className="space-y-3 rounded-xl bg-muted/30 p-4 text-sm">
    <p className="break-all text-xs text-muted-foreground">原任务 {taskId}</p>
    <p className="whitespace-pre-wrap break-words"><strong>运营要求</strong><br />{request.text}</p>
    {view.status === "awaiting_input" && view.expiresAt && <p className="text-muted-foreground">提交期限 {new Date(view.expiresAt).toLocaleString("zh-CN", { hour12: false })}</p>}
    {submission && <p className="whitespace-pre-wrap break-words"><strong>当前提交</strong><br />{submission.text}</p>}
    {review?.decision === "returned" && <p role="status" className="whitespace-pre-wrap break-words">运营已退回 · {review.text}</p>}
    {view.status === "awaiting_input" && view.canSubmit && submission && !review && <p role="status">已提交，等待运营审核。</p>}
    {view.status === "awaiting_input" && !view.canSubmit && <p role="status">本次补件期限已到。</p>}
    {view.status === "user_not_continued" && view.canSubmit && <p role="status">任务已转为用户未继续。重新补交会开启新的补件等待，提交后仍需运营审核。</p>}
    {view.canSubmit && <form className="space-y-2" onSubmit={event => { event.preventDefault(); void submit() }}>
      <label className="grid gap-2">补充资料<textarea className="min-h-20 rounded-lg border bg-background p-2" required maxLength={4000} disabled={busy || disabled} value={text} onChange={event => setText(event.target.value)} /></label>
      <Button type="submit" size="sm" disabled={busy || disabled || !text.trim()}>{view.status === "user_not_continued" ? "继续原任务并提交补件" : submission ? "更新补件并提交审核" : "提交运营审核"}</Button>
    </form>}
    {error && <p role="alert" className="text-destructive">{error}</p>}
    {review?.decision === "approved" && <p role="status">补件已通过。</p>}
    {review?.decision === "approved" &&
      <MarketingTotalQuoteCard key={String(view.canGetQuote)} workspaceId={workspaceId} projectId={projectId} taskId={taskId}
        inputReviewId={review.id} confirmationOnly={!view.canGetQuote} onAccessLost={onAccessLost} />}
  </article>
}
