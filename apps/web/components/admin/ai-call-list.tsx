"use client"

import { NativeSelect } from "@/components/ui/native-select"
import { adminLocalePath } from "@/lib/admin-locale"

import { formatNumber } from "@/lib/format"
import { ledgerKinds } from "./ai-call-costs"
import Link from "next/link"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { adminConsoleAPI, type AdminAICallPage } from "../../../../packages/api-client/src/admin-console"
import { useAdminSession } from "./admin-boundary"
import { Empty, Forbidden, formatTime, LoadState, useAdminCopy, useConsoleLoad } from "./console-kit"

type Item = AdminAICallPage["items"][number]
const statuses: Record<Item["status"], string> = {
  unknown: "aiCalls.status.unknown", accepted: "aiCalls.status.accepted", succeeded: "aiCalls.status.succeeded", rejected: "aiCalls.status.rejected", failed: "aiCalls.status.failed",
}
const permission = "ai_call.read"
const usageUnits: Record<string, string> = {
  input_tokens: "aiCalls.usage.inputTokens", output_tokens: "aiCalls.usage.outputTokens", images: "aiCalls.usage.images", audio_seconds: "aiCalls.usage.audioSeconds", audio: "aiCalls.usage.audio",
}

export function AICallsPage({ filters }: { filters: string }) {
  const { permissions } = useAdminSession()
  const { locale, t } = useAdminCopy()
  const allowed = permissions.includes(permission)
  const query = new URLSearchParams(filters)
  const page = useConsoleLoad(allowed ? signal => adminConsoleAPI.aiCalls(query, signal) : null, filters)
  if (!allowed) return <Forbidden permission={permission} />

  const fromDate = query.get("fromDate") ?? ""
  const beforeDate = query.get("beforeDate") ?? ""
  const timeZone = query.get("timeZone") ?? "UTC"
  const first = new URLSearchParams(query)
  first.delete("cursor")
  return <div className="space-y-5">
    <h1 className="text-2xl font-semibold">{t("aiCalls.title")}</h1>
    <form action={adminLocalePath(locale, "ai-calls")} className="flex flex-wrap items-end gap-3">
      <label className="grid gap-1 text-sm">{t("aiCalls.fromDate")}<Input type="date" name="fromDate" defaultValue={fromDate} required /></label>
      <label className="grid gap-1 text-sm">{t("aiCalls.beforeDate")}<Input type="date" name="beforeDate" defaultValue={beforeDate} min={fromDate} required /></label>
      <label className="grid gap-1 text-sm">{t("aiCalls.timeZone")}<Input name="timeZone" defaultValue={timeZone} required maxLength={100} /></label>
      <label className="grid gap-1 text-sm">{t("aiCalls.workspaceId")}<Input name="workspaceId" defaultValue={query.get("workspaceId") ?? ""} maxLength={36} /></label>
      <label className="grid gap-1 text-sm">{t("aiCalls.jobId")}<Input name="jobId" defaultValue={query.get("jobId") ?? ""} maxLength={36} /></label>
      {permissions.includes("cost.read") && <label className="grid gap-1 text-sm">{t("aiCalls.costPurpose")}
        <NativeSelect name="costPurpose" defaultValue={query.get("costPurpose") ?? ""}>
          <option value="">{t("aiCalls.hideCosts")}</option>
          <option value="operations_review">{t("aiCalls.operationsReview")}</option>
          <option value="billing_review">{t("aiCalls.billingReview")}</option>
        </NativeSelect>
      </label>}
      <Button type="submit" variant="outline">{t("aiCalls.query")}</Button>
    </form>
    <LoadState state={page.state} permission={permission} onRetry={page.reload}>{data => <>
      {data.items.length === 0 ? <Empty>{t("aiCalls.empty")}</Empty> :
        <div className="overflow-x-auto rounded-xl border">
          <table className="w-full min-w-[64rem] text-left text-sm">
            <thead className="border-b bg-muted/40 text-muted-foreground"><tr>
              {[t("aiCalls.jobAttempt"), t("aiCalls.providerModel"), t("aiCalls.accountConfig"), t("aiCalls.externalId"), t("aiCalls.transportTime"), t("aiCalls.statusLabel"), t("aiCalls.usageLabel"), t("aiCalls.cost")].map(label =>
                <th key={label} scope="col" className="px-4 py-3 font-medium">{label}</th>
              )}
            </tr></thead>
            <tbody>{data.items.map(item => {
              const context = new URLSearchParams(query)
              context.set("callWorkspaceId", item.workspaceId)
              context.set("returnCallList", "1")
              return <tr key={item.id} className="border-b align-top last:border-0">
                <td className="px-4 py-3">
                  <Link className="font-medium text-primary underline" href={`${adminLocalePath(locale, "ai-calls")}/${encodeURIComponent(item.id)}?${context}`}>{t("aiCalls.viewAttempt", { number: item.number })}</Link>
                  <span className="mt-1 block break-all text-xs text-muted-foreground">{item.jobId}</span>
                </td>
                <td className="px-4 py-3">{item.provider} · {item.model}<span className="mt-1 block text-xs text-muted-foreground">{item.capability}</span></td>
                <td className="px-4 py-3">{item.accountRef}<span className="mt-1 block break-all text-xs text-muted-foreground">{item.routeVersionId}</span></td>
                <td className="break-all px-4 py-3">{item.externalId || t("aiCalls.missingRecord")}</td>
                <td className="space-y-1 px-4 py-3 text-xs">
                  <div>{t("aiCalls.submitted")} {formatTime(item.submittedAt, locale)}</div>
                  <div>{t("aiCalls.firstResponse")} {formatTime(item.firstResponseAt, locale)}</div>
                  <div>{t("aiCalls.finished")} {formatTime(item.finishedAt, locale)}</div>
                </td>
                <td className="px-4 py-3">{t(statuses[item.status])}
                  {item.errorHttpStatus && <span className="block text-xs">HTTP {item.errorHttpStatus}</span>}
                  {item.errorProviderState && <span className="block text-xs">{item.errorProviderState}</span>}
                </td>
                <td className="px-4 py-3">{item.usage ? Object.entries(item.usage).map(([unit, quantity]) =>
                  <span key={unit} className="block whitespace-nowrap">{quantity} {usageUnits[unit] ? t(usageUnits[unit]) : unit}</span>
                ) : t("aiCalls.unknown")}</td>
                <td className="space-y-1 px-4 py-3">{permissions.includes("cost.read") ? (item.costs ? <>
                  {item.costs.originalExpenses.length ? item.costs.originalExpenses.map(entry => <div key={entry.id}>
                    {t(ledgerKinds[entry.kind])} · {formatNumber(BigInt(entry.amount), locale)} {t("payments.credits")} · {t("aiCalls.availableDelta")} {formatNumber(BigInt(entry.availableDelta), locale)} · {t("aiCalls.reservedDelta")} {formatNumber(BigInt(entry.reservedDelta), locale)}
                  </div>) : <span>{t("aiCalls.noCosts")}</span>}
                  <span className="block break-all text-xs text-muted-foreground">{t("aiCalls.billingUnit")} {item.costs.billingUnitId}</span>
                </> : t("aiCalls.selectPurpose")) : t("aiCalls.unauthorized")}</td>
              </tr>
            })}</tbody>
          </table>
        </div>}
      {(query.has("cursor") || data.nextCursor) && <nav aria-label={t("aiCalls.pagination")} className="flex gap-4 text-sm">
        {query.has("cursor") && <Link className="text-primary underline" href={`${adminLocalePath(locale, "ai-calls")}?${first}`}>{t("aiCalls.firstPage")}</Link>}
        {data.nextCursor && <Link className="text-primary underline" href={`${adminLocalePath(locale, "ai-calls")}?${new URLSearchParams([...first, ["cursor", data.nextCursor]])}`}>{t("aiCalls.nextPage")}</Link>}
      </nav>}
    </>}</LoadState>
  </div>
}
