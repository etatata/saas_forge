"use client"

import { useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import { AuthError } from "../../../../packages/api-client/src/auth"
import { creativeAccessLost, notifyCreativeSessionLoss } from "../../../../packages/api-client/src/creative-errors"
import { readMarketingTaskStatus, type MarketingTaskStatus } from "../../../../packages/api-client/src/marketing-quotes"

const labels: Record<MarketingTaskStatus["status"], string> = {
  awaiting_confirmation: "等待确认",
  awaiting_input: "待补资料",
  queued: "已排队",
  running: "制作中",
  succeeded: "正式成片已完成",
  failed: "制作未完成",
  canceled: "已取消",
  user_not_continued: "用户未继续",
}

const dateTime = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short" })
const refreshInterval = 5000

export function MarketingTaskStatusPanel({ workspaceId, projectId, taskId, onOpenRecovery }: {
  workspaceId: string
  projectId: string
  taskId: string
  onOpenRecovery: (taskId: string) => void
}) {
  const [revision, refresh] = useState(0)
  const [task, setTask] = useState<MarketingTaskStatus | null>(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    const request = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    let retriedConflict = false
    let expiryRefreshes = 0
    async function read() {
      try {
        const next = await readMarketingTaskStatus(workspaceId, projectId, taskId, request.signal)
        if (request.signal.aborted) return
        if (next.videoTaskId !== taskId) throw new AuthError("NOT_FOUND")
        retriedConflict = false
        setTask(next)
        setFailed(false)
        if (next.status === "queued" || next.status === "running" || next.deadlineAt) {
          const interval = next.nextCheckAt ? Date.parse(next.nextCheckAt) - Date.now() : refreshInterval
          timer = setTimeout(read, Math.max(2000, Math.min(15000, interval)))
        } else if (next.status === "user_not_continued" && next.allowedActions.length === 1 && expiryRefreshes < 4) {
          expiryRefreshes += 1
          timer = setTimeout(read, 15000)
        }
      } catch (error) {
        if (request.signal.aborted) return
        setTask(null)
        setFailed(true)
        if (error instanceof AuthError && error.code === "CONFLICT" && !retriedConflict) {
          retriedConflict = true
          timer = setTimeout(read, 2000)
        }
        if (creativeAccessLost(error)) notifyCreativeSessionLoss(error)
      }
    }
    void read()
    return () => {
      request.abort()
      clearTimeout(timer)
    }
  }, [projectId, revision, taskId, workspaceId])

  const workUrl = task?.workVersionId && task.allowedActions.includes("review_work")
    ? `/w/${encodeURIComponent(workspaceId)}/projects/${encodeURIComponent(projectId)}/review?version=${encodeURIComponent(task.workVersionId)}`
    : undefined
  return <section aria-label="原任务状态" className="space-y-3 rounded-xl border bg-card p-4">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <h2 className="font-medium">原任务状态</h2>
      <Button size="sm" variant="outline" onClick={() => refresh(value => value + 1)}>刷新任务状态</Button>
    </div>
    {failed && <p role="alert" className="text-sm text-destructive">暂时无法读取原任务状态。</p>}
    {!failed && !task && <p role="status" className="text-sm text-muted-foreground">正在读取任务状态…</p>}
    {task && <>
      <p role="status" className="text-sm font-medium">{labels[task.status]}</p>
      <dl className="flex flex-wrap gap-x-6 gap-y-2 text-sm text-muted-foreground">
        <div><dt>最后更新</dt><dd><time dateTime={task.updatedAt}>{dateTime.format(new Date(task.updatedAt))}</time></dd></div>
        {task.nextCheckAt && <div><dt>下次检查</dt><dd><time dateTime={task.nextCheckAt}>{dateTime.format(new Date(task.nextCheckAt))}</time></dd></div>}
        {task.deadlineAt && <div><dt>等待截止</dt><dd><time dateTime={task.deadlineAt}>{dateTime.format(new Date(task.deadlineAt))}</time></dd></div>}
      </dl>
      <div className="flex flex-wrap gap-4 text-sm">
        {task.allowedActions.includes("submit_input") && <a className="text-primary underline" href={`#task-input-${taskId}`}>补充原任务资料</a>}
        {task.allowedActions.includes("request_recovery_quote") && <a className="text-primary underline" href="#task-wait-recovery" onClick={() => onOpenRecovery(taskId)}>{task.status === "awaiting_confirmation" ? "核对剩余制作报价" : "核对到期任务余量"}</a>}
        {workUrl && <a className="text-primary underline" href={workUrl}>复核原成片</a>}
      </div>
    </>}
  </section>
}
