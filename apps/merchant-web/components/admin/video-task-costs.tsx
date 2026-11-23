"use client"

import Link from "next/link"
import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminTaskExportRequest, type AdminTaskReportRequest, type AdminVideoTaskTimeline } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { ExpenseDetail, ExpenseTotals } from "./ai-call-costs"
import { Detail, Empty, errorMessage, formatTime, LoadState, useConsoleLoad } from "./console-kit"

export function VideoTaskCosts({ task, filters, allowed }: {
  task?: AdminVideoTaskTimeline["task"]; filters: string; allowed: boolean
}) {
  const [reportId, setReportId] = useState("")
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  const [action, setAction] = useState<{ purpose: string; key: string } | null>(null)
  const [reportPurpose, setReportPurpose] = useState<AdminTaskExportRequest["purpose"]>("operations_review")
  const { permissions } = useAdminSession()
  const canExport = permissions.includes("task_monitor.export")
  const report = useConsoleLoad((allowed || canExport) && reportId ? signal => adminConsoleAPI.videoTaskReport(reportId, signal) : null, reportId)
  const selected = new URLSearchParams(filters)

  async function create(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const purpose = new FormData(event.currentTarget).get("purpose")
    if (purpose !== "operations_review" && purpose !== "billing_review") return
    const key = action?.purpose === purpose ? action.key : crypto.randomUUID()
    const fromDate = selected.get("fromDate")
    const beforeDate = selected.get("beforeDate")
    if ((!fromDate || !beforeDate) && !task) return
    const before = new Date(task?.createdAt ?? 0)
    before.setUTCDate(before.getUTCDate() + 1)
    const hasRange = fromDate && beforeDate
    const filterNames = ["actorId", "taskId", "projectId", "skillId", "status", "failurePhase", "failureReason", "failureCause"]
    const taskFilters = Object.fromEntries(filterNames.flatMap(name => {
      const value = selected.get(name)
      return value ? [[name, value]] : []
    })) as AdminTaskReportRequest["filters"]
    const input: AdminTaskReportRequest = {
      workspaceId: task?.workspaceId ?? selected.get("workspaceId"),
      filters: task ? { taskId: task.id } : taskFilters,
      ...(allowed ? { costPurpose: purpose } : {}),
      fromDate: hasRange ? fromDate : task?.createdAt.slice(0, 10) ?? "",
      beforeDate: hasRange ? beforeDate : before.toISOString().slice(0, 10),
      timeZone: hasRange ? selected.get("timeZone") || "UTC" : "UTC",
    }
    setAction({ purpose, key })
    setPending(true)
    setError("")
    try {
      const created = await adminConsoleAPI.createVideoTaskReport(input, key)
      setReportPurpose(purpose)
      setReportId(created.id)
      setAction(null)
    } catch (reason) {
      setError(errorMessage(reason))
    } finally {
      setPending(false)
    }
  }

  return <section className="space-y-3" aria-labelledby="task-cost-panel">
    <h2 id="task-cost-panel" className="font-semibold">{!allowed && canExport ? "任务报告导出" : task ? "任务费用及关联 Credits" : "所选任务费用及关联 Credits"}</h2>
    {(allowed || canExport) ? <>
      <form onSubmit={create} className="flex flex-wrap items-end gap-3">
        <label className="grid gap-1 text-sm">查看用途
          <select name="purpose" required defaultValue="" className="h-9 rounded-md border bg-background px-2">
            <option value="" disabled>请选择用途</option>
            <option value="operations_review">运营核查</option>
            <option value="billing_review">账务核查</option>
          </select>
        </label>
        <Button type="submit" variant="outline" size="sm" disabled={pending}>{pending ? "正在生成…" : allowed ? "生成费用快照" : "生成任务快照"}</Button>
      </form>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {reportId && <LoadState state={report.state} permission="video_task.read" onRetry={report.reload}>{data => {
        const costs = data.report.costs
        if (!costs) return canExport ? <ReportExport key={data.report.id} reportId={data.report.id} purpose={reportPurpose} includeCosts={false} /> : <Empty>当前账号无成本查看权限。</Empty>
        const expenses = task ? data.items.find(item => item.id === task.id)?.costEvidence ?? [] : []
        const period = new URLSearchParams({ workspaceId: task?.workspaceId ?? data.report.workspaceId ?? "", fromDate: data.report.fromDate,
          beforeDate: data.report.beforeDate, timeZone: data.report.timeZone, purpose: costs.purpose, asOf: data.report.summary.asOf })
        return <>
          <dl className="grid gap-3 rounded-xl border p-4 sm:grid-cols-3">
            <Detail label="费用截止">{formatTime(data.report.summary.asOf)}</Detail>
            <Detail label="关联 Credits 净消耗">{costs.linkedCredits.ledgerCount ? costs.linkedCredits.net : "无关联流水"}</Detail>
            <Detail label="来源快照">{data.report.id}</Detail>
          </dl>
          {canExport && <ReportExport key={data.report.id} reportId={data.report.id} purpose={costs.purpose} includeCosts={allowed} />}
          <ExpenseTotals totals={costs.originalExpenses} />
          {task && (expenses.length ? <ul className="space-y-3">
            {expenses.map(expense => {
              const query = new URLSearchParams(period)
              query.set("snapshotId", data.report.id)
              query.set("eventId", expense.eventId)
              if (expense.occurredAt) {
                const day = new Date(expense.occurredAt)
                query.set("timeZone", "UTC")
                query.set("fromDate", day.toISOString().slice(0, 10))
                day.setUTCDate(day.getUTCDate() + 1)
                query.set("beforeDate", day.toISOString().slice(0, 10))
              }
              return <li key={expense.eventId} className="space-y-3 rounded-xl border p-4">
                <ExpenseDetail expense={expense} />
                <Link href={`/admin/model-costs?${query}#expense-${expense.eventId}`} className="text-sm text-primary underline">在模型成本中核对</Link>
              </li>
            })}
          </ul> : <Empty>此任务暂无费用记录。</Empty>)}
        </>
      }}</LoadState>}
    </> : <Empty>当前账号无成本查看权限。</Empty>}
  </section>
}

function ReportExport({ reportId, purpose, includeCosts }: { reportId: string; purpose: AdminTaskExportRequest["purpose"]; includeCosts: boolean }) {
  const [download, setDownload] = useState("")
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  async function prepare(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const fields = new FormData(event.currentTarget).get("fields")
    if (fields !== "tasks" && fields !== "costs") return
    setPending(true)
    setDownload("")
    setError("")
    try {
      const ticket = await adminConsoleAPI.prepareTaskExport(reportId, { fields, purpose })
      setDownload(adminConsoleAPI.taskExportDownloadURL(ticket.reportId, ticket.id))
    } catch (reason) {
      setError(errorMessage(reason))
    } finally {
      setPending(false)
    }
  }

  return <form onSubmit={prepare} className="flex flex-wrap items-end gap-3">
    <label className="grid gap-1 text-sm">导出字段
      <select name="fields" className="h-9 rounded-md border bg-background px-2" onChange={() => setDownload("")} disabled={pending}>
        <option value="tasks">任务信息</option>
        {includeCosts && <option value="costs">任务和费用</option>}
      </select>
    </label>
    <Button type="submit" size="sm" variant="outline" disabled={pending}>{pending ? "正在准备…" : "准备 CSV"}</Button>
    {download && <a href={download} referrerPolicy="origin" className="text-sm text-primary underline">下载 CSV</a>}
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
  </form>
}
