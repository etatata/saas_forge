"use client"

import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { ExpenseDetail, ExpenseTotals } from "./ai-call-costs"
import { Detail, Empty, Forbidden, formatTime, LoadState, useConsoleLoad } from "./console-kit"

const permission = "cost.read"

export function ModelCostsPage({ filters }: { filters: string }) {
  const { permissions } = useAdminSession()
  const allowed = permissions.includes(permission)
  const query = new URLSearchParams(filters)
  const active = ["workspaceId", "fromDate", "beforeDate", "timeZone", "purpose"].every(name => query.has(name))
  const report = useConsoleLoad(allowed && active ? signal => adminConsoleAPI.modelCosts(query, signal) : null, filters)
  if (!allowed) return <Forbidden permission={permission} />

  const workspaceId = query.get("workspaceId") ?? ""
  const date = new Date()
  const currentDate = date.toISOString().slice(0, 10)
  date.setUTCDate(date.getUTCDate() + 1)
  const nextDate = date.toISOString().slice(0, 10)
  return <div className="space-y-5">
    <h1 className="text-2xl font-semibold">模型成本</h1>
    <form action="/admin/model-costs" className="flex flex-wrap items-end gap-3">
      <label className="grid gap-1 text-sm">空间 ID<Input name="workspaceId" defaultValue={workspaceId} maxLength={36} required /></label>
      <label className="grid gap-1 text-sm">起始日期<Input name="fromDate" type="date" defaultValue={query.get("fromDate") ?? currentDate} required /></label>
      <label className="grid gap-1 text-sm">截止日期（不含）<Input name="beforeDate" type="date" defaultValue={query.get("beforeDate") ?? nextDate} required /></label>
      <label className="grid gap-1 text-sm">时区<Input name="timeZone" defaultValue={query.get("timeZone") ?? "UTC"} maxLength={100} required /></label>
      <label className="grid gap-1 text-sm">查看用途
        <select name="purpose" required defaultValue={query.get("purpose") ?? ""} className="h-9 rounded-md border bg-background px-2">
          <option value="" disabled>请选择用途</option>
          <option value="operations_review">运营核查</option>
          <option value="billing_review">账务核查</option>
        </select>
      </label>
      <Button type="submit" variant="outline">查询费用</Button>
    </form>
    {active && <LoadState state={report.state} permission={permission} onRetry={report.reload}>{data => <>
      <dl className="grid gap-3 rounded-xl border p-4 sm:grid-cols-2 lg:grid-cols-4">
        <Detail label="费用截止">{formatTime(data.asOf)}</Detail>
        {data.snapshotId && <Detail label="来源快照">{data.snapshotId}</Detail>}
        <Detail label="关联 Credits 净消耗">{data.linkedCredits.ledgerCount > 0 ? data.linkedCredits.net : "无关联流水"}</Detail>
        <Detail label="关联 Credits 结算">{data.linkedCredits.ledgerCount > 0 ? data.linkedCredits.settled : "—"}</Detail>
        <Detail label="关联 Credits 退回">{data.linkedCredits.ledgerCount > 0 ? data.linkedCredits.returned : "—"}</Detail>
      </dl>
      <ExpenseTotals totals={data.originalExpenses} />
      {data.expenses.length === 0 ? <Empty>此范围暂无费用记录。</Empty> : <ul className="space-y-3">
        {data.expenses.map(({ evidence, provider, model, attemptId }) => {
          const context = new URLSearchParams({ callWorkspaceId: workspaceId, costAsOf: data.asOf })
          if (data.snapshotId) {
            context.set("costSnapshotId", data.snapshotId)
            context.set("costEventId", evidence.eventId)
          }
          return <li key={evidence.eventId} id={`expense-${evidence.eventId}`} className="space-y-3 rounded-xl border p-4">
          <div className="flex flex-wrap items-center gap-3 text-sm">
            <strong>{provider}{model && ` · ${model}`}</strong>
            {attemptId && permissions.includes("ai_call.read") && <Link className="text-primary underline" href={
              `/admin/ai-calls/${encodeURIComponent(attemptId)}?${context}`
            }>查看调用详情</Link>}
          </div>
          <ExpenseDetail expense={evidence} />
        </li>})}
      </ul>}
    </>}</LoadState>}
  </div>
}
