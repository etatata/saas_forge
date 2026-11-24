"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminWorkspaceTaskPage } from "../../../../packages/api-client/src/admin-console"
import { AdminTaskInputSupplement } from "./task-input-supplement"
import { Badge, Detail, Empty, formatTime, LoadState, useConsoleLoad } from "./console-kit"
import { WorkspaceTaskRecovery } from "./workspace-task-recovery"

const statuses: Record<string, string> = { awaiting_input: "等待补充", awaiting_confirmation: "等待确认", queued: "已入队", running: "执行中", succeeded: "执行成功", failed: "执行失败", canceled: "已取消", user_not_continued: "用户未继续" }

export function WorkspaceTasks({ workspaceId, canManageInput, canRecover }: { workspaceId: string; canManageInput: boolean; canRecover: boolean }) {
  const [openInputTask, setOpenInputTask] = useState("")
  const [openRecoveryTask, setOpenRecoveryTask] = useState("")
  const [history, setHistory] = useState<string[]>([])
  const cursor = history.at(-1) ?? null
  const page = useConsoleLoad<AdminWorkspaceTaskPage>(signal => adminConsoleAPI.workspaceTasks(workspaceId, cursor, signal), `${workspaceId}:${cursor ?? "first"}`)
  return <section aria-label="关联任务" className="space-y-3">
    <div className="flex items-center justify-between gap-3">
      <h3 className="text-sm font-semibold">关联任务</h3>
      <Button variant="outline" size="sm" onClick={page.reload}>刷新</Button>
    </div>
    <p className="text-xs leading-5 text-muted-foreground">按创建时间倒序；批量汇总不计视频任务。</p>
    <LoadState state={page.state} permission="video_task.read" onRetry={page.reload}>{data => <>
      <p className="text-xs text-muted-foreground">本页读取于 {formatTime(data.readAt)}</p>
      {data.items.length ? <ul className="space-y-3">{data.items.map(task => <li key={task.id} className="space-y-3 rounded-lg border p-3">
        <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
          <span className="font-medium">{task.kind === "batch_parent" ? "批量汇总（不计视频任务）" : task.kind === "variant" ? `变体：${task.variantKey}` : "单片"} · {task.workflowType === "marketing_video" ? "营销视频" : task.workflowType}</span>
          <Badge tone={task.status === "failed" ? "warning" : "muted"}>{statuses[task.status] ?? task.status}</Badge>
        </div>
        <dl className="grid gap-2 sm:grid-cols-2">
          <Detail label="任务 ID">{task.id}</Detail>
          <Detail label="请求 ID">{task.requestId}</Detail>
          <Detail label="项目 ID">{task.projectId}</Detail>
          <Detail label="技能版本">{task.skillVersionId}</Detail>
          {task.parentTaskId && <Detail label="父任务 ID">{task.parentTaskId}</Detail>}
          <Detail label="创建时间">{formatTime(task.createdAt)}</Detail>
          <Detail label="最后更新">{formatTime(task.updatedAt)}</Detail>
        </dl>
        {canManageInput && task.kind === "single" && task.workflowType === "marketing_video" && <div className="space-y-3">
          <Button type="button" size="sm" variant="outline" aria-expanded={openInputTask === task.id} onClick={() => setOpenInputTask(openInputTask === task.id ? "" : task.id)}>补件与审核</Button>
          {openInputTask === task.id && <AdminTaskInputSupplement workspaceId={workspaceId} projectId={task.projectId} taskId={task.id} onChanged={page.reload} />}
        </div>}
        {canRecover && task.kind === "single" && task.workflowType === "marketing_video" && task.status === "failed" && <div className="space-y-3">
          <Button type="button" size="sm" variant="outline" aria-expanded={openRecoveryTask === task.id} onClick={() => setOpenRecoveryTask(openRecoveryTask === task.id ? "" : task.id)}>恢复失败项</Button>
          {openRecoveryTask === task.id && <WorkspaceTaskRecovery target={{ workspaceId, projectId: task.projectId, taskId: task.id }} onClose={() => {
            setOpenRecoveryTask("")
            page.reload()
          }} />}
        </div>}
      </li>)}</ul> : <Empty>暂无已受理任务。</Empty>}
      {(history.length > 0 || data.pageInfo.nextCursor) && <div className="flex gap-2">
        <Button variant="outline" size="sm" disabled={!history.length} onClick={() => setHistory(current => current.slice(0, -1))}>上一页</Button>
        <Button variant="outline" size="sm" disabled={!data.pageInfo.nextCursor} onClick={() => { const next = data.pageInfo.nextCursor; if (next) setHistory(current => [...current, next]) }}>下一页</Button>
      </div>}
    </>}</LoadState>
  </section>
}
