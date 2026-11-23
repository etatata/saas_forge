"use client"

import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { browserActionRecovery, recoveryError } from "../../../../packages/api-client/src/action-recovery"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { creativeAccessLost, notifyCreativeSessionLoss } from "../../../../packages/api-client/src/creative-errors"
import {
  acceptWorkVersion, submitWorkAppeal, type WorkAppealReason, type WorkReviewVersion,
} from "../../../../packages/api-client/src/works"

const reasons: Record<WorkAppealReason, string> = {
  PRODUCT_MISMATCH: "商品不符",
  PRICE_MISMATCH: "价格不符",
  BRAND_MISMATCH: "品牌标识不符",
  TEXT_MISMATCH: "关键文字有误",
  AUDIO_VIDEO_MISMATCH: "音画问题",
  TRUNCATED_CONTENT: "内容缺失或截断",
}
const uuid = /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/
const revision = /^(0|[1-9][0-9]{0,18})$/

type WorkWithFile = WorkReviewVersion & { file: NonNullable<WorkReviewVersion["file"]> }
type Locator = { key: string; fileVersionId: string } & (
  | { kind: "acceptance"; expectedRevision: string }
  | { kind: "appeal"; reasonCode: WorkAppealReason }
)

function isReason(value: unknown): value is WorkAppealReason {
  return typeof value === "string" && Object.hasOwn(reasons, value)
}

function readLocator(value: unknown, fileVersionId: string): Locator | null {
  if (value === null) return null
  if (typeof value !== "object" || !value) throw new Error(recoveryError)
  const data = value as Record<string, unknown>
  const { key, kind, expectedRevision, reasonCode } = data
  if (typeof key !== "string" || !uuid.test(key) || data.fileVersionId !== fileVersionId) {
    throw new Error(recoveryError)
  }
  if (kind === "acceptance" && typeof expectedRevision === "string" && revision.test(expectedRevision)) {
    return { key, fileVersionId, kind, expectedRevision }
  }
  if (kind === "appeal" && isReason(reasonCode)) return { key, fileVersionId, kind, reasonCode }
  throw new Error(recoveryError)
}

export function WorkReviewActions({ scope, workspaceId, work, refresh }: {
  scope: string
  workspaceId: string
  work: WorkWithFile
  refresh: () => void
}) {
  const [pending, setPending] = useState<Locator | null>()
  const [reason, setReason] = useState<WorkAppealReason | "">("")
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState("")
  const active = useRef<AbortController | null>(null)
  const { projectId, workVersionId, file: { fileVersionId } } = work

  useEffect(() => {
    let current = true
    void Promise.resolve().then(() => {
      if (!current) return
      try {
        const recovery = browserActionRecovery(scope, ["work-review", projectId, workVersionId])
        setPending(readLocator(recovery.read(), fileVersionId))
      } catch {
        setProblem(recoveryError)
      }
    })
    return () => {
      current = false
      active.current?.abort()
    }
  }, [scope, projectId, workVersionId, fileVersionId])

  async function submit(intent: Locator) {
    if (active.current) return
    const request = new AbortController()
    active.current = request
    setBusy(true)
    setProblem("")
    try {
      const recovery = browserActionRecovery(scope, ["work-review", projectId, workVersionId])
      recovery.write(intent)
      setPending(intent)
      let receipt
      try {
        receipt = intent.kind === "acceptance"
          ? await acceptWorkVersion(workspaceId, work, { file: work.file, expectedRevision: intent.expectedRevision }, intent.key, request.signal)
          : await submitWorkAppeal(workspaceId, work, { file: work.file, reasonCode: intent.reasonCode }, intent.key, request.signal)
      } catch (error) {
        if (request.signal.aborted) return
        if (creativeAccessLost(error)) {
          refresh()
          notifyCreativeSessionLoss(error)
          return
        }
        if (error instanceof AuthError && ["INVALID_INPUT", "CONFLICT", "CSRF_REJECTED", "ORIGIN_REJECTED"].includes(error.code)) {
          recovery.clear()
          setPending(null)
          setProblem("作品操作未提交。请刷新复核状态后再确认。")
          return
        }
        setProblem("提交结果待核对。请恢复原作品操作。")
        return
      }
      if (request.signal.aborted) return
      if (!receipt || receipt.workVersionId !== workVersionId || !uuid.test(receipt.id)) {
        setProblem("提交结果待核对。请恢复原作品操作。")
        return
      }
      recovery.clear()
      refresh()
    } catch {
      if (!request.signal.aborted) setProblem(recoveryError)
    } finally {
      active.current = null
      if (!request.signal.aborted) setBusy(false)
    }
  }

  return (
    <div className="space-y-4 border-t pt-4">
      {work.latestAppeal && (
        <div className="space-y-1 text-sm">
          <p role="status">申诉已提交 · {reasons[work.latestAppeal.reasonCode]}</p>
          <p className="break-all text-muted-foreground">回执 {work.latestAppeal.id}</p>
        </div>
      )}
      {pending && (
        <Button variant="outline" disabled={busy} onClick={() => void submit(pending)}>
          恢复原作品操作
        </Button>
      )}
      {pending === null && (
        <div className="space-y-4">
          {work.technical === "succeeded" && work.acceptance !== "accepted" && (
            <Button disabled={busy || !revision.test(work.acceptanceRevision)} onClick={() => void submit({
              key: crypto.randomUUID(), fileVersionId, kind: "acceptance", expectedRevision: work.acceptanceRevision,
            })}>
              {work.sampleCoverage ? "确认接受样片" : "确认接受"} V{work.ordinal}
            </Button>
          )}
          <div className="flex flex-wrap items-end gap-2">
            <label className="grid gap-1 text-sm">
              质量问题
              <select
                className="h-8 rounded-lg border bg-background px-2 text-sm focus-visible:ring-2 focus-visible:ring-ring"
                value={reason}
                onChange={event => {
                  const value = event.currentTarget.value
                  setReason(isReason(value) ? value : "")
                }}
              >
                <option value="">选择问题类型</option>
                {Object.entries(reasons).map(([code, label]) => <option key={code} value={code}>{label}</option>)}
              </select>
            </label>
            <Button variant="outline" disabled={busy || !reason} onClick={() => {
              if (reason) void submit({ key: crypto.randomUUID(), fileVersionId, kind: "appeal", reasonCode: reason })
            }}>
              提交质量申诉
            </Button>
          </div>
        </div>
      )}
      {problem && <p role="alert" className="text-sm text-destructive">{problem}</p>}
    </div>
  )
}
