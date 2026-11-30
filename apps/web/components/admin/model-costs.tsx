"use client"

import { NativeSelect } from "@/components/ui/native-select"
import { adminLocalePath } from "@/lib/admin-locale"

import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { ExpenseDetail, ExpenseTotals } from "./ai-call-costs"
import { Detail, Empty, Forbidden, formatTime, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"

const permission = "cost.read"

export function ModelCostsPage({ filters }: { filters: string }) {
  const { permissions } = useAdminSession()
  const { locale, t } = useAdminCopy()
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
    <h1 className="text-2xl font-semibold">{t("modelCosts.title")}</h1>
    <form action={adminLocalePath(locale, "model-costs")} className="flex flex-wrap items-end gap-3">
      <label className="grid gap-1 text-sm">{t("modelCosts.workspaceId")}<Input name="workspaceId" defaultValue={workspaceId} maxLength={36} required /></label>
      <label className="grid gap-1 text-sm">{t("modelCosts.fromDate")}<Input name="fromDate" type="date" defaultValue={query.get("fromDate") ?? currentDate} required /></label>
      <label className="grid gap-1 text-sm">{t("modelCosts.beforeDate")}<Input name="beforeDate" type="date" defaultValue={query.get("beforeDate") ?? nextDate} required /></label>
      <label className="grid gap-1 text-sm">{t("modelCosts.timeZone")}<Input name="timeZone" defaultValue={query.get("timeZone") ?? "UTC"} maxLength={100} required /></label>
      <label className="grid gap-1 text-sm">{t("modelCosts.purpose")}
        <NativeSelect name="purpose" required defaultValue={query.get("purpose") ?? ""}>
          <option value="" disabled>{t("modelCosts.selectPurpose")}</option>
          <option value="operations_review">{t("modelCosts.operationsReview")}</option>
          <option value="billing_review">{t("modelCosts.billingReview")}</option>
        </NativeSelect>
      </label>
      <Button type="submit" variant="outline">{t("modelCosts.query")}</Button>
    </form>
    {active && <LoadState state={report.state} permission={permission} onRetry={report.reload}>{data => <>
      <dl className="grid gap-3 rounded-xl border p-4 sm:grid-cols-2 lg:grid-cols-4">
        <Detail label={t("modelCosts.asOf")}>{formatTime(data.asOf, locale)}</Detail>
        {data.snapshotId && <Detail label={t("modelCosts.snapshot")}>{data.snapshotId}</Detail>}
        <Detail label={t("modelCosts.ledgerCount")}>{new Intl.NumberFormat(locale).format(data.originalExpenses.length)}</Detail>
      </dl>
      <ExpenseTotals totals={data.originalExpenses} />
      {data.expenses.length === 0 ? <Empty>{t("modelCosts.empty")}</Empty> : <ul className="space-y-3">
        {data.expenses.map(({ evidence, provider, model, attemptId }) => {
          const context = new URLSearchParams({ callWorkspaceId: workspaceId, costAsOf: data.asOf })
          if (data.snapshotId) {
            context.set("costSnapshotId", data.snapshotId)
            context.set("costEventId", evidence.id)
          }
          return <li key={evidence.id} id={`expense-${evidence.id}`} className="space-y-3 rounded-xl border p-4">
          <div className="flex flex-wrap items-center gap-3 text-sm">
            <strong>{provider}{model && ` · ${model}`}</strong>
            {attemptId && permissions.includes("ai_call.read") && <Link className="text-primary underline" href={
              `${adminLocalePath(locale, "ai-calls")}/${encodeURIComponent(attemptId)}?${context}`
            }>{t("modelCosts.viewCall")}</Link>}
          </div>
          <ExpenseDetail expense={evidence} />
        </li>})}
      </ul>}
    </>}</LoadState>}
  </div>
}
