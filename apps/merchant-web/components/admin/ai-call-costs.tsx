"use client"

import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminAICallCosts, type AdminAICallCostPurpose } from "../../../../packages/api-client/src/admin-console"
import { Detail, Empty, formatTime, LoadState, useConsoleLoad } from "./console-kit"

const permission = "cost.read"
type Expense = AdminAICallCosts["expenses"][number]
const states: Record<Expense["state"], string> = {
  unknown: "实际未知", provider_reported: "供应商报告实际", reconciled: "已对账",
}
const allocations: Record<Expense["allocationState"], string> = {
  unknown: "未知", pending: "待分摊", stale: "待按照调整后的费用重算", current: "已分摊",
}

export function AICallCosts({ attemptId, workspaceId, context, allowed }: { attemptId: string; workspaceId: string; context: string; allowed: boolean }) {
  const [purpose, setPurpose] = useState<AdminAICallCostPurpose | null>(null)
  const costs = useConsoleLoad(allowed && purpose ? signal => adminConsoleAPI.aiCallCosts(attemptId, workspaceId, purpose, context, signal) : null,
    JSON.stringify([attemptId, workspaceId, purpose, context]))

  function read(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const requested = new FormData(event.currentTarget).get("purpose")
    if (requested !== "operations_review" && requested !== "billing_review") return
    if (requested === purpose) costs.reload()
    setPurpose(requested)
  }

  return <section className="space-y-3" aria-labelledby="call-costs-title">
    <h2 id="call-costs-title" className="font-semibold">费用及关联 Credits</h2>
    {allowed ? <>
      <form className="flex flex-wrap items-end gap-2" onSubmit={read}>
        <label className="grid gap-1 text-sm">查看用途
          <select name="purpose" required defaultValue="" className="h-9 rounded-md border bg-background px-2">
            <option value="" disabled>请选择用途</option>
            <option value="operations_review">运营核查</option>
            <option value="billing_review">账务核查</option>
          </select>
        </label>
        <Button type="submit" size="sm" variant="outline">查看费用</Button>
      </form>
      {purpose && <LoadState state={costs.state} permission={permission} onRetry={costs.reload}>{data =>
        <ExpenseList data={data} />
      }</LoadState>}
    </> : <Empty>当前账号无成本查看权限。</Empty>}
  </section>
}

function ExpenseList({ data }: { data: AdminAICallCosts }) {
  return <div className="space-y-3">
    <dl className="grid gap-3 rounded-xl border p-4 sm:grid-cols-2">
      <Detail label="关联业务账务单元">{data.billingUnitId}</Detail>
      <Detail label="费用截止">{formatTime(data.asOf)}</Detail>
      <Detail label="读取时间">{formatTime(data.sourceReadAt)}</Detail>
      {data.snapshotId && <Detail label="来源快照">{data.snapshotId}</Detail>}
    </dl>
    {data.expenses.length === 0 ? <Empty>此尝试暂无费用记录。</Empty> : <>
      <ExpenseTotals totals={data.originalExpenses} />
      <ul className="space-y-3">
        {data.expenses.map(expense => <li key={expense.eventId} className="rounded-xl border p-4"><ExpenseDetail expense={expense} /></li>)}
      </ul>
    </>}
  </div>
}

export function ExpenseTotals({ totals }: { totals: AdminAICallCosts["originalExpenses"] }) {
  return totals.map(total => <dl key={total.currency} className="grid gap-3 rounded-xl border p-4 sm:grid-cols-3">
        <Detail label={`已知实际（${total.currency}）`}>{total.knownActual ?? "未知"}</Detail>
        <Detail label="可折算实际（人民币）">{total.cnyKnown ?? "未知"}</Detail>
        <Detail label={`未分摊（${total.currency}）`}>{total.unallocated ?? "未知"}</Detail>
      </dl>)
}

export function ExpenseDetail({ expense }: { expense: Expense }) {
  return <div className="space-y-3">
          <h3 className="text-sm font-medium">{states[expense.state]} · 修订 {expense.revision}</h3>
          <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Detail label="费用事件">{expense.eventId}</Detail>
            <Detail label="计量">{expense.quantity === null ? "数量未知" : `${expense.quantity} ${expense.unit}`}</Detail>
            <Detail label="原币实际">{expense.actual === null ? "未知" : `${expense.actual} ${expense.currency}`}</Detail>
            {expense.estimate && <Detail label="历史估算">{expense.estimate.amount} {expense.estimate.currency}</Detail>}
            <Detail label="费用来源">{expense.sourceRef}</Detail>
            <Detail label="费用证据">{expense.evidenceId}</Detail>
            {expense.occurredAt && <Detail label="原始费用发生时间">{formatTime(expense.occurredAt)}</Detail>}
            {expense.adjustment && <>
              <Detail label="调整前实际">{expense.adjustment.previousActual === null ? "未知" : `${expense.adjustment.previousActual} ${expense.adjustment.previousCurrency}`}</Detail>
              <Detail label="调整差额">{expense.adjustment.delta ?? "跨币种"}</Detail>
              <Detail label="调整原因">{expense.adjustment.reasonCode}</Detail>
            </>}
            {expense.fx && <>
              <Detail label="人民币汇率">{expense.fx.rateCny}</Detail>
              <Detail label="汇率来源">{expense.fx.sourceRef}</Detail>
              <Detail label="汇率证据">{expense.fx.evidenceId}</Detail>
            </>}
            <Detail label="分摊状态">{allocations[expense.allocationState]}</Detail>
          </dl>
          {!!expense.effectiveShares?.length && <ul className="space-y-1 text-sm">
            {expense.effectiveShares.map(share => <li key={share.unitId}>账务单元 {share.unitId} · {share.amount} {expense.currency}</li>)}
          </ul>}
  </div>
}
