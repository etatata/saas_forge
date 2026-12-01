"use client"

import { useEffect, useState, type FormEvent } from "react"
import { Coins, Layers, SquareCheck } from "lucide-react"
import { useUserSessionScope } from "@/components/auth/user-session-context"
import { UserSidebar } from "@/components/user-sidebar"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { readUserCreditUsage, type UserCreditUsage } from "../../../../packages/api-client/src/billing-usage"
import { userAccessLost, notifyUserSessionLoss } from "../../../../packages/api-client/src/user-errors"
import { userAppPath } from "@/lib/user-surface"
import { SubscriptionSummary } from "@/components/user-console/user-console"
import { useTranslations } from "next-intl"

const kindLabels: Record<UserCreditUsage["items"][number]["kind"], string> = {
  grant: "kind.grant",
  adjustment_debit: "kind.adjustmentDebit",
  generation_reserve: "kind.generationReserve",
  generation_release: "kind.generationRelease",
  generation_settle: "kind.generationSettle",
  generation_refund: "kind.generationRefund",
  refund_reserve: "kind.refundReserve",
  refund_release: "kind.refundRelease",
  refund_commit: "kind.refundCommit",
}

function credits(value: string) {
  return new Intl.NumberFormat("zh-CN").format(BigInt(value))
}

type Query = { fromDate: string; beforeDate: string; cursor: string; revision: number }
type State = { kind: "loading" } | { kind: "denied" } | { kind: "failed" } | { kind: "loaded"; report: UserCreditUsage }
const month: Query = { fromDate: "", beforeDate: "", cursor: "", revision: 0 }

export function BillingUsagePage({ workspaceId, locale }: { workspaceId: string; locale: string }) {
  const scope = useUserSessionScope()
  return <BillingUsageContent key={JSON.stringify([scope, workspaceId, locale])} scope={scope} workspaceId={workspaceId} locale={locale} />
}

function BillingUsageContent({ scope, workspaceId, locale }: { scope: string; workspaceId: string; locale: string }) {
  const t = useTranslations("billing")
  const [query, setQuery] = useState(month)
  const [state, setState] = useState<State>({ kind: "loading" })
  const [dates, setDates] = useState({ fromDate: "", beforeDate: "" })

  useEffect(() => {
    if (!scope) return
    const controller = new AbortController()
    const params = new URLSearchParams()
    if (query.fromDate) params.set("fromDate", query.fromDate)
    if (query.beforeDate) params.set("beforeDate", query.beforeDate)
    if (query.cursor) params.set("cursor", query.cursor)
    void readUserCreditUsage(workspaceId, params, controller.signal).then(report => {
      if (!controller.signal.aborted) setState({ kind: "loaded", report })
    }).catch(error => {
      if (controller.signal.aborted) return
      setState({ kind: userAccessLost(error) ? "denied" : "failed" })
      notifyUserSessionLoss(error)
    })
    return () => controller.abort()
  }, [query, scope, workspaceId])

  function load(next: Omit<Query, "revision">) {
    setState({ kind: "loading" })
    setQuery(current => ({ ...next, revision: current.revision + 1 }))
  }

  function applyDates(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    load({ ...dates, cursor: "" })
  }

  return (
    <div className="min-h-svh bg-background text-foreground md:grid md:grid-cols-[220px_1fr]">
      <UserSidebar locale={locale} workspaceId={workspaceId} section="billing" />
      <main className="min-w-0 space-y-6 p-6 lg:p-10">
        <h1 className="text-3xl font-semibold tracking-tight">{t("usageTitle")}</h1>
        <SubscriptionSummary workspaceId={workspaceId} />
        {state.kind !== "denied" && (
          <form className="flex flex-wrap items-end gap-3" onSubmit={applyDates}>
            <label className="grid gap-1 text-sm">{t("fromDate")}<Input type="date" required value={dates.fromDate} onChange={event => setDates({ ...dates, fromDate: event.target.value })} /></label>
            <label className="grid gap-1 text-sm">{t("beforeDate")}<Input type="date" required value={dates.beforeDate} onChange={event => setDates({ ...dates, beforeDate: event.target.value })} /></label>
            <Button type="submit" variant="outline">{t("filter")}</Button>
            <Button type="button" variant="ghost" onClick={() => { setDates({ fromDate: "", beforeDate: "" }); load(month) }}>{t("thisMonth")}</Button>
          </form>
        )}
        {state.kind === "loading" && <p role="status" className="text-sm text-muted-foreground">{t("loadingUsage")}</p>}
        {state.kind === "denied" && <p role="alert" className="text-sm text-destructive">{t("accessDenied")}<a href={userAppPath(locale)} className="ml-2 underline">{t("backToWorkspace")}</a></p>}
        {state.kind === "failed" && (
          <div role="alert" className="space-y-2 text-sm text-destructive">
            <p>{t("loadFailed")}</p>
            <Button variant="outline" onClick={() => load(query)}>{t("retry")}</Button>
          </div>
        )}
        {state.kind === "loaded" && <UsageReport report={state.report} query={query} load={load} />}
      </main>
    </div>
  )
}

