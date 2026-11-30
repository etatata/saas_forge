"use client"

import { NativeSelect } from "@/components/ui/native-select"
import { useState, type FormEvent } from "react"
import { formatNumber } from "@/lib/format"
import { Button } from "@/components/ui/button"
import { adminConsoleAPI, type AdminAICallCosts, type AdminAICallCostPurpose } from "../../../../packages/api-client/src/admin-console"
import { Detail, Empty, formatTime, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"

const permission = "cost.read"
type Expense = AdminAICallCosts["expenses"][number]
export const ledgerKinds: Record<Expense["kind"], string> = {
  grant: "aiCalls.ledger.grant",
  adjustment_debit: "aiCalls.ledger.adjustmentDebit",
  generation_reserve: "aiCalls.ledger.generationReserve",
  generation_release: "aiCalls.ledger.generationRelease",
  generation_settle: "aiCalls.ledger.generationSettle",
  generation_refund: "aiCalls.ledger.generationRefund",
  refund_reserve: "aiCalls.ledger.refundReserve",
  refund_release: "aiCalls.ledger.refundRelease",
  refund_commit: "aiCalls.ledger.refundCommit",
}

export function AICallCosts({ attemptId, workspaceId, context, allowed }: { attemptId: string; workspaceId: string; context: string; allowed: boolean }) {
  const { t } = useAdminCopy()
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
    <h2 id="call-costs-title" className="font-semibold">{t("aiCalls.costTitle")}</h2>
    {allowed ? <>
      <form className="flex flex-wrap items-end gap-2" onSubmit={read}>
        <label className="grid gap-1 text-sm">{t("aiCalls.viewPurpose")}
          <NativeSelect name="purpose" required defaultValue="">
            <option value="" disabled>{t("modelCosts.selectPurpose")}</option>
            <option value="operations_review">{t("aiCalls.operationsReview")}</option>
            <option value="billing_review">{t("aiCalls.billingReview")}</option>
          </NativeSelect>
        </label>
        <Button type="submit" size="sm" variant="outline">{t("modelCosts.query")}</Button>
      </form>
      {purpose && <LoadState state={costs.state} permission={permission} onRetry={costs.reload}>{data =>
        <ExpenseList data={data} />
      }</LoadState>}
    </> : <Empty>{t("aiCalls.costsPermission")}</Empty>}
  </section>
}

function ExpenseList({ data }: { data: AdminAICallCosts }) {
  const { locale, t } = useAdminCopy()
  return <div className="space-y-3">
    <dl className="grid gap-3 rounded-xl border p-4 sm:grid-cols-2">
      <Detail label={t("aiCalls.billingUnit")}>{data.billingUnitId}</Detail>
      <Detail label={t("aiCalls.costAsOf")}>{formatTime(data.asOf, locale)}</Detail>
      <Detail label={t("aiCalls.readAt")}>{formatTime(data.sourceReadAt, locale)}</Detail>
      {data.snapshotId && <Detail label={t("aiCalls.sourceSnapshot")}>{data.snapshotId}</Detail>}
    </dl>
    {data.expenses.length === 0 ? <Empty>{t("aiCalls.noExpense")}</Empty> : <>
      <ExpenseTotals totals={data.originalExpenses} />
      <ul className="space-y-3">
        {data.expenses.map(expense => <li key={expense.id} className="rounded-xl border p-4"><ExpenseDetail expense={expense} /></li>)}
      </ul>
    </>}
  </div>
}

export function ExpenseTotals({ totals }: { totals: AdminAICallCosts["originalExpenses"] }) {
  const { t } = useAdminCopy()
  return totals.map(total => <dl key={total.id} className="grid gap-3 rounded-xl border p-4 sm:grid-cols-3">
    <Detail label={t("aiCalls.entryType")}>{t(ledgerKinds[total.kind])}</Detail>
    <BalanceChanges entry={total} />
  </dl>)
}

function BalanceChanges({ entry }: { entry: Expense }) {
  const { locale, t } = useAdminCopy()
  return <>
    <Detail label={t("payments.credits")}>{formatNumber(BigInt(entry.amount), locale)}</Detail>
    <Detail label={t("aiCalls.availableDelta")}>{formatNumber(BigInt(entry.availableDelta), locale)}</Detail>
    <Detail label={t("aiCalls.reservedDelta")}>{formatNumber(BigInt(entry.reservedDelta), locale)}</Detail>
    <Detail label={t("aiCalls.refundReservedDelta")}>{formatNumber(BigInt(entry.refundReservedDelta), locale)}</Detail>
  </>
}

export function ExpenseDetail({ expense }: { expense: Expense }) {
  const { locale, t } = useAdminCopy()
  return <div className="space-y-3">
    <h3 className="text-sm font-medium">{t(ledgerKinds[expense.kind])} · #{formatNumber(BigInt(expense.sequence), locale)}</h3>
    <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
      <Detail label={t("credits.ledger")}>{expense.id}</Detail>
      <Detail label={t("credits.businessRef")}>{expense.businessKey}</Detail>
      <Detail label={t("aiCalls.transactionGroup")}>{expense.transactionGroupId}</Detail>
      <Detail label={t("aiCalls.billingUnit")}>{expense.billingUnitId ?? "—"}</Detail>
      <Detail label={t("aiCalls.reservation")}>{expense.reservationId ?? "—"}</Detail>
      <Detail label={t("aiCalls.grantLot")}>{expense.grantLotId ?? "—"}</Detail>
      <BalanceChanges entry={expense} />
    </dl>
    {!!expense.allocations.length && <ul className="space-y-1 text-sm">
      {expense.allocations.map(allocation => <li key={allocation.allocationId}>{t("aiCalls.allocation", {
        id: allocation.allocationId, amount: formatNumber(BigInt(allocation.amount), locale),
        reservation: allocation.reservationId, lot: allocation.grantLotId,
      })}</li>)}
    </ul>}
  </div>
}
