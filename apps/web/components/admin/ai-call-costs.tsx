"use client"

import { useState, type FormEvent } from "react"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminAICallCosts, type AdminAICallCostPurpose } from "../../../../packages/api-client/src/admin-console"
import { Detail, Empty, formatTime, LoadState, useConsoleLoad } from "./console-kit"

const permission = "cost.read"
type Expense = AdminAICallCosts["expenses"][number]
const ledgerKinds: Record<Expense["kind"], string> = {
  grant: "发放",
  adjustment_debit: "调整扣减",
  generation_reserve: "生成预占",
  generation_release: "生成释放",
  generation_settle: "生成结算",
  generation_refund: "生成退回",
  refund_reserve: "退款冻结",
  refund_release: "退款解冻",
  refund_commit: "退款提交",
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
        {data.expenses.map(expense => <li key={expense.id} className="rounded-xl border p-4"><ExpenseDetail expense={expense} /></li>)}
      </ul>
    </>}
  </div>
}

export function ExpenseTotals({ totals }: { totals: AdminAICallCosts["originalExpenses"] }) {
  return totals.map(total => <dl key={total.id} className="grid gap-3 rounded-xl border p-4 sm:grid-cols-3">
        <Detail label="账务类型">{ledgerKinds[total.kind]}</Detail>
        <Detail label="Credits 金额">{total.amount}</Detail>
        <Detail label="可用余额变更">{total.availableDelta}</Detail>
        <Detail label="预占余额变更">{total.reservedDelta}</Detail>
        <Detail label="退款冻结变更">{total.refundReservedDelta}</Detail>
      </dl>)
}

export function ExpenseDetail({ expense }: { expense: Expense }) {
  return <div className="space-y-3">
          <h3 className="text-sm font-medium">{ledgerKinds[expense.kind]} · 序号 {expense.sequence}</h3>
          <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <Detail label="账务流水 ID">{expense.id}</Detail>
            <Detail label="业务标识">{expense.businessKey}</Detail>
            <Detail label="事务组">{expense.transactionGroupId}</Detail>
            <Detail label="账务单元">{expense.billingUnitId ?? "未绑定"}</Detail>
            <Detail label="预占 ID">{expense.reservationId ?? "无"}</Detail>
            <Detail label="额度批次">{expense.grantLotId ?? "无"}</Detail>
            <Detail label="Credits 金额">{expense.amount}</Detail>
            <Detail label="可用余额变更">{expense.availableDelta}</Detail>
            <Detail label="预占余额变更">{expense.reservedDelta}</Detail>
            <Detail label="退款冻结变更">{expense.refundReservedDelta}</Detail>
          </dl>
          {!!expense.allocations.length && <ul className="space-y-1 text-sm">
            {expense.allocations.map(allocation => <li key={allocation.allocationId}>分配 {allocation.allocationId} · {allocation.amount} Credits · 预占 {allocation.reservationId} · 批次 {allocation.grantLotId}</li>)}
          </ul>}
  </div>
}