function UsageReport({ report, query, load }: { report: UserCreditUsage; query: Query; load: (next: Omit<Query, "revision">) => void }) {
  const t = useTranslations("billing")
  const dateTime = new Intl.DateTimeFormat(undefined, { timeZone: report.timeZone, dateStyle: "medium", timeStyle: "short" })
  const totals = [
    { label: t("availableBalance"), value: `${credits(report.wallet.available)} Credits`, icon: Coins },
    { label: t("netUsage"), value: `${credits(report.summary.net)} Credits`, icon: Layers },
    { label: t("settledTasks"), value: report.summary.taskCount, icon: SquareCheck },
  ]
  const period = { fromDate: report.fromDate, beforeDate: report.beforeDate }
  return (
    <>
      <p className="text-sm text-muted-foreground">{t("period", { from: report.fromDate, before: report.beforeDate, timeZone: report.timeZone })}</p>
      <dl className="grid gap-3 sm:grid-cols-3">
        {totals.map(({ label, value, icon: Icon }) => (
          <div key={label} className="grid grid-cols-[auto_1fr] gap-x-3 rounded-xl border bg-card p-4">
            <Icon className="row-span-2 mt-0.5 size-5 text-primary" aria-hidden="true" />
            <dt className="text-sm text-muted-foreground">{label}</dt>
            <dd className="text-2xl font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <p className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-muted-foreground">
        <span>{t("reservedUsage", { value: credits(report.wallet.reserved) })}</span>
        <span>{t("refundReserved", { value: credits(report.wallet.refundReserved) })}</span>
        <span>{t("settledUsage", { value: credits(report.summary.settled) })}</span>
        <span>{t("returnedUsage", { value: credits(report.summary.returned) })}</span>
      </p>
      <section className="space-y-4 rounded-xl border bg-card p-4" aria-labelledby="usage-postings">
        <h2 id="usage-postings" className="text-lg font-semibold">{t("usageRecords")}</h2>
        {report.items.length === 0 ? <p className="text-sm text-muted-foreground">{t("emptyUsage")}</p> : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="bg-muted text-muted-foreground"><tr>
                <th scope="col" className="px-3 py-2">{t("postedAt")}</th>
                <th scope="col" className="px-3 py-2">{t("kindLabel")}</th>
                <th scope="col" className="px-3 py-2 text-right">Credits</th>
                <th scope="col" className="px-3 py-2">{t("ledger")}</th>
              </tr></thead>
              <tbody>{report.items.map(entry => (
                <tr key={entry.id} className="border-t">
                  <td className="whitespace-nowrap px-3 py-2"><time dateTime={entry.postedAt}>{dateTime.format(new Date(entry.postedAt))}</time></td>
                  <td className="min-w-28 px-3 py-2">{t(kindLabels[entry.kind])}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{credits(entry.amount)}</td>
                  <td className="px-3 py-2">
                    <details><summary className="cursor-pointer text-primary">{t("ledgerId")}</summary>
                      <p className="break-all">{entry.id}</p>
                      {entry.originalEntryId && entry.originalPostedAt && entry.originalAmount && (
                        <div className="mt-1 space-y-1">
                          <p>{t("originalDebit", { value: credits(entry.originalAmount) })} · <time dateTime={entry.originalPostedAt}>{dateTime.format(new Date(entry.originalPostedAt))}</time></p>
                          <p className="break-all">{entry.originalEntryId}</p>
                        </div>
                      )}
                    </details>
                  </td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
        <div className="flex flex-wrap items-center gap-2">
          {query.cursor && <Button variant="outline" onClick={() => load({ ...period, cursor: "" })}>{t("firstPage")}</Button>}
          {report.nextCursor && <Button variant="outline" onClick={() => load({ ...period, cursor: report.nextCursor ?? "" })}>{t("nextPage")}</Button>}
        </div>
      </section>
    </>
  )
}
