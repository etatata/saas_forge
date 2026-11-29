"use client"

import { useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { adminTaskInputSupplements, type ReviewTaskInput, type TaskInputSupplement } from "../../../../packages/api-client/src/task-input-supplements"
import { errorMessage, formatTime, LoadState, useConsoleLoad } from "./console-kit"

type Target = Pick<TaskInputSupplement, "workspaceId" | "projectId" | "taskId">

export function AdminTaskInputSupplement({ workspaceId, projectId, taskId, onChanged }: Target & { onChanged: () => void }) {
  const read = useConsoleLoad(signal => adminTaskInputSupplements.read(workspaceId, projectId, taskId, signal), `${workspaceId}:${projectId}:${taskId}`)
  return <section aria-label="任务补件" className="space-y-3 rounded-lg bg-muted/30 p-3">
    <div className="flex items-center justify-between gap-2">
      <h4 className="font-medium">任务补件</h4>
      <Button type="button" variant="outline" size="sm" onClick={read.reload}>刷新补件</Button>
    </div>
    <LoadState state={read.state} permission="task_input.manage" onRetry={read.reload}>
      {view => <SupplementActions key={`${view.revision}:${view.submission?.id ?? ""}:${view.review?.id ?? ""}`} view={view} onChanged={onChanged} />}
    </LoadState>
  </section>
}

function SupplementActions({ view, onChanged }: { view: TaskInputSupplement; onChanged: () => void }) {
  const { workspaceId, projectId, taskId, request, submission, review, revision } = view
  const [text, setText] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const attempted = useRef<{ fingerprint: string; id: string } | null>(null)
  async function submit(decision?: ReviewTaskInput["decision"]) {
    if (busy || (decision ? !view.canReview || !request || !submission : !view.canRequest)) return
    const body = decision === "approved" ? "" : text.trim()
    if (decision !== "approved" && !body) return
    const fingerprint = JSON.stringify([decision, body])
    if (attempted.current?.fingerprint !== fingerprint) attempted.current = { fingerprint, id: crypto.randomUUID() }
    const actionId = attempted.current.id
    setBusy(true)
    setError("")
    try {
      if (decision && request && submission) {
        await adminTaskInputSupplements.review(workspaceId, projectId, taskId, {
          actionId, revision, requestId: request.id, submissionId: submission.id, decision, ...(body ? { text: body } : {}),
        })
      } else {
        await adminTaskInputSupplements.request(workspaceId, projectId, taskId, { actionId, revision, text: body })
      }
      onChanged()
    } catch (reason) {
      if (reason instanceof AuthError && ["UNAUTHENTICATED", "FORBIDDEN"].includes(reason.code)) onChanged()
      else setError(reason instanceof AuthError && reason.code === "CONFLICT" ? "补件或任务状态已更新，请刷新后核对当前记录。" : errorMessage(reason))
    } finally {
      setBusy(false)
    }
  }
  return <div className="space-y-3 text-sm">
    {request && <p className="whitespace-pre-wrap break-words"><strong>补件要求</strong><br />{request.text}</p>}
    {view.status === "awaiting_input" && view.expiresAt && <p className="text-muted-foreground">补件期限 {formatTime(view.expiresAt)}</p>}
    {submission && <p className="whitespace-pre-wrap break-words"><strong>当前用户提交</strong> · {formatTime(submission.recordedAt)}<br />{submission.text}</p>}
    {review && <p role="status" className="whitespace-pre-wrap break-words">{review.decision === "approved" ? "当前补件已通过" : `已退回补充 · ${review.text}`}</p>}
    {view.status === "awaiting_input" && !submission && <p role="status">等待用户补交</p>}
    {view.canRequest && <form className="space-y-2" onSubmit={event => { event.preventDefault(); void submit() }}>
      <label className="grid gap-2">需要补充的资料<textarea className="min-h-20 rounded-lg border bg-background p-2" required maxLength={4000} disabled={busy} value={text} onChange={event => setText(event.target.value)} /></label>
      <Button type="submit" size="sm" disabled={busy || !text.trim()}>发起补件</Button>
    </form>}
    {view.canReview && <div className="space-y-2">
      <label className="grid gap-2">退回说明<textarea className="min-h-20 rounded-lg border bg-background p-2" maxLength={4000} disabled={busy} value={text} onChange={event => setText(event.target.value)} /></label>
      <div className="flex flex-wrap gap-2">
        <Button type="button" size="sm" disabled={busy} onClick={() => void submit("approved")}>审核通过</Button>
        <Button type="button" size="sm" variant="outline" disabled={busy || !text.trim()} onClick={() => void submit("returned")}>退回补充</Button>
      </div>
    </div>}
    {!request && !view.canRequest && <p className="text-muted-foreground">当前任务没有可发起的首次报价补件。</p>}
    {error && <p role="alert" className="text-destructive">{error}</p>}
  </div>
}
