"use client"

import { useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { adminDAGRecovery, type AdminDAGRecoveryOffer, type AdminDAGRecoveryReceipt } from "../../../../packages/api-client/src/admin-dag-recovery"
import { errorMessage, formatTime, LoadState, useConsoleLoad } from "./console-kit"

type Target = { workspaceId: string; projectId: string; taskId: string }

export function WorkspaceTaskRecovery({ target, onClose }: { target: Target; onClose: () => void }) {
  const read = useConsoleLoad(signal => adminDAGRecovery.read(target, signal), target.taskId)
  return <section aria-label="恢复失败项" className="space-y-3 rounded-lg bg-muted/30 p-3">
    <h4 className="font-medium">恢复失败项</h4>
    <LoadState state={read.state} permission="merchant.manage、video_task.read" onRetry={read.reload}>
      {({ offer }) => offer
        ? <RecoveryConfirmation key={`${offer.graphId}:${offer.sourceCycle}`} target={target} offer={offer} onClose={onClose} />
        : <p role="status" className="text-sm text-muted-foreground">当前任务没有可提交的恢复窗口。</p>}
    </LoadState>
  </section>
}

function RecoveryConfirmation({ target, offer, onClose }: { target: Target; offer: AdminDAGRecoveryOffer; onClose: () => void }) {
  const action = useRef("")
  const submitting = useRef(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [receipt, setReceipt] = useState<AdminDAGRecoveryReceipt>()
  const [blocked, setBlocked] = useState(false)

  async function submit() {
    if (submitting.current || blocked || receipt) return
    action.current ||= crypto.randomUUID()
    submitting.current = true
    setBusy(true)
    setError("")
    try {
      setReceipt(await adminDAGRecovery.submit(target, { graphId: offer.graphId, sourceCycle: offer.sourceCycle, actionId: action.current }))
    } catch (reason) {
      if (reason instanceof AuthError && ["UNAUTHENTICATED", "FORBIDDEN", "WORKSPACE_RESTRICTED", "CONFLICT", "NOT_FOUND"].includes(reason.code)) {
        setBlocked(true)
        setError(reason.code === "CONFLICT" ? "当前条件已变化或失败项暂不能恢复。请返回并刷新任务。" : errorMessage(reason))
      } else {
        setError(errorMessage(reason))
      }
    } finally {
      setBusy(false)
      submitting.current = false
    }
  }

  return <div className="space-y-2 text-sm">
    {receipt ? <p role="status">已提交恢复，原任务进入第 {receipt.targetCycle} 个执行代次。</p> : <>
      <p>恢复截止时间 {formatTime(offer.expiresAt)}</p>
      <p className="text-muted-foreground">保留已成功的产物，对原任务中符合条件的失败项重新排队。</p>
      {error && <p role="alert" className="text-destructive">{error}</p>}
    </>}
    <div className="flex gap-2">
      {!receipt && <Button type="button" size="sm" disabled={busy || blocked} onClick={() => void submit()}>{busy ? "正在提交" : "确认恢复"}</Button>}
      <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onClose}>返回</Button>
    </div>
  </div>
}
