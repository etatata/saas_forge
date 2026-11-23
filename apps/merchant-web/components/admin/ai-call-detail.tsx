"use client"

import Link from "next/link"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminAICallDetail } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { AICallCosts } from "./ai-call-costs"
import { Detail, Empty, Forbidden, formatTime, LoadState, useConsoleLoad } from "./console-kit"

const directionLabels: Record<AdminAICallDetail["evidence"]["items"][number]["direction"], string> = {
  request: "提交请求", response: "同步响应", poll: "状态查询", callback: "回调", retrieval: "取回", result: "结果",
}
const statusLabels: Record<AdminAICallDetail["attempt"]["status"], string> = {
  accepted: "供应商已受理", unknown: "结果未知", succeeded: "供应商成功", failed: "供应商失败", rejected: "供应商拒绝",
}
const transportLabels = { prepared: "已准备", response_received: "已收到响应", transport_failed: "传输失败" }
const captureLabels = { capture_failed: "采集失败", complete: "完整", too_large: "超限", truncated: "截断" }
const payloadLabels = { no_body: "未留存" }
const permission = "ai_call.read"

export function AICallDetailPage({ attemptId, workspaceId, taskFilters, callListFilters, costContext }: {
  attemptId: string; workspaceId: string; taskFilters: string; callListFilters: string; costContext: string
}) {
  const { permissions } = useAdminSession()
  const allowed = permissions.includes(permission)
  const [history, setHistory] = useState<string[]>([])
  const after = history.at(-1) ?? null
  const detail = useConsoleLoad(allowed ? signal => adminConsoleAPI.aiCallDetail(attemptId, workspaceId, after, signal) : null,
    JSON.stringify([attemptId, workspaceId, after]))
  if (!allowed) return <Forbidden permission={permission} />

  return <div className="space-y-5">
    {callListFilters && <Link className="text-sm text-primary underline" href={`/admin/ai-calls?${callListFilters}`}>返回 AI 调用列表</Link>}
    <h1 className="text-2xl font-semibold">AI 调用详情</h1>
    <LoadState state={detail.state} permission={permission} onRetry={detail.reload}>{({ attempt, evidence, taskId }) => <>
      {taskId && permissions.includes("video_task.read") && <Link className="text-sm text-primary underline" href={
        `/admin/video-tasks/${encodeURIComponent(taskId)}${taskFilters ? `?${taskFilters}` : ""}`
      }>返回任务时间线</Link>}
      <dl className="grid gap-3 rounded-xl border p-4 sm:grid-cols-2 lg:grid-cols-3">
        <Detail label="尝试 ID">{attempt.id}</Detail>
        <Detail label="空间 ID">{attempt.workspaceId}</Detail>
        <Detail label="作业 ID">{attempt.jobId}</Detail>
        <Detail label="尝试序号">{attempt.number}</Detail>
        <Detail label="能力">{attempt.capability}</Detail>
        <Detail label="供应商与模型">{attempt.provider} · {attempt.model}</Detail>
        <Detail label="提交时间">{attempt.submittedAt ? formatTime(attempt.submittedAt) : "缺少传输时间记录"}</Detail>
        <Detail label="当前状态">{statusLabels[attempt.status]}</Detail>
      </dl>
      <section className="space-y-3" aria-label="调用证据">
        <div className="flex items-center justify-between gap-2">
          <h2 className="font-semibold">调用证据</h2>
          <Button type="button" variant="outline" size="sm" onClick={detail.reload}>刷新</Button>
        </div>
        {evidence.items.length === 0 ? <Empty>此页暂无调用证据。</Empty> : <ol className="space-y-3">
          {evidence.items.map(item => <li key={item.id} className="space-y-2 rounded-xl border p-4">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <strong>{directionLabels[item.direction]} #{item.sequence}</strong>
              <time className="text-muted-foreground" dateTime={item.observedAt}>{formatTime(item.observedAt)}</time>
            </div>
            <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              <Detail label="证据 ID">{item.id}</Detail>
              {item.transportState && <Detail label="传输状态">{transportLabels[item.transportState]}</Detail>}
              {item.httpStatus && <Detail label="HTTP 状态">{item.httpStatus}</Detail>}
              {item.providerState && <Detail label="供应商状态">{item.providerState}</Detail>}
              {item.model && <Detail label="实际模型">{item.model}</Detail>}
              {item.resolution && <Detail label="分辨率">{item.resolution}</Detail>}
              {item.durationSeconds && <Detail label="时长（秒）">{item.durationSeconds}</Detail>}
              {item.direction === "request" && <>
                <Detail label="提示词">{item.promptPresent ? "已提供" : "未提供"}</Detail>
                <Detail label="媒体数量">{item.mediaCount}</Detail>
                <Detail label="水印">{item.watermark ? "启用" : "关闭"}</Detail>
              </>}
              <Detail label="安全元数据">{item.metadataBytes} 字节</Detail>
              <Detail label="元数据采集状态">{item.metadataCaptureStates
                ? item.metadataCaptureStates.map(state => captureLabels[state]).join("、") || "无独立采集记录"
                : "状态未提供"}</Detail>
              <Detail label="正文状态">{payloadLabels[item.payloadState]}</Detail>
            </dl>
          </li>)}
        </ol>}
        <div className="flex gap-2">
          {history.length > 0 && <Button type="button" variant="outline" size="sm" onClick={() => setHistory(current => current.slice(0, -1))}>上一页</Button>}
          <NextEvidencePage cursor={evidence.nextSequence} onNext={cursor => setHistory(current => [...current, cursor])} />
        </div>
      </section>
    </>}</LoadState>
    <AICallCosts attemptId={attemptId} workspaceId={workspaceId} context={costContext} allowed={permissions.includes("cost.read")} />
  </div>
}

function NextEvidencePage({ cursor, onNext }: { cursor: string | null; onNext: (value: string) => void }) {
  if (!cursor) return null
  return <Button type="button" variant="outline" size="sm" onClick={() => onNext(cursor)}>下一页</Button>
}
